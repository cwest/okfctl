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
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// These are class checks: each one covers a kind of defect, not a single bug.
// They run the commands the way a user does and check a property every output
// has to hold, so a new writer or a new command is covered without a new test.

// classBundleFiles is a bundle shaped to reach the code paths past defects
// lived in: directory names that start with a multi-byte rune (an index
// heading is built from the first rune of the name), and an alias three nodes
// declare in different case (the coverage-gap message picks one spelling).
func classBundleFiles() map[string]string {
	doc := func(title, alias, body string) string {
		return "---\ntype: Concept\ntitle: " + title + "\naliases: [" + alias + "]\ntags: [wine]\n---\n\n# " + title + "\n\n" + body + "\n"
	}
	return map[string]string{
		"index.md":          "# Index\n",
		"log.md":            "# Log\n",
		"über/alpha.md":     doc("Alpha", "ai slop", "Alpha links to [Beta](../🍷notes/beta.md). AI slop is a term."),
		"🍷notes/beta.md":    doc("Beta", "AI Slop", "Beta mentions ai slop and Tannin."),
		"café/gamma.md":     doc("Gamma", "AI SLOP", "Gamma mentions AI SLOP and links to [Alpha](../über/alpha.md)."),
		"ßtraße/delta.md":   doc("Delta", "Tannin", "Delta mentions ai slop."),
		"wine/red/epsil.md": doc("Epsilon", "Acidity", "Epsilon mentions Tannin and ai slop."),
	}
}

// TestGeneratedFiles_AreValidUTF8 runs every command that writes into a
// bundle, then asserts that each file it wrote, and everything it printed, is
// valid UTF-8. OKF Markdown files are UTF-8 (OKF v0.3 §4), so a writer that
// splits a multi-byte rune produces a file validate rejects.
func TestGeneratedFiles_AreValidUTF8(t *testing.T) {
	dir := writeTree(t, classBundleFiles())
	var printed []string
	run := func(args ...string) {
		t.Helper()
		out, err := runOKF(t, args...)
		if err != nil {
			t.Fatalf("okfctl %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		printed = append(printed, strings.Join(args, " ")+"\x00"+out)
	}
	run("index", "build", dir)
	run("node", "new", "ünïcode/zeta", "--type", "Concept", "--title", "Zéta 🍷", "--bundle", dir)
	run("log", "append", dir, "--message", "añadido über café 🍷")
	run("index", "build", dir)

	for _, args := range [][]string{
		{"validate", dir},
		{"index", "check", dir},
		{"lint", dir},
		{"analyze", dir},
		{"node", "list", "--bundle", dir},
		{"graph", "export", dir},
		{"log", "show", dir},
	} {
		run(args...)
	}

	for _, rel := range nonUTF8Files(t, dir) {
		t.Errorf("%s is not valid UTF-8", rel)
	}
	for _, p := range printed {
		args, out, _ := strings.Cut(p, "\x00")
		if !utf8.ValidString(out) {
			t.Errorf("okfctl %s printed invalid UTF-8:\n%q", args, out)
		}
	}
}

// nonUTF8Files returns, sorted, the bundle-relative paths of files under dir
// whose bytes are not valid UTF-8.
func nonUTF8Files(t *testing.T, dir string) []string {
	t.Helper()
	var bad []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !utf8.Valid(b) {
			rel, _ := filepath.Rel(dir, p)
			bad = append(bad, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bad
}

// TestGeneratedFiles_UTF8CheckBites proves the walk catches a split rune (the
// bytes a first-byte upper-case of "über" writes) and passes multi-byte text.
func TestGeneratedFiles_UTF8CheckBites(t *testing.T) {
	split := strings.ToUpper("über"[:1]) + "über"[1:]
	dir := writeTree(t, map[string]string{
		"bad/index.md":  "# " + split + "\n",
		"good/index.md": "# Über 🍷 café\n",
	})
	if got := nonUTF8Files(t, dir); len(got) != 1 || got[0] != "bad/index.md" {
		t.Fatalf("nonUTF8Files = %q, want [bad/index.md]", got)
	}
}

// TestReadCommands_OutputIsDeterministic runs each read-only command several
// times on one bundle and asserts every run prints the same bytes. Go
// randomizes map iteration order per range loop, so output built while
// ranging over a map changes between runs inside one process; a diff here is
// that defect. The bundle has an alias declared in three spellings, so a
// command that picks "the first one seen" from a map shows it.
func TestReadCommands_OutputIsDeterministic(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1798000000") // pin "now" for age-based output
	dir := writeTree(t, classBundleFiles())
	if out, err := runOKF(t, "index", "build", dir); err != nil {
		t.Fatalf("index build: %v\n%s", err, out)
	}
	commands := [][]string{
		{"validate", dir},
		{"index", "check", dir},
		{"lint", dir},
		{"lint", "--format", "json", dir},
		{"lint", "--format", "json", "--coverage-threshold", "2", dir},
		{"analyze", dir},
		{"analyze", "--format", "json", dir},
		{"analyze", "--format", "json", "--coverage-threshold", "2", dir},
		{"search", "ai slop", dir},
		{"search", "--format", "json", "tannin", dir},
		{"search", "--neighbors", "über/alpha.md", "--depth", "2", dir},
		{"graph", "export", dir},
		{"node", "list", "--bundle", dir},
		{"eval", "transparency", dir},
		{"eval", "sample", "--sample", "3", dir},
	}
	const runs = 20
	for _, args := range commands {
		name := strings.Join(args[:len(args)-1], " ")
		t.Run(name, func(t *testing.T) {
			first := runCapture(t, args...)
			for i := 1; i < runs; i++ {
				got := runCapture(t, args...)
				if got != first {
					t.Fatalf("run %d printed different output from run 0:\n--- run 0\n%s\n--- run %d\n%s", i, first, i, got)
				}
			}
		})
	}
}

// runCapture runs okfctl in-process and returns what it printed plus its
// error, so a run that fails differently also shows up as a diff.
func runCapture(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runOKF(t, args...)
	if err != nil {
		out += "\nerror: " + err.Error()
	}
	return out
}
