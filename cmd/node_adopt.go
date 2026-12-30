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
	"sort"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// newNodeAdoptCmd builds `node adopt`, the authoring step that turns existing
// Markdown files into concepts in place. OKF v0.3 §4 says a concept file MUST
// start with a line that is exactly `---`, so a file that opens with an HTML
// comment and only then a YAML block is not a concept, and okfctl's readers
// keep saying so. adopt is the explicit rewrite: the YAML block moves to line
// 1 with the comment after it, or a file with no block gets one, and the
// --set/--source edits `node edit` takes apply on top.
func newNodeAdoptCmd() *cobra.Command {
	var bundle string
	var all, dry, noIgnore bool
	var sets, sources []string
	var output *outputFlags
	c := &cobra.Command{
		Use:   "adopt <path>...",
		Short: "Turn existing Markdown files into nodes in place, then update log.md and index.md",
		Long: "adopt makes each Markdown file you name in the bundle --bundle names (the current directory " +
			"by default) into a concept node where it stands. The .md suffix is optional. Use it to bring " +
			"a repository of notes into a bundle without moving a file. --all adopts every .md file that " +
			"isn't a concept yet. index.md and log.md are never concepts, and adopt refuses them.\n\n" +
			"The spec says a concept file starts with a line that is exactly `---`. adopt handles three shapes:\n\n" +
			"A file with no frontmatter gets a new block at the top, holding the --set and --source fields. " +
			"The rest of the file becomes the body, byte for byte.\n\n" +
			"A file that opens with an HTML comment and then a `---` YAML block has the block moved to line 1, " +
			"its bytes as they were, and the comment put right after it as the start of the body. If the " +
			"YAML doesn't parse, or text other than blank lines sits between the comment and the `---`, adopt " +
			"refuses and changes nothing. With only blank lines after the comment, the `---` line has to open " +
			"a closed block that holds YAML keys: a horizontal rule, an unclosed `---`, or an empty block could " +
			"be either, so adopt refuses those too. okfctl doesn't read such a file as a concept until you adopt it: " +
			"validate reports it as not a concept, with no frontmatter.\n\n" +
			"A file that already starts with `---` keeps its shape. --set and --source change it exactly as " +
			"`okfctl node edit` would.\n\n" +
			"--set and --source work as they do on node edit, which describes them in full. Every file " +
			"has to come out with a non-empty type, so a file without one needs --set type=<type>. A file " +
			"that changes gets modified set to now and an \"adopted <path>\" line in log.md, and index.md " +
			"is rebuilt once at the end. A file that is already a concept, with nothing to set, is listed " +
			"as unchanged and not written.\n\n" +
			"--dry-run prints a unified diff of each change and writes nothing. adopt checks every file " +
			"before it writes one: a refused file, or a file that would fail validate, makes adopt list " +
			"each problem, exit 1, and leave every file as it was.\n\n" +
			"--format json prints the result in the okfctl.dev/v1 envelope: one entry per file with its " +
			"shape, its action, and on --dry-run its diff.",
		Example: "  $ okfctl bundle init drafts\n" +
			"  Initialized OKF bundle in drafts\n" +
			"  $ printf '# KCD Texas\\n\\nOne day of talks.\\n' > drafts/kcd.md\n" +
			"  $ printf -- '<!-- draft notes -->\\n---\\ntitle: Draft\\n---\\n\\nText.\\n' > drafts/draft.md\n" +
			"  $ okfctl node adopt draft --bundle drafts\n" +
			"  okfctl: 1 file(s) refused; nothing was written:\n" +
			"    draft.md: would not be a concept: it has no non-empty type; pass --set type=<type> (OKF spec, \"Concepts, assets, and other files\")\n" +
			"  $ okfctl node adopt kcd --set type=venue --bundle drafts --dry-run\n" +
			"  --- a/kcd.md\n" +
			"  +++ b/kcd.md\n" +
			"  @@ -1,3 +1,8 @@\n" +
			"  +---\n" +
			"  +type: venue\n" +
			"  +modified: <TIMESTAMP>\n" +
			"  +---\n" +
			"  +\n" +
			"   # KCD Texas\n" +
			"  \n" +
			"   One day of talks.\n" +
			"  1 file(s) would be adopted (dry run; nothing written)\n" +
			"  $ okfctl node adopt kcd draft --set type=note --bundle drafts\n" +
			"  adopted draft.md (comment-first)\n" +
			"  adopted kcd.md (no-frontmatter)\n" +
			"  2 file(s) adopted\n" +
			"  $ cat drafts/draft.md\n" +
			"  ---\n" +
			"  title: Draft\n" +
			"  type: note\n" +
			"  modified: <TIMESTAMP>\n" +
			"  ---\n" +
			"\n" +
			"  <!-- draft notes -->\n" +
			"\n" +
			"  Text.\n" +
			"  $ okfctl validate drafts\n" +
			"  OK: bundle conforms to OKF v0.3",
		Annotations: map[string]string{
			transcriptAnnotation: "<!-- transcript: exit 1 okfctl node adopt draft --bundle drafts -->",
		},
		Args: usageArgs(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := output.mode(cmd)
			if err != nil {
				return err
			}
			// Every flag is checked before the bundle is read, so a refused
			// call leaves the bundle exactly as it was.
			if all && len(args) > 0 {
				return envelope.WithCode(envelope.CodeUsage, "", errors.New("give file paths or --all, not both"))
			}
			if !all && len(args) == 0 {
				return envelope.WithCode(envelope.CodeUsage, "", errors.New("name at least one file, or pass --all"))
			}
			fieldSets, err := parseSets(sets)
			if err != nil {
				return err
			}
			entries, err := parseSources(sources, fieldSets)
			if err != nil {
				return err
			}
			keys := make([]string, 0, len(args))
			for _, a := range args {
				k, err := resolveNodeArg(a)
				if err != nil {
					return err
				}
				keys = append(keys, k)
			}

			b, err := loadBundleForCmd(cmd, bundle, noIgnore)
			if err != nil {
				return err
			}
			paths, err := adoptTargets(b, keys, all)
			if err != nil {
				return err
			}
			plan, err := okf.PlanAdopt(b, paths, fieldSets, entries, clock.Now())
			if err != nil {
				return err
			}
			if !dry {
				if err := okf.AdoptApply(bundle, plan); err != nil {
					return err
				}
				changed := 0
				for _, ch := range plan {
					if ch.Changed() {
						changed++
						if err := okf.AppendLog(bundle, "adopted "+ch.Path); err != nil {
							fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
						}
					}
				}
				// One index rebuild for the whole run, as refresh and
				// promote do, and only when a file changed.
				if changed > 0 {
					maintainIndex(cmd, bundle, noIgnore)
				}
			}
			result := adoptResult(plan, !dry)
			if mode != modeText {
				return emit(cmd, mode, "adopt result", result)
			}
			printAdoptText(cmd, result)
			return nil
		},
	}
	c.Flags().StringVar(&bundle, "bundle", ".", "bundle directory to operate on")
	c.Flags().BoolVar(&all, "all", false, "adopt every .md file in the bundle that is not a concept yet")
	c.Flags().BoolVar(&dry, "dry-run", false, "print a unified diff of each change and write nothing")
	c.Flags().StringArrayVar(&sets, "set", nil, "set a frontmatter field, key=value (repeatable); works as on node edit")
	c.Flags().StringArrayVar(&sources, "source", nil, "add a sources entry, resource=<r>,id=<id>,title=<t> (repeatable); works as on node edit")
	c.Flags().BoolVar(&noIgnore, "no-ignore", false, noIgnoreFlagUsage)
	output = addFormatFlagOnly(c)
	return c
}

// adoptTargets resolves the files to adopt: under --all, every .md file the
// bundle loaded that is not a concept; otherwise each key given, which must
// be a concept or a non-concept the bundle loaded. index.md and log.md are
// refused (§3.1: they are never concepts), as is a path through a symlink out
// of the bundle root and a file the bundle did not load (a dot path, a file in
// a skipped directory, a missing file). The result is de-duplicated and
// sorted, so the plan and its output are in path order.
func adoptTargets(b *okf.Bundle, keys []string, all bool) ([]string, error) {
	var out []string
	if all {
		for p := range b.NonConcepts {
			out = append(out, p)
		}
		sort.Strings(out)
		return out, nil
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if okf.IsReservedPath(k) {
			return nil, fmt.Errorf("cannot adopt reserved file: %s (index.md and log.md are never concepts; OKF spec, \"Reserved filenames\")", k)
		}
		if outsideThroughSymlink(b, k) {
			return nil, outsideBundle(k)
		}
		if b.Nodes[k] == nil && b.NonConcepts[k] == nil {
			return nil, envelope.WithCode(envelope.CodeNodeNotFound, k, fmt.Errorf("file not found in the bundle: %s", k))
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

func adoptResult(plan []okf.AdoptChange, written bool) okf.AdoptResult {
	r := okf.AdoptResult{Written: written, Nodes: []okf.AdoptNode{}}
	for _, ch := range plan {
		n := okf.AdoptNode{Path: ch.Path, Shape: string(ch.Shape), Action: okf.AdoptActionUnchanged}
		if ch.Changed() {
			n.Action = okf.AdoptActionAdopt
			r.Adopted++
			if !written {
				n.Diff = unifiedDiff(ch.Path, string(ch.Old), string(ch.New))
			}
		}
		r.Nodes = append(r.Nodes, n)
	}
	return r
}

func printAdoptText(cmd *cobra.Command, r okf.AdoptResult) {
	out := cmd.OutOrStdout()
	for _, n := range r.Nodes {
		switch {
		case n.Action == okf.AdoptActionUnchanged:
			fmt.Fprintf(out, "unchanged %s: already a concept, nothing to set\n", n.Path)
		case r.Written:
			fmt.Fprintf(out, "adopted %s (%s)\n", n.Path, n.Shape)
		default:
			fmt.Fprint(out, n.Diff)
		}
	}
	if r.Written {
		fmt.Fprintf(out, "%d file(s) adopted\n", r.Adopted)
		return
	}
	fmt.Fprintf(out, "%d file(s) would be adopted (dry run; nothing written)\n", r.Adopted)
}
