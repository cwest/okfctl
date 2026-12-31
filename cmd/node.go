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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

func newNodeCmd() *cobra.Command {
	node := &cobra.Command{Use: "node", Short: "Create, move, remove, edit, and read concept nodes"}

	var typ, title, dir, templatesFrom, newBodyFile string
	var newNoIgnore bool
	var newSets, newSources []string
	newC := &cobra.Command{
		Use:   "new <path>",
		Short: "Create a concept node, then update log.md and index.md",
		Long: "new writes a concept node at <path> in the bundle --bundle names (the current " +
			"directory by default). The .md suffix is optional. You have to pass --type (a file " +
			"with no type isn't a concept). Any value works. The spec " +
			"leaves the list of types open. The node gets that type and created and modified " +
			"timestamps, plus the --title if you gave one. With no title, the heading is the " +
			"file name.\n\n" +
			"Then new adds \"created <path>\" to log.md and rebuilds each index.md, and that's " +
			"why `okfctl index check` passes right after. If the --bundle directory is missing, " +
			"new makes it and declares no okf_version.\n\n" +
			"With a type template for --type in the bundle, the node starts from that template's " +
			"fields and body headings. Templates live in the bundle itself or in " +
			"another bundle named by the .okf templates key or --templates-from. Run " +
			"`okfctl template list` to see them.\n\n" +
			"--body-file <file> writes that file's content as the body in place of the heading " +
			"(and any template body headings); --body-file - reads it from standard input. The " +
			"frontmatter is the same as without it, template fields included. An empty file " +
			"gives a node with frontmatter only. The file holds only the body: content whose first " +
			"line is a `---` frontmatter fence is refused. new reads the file before it writes anything, so a " +
			"missing or refused file exits 1 and leaves the bundle as it was. It also validates the node " +
			"before it writes it: when the node would fail, new prints the findings, exits 1, " +
			"and writes nothing.\n\n" +
			"--set key=value and --source set frontmatter fields as the node is made, so one call " +
			"writes the whole node. They work as they do on `okfctl node edit`, which describes " +
			"them in full. tags=a,b and aliases=a,b each write a list, and repeating the key adds " +
			"to it. Each --source resource=<r>,id=<id>,title=<t> writes one sources entry with " +
			"those keys in that order. --set type is refused: use --type. The node is validated " +
			"before it is written, the same as with --body-file.\n\n" +
			"Overwriting a node, writing outside the bundle, and a path that starts with a dot " +
			"all exit 1.\n\n" +
			"When the bundle's .okf sets title_max_chars or title_subtitle: forbid and the " +
			"title breaks it, new prints a warning on standard error and writes the node " +
			"anyway. okfctl lint reports the same thing as title-length or title-subtitle.\n\n" +
			"created and modified are the current time in your local offset. Set " +
			"SOURCE_DATE_EPOCH to a Unix time and both are that instant in UTC instead, so two " +
			"runs write the same bytes; see the Environment section of the command reference.\n\n" +
			"To change a node later, use `okfctl node edit`.",
		Annotations: map[string]string{
			transcriptAnnotation: "<!-- transcript: exit 1 okfctl node new tannin --bundle shelf -->",
		},
		Example: "  $ okfctl bundle init shelf\n" +
			"  Initialized OKF bundle in shelf\n" +
			"  $ okfctl node new tannin --bundle shelf\n" +
			"  okfctl: --type is required: every node needs a non-empty type (OKF spec, \"Frontmatter\")\n" +
			"  $ okfctl node new tannin --type Concept --title Tannin --bundle shelf\n" +
			"  Created shelf/tannin.md\n" +
			"  $ cat shelf/tannin.md\n" +
			"  ---\n" +
			"  type: Concept\n" +
			"  title: Tannin\n" +
			"  created: <TIMESTAMP>\n" +
			"  modified: <TIMESTAMP>\n" +
			"  ---\n" +
			"\n" +
			"  # Tannin\n" +
			"  $ okfctl index check shelf\n" +
			"  OK: index.md is current\n" +
			"  $ printf '# Oak\\n\\nOak barrels add tannin.\\n' | okfctl node new oak --type Concept --body-file - --bundle shelf\n" +
			"  Created shelf/oak.md\n" +
			"  $ tail -n 3 shelf/oak.md\n" +
			"  # Oak\n" +
			"\n" +
			"  Oak barrels add tannin.\n" +
			"  $ okfctl node new cork --type Concept --set aliases=bark,stopper --source resource=https://example.com/cork,id=1,title=Cork --bundle shelf\n" +
			"  Created shelf/cork.md\n" +
			"  $ grep -A4 '^aliases:' shelf/cork.md\n" +
			"  aliases: [bark, stopper]\n" +
			"  sources:\n" +
			"    - resource: \"https://example.com/cork\"\n" +
			"      id: \"1\"\n" +
			"      title: \"Cork\"",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if typ == "" {
				return fmt.Errorf("--type is required: every node needs a non-empty type (OKF spec, \"Frontmatter\")")
			}
			// --set and --source are parsed before anything is touched, so a
			// refused flag exits 1 with the bundle exactly as it was.
			sets, err := parseSets(newSets)
			if err != nil {
				return err
			}
			for _, s := range sets {
				if s.Key == "type" {
					return fmt.Errorf("--set type: use --type to name the new node's type")
				}
			}
			sources, err := parseSources(newSources, sets)
			if err != nil {
				return err
			}
			// --body-file is read before anything else is touched, so a missing
			// file exits 1 with the bundle exactly as it was.
			var body *string
			if newBodyFile != "" {
				b, err := readBodyFile(cmd, newBodyFile)
				if err != nil {
					return err
				}
				s := string(b)
				body = &s
			}
			// If a template governs this type, scaffold from it (PRD §9.3); otherwise
			// create a plain conformant node (unchanged path). Templates resolve
			// through the PRD §9.2 reference overlay: a referenced bundle folded in,
			// local Type Template nodes overlaid (local wins). A broken reference
			// is a hard error — the author asked for the overlay via the key/flag.
			var tmpl okf.Template
			fromTemplate := false
			if b, err := loadBundleForCmd(cmd, dir, newNoIgnore); err == nil {
				rt, rerr := okf.ResolveTemplates(b, templatesFrom)
				if rerr != nil {
					return rerr
				}
				if t, ok := rt.ByType[typ]; ok {
					tmpl, fromTemplate = t, true
				}
			}
			abs, content, err := okf.RenderNewNode(dir, args[0], typ, title, tmpl, body)
			if err != nil {
				return err
			}
			if content, err = applyFrontmatterFlags(content, sets, sources); err != nil {
				return err
			}
			if body != nil || len(sets) > 0 || len(sources) > 0 {
				// The body and fields are the caller's own bytes, so judge the
				// node before it exists: a node that would not validate is never
				// written, and log.md and index.md stay as they were.
				rel, err := bundleRel(dir, abs)
				if err != nil {
					return err
				}
				findings, err := okf.ValidateNewNode(dir, rel, content, loadOptions(newNoIgnore)...)
				if err != nil {
					return err
				}
				if len(findings) != 0 {
					for _, f := range findings {
						fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", f.Path, f.Message)
					}
					return fmt.Errorf("%d validation finding(s); %s was not created", len(findings), rel)
				}
			}
			if err := okf.WriteNewNode(abs, content); err != nil {
				return err
			}
			created := abs
			if fromTemplate {
				fmt.Fprintf(cmd.OutOrStdout(), "Created %s (from %s template)\n", created, typ)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Created %s\n", created)
			}
			// Maintain the derived artifacts: record the creation in log.md and
			// regenerate index.md so a new node is never an audit gap and the
			// index never silently drifts. Best-effort: a failure here must not
			// undo an already-written node, so it is reported, not fatal.
			if rel, rerr := bundleRel(dir, created); rerr == nil {
				warnTitleRules(cmd, dir, rel, content)
				maintainOnCreate(cmd, dir, rel, newNoIgnore)
			}
			return nil
		},
	}
	newC.Flags().StringVar(&typ, "type", "", "type to assign the new node (required; any non-empty value)")
	newC.Flags().StringVar(&title, "title", "", "title for the new node (omitted from frontmatter when empty)")
	newC.Flags().StringVar(&dir, "bundle", ".", "bundle directory to operate on")
	newC.Flags().StringVar(&templatesFrom, "templates-from", "", templatesFromFlagUsage)
	newC.Flags().StringVar(&newBodyFile, "body-file", "", "use this file's content as the body (- reads standard input)")
	newC.Flags().StringArrayVar(&newSets, "set", nil, "set a frontmatter field, key=value (repeatable); tags and aliases take a list")
	newC.Flags().StringArrayVar(&newSources, "source", nil, "add a sources entry, resource=<r>,id=<id>,title=<t> (repeatable)")
	newC.Flags().BoolVar(&newNoIgnore, "no-ignore", false, noIgnoreFlagUsage)
	node.AddCommand(newC)

	var showBundle string
	var showNoIgnore bool
	var showOffset, showLimit int
	var showOutput *outputFlags
	showC := &cobra.Command{
		Use:   "show <path>",
		Short: "Print one node's path, type, and body",
		Long: "show prints a node's path and type, then its Markdown body, from the bundle --bundle " +
			"names (the current directory by default). The .md suffix is optional. The type gets " +
			"a line of its own: you see what kind of concept you're reading before the body " +
			"starts. The rest of the frontmatter (title, timestamps, sources) stays " +
			"hidden. cat the file for that, or use --format json, which prints the path, type, " +
			"every frontmatter key, and the body in the okfctl.dev/v1 envelope.\n\n" +
			"show never writes. Any path that isn't a concept node exits 1 with \"node not " +
			"found\", index.md and log.md included. The spec says neither is ever a concept " +
			"(the two files every bundle reserves). A path outside the bundle root exits 1 " +
			"without reading anything: an absolute path, one whose .. climbs out of the root, " +
			"or one through a symlink that leads out of it.\n\n" +
			"--limit N prints at most N bytes of the body, and --offset O starts it O bytes in, so " +
			"a large node can be read a part at a time. A cut never splits a UTF-8 character. " +
			"The path, type, and frontmatter always print whole. With --format json, data then " +
			"also carries body_bytes (the whole body's size), truncated, and, when more remains, " +
			"next_offset, the --offset for the next part. In text a note on stderr names that " +
			"offset. With neither flag (or both 0) show prints the whole body, as it always has.\n\n" +
			"The guide at https://okfctl.dev/guides/inspect-and-repair/ walks through show, list, refresh, and promote.",
		Example: "  $ okfctl bundle init reader\n" +
			"  Initialized OKF bundle in reader\n" +
			"  $ okfctl node new wine/oak --type Concept --title Oak --bundle reader\n" +
			"  Created reader/wine/oak.md\n" +
			"  $ echo 'Oak barrels add tannin.' >> reader/wine/oak.md\n" +
			"  $ okfctl node show wine/oak --bundle reader\n" +
			"  path: wine/oak.md\n" +
			"  type: Concept\n" +
			"\n" +
			"  # Oak\n" +
			"  Oak barrels add tannin.\n" +
			"\n" +
			"  $ okfctl node show index --bundle reader\n" +
			"  okfctl: node not found: index.md",
		Annotations: map[string]string{
			transcriptAnnotation: "<!-- transcript: exit 1 okfctl node show index --bundle reader -->",
		},
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := showOutput.mode(cmd)
			if err != nil {
				return err
			}
			if err := checkBodyWindow(showOffset, showLimit); err != nil {
				return err
			}
			// OKF v0.3 section 11.2: an absolute path or a climb out of the
			// root is refused before the bundle is read; a symlink out is
			// refused after the load, below.
			key, err := resolveNodeArg(args[0])
			if err != nil {
				return err
			}
			b, err := loadBundleForCmd(cmd, showBundle, showNoIgnore)
			if err != nil {
				return err
			}
			if outsideThroughSymlink(b, key) {
				return outsideBundle(args[0])
			}
			n, ok := b.Nodes[key]
			if !ok {
				return envelope.WithCode(envelope.CodeNodeNotFound, key, fmt.Errorf("node not found: %s", key))
			}
			d := nodeShowPayload(n)
			if err := sliceBody(&d, showOffset, showLimit); err != nil {
				return err
			}
			if mode != modeText {
				return emit(cmd, mode, "node", d)
			}
			if d.NextOffset != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "note: showing %d of %d body bytes from offset %d; continue with --offset %d\n",
					len(d.Body), *d.BodyBytes, showOffset, *d.NextOffset)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "path: %s\ntype: %s\n\n%s\n", d.Path, d.Type, d.Body)
			return nil
		},
	}
	showC.Flags().StringVar(&showBundle, "bundle", ".", "bundle directory to operate on")
	showC.Flags().BoolVar(&showNoIgnore, "no-ignore", false, noIgnoreFlagUsage)
	showC.Flags().IntVar(&showOffset, "offset", 0, "start the body this many bytes in (a next_offset okfctl printed)")
	showC.Flags().IntVar(&showLimit, "limit", 0, "print at most this many bytes of the body (0: all); --format json adds body_bytes, truncated, and next_offset")
	showOutput = addFormatFlagOnly(showC)
	node.AddCommand(showC)

	var listBundle string
	listC := &cobra.Command{
		Use:   "list",
		Short: "List every concept node with its type, sorted by path",
		Long: "list prints one line per concept node in the bundle given by --bundle (the current " +
			"directory by default), sorted by path, with the node's type in the second column. " +
			"Use it to see what a bundle holds, or to find nodes of one type with " +
			"grep.\n\n" +
			"index.md and log.md never appear. Neither does a .md file with no type, " +
			"such as a README.md. The spec doesn't count those as concepts, and " +
			"`okfctl validate` warns about them. list only reads.\n\n" +
			"The guide at https://okfctl.dev/guides/inspect-and-repair/ walks through show, list, refresh, and promote.",
		Example: "  $ okfctl bundle init catalog\n" +
			"  Initialized OKF bundle in catalog\n" +
			"  $ okfctl node new wine/tannin --type Concept --bundle catalog\n" +
			"  Created catalog/wine/tannin.md\n" +
			"  $ okfctl node new grape/sangiovese --type 'Grape Variety' --bundle catalog\n" +
			"  Created catalog/grape/sangiovese.md\n" +
			"  $ echo 'Notes for editors.' > catalog/README.md\n" +
			"  $ okfctl node list --bundle catalog\n" +
			"  grape/sangiovese.md                      Grape Variety\n" +
			"  wine/tannin.md                           Concept",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := okf.Load(listBundle)
			if err != nil {
				return err
			}
			paths := make([]string, 0, len(b.Nodes))
			for p := range b.Nodes {
				paths = append(paths, p)
			}
			sort.Strings(paths)
			for _, p := range paths {
				fmt.Fprintf(cmd.OutOrStdout(), "%-40s %s\n", p, b.Nodes[p].Type())
			}
			return nil
		},
	}
	listC.Flags().StringVar(&listBundle, "bundle", ".", "bundle directory to operate on")
	node.AddCommand(listC)

	var mvBundle string
	var mvDry, mvNoIgnore bool
	mvC := &cobra.Command{
		Use:   "mv <old> <new>",
		Short: "Move or rename a node and rewrite every link that points at it",
		Long: "mv takes the node at <old> to <new> in the bundle --bundle names (the current " +
			"directory by default, with the .md suffix optional on either path). Links find their " +
			"target by path. So mv rewrites each link in the bundle that pointed " +
			"at the old path, README files included: one that started with / still starts with " +
			"/ while a relative one gets worked out again from its own file. Then mv adds \"moved " +
			"<old> -> <new>\" to log.md and rebuilds each index.md.\n\n" +
			"Directories skipped by default, like build/ and dist/, aren't read, so links " +
			"in them stay as written. --no-ignore reads and rewrites them too.\n\n" +
			"Try --dry-run first: it prints the move and each rewrite with nothing written.\n\n" +
			"The links in the moved " +
			"node stay as written. Relative ones that worked from the old directory can " +
			"point at nothing from the new one. `okfctl lint` reports them as broken-link.\n\n" +
			"With a file at <new>, mv exits 1 and changes nothing. It won't move index.md " +
			"or log.md, nor put a node at either name.",
		Example: "  $ okfctl bundle init map\n" +
			"  Initialized OKF bundle in map\n" +
			"  $ okfctl node new wine/tannin --type Concept --title Tannin --bundle map\n" +
			"  Created map/wine/tannin.md\n" +
			"  $ okfctl node new wine/oak --type Concept --title Oak --bundle map\n" +
			"  Created map/wine/oak.md\n" +
			"  $ echo 'Oak barrels add [tannin](tannin.md).' >> map/wine/oak.md\n" +
			"  $ okfctl node mv wine/tannin wine/tannins --dry-run --bundle map\n" +
			"  move wine/tannin.md -> wine/tannins.md\n" +
			"    rewrite wine/oak.md: tannin.md -> tannins.md\n" +
			"  $ okfctl node mv wine/tannin wine/tannins --bundle map\n" +
			"  Moved wine/tannin.md -> wine/tannins.md (1 inbound link(s) rewritten)\n" +
			"  $ tail -n 1 map/wine/oak.md\n" +
			"  Oak barrels add [tannin](tannins.md).",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := loadBundleForCmd(cmd, mvBundle, mvNoIgnore)
			if err != nil {
				return err
			}
			old, newP := withMD(args[0]), withMD(args[1])
			rewrites, err := okf.PlanMove(b, old, newP)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if mvDry {
				fmt.Fprintf(out, "move %s -> %s\n", old, newP)
				for _, rw := range rewrites {
					fmt.Fprintf(out, "  rewrite %s: %s -> %s\n", rw.NodePath, rw.Old, rw.New)
				}
				return nil
			}
			if err := okf.ApplyMove(mvBundle, b, old, newP, rewrites); err != nil {
				return err
			}
			maintainOnMove(cmd, mvBundle, old, newP, mvNoIgnore)
			fmt.Fprintf(out, "Moved %s -> %s (%d inbound link(s) rewritten)\n", old, newP, len(rewrites))
			return nil
		},
	}
	mvC.Flags().StringVar(&mvBundle, "bundle", ".", "bundle directory to operate on")
	mvC.Flags().BoolVar(&mvDry, "dry-run", false, "print the plan without touching disk")
	mvC.Flags().BoolVar(&mvNoIgnore, "no-ignore", false, noIgnoreFlagUsage)
	node.AddCommand(mvC)

	var rmBundle string
	var rmDry, rmNoIgnore bool
	rmC := &cobra.Command{
		Use:   "rm <path>",
		Short: "Delete a node and list the nodes it leaves with no inbound links",
		Long: "rm deletes the node at <path> from the bundle --bundle names (the current directory " +
			"by default). The .md suffix is optional. Then it adds \"removed <path>\" to log.md, " +
			"rebuilds each index.md, and lists as orphaned each node the deleted one linked to " +
			"that no other node links to now. Its directory's index.md still lists it, so lint " +
			"doesn't report it as an orphan. In the example oak was tannin's only link.\n\n" +
			"Run it with --dry-run first to print the same list and leave the node in place.\n\n" +
			"Links that pointed at the deleted node stay as they were. The spec allows a broken " +
			"link, and afterward validate and lint pass. Only `okfctl analyze` " +
			"mentions them, as dangling forward-links. To find them yourself, grep the bundle " +
			"for the old path first.\n\n" +
			"rm won't delete index.md or log.md; it exits 1.",
		Example: "  $ okfctl bundle init rack\n" +
			"  Initialized OKF bundle in rack\n" +
			"  $ okfctl node new tannin --type Concept --bundle rack\n" +
			"  Created rack/tannin.md\n" +
			"  $ okfctl node new oak --type Concept --bundle rack\n" +
			"  Created rack/oak.md\n" +
			"  $ echo 'Oak barrels add [tannin](tannin.md).' >> rack/oak.md\n" +
			"  $ okfctl node rm oak --dry-run --bundle rack\n" +
			"  remove oak.md\n" +
			"    orphaned: tannin.md\n" +
			"  $ okfctl node rm oak --bundle rack\n" +
			"  Removed oak.md\n" +
			"    orphaned: tannin.md",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := loadBundleForCmd(cmd, rmBundle, rmNoIgnore)
			if err != nil {
				return err
			}
			p := withMD(args[0])
			orphans, err := okf.PlanRemoveOrphans(b, p)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if rmDry {
				fmt.Fprintf(out, "remove %s\n", p)
			} else {
				abs := filepath.Join(rmBundle, filepath.FromSlash(p))
				if err := os.Remove(abs); err != nil {
					return fmt.Errorf("remove %s: %w", p, err)
				}
				maintainOnDelete(cmd, rmBundle, p, rmNoIgnore)
				fmt.Fprintf(out, "Removed %s\n", p)
			}
			for _, o := range orphans {
				fmt.Fprintf(out, "  orphaned: %s\n", o)
			}
			return nil
		},
	}
	rmC.Flags().StringVar(&rmBundle, "bundle", ".", "bundle directory to operate on")
	rmC.Flags().BoolVar(&rmDry, "dry-run", false, "print the plan without touching disk")
	rmC.Flags().BoolVar(&rmNoIgnore, "no-ignore", false, noIgnoreFlagUsage)
	node.AddCommand(rmC)

	var editBundle, editBodyFile string
	var editSets, editSources []string
	var editNoIgnore bool
	editC := &cobra.Command{
		Use:   "edit <path>",
		Short: "Edit a node in your editor or from flags, then validate and log the change",
		Long: "edit opens the node at <path> in your editor and waits for it to close. The editor " +
			"is $OKFCTL_EDITOR, then $VISUAL, then $EDITOR (vi if none is set). The .md suffix " +
			"is optional. The example sets OKFCTL_EDITOR=true, a program that exits at once, " +
			"as if you closed the editor without changing anything.\n\n" +
			"After the editor closes, edit validates the whole bundle and, if that " +
			"passes with the node's type still set, sets modified to now, adds \"edited <path>\" " +
			"to log.md, and rebuilds each index.md. created stays as it was. With SOURCE_DATE_EPOCH " +
			"set, now is that Unix time in UTC. A node changed in " +
			"your editor without okfctl keeps its old modified date. validate reports that later " +
			"as git drift.\n\n" +
			"A failed check prints the findings and exits 1. So does an emptied type (the file " +
			"is no longer a concept). Either way your change stays on disk and nothing " +
			"else is touched. Fix it and run edit again.\n\n" +
			"The variable's whole value is taken as one program name. OKFCTL_EDITOR=\"code " +
			"--wait\" fails. Put the arguments in a short script and name the script there.\n\n" +
			"To edit without an editor, pass --body-file, --set, or both. No editor runs. " +
			"--body-file <file> replaces the body with that file's content and keeps the " +
			"frontmatter; --body-file - reads standard input, and an empty body is allowed. " +
			"Content whose first line is a `---` frontmatter fence is refused: pass only the body. " +
			"--set key=value sets one frontmatter field and can be repeated. Other keys keep " +
			"their place and their text, and a new key goes at the end. tags=a,b sets the list " +
			"[a, b], and repeating --set tags adds to it; aliases works the same way. Each --set " +
			"sources=<resource> adds one sources entry, and together they replace the list. Any " +
			"other key takes one value, written as a string. An empty value removes the key. --set refuses created, modified, " +
			"and keys whose value is a mapping (generated, verified, and others): edit those in " +
			"your editor. Keys are top-level only, so --set refuses a key with a dot in it " +
			"(provenance.author=x) instead of writing it as a literal key.\n\n" +
			"--source writes one sources entry with more than a resource, and can be repeated; " +
			"together they replace the list. It takes key=value pairs separated by commas, " +
			"written in the order given: resource=https://example.com/a,id=1,title=Example. " +
			"resource is required in each entry. id is the key a footnote cites, and a " +
			"number-like id is quoted so it stays a string. usage_count must be a whole number. " +
			"Other keys, such as author or an x- key, are written as strings. A comma ends a " +
			"value only when another key= follows it, so title=Oak, a guide keeps its comma. To " +
			"put \",key=\" inside a value, wrap the value in double quotes and write \"\" for a " +
			"quote: title=\"Pick a, b=c\". --source can't be used with --set sources.\n\n" +
			"The checks and the log and index steps are the same as after an editor. One thing " +
			"differs: edit judges the new content before it writes it. If it fails, edit prints " +
			"the findings and exits 1, and the node, log.md, and index.md stay byte for byte as " +
			"they were. A missing or refused --body-file, or a refused --set, exits 1 before " +
			"anything is written.\n\n" +
			"When --set title= gives a title that breaks the bundle's .okf title_max_chars or " +
			"title_subtitle: forbid, edit prints a warning on standard error after it writes. " +
			"It never refuses the edit for it.\n\n" +
			"edit won't open index.md or log.md.",
		Example: "  $ okfctl bundle init desk\n" +
			"  Initialized OKF bundle in desk\n" +
			"  $ okfctl node new tannin --type Concept --bundle desk\n" +
			"  Created desk/tannin.md\n" +
			"  $ OKFCTL_EDITOR=true okfctl node edit tannin --bundle desk\n" +
			"  tannin.md edited; bundle valid\n" +
			"  $ okfctl log show desk\n" +
			"  # Change Log\n" +
			"\n" +
			"  ## <DATE>\n" +
			"  * edited tannin.md\n" +
			"  * created tannin.md\n" +
			"  $ printf 'Tannin dries the palate.\\n' | okfctl node edit tannin --body-file - --set status=draft --set tags=wine,taste --bundle desk\n" +
			"  tannin.md edited; bundle valid\n" +
			"  $ grep -E '^(status|tags):' desk/tannin.md\n" +
			"  status: draft\n" +
			"  tags: [wine, taste]\n" +
			"  $ okfctl node edit tannin --set type= --bundle desk\n" +
			"  tannin.md: no longer a concept: it has no non-empty type, so every consumer skips it (OKF spec, \"Concepts, assets, and other files\")\n" +
			"  okfctl: tannin.md is no longer a concept after edit\n" +
			"  $ grep '^type:' desk/tannin.md\n" +
			"  type: Concept",
		Annotations: map[string]string{
			transcriptAnnotation: "<!-- transcript: exit 1 okfctl node edit tannin --set type= --bundle desk -->",
		},
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p := withMD(args[0])
			if okf.IsReservedPath(p) {
				return fmt.Errorf("cannot edit reserved file: %s", p)
			}
			abs := filepath.Join(editBundle, filepath.FromSlash(p))
			if _, err := os.Stat(abs); err != nil {
				return fmt.Errorf("node not found: %s", p)
			}
			if editBodyFile != "" || len(editSets) > 0 || len(editSources) > 0 {
				// Non-interactive: build the new bytes in memory, then commit
				// them only if the bundle validates with them. No editor runs.
				sets, err := parseSets(editSets)
				if err != nil {
					return err
				}
				sources, err := parseSources(editSources, sets)
				if err != nil {
					return err
				}
				var body []byte
				if editBodyFile != "" {
					if body, err = readBodyFile(cmd, editBodyFile); err != nil {
						return err
					}
				}
				// abs is the user's node file being edited.
				candidate, err := os.ReadFile(abs) //nolint:gosec // G304: reading the user's own bundle node
				if err != nil {
					return err
				}
				if candidate, err = applyFrontmatterFlags(candidate, sets, sources); err != nil {
					return fmt.Errorf("%s: %w", p, err)
				}
				if editBodyFile != "" {
					if candidate, err = okf.ReplaceBody(candidate, body); err != nil {
						return fmt.Errorf("%s: %w", p, err)
					}
				}
				if err := commitEdit(cmd, editBundle, p, abs, candidate, editNoIgnore); err != nil {
					return err
				}
				if setsTitle(sets) {
					warnTitleRules(cmd, editBundle, p, candidate)
				}
				return nil
			}
			editor := resolveEditor()
			// Launching the user's configured $EDITOR on the node file is the
			// entire purpose of `node edit`; the variable command is the feature.
			ed := exec.Command(editor, abs) //nolint:gosec // G204: invoking the user's own $EDITOR is the command's purpose
			ed.Stdin, ed.Stdout, ed.Stderr = os.Stdin, cmd.OutOrStdout(), cmd.ErrOrStderr()
			if err := ed.Run(); err != nil {
				return fmt.Errorf("editor %q exited: %w", editor, err)
			}
			return commitEdit(cmd, editBundle, p, abs, nil, editNoIgnore)
		},
	}
	editC.Flags().StringVar(&editBundle, "bundle", ".", "bundle directory to operate on")
	editC.Flags().StringVar(&editBodyFile, "body-file", "", "replace the body with this file's content (- reads standard input); no editor runs")
	editC.Flags().StringArrayVar(&editSets, "set", nil, "set a frontmatter field, key=value (repeatable); no editor runs")
	editC.Flags().StringArrayVar(&editSources, "source", nil, "add a sources entry, resource=<r>,id=<id>,title=<t> (repeatable); no editor runs")
	editC.Flags().BoolVar(&editNoIgnore, "no-ignore", false, noIgnoreFlagUsage)
	node.AddCommand(editC)

	node.AddCommand(newNodeAdoptCmd())
	node.AddCommand(newNodeRefreshCmd())
	node.AddCommand(newNodePromoteCmd())
	node.AddCommand(newNodeVerifyCmd())
	return node
}

// newNodeRefreshCmd builds `node refresh`, the bulk remediation for the git
// drift the validate/drift check reports: it rewrites each drifting node's
// frontmatter `modified` to its git last-commit day. `created` is never touched,
// the body is preserved verbatim, and log.md/index.md are maintained via the
// same derived-artifact paths as the other node verbs.
//
//	okfctl node refresh <bundle>          # fix every drifting node
//	okfctl node refresh <bundle> <path>   # fix a single node
//	okfctl node refresh --dry-run <bundle>  # list, write nothing, exit 0
//
// It degrades cleanly outside a git repo (no git = no drift = no-op, exit 0) and
// exits non-zero ONLY on a real failure, never on "found drift and fixed it".
func newNodeRefreshCmd() *cobra.Command {
	var dry, yes, noIgnore bool
	c := &cobra.Command{
		Use:   "refresh <bundle> [path]",
		Short: "Set modified to each node's last git commit date",
		Long: "refresh fixes the git drift `okfctl validate` warns about: a node whose modified " +
			"timestamp disagrees with the day git last committed it. Each drifting node gets that " +
			"commit day as its modified date and a \"refreshed <path>\" line in log.md. The index " +
			"is rebuilt once at the end. created and the body don't change. Put a path after the " +
			"bundle to fix one node.\n\n" +
			"The example commits a node created today with a January date. validate warns. " +
			"--dry-run lists the change and writes nothing. After refresh makes it, validate " +
			"passes. Outside a git repository nothing drifts, and refresh exits 0 having done " +
			"nothing.\n\n" +
			"A bulk commit (a migration, a reformat) is the case to watch. Refreshing from it " +
			"would stamp its date on every node it touched and wipe out their real history. So " +
			"refresh stops when one commit accounts for half or more of a plan of 10 or more " +
			"changes: it exits 1 and prints the commit's SHA. Add that SHA to " +
			okf.DriftIgnoreRevsFile + " in the bundle root (it works like git blame " +
			"--ignore-revs-file) and drift looks past the commit to the one before. --yes " +
			"refreshes anyway.\n\n" +
			"The guide at https://okfctl.dev/guides/inspect-and-repair/ shows a node's file before and after a refresh.",
		Example: "  $ okfctl bundle init ledger\n" +
			"  Initialized OKF bundle in ledger\n" +
			"  $ okfctl node new tannin --type Concept --bundle ledger\n" +
			"  Created ledger/tannin.md\n" +
			"  $ git -C ledger init -q && git -C ledger add .\n" +
			"  $ GIT_COMMITTER_DATE=2026-01-15T12:00:00Z git -C ledger -c user.name=me -c user.email=me@example.com commit -q -m import\n" +
			"  $ okfctl validate ledger\n" +
			"  warning tannin.md: modified <DATE> disagrees with git last-commit 2026-01-15; run `okfctl node refresh` to fix it (or `okfctl node edit` per node)\n" +
			"  1 drift warning(s)\n" +
			"  $ okfctl node refresh --dry-run ledger\n" +
			"  would refresh tannin.md: <DATE> -> 2026-01-15\n" +
			"  1 node(s) would be refreshed (dry run; nothing written)\n" +
			"  $ okfctl node refresh ledger\n" +
			"  refreshed tannin.md: <DATE> -> 2026-01-15\n" +
			"  1 node(s) refreshed\n" +
			"  $ okfctl validate ledger\n" +
			"  OK: bundle conforms to OKF v0.3",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := args[0]
			b, err := loadBundleForCmd(cmd, dir, noIgnore)
			if err != nil {
				return err
			}

			var plan []okf.RefreshChange
			if len(args) == 2 {
				plan, err = okf.RefreshPlanNode(b, withMD(args[1]))
				if err != nil {
					return err
				}
			} else {
				plan = okf.RefreshPlan(b)
			}

			out := cmd.OutOrStdout()
			if len(plan) == 0 {
				fmt.Fprintln(out, "No drift: all modified timestamps agree with git.")
				return nil
			}

			if dry {
				for _, ch := range plan {
					fmt.Fprintf(out, "would refresh %s: %s -> %s\n", ch.Path, ch.OldModified, ch.NewModified[:10])
				}
				fmt.Fprintf(out, "%d node(s) would be refreshed (dry run; nothing written)\n", len(plan))
				return nil
			}

			// Guardrail: a plan dominated by one commit is a bulk mechanical
			// commit, not incremental cleanup — refuse to silently flatten its
			// distinct authoring dates. --yes is the explicit escape hatch; the
			// durable cure is to list the commit in .okf-drift-ignore-revs.
			if g := okf.RefreshGuard(plan); g.Triggered && !yes {
				return fmt.Errorf(
					"refusing: %d of %d planned refreshes come from a single commit (%s) — "+
						"this looks like a bulk mechanical commit, and refreshing would collapse "+
						"the real authoring dates it touched into that one date.\n"+
						"  To opt the commit out of drift (recommended), add its SHA to %s in the "+
						"bundle root:\n\n      echo %s >> %s\n\n"+
						"  and re-run — drift will walk back to the prior real commit.\n"+
						"  To refresh anyway (this rewrites the dates), re-run with --yes.",
					g.Count, g.Total, g.Commit, okf.DriftIgnoreRevsFile, g.Commit, okf.DriftIgnoreRevsFile)
			}

			if err := okf.RefreshApply(plan); err != nil {
				return err
			}
			for _, ch := range plan {
				fmt.Fprintf(out, "refreshed %s: %s -> %s\n", ch.Path, ch.OldModified, ch.NewModified[:10])
				logOnRefresh(cmd, dir, ch.Path)
			}
			// Regenerate index.md once after all refreshes (not per node).
			maintainIndex(cmd, dir, noIgnore)
			fmt.Fprintf(out, "%d node(s) refreshed\n", len(plan))
			return nil
		},
	}
	c.Flags().BoolVar(&dry, "dry-run", false, "list what would change and exit 0 without writing")
	c.Flags().BoolVar(&noIgnore, "no-ignore", false, noIgnoreFlagUsage)
	c.Flags().BoolVar(&yes, "yes", false, "refresh even when a single commit dominates the plan (overrides the bulk-commit guard)")
	return c
}

// newNodePromoteCmd builds `node promote`, the bulk remediation for the
// directory-as-concept shape validate reports: every NON-ROOT index.md that
// carries frontmatter is moved to a sibling concept file (dir/<basename>.md;
// basename defaults to the directory name, --name overrides it uniformly). The
// body is preserved verbatim and `created` is immutable, matching node refresh.
// Inbound links to the old directory-concept — in BOTH the dir/index.md and
// dir/ spellings — are rewritten to the new concept path, then log.md/index.md
// are maintained via the same derived-artifact paths as the other node verbs.
// The bundle-root index is left alone (its §8.1 bundle metadata is legal).
//
//	okfctl node promote <bundle>                 # promote every dir-concept index
//	okfctl node promote <bundle> --name overview # pick one basename convention
//	okfctl node promote <bundle> --dry-run       # list moves + rewrites, write nothing
//
// --dry-run lists every move and inbound-link rewrite and writes ZERO bytes; it
// exits non-zero only on a real failure, never on "found promotable indexes".
func newNodePromoteCmd() *cobra.Command {
	var dry, noIgnore bool
	var name string
	c := &cobra.Command{
		Use:   "promote <bundle>",
		Short: "Turn each subdirectory index.md that holds a concept into its own node",
		Long: "promote fixes a concept written as a subdirectory's index.md, which validate " +
			"fails. The spec says an index file there has no frontmatter. promote " +
			"moves each one to a node beside it named after the directory, so grape/index.md " +
			"turns into grape/grape.md. --name picks another name. The body and created carry over " +
			"as they were. Links to the old place get " +
			"rewritten in both spellings, grape/index.md and grape/. One log.md line goes in per " +
			"move. Then the index is rebuilt and grape/index.md is a generated list again.\n\n" +
			"--dry-run prints each move and rewrite with nothing written.\n\n" +
			"Run promote first. Until then, index build and each node command that changes the " +
			"bundle leave such an index.md alone and warn about it. Only index build " +
			"--overwrite-hand-written replaces it, and that drops the concept. The root " +
			"index.md isn't touched; the spec lets it hold bundle metadata. A taken " +
			"target name makes promote exit 1 with nothing changed.\n\n" +
			"The guide at https://okfctl.dev/guides/inspect-and-repair/ shows the files before and after a promote.",
		Annotations: map[string]string{
			transcriptAnnotation: "<!-- transcript: exit 1 okfctl validate handbook -->",
		},
		Example: "  $ okfctl bundle init handbook\n" +
			"  Initialized OKF bundle in handbook\n" +
			"  $ mkdir handbook/grape\n" +
			"  $ printf -- '---\\ntype: Concept\\ntitle: Grape\\n---\\n\\nThe fruit.\\n' > handbook/grape/index.md\n" +
			"  $ printf -- '---\\ntype: Concept\\ntitle: Tannin\\n---\\n\\nTannin comes from [grape](grape/) skins.\\n' > handbook/tannin.md\n" +
			"  $ okfctl validate handbook\n" +
			"  FAIL grape/index.md: index files contain no frontmatter; only the bundle-root index may carry frontmatter (OKF spec, \"Index files\")\n" +
			"  okfctl: 1 conformance finding(s)\n" +
			"  $ okfctl node promote --dry-run handbook\n" +
			"  would promote grape/index.md -> grape/grape.md\n" +
			"    rewrite tannin.md: grape/ -> grape/grape.md\n" +
			"  1 index(es) would be promoted (dry run; nothing written)\n" +
			"  $ okfctl node promote handbook\n" +
			"  promoted grape/index.md -> grape/grape.md (1 inbound link(s) rewritten)\n" +
			"  1 index(es) promoted\n" +
			"  $ tail -n 1 handbook/tannin.md\n" +
			"  Tannin comes from [grape](grape/grape.md) skins.\n" +
			"  $ cd handbook && okfctl validate .\n" +
			"  OK: bundle conforms to OKF v0.3",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := args[0]
			b, err := loadBundleForCmd(cmd, dir, noIgnore)
			if err != nil {
				return err
			}

			plan, err := okf.PromotePlan(b, name)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if len(plan) == 0 {
				fmt.Fprintln(out, "No directory-as-concept indexes to promote.")
				return nil
			}

			if dry {
				for _, ch := range plan {
					fmt.Fprintf(out, "would promote %s -> %s\n", ch.OldPath, ch.NewPath)
					for _, rw := range ch.Rewrites {
						fmt.Fprintf(out, "  rewrite %s: %s -> %s\n", rw.NodePath, rw.Old, rw.New)
					}
				}
				fmt.Fprintf(out, "%d index(es) would be promoted (dry run; nothing written)\n", len(plan))
				return nil
			}

			if err := okf.PromoteApply(dir, b, plan); err != nil {
				return err
			}
			for _, ch := range plan {
				fmt.Fprintf(out, "promoted %s -> %s (%d inbound link(s) rewritten)\n",
					ch.OldPath, ch.NewPath, len(ch.Rewrites))
				logOnPromote(cmd, dir, ch.OldPath, ch.NewPath)
			}
			// Regenerate index.md once after all promotions (not per node), so the
			// old directory indexes are rebuilt as clean, frontmatter-free
			// navigation surfaces.
			maintainIndex(cmd, dir, noIgnore)
			fmt.Fprintf(out, "%d index(es) promoted\n", len(plan))
			return nil
		},
	}
	c.Flags().BoolVar(&dry, "dry-run", false, "list what would change and exit 0 without writing")
	c.Flags().BoolVar(&noIgnore, "no-ignore", false, noIgnoreFlagUsage)
	c.Flags().StringVar(&name, "name", "", "basename for every promoted concept file (default: the directory name)")
	return c
}

// resolveEditor picks the editor command: $OKFCTL_EDITOR, then $VISUAL, then
// $EDITOR, then a sensible default (vi).
func resolveEditor() string {
	for _, env := range []string{"OKFCTL_EDITOR", "VISUAL", "EDITOR"} {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	return "vi"
}

// withMD appends the .md extension when the caller omitted it, matching the
// other node subcommands' path handling.
func withMD(p string) string {
	if !strings.HasSuffix(p, ".md") {
		return p + ".md"
	}
	return p
}
