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
	"reflect"
	"sort"
	"testing"
)

// lintSimilarUnlinkedReference is the per-pair form the precomputed link sets
// replaced: for every candidate pair it rescans both bodies. It is kept here as
// the specification the fast path must match finding for finding.
func lintSimilarUnlinkedReference(b *Bundle, idx SemanticIndex, threshold float64) []LintFinding {
	type pair struct{ a, z string }
	best := map[pair]float64{}
	for path, neighbors := range idx {
		if _, ok := b.Nodes[path]; !ok {
			continue
		}
		for _, nb := range neighbors {
			if nb.Score < threshold || nb.Path == path {
				continue
			}
			if _, ok := b.Nodes[nb.Path]; !ok {
				continue
			}
			a, z := path, nb.Path
			if z < a {
				a, z = z, a
			}
			if s, seen := best[pair{a, z}]; !seen || nb.Score > s {
				best[pair{a, z}] = nb.Score
			}
		}
	}
	edge := func(a, z string) bool {
		if n, ok := b.Nodes[a]; ok && linkedTargets(b, a, n)[z] {
			return true
		}
		if n, ok := b.Nodes[z]; ok && linkedTargets(b, z, n)[a] {
			return true
		}
		return false
	}
	var out []LintFinding
	for p, score := range best {
		if edge(p.a, p.z) {
			continue
		}
		out = append(out, LintFinding{
			Check: CheckSimilarUnlinked,
			Path:  p.a,
			Message: fmt.Sprintf("%.2f semantically similar to %s with no link between them — missing cross-reference?",
				score, p.z),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Message < out[j].Message })
	return out
}

// lintSemanticReference is LintSemantic over the reference similar-unlinked
// pass, assembled exactly as LintSemantic assembles its result.
func lintSemanticReference(b *Bundle, idx SemanticIndex, opts SemanticOptions) []LintFinding {
	threshold := opts.SimilarityThreshold
	if threshold <= 0 {
		threshold = defaultSimilarityThreshold
	}
	minScore := opts.MinNeighborScore
	if minScore <= 0 {
		minScore = defaultMinNeighborScore
	}
	var findings []LintFinding
	findings = append(findings, lintStaleIndex(b, idx)...)
	findings = append(findings, lintSimilarUnlinkedReference(b, idx, threshold)...)
	findings = append(findings, lintNoSemanticNeighbors(b, idx, minScore)...)
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Path != findings[j].Path {
			return findings[i].Path < findings[j].Path
		}
		return findings[i].Check < findings[j].Check
	})
	assignLintRuleIDs(findings)
	return findings
}

// randomSemanticIndex scores every ordered pair of nodes with a seeded random
// value, symmetric or (with asym) not, so the threshold, the max-of-both-
// directions rule, and drift entries for paths outside the bundle are all
// exercised.
func randomSemanticIndex(b *Bundle, seed int64, asym bool) SemanticIndex {
	r := rand.New(rand.NewSource(seed))
	paths := make([]string, 0, len(b.Nodes))
	for p := range b.Nodes {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	score := map[[2]string]float64{}
	idx := SemanticIndex{}
	for i, p := range paths {
		if i%17 == 16 {
			continue // left out of the index: stale-index drift
		}
		var nbs []Neighbor
		for _, q := range paths {
			if q == p {
				continue
			}
			k := [2]string{p, q}
			if !asym && q < p {
				k = [2]string{q, p}
			}
			s, ok := score[k]
			if !ok {
				s = float64(r.Intn(100)) / 100
				score[k] = s
			}
			nbs = append(nbs, Neighbor{Path: q, Score: s})
		}
		nbs = append(nbs, Neighbor{Path: "gone/" + p, Score: 0.99}) // not in bundle
		sort.SliceStable(nbs, func(x, y int) bool { return nbs[x].Score > nbs[y].Score })
		idx[p] = nbs
	}
	return idx
}

func assertSemanticAgrees(t *testing.T, name string, b *Bundle, idx SemanticIndex, opts SemanticOptions) {
	t.Helper()
	got, want := LintSemantic(b, idx, opts), lintSemanticReference(b, idx, opts)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: LintSemantic differs from the per-pair reference: got %d findings, want %d", name, len(got), len(want))
	}
}

// nodeLinkSets holds, for every node, exactly the set linkedTargets returns.
func TestNodeLinkSets_EqualLinkedTargets(t *testing.T) {
	for _, root := range fixtureBundleRoots(t) {
		b, err := Load(root)
		if err != nil {
			continue
		}
		sets := nodeLinkSets(b)
		if len(sets) != len(b.Nodes) {
			t.Fatalf("%s: %d link sets for %d nodes", root, len(sets), len(b.Nodes))
		}
		for p, n := range b.Nodes {
			if want := linkedTargets(b, p, n); !reflect.DeepEqual(sets[p], want) {
				t.Fatalf("%s/%s: link set %v, want %v", root, p, sets[p], want)
			}
		}
	}
}

// Every fixture bundle, under a symmetric and an asymmetric random index at
// several thresholds: the fast path emits the reference's findings exactly.
func TestLintSemantic_FixturesEqualPerPairReference(t *testing.T) {
	roots := fixtureBundleRoots(t)
	if len(roots) == 0 {
		t.Fatal("no fixture bundles found")
	}
	cases := 0
	for i, root := range roots {
		b, err := Load(root)
		if err != nil || len(b.Nodes) < 2 {
			continue
		}
		for _, asym := range []bool{false, true} {
			idx := randomSemanticIndex(b, int64(i), asym)
			for _, th := range []float64{0, 0.3, 0.6, 0.95} {
				assertSemanticAgrees(t, fmt.Sprintf("%s asym=%v th=%v", root, asym, th), b, idx,
					SemanticOptions{SimilarityThreshold: th, MinNeighborScore: th / 2})
				cases++
			}
		}
	}
	if cases == 0 {
		t.Fatal("no fixture bundle had two or more nodes")
	}
}

// The synthetic benchmark bundle links nodes with "/"-rooted links, some to
// missing targets, so the link sets are dense and the pair check matters.
func TestLintSemantic_BenchBundleEqualsPerPairReference(t *testing.T) {
	dir := t.TempDir()
	writeAnalyzeBenchBundle(t, dir, 120)
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, asym := range []bool{false, true} {
		idx := randomSemanticIndex(b, 391, asym)
		assertSemanticAgrees(t, fmt.Sprintf("bench asym=%v", asym), b, idx, SemanticOptions{SimilarityThreshold: 0.5})
	}
}

// With -diff-corpus <bundle dir>, the same differential over a real corpus.
func TestLintSemantic_CorpusEqualsPerPairReference(t *testing.T) {
	b := loadDiffCorpus(t)
	if b == nil {
		t.Skip("pass -diff-corpus <bundle dir>")
	}
	idx := randomSemanticIndex(b, 7, false)
	assertSemanticAgrees(t, *diffCorpus, b, idx, SemanticOptions{SimilarityThreshold: 0.9})
	t.Logf("%s: %d nodes agree", *diffCorpus, len(b.Nodes))
}

// BenchmarkLintSemantic runs the semantic checks over a 2,000-node synthetic
// bundle (about a 4x copy of a real knowledge base by node count) whose index
// gives every node 40 neighbors, a quarter of them above the default
// threshold, so the similar-unlinked pair check sees ~20k candidate pairs.
func BenchmarkLintSemantic(b *testing.B) {
	dir := b.TempDir()
	writeAnalyzeBenchBundle(b, dir, 2000)
	bundle, err := Load(dir)
	if err != nil {
		b.Fatal(err)
	}
	idx := benchSemanticIndex(bundle, 40)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = LintSemantic(bundle, idx, SemanticOptions{})
	}
}

func benchSemanticIndex(b *Bundle, k int) SemanticIndex {
	paths := make([]string, 0, len(b.Nodes))
	for p := range b.Nodes {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	r := rand.New(rand.NewSource(1))
	idx := SemanticIndex{}
	for _, p := range paths {
		nbs := make([]Neighbor, 0, k)
		for j := 0; j < k; j++ {
			q := paths[r.Intn(len(paths))]
			if q == p {
				continue
			}
			s := 0.5 + 0.4*r.Float64()
			if j < k/4 {
				s = 0.8 + 0.19*r.Float64()
			}
			nbs = append(nbs, Neighbor{Path: q, Score: s})
		}
		sort.SliceStable(nbs, func(x, y int) bool { return nbs[x].Score > nbs[y].Score })
		idx[p] = nbs
	}
	return idx
}
