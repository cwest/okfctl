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
	out, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	files := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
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

// TestMarkerExclusions_AreTrackedAndReasoned keeps the exclusion list honest:
// every entry names a tracked file and says why it may hold markers.
func TestMarkerExclusions_AreTrackedAndReasoned(t *testing.T) {
	root := filepath.Join("..", "..")
	for f, reason := range markerExclusions {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("exclusion %s has no reason", f)
		}
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Errorf("exclusion %s: %v; drop the stale entry", f, err)
		}
	}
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
