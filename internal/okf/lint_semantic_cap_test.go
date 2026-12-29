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
	"reflect"
	"sort"
	"strings"
	"testing"
)

// capFixture builds a bundle and a symmetric index from scored pairs. Every
// node gets an empty body, so no pair is linked unless links names it.
type capFixture struct {
	bodies map[string]string
	idx    SemanticIndex
}

func newCapFixture() *capFixture {
	return &capFixture{bodies: map[string]string{}, idx: SemanticIndex{}}
}

func (f *capFixture) pair(a, z string, score float64) {
	for _, p := range []string{a, z} {
		if _, ok := f.bodies[p]; !ok {
			f.bodies[p] = "Body."
		}
	}
	f.idx[a] = append(f.idx[a], Neighbor{Path: z, Score: score})
	f.idx[z] = append(f.idx[z], Neighbor{Path: a, Score: score})
}

// hub gives node hub one unlinked pair with each of others, at the scores
// given, and gives each of others five private partners that outscore the hub
// pair. That pushes the hub pair out of every other node's top five, so the
// only way a hub pair survives the cap is through the hub's own top five.
func (f *capFixture) hub(hub string, others []string, scores []float64) {
	for i, o := range others {
		f.pair(hub, o, scores[i])
		base := strings.TrimSuffix(o, ".md")
		for j := 1; j <= 5; j++ {
			f.pair(o, fmt.Sprintf("%s-p%d.md", base, j), 0.99)
		}
	}
}

func (f *capFixture) run(t *testing.T, max int) []LintFinding {
	t.Helper()
	return LintSemantic(semBundle(t, f.bodies), f.idx, SemanticOptions{MaxSimilarPerNode: max})
}

// pairsOn returns, sorted, the other node of each similar-unlinked finding
// reported on path.
func pairsOn(fs []LintFinding, path string) []string {
	var out []string
	for _, f := range fs {
		if f.Check != CheckSimilarUnlinked || f.Path != path {
			continue
		}
		// "0.88 semantically similar to b/n1.md with no link ..."
		fields := strings.Fields(f.Message)
		out = append(out, fields[4])
	}
	sort.Strings(out)
	return out
}

func cappedFindings(fs []LintFinding) []LintFinding {
	return findingsFor(fs, CheckSimilarUnlinkedCapped)
}

// Positive control: a node with eight above-threshold unlinked neighbors keeps
// its five best, and one bundle-level finding counts the three dropped.
func TestLintSimilarUnlinked_CapKeepsTopFivePerNode(t *testing.T) {
	f := newCapFixture()
	others := []string{"b/n1.md", "b/n2.md", "b/n3.md", "b/n4.md", "b/n5.md", "b/n6.md", "b/n7.md", "b/n8.md"}
	f.hub("a/hub.md", others, []float64{0.81, 0.88, 0.82, 0.87, 0.83, 0.86, 0.84, 0.85})

	got := f.run(t, 5)
	want := []string{"b/n2.md", "b/n4.md", "b/n6.md", "b/n7.md", "b/n8.md"}
	if on := pairsOn(got, "a/hub.md"); !reflect.DeepEqual(on, want) {
		t.Errorf("hub keeps %v, want its five best %v", on, want)
	}
	// 8 hub pairs + 40 private pairs = 48; three hub pairs are dropped.
	if n := len(findingsFor(got, CheckSimilarUnlinked)); n != 45 {
		t.Errorf("want 45 similar-unlinked findings, got %d", n)
	}
	capped := cappedFindings(got)
	if len(capped) != 1 {
		t.Fatalf("want one capped finding, got %+v", capped)
	}
	if capped[0].Path != "" {
		t.Errorf("capped finding is bundle-level, got path %q", capped[0].Path)
	}
	wantMsg := "3 similar-unlinked pair(s) beyond the top 5 per node not shown; --max-similar-per-node 0 shows all"
	if capped[0].Message != wantMsg {
		t.Errorf("capped message:\n got %q\nwant %q", capped[0].Message, wantMsg)
	}
	if capped[0].RuleID != "okf/semantic/similar-unlinked-capped" {
		t.Errorf("capped rule ID = %q", capped[0].RuleID)
	}
}

// Negative control: a node with five candidates keeps all five, and nothing
// dropped means no capped finding.
func TestLintSimilarUnlinked_CapAtOrUnderLimitKeepsAll(t *testing.T) {
	f := newCapFixture()
	others := []string{"b/n1.md", "b/n2.md", "b/n3.md", "b/n4.md", "b/n5.md"}
	f.hub("a/hub.md", others, []float64{0.81, 0.82, 0.83, 0.84, 0.85})

	got := f.run(t, 5)
	if on := pairsOn(got, "a/hub.md"); !reflect.DeepEqual(on, others) {
		t.Errorf("hub keeps %v, want all of %v", on, others)
	}
	if c := cappedFindings(got); len(c) != 0 {
		t.Errorf("nothing dropped, want no capped finding, got %+v", c)
	}
}

// A linked pair is not a candidate, so it never takes a slot in the top five.
func TestLintSimilarUnlinked_CapRanksOnlyUnlinkedPairs(t *testing.T) {
	f := newCapFixture()
	others := []string{"b/n1.md", "b/n2.md", "b/n3.md", "b/n4.md", "b/n5.md", "b/n6.md"}
	f.hub("a/hub.md", others, []float64{0.99, 0.81, 0.82, 0.83, 0.84, 0.85})
	f.bodies["a/hub.md"] = "See [n1](../b/n1.md)."

	got := f.run(t, 5)
	if on := pairsOn(got, "a/hub.md"); !reflect.DeepEqual(on, others[1:]) {
		t.Errorf("hub keeps %v, want the five unlinked pairs %v", on, others[1:])
	}
	if c := cappedFindings(got); len(c) != 0 {
		t.Errorf("five unlinked candidates fit the cap, got %+v", c)
	}
}

// Equal scores break on the other node's path, ascending, so which pairs
// survive never depends on map order.
func TestLintSimilarUnlinked_CapTieBreakIsDeterministic(t *testing.T) {
	f := newCapFixture()
	others := []string{"b/n7.md", "b/n3.md", "b/n6.md", "b/n1.md", "b/n5.md", "b/n2.md", "b/n4.md"}
	scores := []float64{0.90, 0.90, 0.90, 0.90, 0.90, 0.90, 0.90}
	f.hub("a/hub.md", others, scores)

	first := f.run(t, 5)
	want := []string{"b/n1.md", "b/n2.md", "b/n3.md", "b/n4.md", "b/n5.md"}
	if on := pairsOn(first, "a/hub.md"); !reflect.DeepEqual(on, want) {
		t.Errorf("tied hub keeps %v, want the five lowest paths %v", on, want)
	}
	for i := 0; i < 20; i++ {
		if again := f.run(t, 5); !reflect.DeepEqual(again, first) {
			t.Fatalf("run %d differs from the first run", i)
		}
	}
}

// A pair is kept when it is in the top five of either node. A node whose path
// sorts last still keeps its own five best, even though each of those pairs is
// reported on the other, earlier path and ranks sixth there.
func TestLintSimilarUnlinked_CapCountsEitherEndpoint(t *testing.T) {
	f := newCapFixture()
	others := []string{"a/e1.md", "a/e2.md", "a/e3.md", "a/e4.md", "a/e5.md", "a/e6.md"}
	f.hub("z/late.md", others, []float64{0.86, 0.85, 0.84, 0.83, 0.82, 0.81})

	got := f.run(t, 5)
	for _, o := range others[:5] {
		if on := pairsOn(got, o); !contains(on, "z/late.md") {
			t.Errorf("%s should keep its pair with z/late.md (late node's top five), got %v", o, on)
		}
	}
	if on := pairsOn(got, "a/e6.md"); contains(on, "z/late.md") {
		t.Errorf("a/e6.md ranks sixth for z/late.md and sixth for itself, should be dropped, got %v", on)
	}
	if c := cappedFindings(got); len(c) != 1 || !strings.HasPrefix(c[0].Message, "1 similar-unlinked pair(s)") {
		t.Errorf("want one capped finding counting 1 pair, got %+v", c)
	}
}

// Zero means no cap: the result is exactly what an uncapped run gives, with
// no capped finding.
func TestLintSimilarUnlinked_CapZeroIsUnlimited(t *testing.T) {
	f := newCapFixture()
	others := []string{"b/n1.md", "b/n2.md", "b/n3.md", "b/n4.md", "b/n5.md", "b/n6.md", "b/n7.md", "b/n8.md"}
	f.hub("a/hub.md", others, []float64{0.81, 0.88, 0.82, 0.87, 0.83, 0.86, 0.84, 0.85})

	got := f.run(t, 0)
	if n := len(findingsFor(got, CheckSimilarUnlinked)); n != 48 {
		t.Errorf("uncapped run wants all 48 pairs, got %d", n)
	}
	if c := cappedFindings(got); len(c) != 0 {
		t.Errorf("uncapped run wants no capped finding, got %+v", c)
	}
	if !reflect.DeepEqual(got, LintSemantic(semBundle(t, f.bodies), f.idx, SemanticOptions{})) {
		t.Error("MaxSimilarPerNode 0 differs from the zero-value options")
	}
}

// The cap touches only similar-unlinked: no-semantic-neighbors and
// stale-index come out the same at any cap.
func TestLintSimilarUnlinked_CapLeavesOtherSemanticChecksAlone(t *testing.T) {
	f := newCapFixture()
	others := []string{"b/n1.md", "b/n2.md", "b/n3.md", "b/n4.md", "b/n5.md", "b/n6.md", "b/n7.md", "b/n8.md"}
	f.hub("a/hub.md", others, []float64{0.81, 0.88, 0.82, 0.87, 0.83, 0.86, 0.84, 0.85})
	f.bodies["a/lonely.md"] = "x"
	f.idx["a/lonely.md"] = []Neighbor{{Path: "a/hub.md", Score: 0.05}}
	f.bodies["a/unindexed.md"] = "y"

	capped, all := f.run(t, 1), f.run(t, 0)
	for _, check := range []string{CheckNoSemanticNeighbors, CheckStaleIndex} {
		if a, b := findingsFor(capped, check), findingsFor(all, check); !reflect.DeepEqual(a, b) || len(a) == 0 {
			t.Errorf("%s changed under the cap: %+v vs %+v", check, a, b)
		}
	}
}

// With Scope set (lint --since), the capped finding counts only the dropped
// pairs reported on a node in scope: exactly the pairs an uncapped scoped run
// would show and the capped one leaves out.
func TestLintSimilarUnlinked_CapCountsOnlyScopedPairs(t *testing.T) {
	f := newCapFixture()
	others := []string{"b/n1.md", "b/n2.md", "b/n3.md", "b/n4.md", "b/n5.md", "b/n6.md", "b/n7.md", "b/n8.md"}
	f.hub("a/hub.md", others, []float64{0.81, 0.88, 0.82, 0.87, 0.83, 0.86, 0.84, 0.85})
	b := semBundle(t, f.bodies)

	run := func(max int, scope map[string]bool) []LintFinding {
		return LintSemantic(b, f.idx, SemanticOptions{MaxSimilarPerNode: max, Scope: scope})
	}
	// Positive control: the hub is in scope, so its three dropped pairs count.
	hub := map[string]bool{"a/hub.md": true}
	capped := cappedFindings(run(5, hub))
	if len(capped) != 1 || !strings.HasPrefix(capped[0].Message, "3 similar-unlinked pair(s)") {
		t.Errorf("hub in scope: want one capped finding counting 3, got %+v", capped)
	}
	kept := len(pairsOn(run(5, hub), "a/hub.md"))
	all := len(pairsOn(run(0, hub), "a/hub.md"))
	if kept+3 != all {
		t.Errorf("kept %d + capped 3 should equal the uncapped %d", kept, all)
	}
	// Negative control: a node whose pairs all survive drops nothing, so no
	// capped finding, even though the bundle-wide run drops three.
	if c := cappedFindings(run(5, map[string]bool{"b/n1-p1.md": true})); len(c) != 0 {
		t.Errorf("nothing dropped in scope, want no capped finding, got %+v", c)
	}
	// A nil Scope counts the whole bundle, as before.
	if c := cappedFindings(run(5, nil)); len(c) != 1 || !strings.HasPrefix(c[0].Message, "3 ") {
		t.Errorf("nil scope: want the bundle-wide count, got %+v", c)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
