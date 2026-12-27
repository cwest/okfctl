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
	"fmt"
	"math/rand"
	"sort"
	"testing"
)

// The missing-xref title index is a speed-up of containsWord, never a change
// in what it matches. Every case here pins the index to containsWord's answer:
// the positive side (a whole-phrase mention is found) and the negative side
// (a title inside a longer word, or cut off by a word byte, stays silent).
func TestTitleIndex_AgreesWithContainsWord(t *testing.T) {
	titles := []string{
		"scope", "card sorting", "a", "go", "c++", "(paren) title", "~tilde",
		"design systems — the umbrella", "naïve title", "x-ray", "ray", "x",
		"block buzz vs. discord", "v0.3", "0.3", "end.", "über", "index",
		"rust", "rustacean", "tool use", "tool",
	}
	bodies := []string{
		"",
		"scope",
		"the scope of work",
		"scoped work, telescope, scopes",
		"we use card sorting.", "card  sorting", "cardsorting",
		"a", "an a b", "abc",
		"we write c++ daily", "c++11", "xc++",
		"see (paren) title here", "a(paren) title", "(paren) titles",
		"~tilde", "a~tilde", "~tildes",
		"design systems — the umbrella discipline",
		"naïve title", "naïve titles",
		"x-ray and ray and x", "xx-ray", "x-rays",
		"block buzz vs. discord as the channel",
		"okf v0.3 ships", "v0.31", "1.0.3", "0.3",
		"the end.", "the end.x", "end.",
		"über alles", "xüber",
		"index.md and log", "rustacean rust", "rust-lang", "tool use and tools",
		"tool usage", "tool",
	}
	idx := newTitleIndex(titles)
	for _, body := range bodies {
		got := idx.matches(body)
		var want []string
		for _, ti := range titles {
			if containsWord(body, ti) {
				want = append(want, ti)
			}
		}
		sort.Strings(want)
		if !sameStrings(got, want) {
			t.Errorf("body %q: index matched %q, containsWord matched %q", body, got, want)
		}
	}
}

// A randomized sweep over a tiny alphabet hits the boundary shapes (adjacent
// occurrences, overlaps, a title that is a prefix of another, a mention at
// either edge) far more densely than prose does.
func TestTitleIndex_AgreesWithContainsWord_Random(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	alphabet := []byte("ab -.é")
	gen := func(max int) string {
		n := r.Intn(max) + 1
		b := make([]byte, 0, n)
		for len(b) < n {
			c := alphabet[r.Intn(len(alphabet))]
			if c == 0xc3 || c == 0xa9 { // keep é whole
				b = append(b, "é"...)
				continue
			}
			b = append(b, c)
		}
		return string(b)
	}
	for round := 0; round < 300; round++ {
		var titles []string
		for i := 0; i < 12; i++ {
			titles = append(titles, gen(5))
		}
		idx := newTitleIndex(titles)
		for j := 0; j < 20; j++ {
			body := gen(40)
			got := idx.matches(body)
			seen := map[string]bool{}
			var want []string
			for _, ti := range titles {
				if !seen[ti] && containsWord(body, ti) {
					want = append(want, ti)
				}
				seen[ti] = true
			}
			sort.Strings(want)
			if !sameStrings(got, want) {
				t.Fatalf("round %d titles %q body %q: index %q, containsWord %q", round, titles, body, got, want)
			}
		}
	}
}

// proseBodies is proseBody computed once per node, in parallel; it must equal
// the serial seam for every node.
func TestProseBodies_EqualsProseBody(t *testing.T) {
	files := map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n",
	}
	for i := 0; i < 40; i++ {
		files[fmt.Sprintf("n%02d.md", i)] = lintDoc("Concept", fmt.Sprintf("N%d", i),
			fmt.Sprintf("See [Foo %d](http://x/%d) and `code %d` and <https://y/%d>.\n\n```\nfenced %d\n```\n\n[^%d]: cite %d\n", i, i, i, i, i, i, i))
	}
	b := mkLintBundle(t, files)
	got := proseBodies(b)
	if len(got) != len(b.Nodes) {
		t.Fatalf("proseBodies has %d entries, bundle has %d nodes", len(got), len(b.Nodes))
	}
	for p, n := range b.Nodes {
		if got[p] != proseBody(n) {
			t.Errorf("%s: proseBodies %q != proseBody %q", p, got[p], proseBody(n))
		}
	}
}

func sameStrings(a, b []string) bool {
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
