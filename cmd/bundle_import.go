// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

func newBundleImportCmd() *cobra.Command {
	var typeMap, defaultType string
	var write, copyAssets, noIgnore bool
	c := &cobra.Command{
		Use:   "import <source-dir> <dest-dir>",
		Short: "Turn a plain Markdown tree into a bundle; a dry run unless you pass --write",
		Long: "import reads the Markdown tree in source-dir and builds a bundle from it in dest-dir. " +
			"Without --write it is a dry run: it prints what it would do and writes nothing, not " +
			"even dest-dir. With --write it writes the bundle, then validates it and prints the result. " +
			"source-dir is only read, never changed. dest-dir must not be inside source-dir, and it " +
			"must be missing or an empty directory.\n\n" +
			"Every node needs a type, and import never makes one up. A file keeps the type its own " +
			"frontmatter gives it. Otherwise the first rule in --type-map whose pattern matches the " +
			"file's path gives it one, else --default-type does. A file none of those covers is not " +
			"imported, and the report lists it as needing a decision. A type map is a YAML file of " +
			"`pattern: Type` lines, tried in order. In a pattern, * matches within one directory, ** " +
			"matches across directories, and ? matches one character.\n\n" +
			"Each file is copied byte for byte with frontmatter added: type, title (the first `# ` " +
			"heading, else the file name), and created and modified (now, the way `okfctl node new` " +
			"stamps them; SOURCE_DATE_EPOCH pins it). Frontmatter a file already has is kept as " +
			"written; only missing keys are added. A file whose frontmatter does not parse is skipped " +
			"and listed. The body is never reflowed or retitled, and no link is rewritten: the tree " +
			"keeps its layout, so relative links between files still resolve.\n\n" +
			"import writes index.md and log.md itself, the way the node commands do, and log.md gets " +
			"one entry recording the import. A source file named index.md or log.md is a name the " +
			"bundle reserves. It is imported as index-imported.md or log-imported.md in the same " +
			"directory, or skipped if that name is taken, and the report lists it either way. Other " +
			"files are listed and left behind unless you pass --copy-assets. Hidden files and " +
			"directories are never imported, and vendored and build directories (node_modules, " +
			"venv, dist, ...) are skipped unless you pass --no-ignore. Symbolic links are never followed.\n\n" +
			"The report gives a count for each rule, then the files needing a type, the files " +
			"skipped and why, the renamed files, and the exact command that applies the plan. " +
			"--format json prints it as the versioned JSON envelope. created and modified record the " +
			"import, not the files' history. Once the bundle is committed to git, " +
			"`okfctl node refresh` can set modified from it.\n\n" +
			"The guide at https://okfctl.dev/guides/importing/ walks through an import.",
		Example: "  $ mkdir -p notes/wine\n" +
			"  $ printf '# Tannin\\n\\nGrape skins. See [oak](oak.md).\\n' > notes/wine/tannin.md\n" +
			"  $ printf '# Oak\\n' > notes/wine/oak.md\n" +
			"  $ printf '# Scratch\\n' > notes/scratch.md\n" +
			"  $ printf 'wine/**: Concept\\n' > types.yaml\n" +
			"  $ okfctl bundle import notes kb --type-map types.yaml\n" +
			"  Dry run: nothing written. Plan to import notes into kb:\n" +
			"\n" +
			"  3 Markdown files: 2 to import, 1 with no type, 0 skipped.\n" +
			"\n" +
			"  Types:\n" +
			"    2  wine/** -> Concept\n" +
			"\n" +
			"  No type (no rule matched and no --default-type), not imported:\n" +
			"    scratch.md\n" +
			"\n" +
			"  Links are not rewritten: the tree keeps its layout, so relative links still resolve.\n" +
			"\n" +
			"  To apply:\n" +
			"    okfctl bundle import notes kb --type-map types.yaml --write\n" +
			"  $ okfctl bundle import notes kb --type-map types.yaml --write\n" +
			"  Wrote 2 nodes from notes into kb, plus index.md and log.md:\n" +
			"\n" +
			"  3 Markdown files: 2 imported, 1 with no type, 0 skipped.\n" +
			"\n" +
			"  Types:\n" +
			"    2  wine/** -> Concept\n" +
			"\n" +
			"  No type (no rule matched and no --default-type), not imported:\n" +
			"    scratch.md\n" +
			"\n" +
			"  Links are not rewritten: the tree keeps its layout, so relative links still resolve.\n" +
			"\n" +
			"  validate: OK: bundle conforms to the OKF spec floor\n" +
			"\n" +
			"  Next:\n" +
			"    okfctl lint kb\n" +
			"    okfctl node refresh kb   (after a git commit: set modified from git history)",
		Args: usageArgs(cobra.ExactArgs(2)),
	}
	out := addFormatFlagOnly(c)
	c.Flags().StringVar(&typeMap, "type-map", "", "YAML `file` of ordered pattern: Type rules; the first pattern matching a file's path gives its type")
	c.Flags().StringVar(&defaultType, "default-type", "", "type for a file no rule matches (no default: such a file is listed, not imported)")
	c.Flags().BoolVar(&write, "write", false, "write the bundle (without it, import is a dry run that writes nothing)")
	c.Flags().BoolVar(&copyAssets, "copy-assets", false, "also copy non-Markdown files, such as images, keeping their paths")
	c.Flags().BoolVar(&noIgnore, "no-ignore", false, "also import vendored and build directories (node_modules, venv, dist, ...) skipped by default; hidden directories are never imported")
	c.RunE = func(cmd *cobra.Command, args []string) error {
		mode, err := out.mode(cmd)
		if err != nil {
			return err
		}
		source, dest := args[0], args[1]
		if cmd.Flags().Changed("default-type") && strings.TrimSpace(defaultType) == "" {
			return envelope.WithCode(envelope.CodeUsage, "", errors.New("--default-type must be a non-empty type name"))
		}
		opts := okf.ImportOptions{DefaultType: defaultType, CopyAssets: copyAssets, NoIgnore: noIgnore}
		if typeMap != "" {
			raw, err := os.ReadFile(typeMap) //nolint:gosec // G304: the type map file the user named
			if err != nil {
				return envelope.WithCode(envelope.CodeUsage, typeMap, fmt.Errorf("read --type-map: %w", err))
			}
			if opts.Rules, err = okf.ParseTypeMap(raw); err != nil {
				return envelope.WithCode(envelope.CodeUsage, typeMap, fmt.Errorf("%s: %w", typeMap, err))
			}
		}
		plan, err := okf.PlanImport(source, dest, opts)
		if err != nil {
			return importError(source, dest, err)
		}
		r := &plan.Report
		if write {
			if err := plan.Apply(); err != nil {
				return envelope.WithCode(envelope.CodeInternal, dest, fmt.Errorf("write bundle: %w", err))
			}
			v := okf.ValidateImported(dest, noIgnore)
			r.Validation = &v
			r.NextSteps = []string{
				"okfctl lint " + shellQuote(dest),
				"okfctl node refresh " + shellQuote(dest) + "   (after a git commit: set modified from git history)",
			}
		} else {
			r.ApplyCommand = applyCommand(source, dest, typeMap, defaultType, copyAssets, noIgnore)
		}
		if mode == modeEnvelope {
			if err := emit(cmd, mode, "import report", *r); err != nil {
				return err
			}
		} else {
			printImportReport(cmd.OutOrStdout(), r)
		}
		if r.Validation != nil && !r.Validation.OK {
			return strictGate(fmt.Errorf("the imported bundle fails validate with %d finding(s); this is an okfctl bug, please report it", len(r.Validation.Findings)))
		}
		return nil
	}
	return c
}

// importError gives a refused import its envelope code.
func importError(source, dest string, err error) error {
	switch {
	case errors.Is(err, okf.ErrSourceNotFound):
		return envelope.WithCode(envelope.CodeSourceNotFound, source, err)
	case errors.Is(err, okf.ErrDestInsideSource):
		return envelope.WithCode(envelope.CodeDestInsideSource, dest, err)
	case errors.Is(err, okf.ErrDestNotEmpty):
		return envelope.WithCode(envelope.CodeDestNotEmpty, dest, err)
	}
	return envelope.WithCode(envelope.CodeBundleUnreadable, source, err)
}

// applyCommand is the command that writes a dry run's plan.
func applyCommand(source, dest, typeMap, defaultType string, copyAssets, noIgnore bool) string {
	parts := []string{"okfctl", "bundle", "import", shellQuote(source), shellQuote(dest)}
	if typeMap != "" {
		parts = append(parts, "--type-map", shellQuote(typeMap))
	}
	if defaultType != "" {
		parts = append(parts, "--default-type", shellQuote(defaultType))
	}
	if copyAssets {
		parts = append(parts, "--copy-assets")
	}
	if noIgnore {
		parts = append(parts, "--no-ignore")
	}
	return strings.Join(append(parts, "--write"), " ")
}

// shellQuote quotes s for a POSIX shell when it holds anything but safe
// characters, so a printed command can be pasted as is.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:=+@%,") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func printImportReport(w io.Writer, r *okf.ImportReport) {
	verb := "to import"
	if r.Written {
		fmt.Fprintf(w, "Wrote %d node%s from %s into %s, plus index.md and log.md:\n\n",
			r.Counts.Imported, plural(r.Counts.Imported, "", "s"), r.Source, r.Dest)
		verb = "imported"
	} else {
		fmt.Fprintf(w, "Dry run: nothing written. Plan to import %s into %s:\n\n", r.Source, r.Dest)
	}
	fmt.Fprintf(w, "%d Markdown file%s: %d %s, %d with no type, %d skipped.\n",
		r.Counts.Markdown, plural(r.Counts.Markdown, "", "s"), r.Counts.Imported, verb, r.Counts.Unmatched, r.Counts.Skipped)

	if r.Counts.Imported > 0 {
		// Right-align the counts so the rule column lines up.
		width := len(fmt.Sprint(max(r.Counts.FromRules, r.Counts.FromDefault, r.Counts.FromFrontmatter)))
		for _, rule := range r.Rules {
			width = max(width, len(fmt.Sprint(rule.Files)))
		}
		fmt.Fprintln(w, "\nTypes:")
		for _, rule := range r.Rules {
			fmt.Fprintf(w, "  %*d  %s -> %s\n", width, rule.Files, rule.Pattern, rule.Type)
		}
		if r.Counts.FromDefault > 0 {
			fmt.Fprintf(w, "  %*d  --default-type -> %s\n", width, r.Counts.FromDefault, r.DefaultType)
		}
		if r.Counts.FromFrontmatter > 0 {
			fmt.Fprintf(w, "  %*d  kept the type in their own frontmatter:\n", width, r.Counts.FromFrontmatter)
			for _, f := range r.Files {
				if f.TypeFrom != okf.TypeFromFrontmatter {
					continue
				}
				if f.RuleType != "" && f.RuleType != f.Type {
					fmt.Fprintf(w, "      %s: %s (a rule would have given %s)\n", f.Source, f.Type, f.RuleType)
				} else {
					fmt.Fprintf(w, "      %s: %s\n", f.Source, f.Type)
				}
			}
		}
	}
	list := func(title string, items []string) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(w, "\n%s\n", title)
		for _, it := range items {
			fmt.Fprintf(w, "  %s\n", it)
		}
	}
	list("No type (no rule matched and no --default-type), not imported:", r.Unmatched)
	var skipped []string
	for _, s := range r.Skipped {
		skipped = append(skipped, s.Path+": "+s.Reason)
	}
	list("Skipped:", skipped)
	var coll []string
	for _, c := range r.Collisions {
		if c.Action == okf.CollisionRenamed {
			coll = append(coll, fmt.Sprintf("%s -> %s", c.Source, c.Dest))
		} else {
			coll = append(coll, fmt.Sprintf("%s: skipped, %s is taken", c.Source, c.Dest))
		}
	}
	list("Reserved names (index.md and log.md belong to the bundle):", coll)
	if r.AssetsCopied {
		list("Other files, copied:", r.Assets)
	} else {
		list("Other files, not copied (pass --copy-assets to copy them):", r.Assets)
	}
	list("Directories skipped (pass --no-ignore to import them):", r.SkippedDirs)

	fmt.Fprintln(w, "\nLinks are not rewritten: the tree keeps its layout, so relative links still resolve.")
	if r.Validation != nil {
		fmt.Fprintln(w)
		for _, f := range r.Validation.Findings {
			fmt.Fprintf(w, "validate: FAIL %s: %s\n", f.Path, f.Message)
		}
		for _, f := range r.Validation.Warnings {
			fmt.Fprintf(w, "validate: warning %s: %s\n", f.Path, f.Message)
		}
		if r.Validation.OK {
			fmt.Fprintln(w, "validate: OK: bundle conforms to the OKF spec floor")
		}
	}
	if r.ApplyCommand != "" {
		fmt.Fprintf(w, "\nTo apply:\n  %s\n", r.ApplyCommand)
	}
	list("Next:", r.NextSteps)
}
