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

package okf

import (
	"strconv"
	"strings"
	"testing"
)

// footnote-ref-repeat (§4.2): a footnote reference attaches a source to a
// claim. The same label twice in one run of adjacent references attaches the
// source twice. The spec does not forbid it, so it is lint guidance only.

func footnoteRefFindings(t *testing.T, body string) []LintFinding {
	t.Helper()
	b := mkLintBundle(t, map[string]string{"index.md": "# Index\n\n- [A](a.md)\n", "a.md": footnoteDoc(body)})
	return findingsFor(Lint(b, LintOptions{}), "footnote-ref-repeat")
}

// Positive controls: the two shapes left on the knowledge base, a plain
// double, and a case-folded double (GFM matches labels case-insensitively).
func TestLint_FootnoteRefRepeat_FlagsRepeatInRun_Section4_2(t *testing.T) {
	cases := map[string]struct{ body, run, label string }{
		"double":          {"A claim [^5][^5].\n\n[^5]: five", "[^5][^5]", "[^5]"},
		"tail of a run":   {"A claim [^2][^3][^3].\n\n[^2]: two\n[^3]: three", "[^2][^3][^3]", "[^3]"},
		"middle repeat":   {"pairs. [^2][^5][^5]\n\n[^2]: two\n[^5]: five", "[^2][^5][^5]", "[^5]"},
		"case-folded":     {"A claim [^a][^A].\n\n[^a]: a", "[^a][^A]", "[^a]"},
		"split by others": {"A claim [^1][^2][^1].\n\n[^1]: one\n[^2]: two", "[^1][^2][^1]", "[^1]"},
	}
	for name, c := range cases {
		fs := footnoteRefFindings(t, c.body)
		if len(fs) != 1 {
			t.Errorf("%s: want 1 footnote-ref-repeat finding, got %+v", name, fs)
			continue
		}
		f := fs[0]
		if f.Path != "a.md" || !strings.Contains(f.Message, c.run) || !strings.Contains(f.Message, c.label) || !strings.Contains(f.Message, `(OKF spec, "Body")`) || strings.Contains(f.Message, "§") {
			t.Errorf("%s: message should name a.md, the run %q, the label %q and name the spec section in words, with no section sign:\n%s", name, c.run, c.label, f.Message)
		}
	}
}

// One finding per run, even when a run repeats two labels.
func TestLint_FootnoteRefRepeat_OneFindingPerRun_Section4_2(t *testing.T) {
	fs := footnoteRefFindings(t, "One [^1][^1][^2][^2]. Two [^3][^3].\n\n[^1]: a\n[^2]: b\n[^3]: c")
	if len(fs) != 2 {
		t.Fatalf("want 2 findings (one per run), got %+v", fs)
	}
}

// Negative controls: distinct labels in a run, the same label in two runs
// split by text (or a space), a case pair split by text, and look-alikes in
// code or a definition's label are silent.
func TestLint_FootnoteRefRepeat_Silent_Section4_2(t *testing.T) {
	for name, body := range map[string]string{
		"distinct V and 1":   "A claim [^V][^1].\n\n[^V]: v\n[^1]: one",
		"distinct pair":      "A claim [^2][^3].\n\n[^2]: two\n[^3]: three",
		"same label, text":   "A claim [^1] and more text [^1].\n\n[^1]: one",
		"same label, space":  "A claim [^1] [^1].\n\n[^1]: one",
		"case pair, text":    "A claim [^a] then [^A].\n\n[^a]: a",
		"fenced look-alike":  "A claim [^1].\n\n```\n[^1][^1]\n```\n\n[^1]: one",
		"inline code":        "A claim [^1] and `[^1][^1]`.\n\n[^1]: one",
		"definition label":   "A claim [^1].\n\n[^1]: one, see also [^2]\n[^2]: two",
		"escaped reference":  "A claim [^1]\\[^1].\n\n[^1]: one",
		"split across lines": "A claim [^1]\n[^1] again.\n\n[^1]: one",
	} {
		if fs := footnoteRefFindings(t, body); len(fs) != 0 {
			t.Errorf("%s: want no finding, got %+v", name, fs)
		}
	}
}

// Each finding names the file line of its run, so two identical runs in one
// node are two distinguishable findings.
func TestLint_FootnoteRefRepeat_NamesFileLine_Section4_2(t *testing.T) {
	body := "First [^5][^5].\n\nSecond [^5][^5].\n\n[^5]: five"
	doc := footnoteDoc(body)
	fs := footnoteRefFindings(t, body)
	if len(fs) != 2 {
		t.Fatalf("want 2 findings, got %+v", fs)
	}
	lines := strings.Split(doc, "\n")
	for i, want := range []string{"First", "Second"} {
		n := 0
		for k, l := range lines {
			if strings.HasPrefix(l, want) {
				n = k + 1
			}
		}
		if tag := "a.md:" + strconv.Itoa(n) + " "; !strings.Contains(fs[i].Message, tag) {
			t.Errorf("finding %d should name %q:\n%s", i, tag, fs[i].Message)
		}
	}
}
