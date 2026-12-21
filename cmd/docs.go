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

//go:generate go run ./gendocs

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

// referencePreamble is the fixed header of the generated command reference. It
// tells a reader what the page is and nothing about how it is made: the
// generate-and-drift-check instructions live in CONTRIBUTING.md.
const referencePreamble = `# Command reference

This page lists every okfctl command with what it does, an example, and its
flags. ` + "`okfctl <cmd> --help`" + ` prints the same entry in your terminal.

## Environment

` + "`SOURCE_DATE_EPOCH`" + ` pins the clock. Set it to a Unix time (a whole number
of seconds, the output of ` + "`date +%s`" + `) and every timestamp okfctl writes
is that instant: ` + "`created`" + ` and ` + "`modified`" + ` from ` + "`node new`" + `, ` + "`modified`" + `
from ` + "`node edit`" + `, and the date heading in ` + "`log.md`" + `. Two runs
under one value write the same bytes. The instant is written in UTC, with a
` + "`Z`" + ` offset, so the machine's time zone doesn't change the output. The
ages ` + "`analyze`" + ` reports and the recency decay in ` + "`okfctl-search`" + `
are measured from it too.

Unset or empty, okfctl reads the real clock and writes your local offset, as
it always has. A value that isn't a whole number from 0 to 253402300799
(9999-12-31T23:59:59Z) makes every command exit 1 before it writes anything.
`

// GenerateCommandReference renders the whole okfctl command tree as a single
// markdown reference. It is deterministic (no timestamps, tree-ordered) so a
// drift check can compare its output byte-for-byte to the committed file.
//
// Layout is chosen to keep README's links alive: each top-level command gets a
// `## okfctl <cmd>` heading, which GitHub slugifies to `#okfctl-<cmd>` — exactly
// what README.md links to. Subcommands render as `### okfctl <cmd> <sub>` under
// their parent. The framework-provided `help` command is omitted (its help text
// is not ours to author); `completion` is documented like any other command.
func GenerateCommandReference(root *cobra.Command) string {
	return RenderReference(referencePreamble, root, false)
}

// RenderReference renders a cobra tree as a markdown reference under the given
// preamble, with the same layout and determinism as GenerateCommandReference.
// includeRoot also renders the root command as the first `##` section; a plugin
// whose root command takes its own flags (okfctl-search --semantic) needs it,
// while okfctl's root only lists subcommands.
func RenderReference(preamble string, root *cobra.Command, includeRoot bool) string {
	var b bytes.Buffer
	b.WriteString(preamble)

	if includeRoot {
		b.WriteString("\n")
		renderCommand(&b, root, 2)
	}
	for _, top := range root.Commands() {
		if !isDocumentable(top) {
			continue
		}
		b.WriteString("\n")
		renderCommand(&b, top, 2)
		// Document runnable subcommands one heading level deeper.
		for _, sub := range top.Commands() {
			if !isDocumentable(sub) {
				continue
			}
			b.WriteString("\n")
			renderCommand(&b, sub, 3)
		}
	}
	// End the file with exactly one trailing newline. Each section ends with a
	// blank line, which would otherwise leave the file ending in "\n\n" — the
	// end-of-file-fixer pre-commit hook strips that to a single newline, and if
	// the generator disagreed with the hook the drift check (which compares the
	// committed, hook-fixed file byte-for-byte) would fail on every commit.
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// transcriptAnnotation is the cobra annotation that carries doc transcript
// directives (internal/transcript) for a command's Example: an exit status
// other than 0, or setup the example assumes. The generator writes the value,
// verbatim, between "Example:" and the example block, where the transcript
// test reads it. --help never prints annotations.
const transcriptAnnotation = "okfctl.dev/transcript"

// isDocumentable reports whether a command belongs in the reference. It filters
// the same set cobra hides from help (unavailable, additional-help-topic) plus
// the framework-generated `help` command whose text we do not author.
func isDocumentable(c *cobra.Command) bool {
	if !c.IsAvailableCommand() || c.IsAdditionalHelpTopicCommand() {
		return false
	}
	if c.Name() == "help" {
		return false
	}
	return true
}

// renderCommand writes one command's section at the given markdown heading level
// (2 for a top-level command, 3 for a subcommand). It mirrors the --help surface:
// heading, short summary, long synopsis, usage line, example, and flags.
func renderCommand(b *bytes.Buffer, c *cobra.Command, level int) {
	path := c.CommandPath() // e.g. "okfctl bundle init"
	fmt.Fprintf(b, "%s %s\n\n", strings.Repeat("#", level), path)

	if s := strings.TrimSpace(c.Short); s != "" {
		fmt.Fprintf(b, "%s\n\n", codeProse(s))
	}
	if l := strings.TrimSpace(c.Long); l != "" {
		fmt.Fprintf(b, "%s\n\n", codeProse(l))
	}
	if c.Runnable() {
		fmt.Fprintf(b, "```\n%s\n```\n\n", c.UseLine())
	}
	if ex := dedent(trimTrailingSpaceEachLine(c.Example)); ex != "" {
		b.WriteString("Example:\n\n")
		if d := strings.TrimSpace(c.Annotations[transcriptAnnotation]); d != "" {
			fmt.Fprintf(b, "%s\n", d)
		}
		fmt.Fprintf(b, "```\n%s\n```\n\n", ex)
	}
	writeFlags(b, c)
}

// placeholderRE matches a help-text placeholder such as <path> or <id>.
var placeholderRE = regexp.MustCompile(`<[A-Za-z][\w-]*>`)

// spanRE matches a token with a space inside that has to stay one code span,
// so it is wrapped whole before the rest is split into words: a quoted
// environment assignment such as OKFCTL_EDITOR="code --wait", or a multi-word
// placeholder such as <that plan>.
var spanRE = regexp.MustCompile(`\b[A-Z][A-Z0-9_]*="[^"]*"|<[A-Za-z][\w-]*(?: [A-Za-z][\w-]*)+>`)

// codeProse wraps the tokens in help prose that a Markdown renderer would
// mangle in inline code: a <placeholder> is otherwise parsed as an unknown HTML
// tag and dropped by the browser, and a bare --flag is otherwise turned into
// an en dash by the site's typographer, so a copied flag fails in a terminal.
// Text already in backticks and indented (code block) lines are left as
// written. --help prints the help text raw; only the reference needs this.
func codeProse(s string) string {
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		if strings.HasPrefix(ln, "    ") || strings.HasPrefix(ln, "\t") {
			continue
		}
		parts := strings.Split(ln, "`")
		for j := 0; j < len(parts); j += 2 { // even parts are outside a code span
			parts[j] = codeTokens(parts[j])
		}
		lines[i] = strings.Join(parts, "`")
	}
	return strings.Join(lines, "\n")
}

// codeTokens applies codeProse's wrapping to one stretch of plain prose.
func codeTokens(s string) string {
	var out strings.Builder
	for len(s) > 0 {
		loc := spanRE.FindStringIndex(s)
		head := s
		if loc != nil {
			head = s[:loc[0]]
		}
		out.WriteString(wrapWords(head))
		if loc == nil {
			break
		}
		out.WriteString("`" + s[loc[0]:loc[1]] + "`")
		s = s[loc[1]:]
	}
	return out.String()
}

// wrapWords wraps each space-separated word that holds a placeholder or starts
// with "--", keeping surrounding brackets, quotes, and punctuation outside the
// code span.
func wrapWords(s string) string {
	words := strings.Split(s, " ")
	for i, w := range words {
		core := strings.TrimLeft(w, "(\"")
		lead := w[:len(w)-len(core)]
		trimmed := strings.TrimRight(core, ".,;:!?)\"")
		trail := core[len(trimmed):]
		if trimmed == "" {
			continue
		}
		isFlag := strings.HasPrefix(trimmed, "--") && len(trimmed) > 2 &&
			(trimmed[2] >= 'a' && trimmed[2] <= 'z')
		if isFlag || placeholderRE.MatchString(trimmed) {
			words[i] = lead + "`" + trimmed + "`" + trail
		}
	}
	return strings.Join(words, " ")
}

// writeFlags renders a command's own (non-inherited) flags as a fenced block,
// matching how cobra prints them under --help. Commands with no local flags emit
// nothing, keeping the reference tight.
func writeFlags(b *bytes.Buffer, c *cobra.Command) {
	flags := c.NonInheritedFlags()
	if !flags.HasAvailableFlags() {
		return
	}
	var buf bytes.Buffer
	flags.SetOutput(&buf)
	b.WriteString("Flags:\n\n```\n")
	flags.PrintDefaults()
	b.WriteString(strings.TrimRight(buf.String(), "\n"))
	b.WriteString("\n```\n\n")
}

// trimTrailingSpaceEachLine strips trailing whitespace from every line. Example
// strings are hand-indented in the command definitions; trimming keeps the
// generated block gofmt-stable and free of trailing-space diffs.
func trimTrailingSpaceEachLine(s string) string {
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		lines[i] = strings.TrimRight(ln, " \t")
	}
	return strings.Join(lines, "\n")
}

// dedent drops leading and trailing blank lines and removes the indent every
// non-blank line shares. Example strings are indented two spaces for the
// terminal; in the reference the block itself sets them apart, and a `$ okfctl`
// line has to start at column 0 for the doc transcript test to replay it.
func dedent(s string) string {
	lines := strings.Split(strings.Trim(s, "\n"), "\n")
	common := -1
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		n := len(ln) - len(strings.TrimLeft(ln, " "))
		if common < 0 || n < common {
			common = n
		}
	}
	if common <= 0 {
		return strings.Join(lines, "\n")
	}
	for i, ln := range lines {
		if len(ln) >= common {
			lines[i] = ln[common:]
		}
	}
	return strings.Join(lines, "\n")
}
