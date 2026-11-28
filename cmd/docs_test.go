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
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// TestCommandReference_EveryTopLevelCommandHasStableAnchor asserts the generated
// reference emits a `## okfctl <cmd>` heading for every top-level command in the
// tree. GitHub slugifies that heading to `#okfctl-<cmd>`, which is exactly the
// anchor README.md links to; a single-file reference keeps those links from
// 404ing. If a command is added or renamed and the anchor moves, this fails.
func TestCommandReference_EveryTopLevelCommandHasStableAnchor(t *testing.T) {
	root := NewRootCmd()
	ref := GenerateCommandReference(root)

	for _, c := range root.Commands() {
		if !c.IsAvailableCommand() || c.IsAdditionalHelpTopicCommand() {
			continue
		}
		heading := "## okfctl " + c.Name()
		if !strings.Contains(ref, heading) {
			t.Errorf("generated reference is missing heading %q (anchor #okfctl-%s that README links to)", heading, c.Name())
		}
	}
}

// TestCommandReference_IsDeterministic guards the drift check itself: the
// generator must produce byte-identical output across runs, or the no-drift test
// would flap. No timestamps, no map iteration order.
func TestCommandReference_IsDeterministic(t *testing.T) {
	root1 := NewRootCmd()
	root2 := NewRootCmd()
	if GenerateCommandReference(root1) != GenerateCommandReference(root2) {
		t.Fatal("GenerateCommandReference is not deterministic; the drift check needs byte-stable output")
	}
}

// TestCommandReference_NoDrift is the CI drift gate. It regenerates the command
// reference from the live cobra tree and compares it to the committed
// docs/commands/README.md. When they differ, the committed reference is stale:
// the fix is to regenerate it (see the error message), never to hand-edit the
// committed file. This is what makes staleness impossible rather than merely
// discouraged.
func TestCommandReference_NoDrift(t *testing.T) {
	path := commandReferencePath(t)
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read committed command reference %s: %v", path, err)
	}
	generated := GenerateCommandReference(NewRootCmd())
	if string(committed) != generated {
		t.Errorf("committed command reference %s is out of date with the cobra tree.\n"+
			"Regenerate it with:\n\n    go generate ./cmd\n\n"+
			"(or: go run ./cmd/gendocs). Never hand-edit the committed file.", path)
	}
}

// commandReferencePath returns the absolute path to the committed command
// reference, resolved relative to this test file's package directory so the test
// works regardless of the process working directory.
func commandReferencePath(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	// Tests run with the package dir (cmd/) as cwd; docs/ is one level up.
	return filepath.Join(wd, "..", "docs", "commands", "README.md")
}

// TestHelpText_NoSectionSignsOrPRDCitations walks every command and asserts its
// reader-facing help (Short, Long, Example, and flag usage) carries no bare
// section sign and no PRD citation. Readers have no PRD, and a bare "§11.1"
// tells them nothing; help names a rule in plain words instead. --help and the
// command reference both render this text, so the guard sits at the source.
func TestHelpText_NoSectionSignsOrPRDCitations(t *testing.T) {
	for _, c := range walkCommands(NewRootCmd()) {
		texts := map[string]string{"Short": c.Short, "Long": c.Long, "Example": c.Example}
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			texts["--"+f.Name] = f.Usage
		})
		for where, s := range texts {
			for _, bad := range []string{"§", "PRD"} {
				if strings.Contains(s, bad) {
					t.Errorf("%s %s contains %q: %q", c.CommandPath(), where, bad, s)
				}
			}
		}
	}
}

// TestCommandReference_OpensWithPlainSentence asserts the reference page opens by
// saying what it is, and that contributor instructions (how it is generated and
// drift-checked) live in CONTRIBUTING.md, not on the reader's page.
func TestCommandReference_OpensWithPlainSentence(t *testing.T) {
	ref := GenerateCommandReference(NewRootCmd())
	head, _, _ := strings.Cut(ref, "\n## ")
	for _, bad := range []string{"TestCommandReference_NoDrift", "go generate", "gendocs", "by hand", "README links", "—"} {
		if strings.Contains(head, bad) {
			t.Errorf("reference preamble contains %q:\n%s", bad, head)
		}
	}
	if !strings.Contains(head, "every okfctl command") {
		t.Errorf("reference preamble does not say what the page is:\n%s", head)
	}
}

// TestCommandReference_ProsePlaceholdersAndFlagsAreCode asserts the generator
// renders <placeholder> tokens and --flags in prose as inline code. Raw, a
// Markdown renderer treats "<old>" as an unknown HTML tag and the browser
// drops it ("mv takes the node at  to "), and a typographer turns a bare
// "--strict" into an en dash that fails when pasted into a terminal.
func TestCommandReference_ProsePlaceholdersAndFlagsAreCode(t *testing.T) {
	root := &cobra.Command{Use: "okfctl"}
	root.AddCommand(&cobra.Command{
		Use:   "demo <old> <new>",
		Short: "Install okfctl-<name> plugins",
		Long: "mv takes the node at <old> to <new>, ids <id>, <id>-2.\n\n" +
			"Run lint --strict in CI. Already code: `okfctl <name> --help` stays.\n\n" +
			"--json prints JSON. An arrow -> and a dash - stay. OKFCTL_EDITOR=\"x\".\n\n" +
			"    orphan   indented --block <kept> as written",
		Example: "  $ okfctl demo <old>",
		Run:     func(*cobra.Command, []string) {},
	})
	ref := GenerateCommandReference(root)
	for _, want := range []string{
		"Install `okfctl-<name>` plugins",
		"mv takes the node at `<old>` to `<new>`, ids `<id>`, `<id>-2`.",
		"Run lint `--strict` in CI. Already code: `okfctl <name> --help` stays.",
		"`--json` prints JSON. An arrow -> and a dash - stay. `OKFCTL_EDITOR=\"x\"`.",
		"    orphan   indented --block <kept> as written",
		"```\nokfctl demo <old> <new>\n```",
		"```\n$ okfctl demo <old>\n```",
	} {
		if !strings.Contains(ref, want) {
			t.Errorf("reference missing %q; got:\n%s", want, ref)
		}
	}
}

// TestCommandReference_MultiWordPlaceholderIsCode asserts a placeholder with a
// space in it, such as <that plan>, becomes one code span. Split on spaces, its
// halves "<that" and "plan>" match nothing, and the raw tag reaches the page.
func TestCommandReference_MultiWordPlaceholderIsCode(t *testing.T) {
	root := &cobra.Command{Use: "okfctl"}
	root.AddCommand(&cobra.Command{
		Use:   "demo",
		Short: "demo",
		Long:  "Plan with --resolve <that plan>: it converts. Math a < b > c stays.",
		Run:   func(*cobra.Command, []string) {},
	})
	ref := GenerateCommandReference(root)
	want := "Plan with `--resolve` `<that plan>`: it converts. Math a < b > c stays."
	if !strings.Contains(ref, want) {
		t.Errorf("reference missing %q; got:\n%s", want, ref)
	}
}

// TestCommandReference_NoRawPlaceholderInProse walks the real command tree's
// generated reference and asserts no <placeholder> survives in prose outside a
// code span or code block, where a browser would swallow it as an HTML tag.
func TestCommandReference_NoRawPlaceholderInProse(t *testing.T) {
	ref := GenerateCommandReference(NewRootCmd())
	inFence := false
	for i, ln := range strings.Split(ref, "\n") {
		if strings.HasPrefix(ln, "```") {
			inFence = !inFence
			continue
		}
		if inFence || strings.HasPrefix(ln, "    ") || strings.HasPrefix(ln, "\t") || strings.HasPrefix(ln, "<!--") {
			continue
		}
		parts := strings.Split(ln, "`")
		for j := 0; j < len(parts); j += 2 {
			if m := rawTagRE.FindString(parts[j]); m != "" {
				t.Errorf("line %d: raw %q in prose: %s", i+1, m, ln)
			}
		}
	}
}

var rawTagRE = regexp.MustCompile(`<[A-Za-z][^<>]*>`)

// TestHelpText_NodeListSentencesEnd guards a sentence boundary lost when a
// citation was removed from node list's help.
func TestHelpText_NodeListSentencesEnd(t *testing.T) {
	ref := GenerateCommandReference(NewRootCmd())
	if strings.Contains(ref, "second column Use") {
		t.Error(`node list help runs "second column Use" together; want "second column. Use"`)
	}
}

// TestCommandReference_DedentsExamples asserts the reference strips the common
// indent cobra examples carry for the terminal, so the first line and the rest
// line up, and a `$ okfctl` transcript line starts at column 0 where the doc
// transcript test (internal/transcript) can find and replay it.
func TestCommandReference_DedentsExamples(t *testing.T) {
	root := &cobra.Command{Use: "okfctl"}
	root.AddCommand(&cobra.Command{
		Use:     "demo",
		Short:   "demo",
		Long:    "demo",
		Example: "  $ okfctl demo\n  output line\n\n    indented more\n",
		Run:     func(*cobra.Command, []string) {},
	})
	ref := GenerateCommandReference(root)
	want := "```\n$ okfctl demo\noutput line\n\n  indented more\n```"
	if !strings.Contains(ref, want) {
		t.Errorf("example not dedented; want block:\n%s\ngot reference:\n%s", want, ref)
	}
}
