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

package repohygiene

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The marker strings are assembled at run time so this file never holds one
// at the start of a line itself.
var (
	ours   = strings.Repeat("<", 7)
	sep    = strings.Repeat("=", 7)
	theirs = strings.Repeat(">", 7)
)

func lines(ls ...string) []byte { return []byte(strings.Join(ls, "\n") + "\n") }

// TestConflictMarkers_PositiveControl proves the scanner bites on each of the
// three lines git writes into a conflicted file, alone and together, with LF
// and CRLF endings.
func TestConflictMarkers_PositiveControl(t *testing.T) {
	cases := map[string]struct {
		src  []byte
		want []int
	}{
		"lone ours marker":    {lines("# Changelog", ours+" HEAD", "- an entry"), []int{2}},
		"lone separator":      {lines("- an entry", sep, "- another"), []int{2}},
		"lone theirs marker":  {lines("- an entry", theirs+" branch"), []int{2}},
		"theirs with a sha":   {lines(theirs + " 9a4f9e0 (feat: something)"), []int{1}},
		"full conflict block": {lines("a", ours+" HEAD", "b", sep, "c", theirs+" topic/x", "d"), []int{2, 4, 6}},
		"CRLF separator":      {[]byte("a\r\n" + sep + "\r\nb\r\n"), []int{2}},
		"no trailing newline": {[]byte("a\n" + theirs + " main"), []int{2}},
		// A fence does not shield a column-0 marker, by design: git cannot
		// tell a fenced example from a real conflict, and neither can a
		// reader of the rendered page. Indent the example instead.
		"column-0 inside a fence": {lines("```text", ours+" HEAD", "```"), []int{2}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := ConflictMarkers(tc.src)
			var gotLines []int
			for _, m := range got {
				gotLines = append(gotLines, m.Line)
			}
			if !equalInts(gotLines, tc.want) {
				t.Fatalf("want marker lines %v, got %v (%+v)", tc.want, gotLines, got)
			}
		})
	}
}

// TestConflictMarkers_NegativeControl proves the scanner stays silent on text
// that looks like a marker but is not one at the start of a line: Markdown
// table rules, setext and horizontal rules of other lengths, inline code
// spans, prose, indented code, and marker runs without the trailing space git
// always writes.
func TestConflictMarkers_NegativeControl(t *testing.T) {
	cases := map[string][]byte{
		"markdown table rule": lines("| a | b |", "|---|---|", "| 1 | 2 |"),
		"setext heading, 3 =": lines("Title", "==="),
		"setext heading, 8 =": lines("Title", strings.Repeat("=", 8)),
		"horizontal rule":     lines("a", "---", "b"),
		"inline code span":    lines("A rebase can leave `" + ours + " HEAD` behind; delete it."),
		"prose mention":       lines("Look for " + sep + " and " + theirs + " branch lines."),
		"indented code":       lines("    "+ours+" HEAD", "\t"+sep, "  "+theirs+" branch"),
		"indented in a fence": lines("```text", "  "+ours+" HEAD", "  "+sep, "  "+theirs+" topic", "```"),
		"separator with text": lines(sep + " not a separator"),
		"ours without space":  lines(ours + "HEAD"),
		"bare ours run":       lines(ours),
		"go comparison":       lines("if a <<= 2 { b >>= 1 }"),
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if got := ConflictMarkers(src); len(got) != 0 {
				t.Fatalf("want no markers, got %+v", got)
			}
		})
	}
}

// TestNoConflictMarkersInTrackedFiles is the gate: no tracked text file may
// hold a git conflict marker line. A rebase that leaves one behind fails CI
// here instead of reaching review green.
func TestNoConflictMarkersInTrackedFiles(t *testing.T) {
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, ".git")); errors.Is(err, os.ErrNotExist) {
		t.Skip("not a git checkout; the gate runs on a clone")
	}
	files := trackedFiles(t, root)
	if len(files) < 500 {
		t.Fatalf("git ls-files listed only %d files; the gate is not reaching the tree", len(files))
	}
	scanned := 0
	for _, f := range files {
		if reason, ok := markerExclusions[f]; ok {
			t.Logf("skipping %s: %s", f, reason)
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, f))
		if errors.Is(err, os.ErrNotExist) {
			continue // deleted in the working tree but not yet staged
		}
		if err != nil {
			t.Fatal(err)
		}
		if isBinary(data) {
			continue
		}
		scanned++
		for _, m := range ConflictMarkers(data) {
			t.Errorf("%s:%d: git conflict marker %q; resolve the conflict and delete the marker line", f, m.Line, m.Text)
		}
	}
	t.Logf("scanned %d tracked text files", scanned)
}

// trackedFiles returns the repo-relative paths git tracks under root.
func trackedFiles(t *testing.T, root string) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	return strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
}

// TestExclusionProblems pins the exclusion-list rule on synthetic input: an
// entry must name a tracked path and give a reason. An untracked file that
// exists on disk is still a problem, because the gate never reads it.
func TestExclusionProblems(t *testing.T) {
	tracked := []string{"CHANGELOG.md", "testdata/conflict.txt"}
	cases := []struct {
		name       string
		exclusions map[string]string
		want       int
	}{
		{"empty list", map[string]string{}, 0},
		{"tracked with reason", map[string]string{"testdata/conflict.txt": "fixture for marker handling"}, 0},
		{"untracked path", map[string]string{"internal/repohygiene/untracked.txt": "fixture"}, 1},
		{"missing reason", map[string]string{"CHANGELOG.md": "  "}, 1},
		{"untracked and no reason", map[string]string{"nope.txt": ""}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := exclusionProblems(tc.exclusions, tracked)
			if len(got) != tc.want {
				t.Errorf("exclusionProblems = %q, want %d problems", got, tc.want)
			}
		})
	}
}

// TestMarkerExclusions_AreTrackedAndReasoned keeps the exclusion list honest:
// every entry names a file in `git ls-files` and says why it may hold markers.
func TestMarkerExclusions_AreTrackedAndReasoned(t *testing.T) {
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, ".git")); errors.Is(err, os.ErrNotExist) {
		t.Skip("not a git checkout; the gate runs on a clone")
	}
	for _, p := range exclusionProblems(markerExclusions, trackedFiles(t, root)) {
		t.Error(p)
	}
}

// exclusionProblems reports each exclusion entry that names a path absent
// from tracked or that carries no reason.
func exclusionProblems(exclusions map[string]string, tracked []string) []string {
	set := make(map[string]bool, len(tracked))
	for _, f := range tracked {
		set[f] = true
	}
	var problems []string
	for f, reason := range exclusions {
		if strings.TrimSpace(reason) == "" {
			problems = append(problems, fmt.Sprintf("exclusion %s has no reason", f))
		}
		if !set[f] {
			problems = append(problems, fmt.Sprintf("exclusion %s is not a tracked file; drop the stale entry", f))
		}
	}
	return problems
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestIsBinary(t *testing.T) {
	if !isBinary([]byte("PNG\x00\x01")) {
		t.Error("NUL byte: want binary")
	}
	if isBinary(bytes.Repeat([]byte("text\n"), 10)) {
		t.Error("plain text: want not binary")
	}
}
