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
	"slices"
	"sort"
	"strings"
)

// Neighbor is one ranked semantic neighbor of a node: the neighbor's path and
// its cosine similarity to the subject node.
type Neighbor struct {
	Path  string
	Score float64
}

// SemanticIndex maps a node path to its ranked neighbors (self excluded). It is
// deliberately a plain data shape rather than a search-package type: the checks
// below are pure functions over similarity scores, so internal/okf stays free of
// any dependency on the index format or the embedder that produced it. The
// caller (cmd) reads the real index and adapts it into this shape.
type SemanticIndex map[string][]Neighbor

// SemanticOptions tunes the similarity-driven checks.
type SemanticOptions struct {
	// SimilarityThreshold is the cosine score at or above which two UNLINKED
	// nodes are reported as a possible missing link. Zero means the default.
	SimilarityThreshold float64
	// MinNeighborScore is the score a node's BEST neighbor must reach for the node
	// to count as semantically connected. Zero means the default.
	MinNeighborScore float64
	// MaxSimilarPerNode caps the similar-unlinked pairs reported per node.
	// A pair is kept when it ranks in the top MaxSimilarPerNode of either of
	// its nodes, and one bundle-level finding counts the pairs dropped. Zero
	// means no cap.
	MaxSimilarPerNode int
	// Scope, when non-nil, limits the capped finding's count to the dropped
	// pairs reported on a path in Scope (lint --since), so the count matches
	// what a scoped uncapped run would add. The cap itself still ranks over
	// the whole bundle. Nil counts every dropped pair.
	Scope map[string]bool
}

const (
	defaultSimilarityThreshold = 0.80
	// defaultMinNeighborScore is deliberately low. Calibrated against
	// potion-base-8M over a small wine corpus, same-topic-different-wording
	// nodes score ~0.27-0.33 while a genuinely off-topic node (a Kubernetes
	// concept among wine notes) scores ~0.13. A 0.30 minimum therefore flags
	// legitimate on-topic nodes as "dead concepts" — a false positive that
	// trains users to ignore the check. 0.20 separates the true outlier from
	// merely-loosely-related kin. Mean-pooled static embeddings produce
	// compressed absolute scores; the RANKING is reliable, the magnitudes are
	// not, so the minimum targets the clear outlier rather than a semantic ideal.
	defaultMinNeighborScore = 0.20
)

// LintSemantic runs the similarity-driven curation checks the PRD (§8.6) calls
// for: pairs that read alike but carry no edge, and nodes with no semantically
// close kin at all. It is the semantic counterpart to the structural checks in
// Lint — structural asks "is anything linked to this?", semantic asks "is
// anything even about the same thing?".
//
// idx supplies the neighbor sets; a node absent from idx is reported once as
// index drift rather than silently skipped, so a partial answer never reads as a
// complete one. Findings are sorted by path then check, so the same inputs
// always produce byte-identical output.
func LintSemantic(b *Bundle, idx SemanticIndex, opts SemanticOptions) []LintFinding {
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
	findings = append(findings, lintSimilarUnlinked(b, idx, threshold, opts.MaxSimilarPerNode, opts.Scope)...)
	findings = append(findings, lintNoSemanticNeighbors(b, idx, minScore)...)

	// slices.SortStableFunc is the same stable (path, check) order as
	// sort.SliceStable without its reflection-based swaps, which dominate on
	// a large --semantic run.
	slices.SortStableFunc(findings, func(x, y LintFinding) int {
		if c := strings.Compare(x.Path, y.Path); c != 0 {
			return c
		}
		return strings.Compare(x.Check, y.Check)
	})
	assignLintRuleIDs(findings)
	return findings
}

// edgeExists reports whether either node links to the other, given each node's
// link set (links[p] == linkedTargets(b, p, b.Nodes[p])). A missing-link
// finding is about the PAIR being disconnected, so a link in either direction
// clears it.
func edgeExists(links map[string]map[string]bool, a, z string) bool {
	return links[a][z] || links[z][a]
}

// nodeLinkSets returns linkedTargets for every concept node, keyed by path.
// The pair check asks about each node many times, and a link scan costs about
// the size of the body, so each body is scanned once per run, across CPUs.
func nodeLinkSets(b *Bundle) map[string]map[string]bool {
	paths := make([]string, 0, len(b.Nodes))
	for p := range b.Nodes {
		paths = append(paths, p)
	}
	sets := make([]map[string]bool, len(paths))
	ForEachIndex(len(paths), func(i int) {
		sets[i] = linkedTargets(b, paths[i], b.Nodes[paths[i]])
	})
	out := make(map[string]map[string]bool, len(paths))
	for i, p := range paths {
		out[p] = sets[i]
	}
	return out
}

// lintSimilarUnlinked reports node pairs scoring at or above threshold with no
// edge between them — the PRD's "0.91 similar, no edge, missing link?" finding.
// Each pair is reported ONCE, on its lexicographically-first path, because the
// finding is a property of the pair and reporting it twice would double-count
// the same curation decision.
//
// With maxPerNode above zero, only pairs in the top maxPerNode of at least one
// of their two nodes are reported (see capSimilarPairs), and one bundle-level
// finding counts the rest, so a capped run never reads as a cleaner bundle.
// A non-nil scope counts only the dropped pairs reported on a path in scope.
func lintSimilarUnlinked(b *Bundle, idx SemanticIndex, threshold float64, maxPerNode int, scope map[string]bool) []LintFinding {
	best := map[similarPair]float64{}

	for path, neighbors := range idx {
		if _, ok := b.Nodes[path]; !ok {
			continue // index entry for a node no longer in the bundle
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
			// Scores are symmetric in principle; keep the max defensively so an
			// asymmetric index cannot make output depend on map order.
			if s, seen := best[similarPair{a, z}]; !seen || nb.Score > s {
				best[similarPair{a, z}] = nb.Score
			}
		}
	}

	if len(best) == 0 {
		return nil
	}
	links := nodeLinkSets(b)
	for p := range best {
		if edgeExists(links, p.a, p.z) {
			delete(best, p)
		}
	}
	dropped := 0
	if maxPerNode > 0 {
		for _, p := range capSimilarPairs(best, maxPerNode) {
			if scope == nil || scope[p.a] {
				dropped++
			}
		}
	}
	out := make([]LintFinding, 0, len(best)+1)
	for p, score := range best {
		out = append(out, LintFinding{
			Check: CheckSimilarUnlinked,
			Path:  p.a,
			Message: fmt.Sprintf("%.2f semantically similar to %s with no link between them — missing cross-reference?",
				score, p.z),
		})
	}
	slices.SortFunc(out, func(x, y LintFinding) int { return strings.Compare(x.Message, y.Message) })
	if dropped > 0 {
		out = append(out, LintFinding{
			Check: CheckSimilarUnlinkedCapped,
			Path:  "",
			Message: fmt.Sprintf("%d similar-unlinked pair(s) beyond the top %d per node not shown; --max-similar-per-node 0 shows all",
				dropped, maxPerNode),
		})
	}
	return out
}

// similarPair is an unordered node pair, stored with a < z.
type similarPair struct{ a, z string }

// capSimilarPairs deletes from pairs every pair outside the top maxPerNode of
// both of its nodes, and returns the pairs it deleted. Each node ranks every
// pair it is in by score, highest first, with ties broken by the other node's
// path, ascending, so the result never depends on map order. Ranking from both
// ends matters: a pair is reported on its lexicographically first path, and
// ranking only there would leave the nodes that sort late with nothing.
func capSimilarPairs(pairs map[similarPair]float64, maxPerNode int) []similarPair {
	type candidate struct {
		other string
		score float64
		pair  similarPair
	}
	byNode := map[string][]candidate{}
	for p, s := range pairs {
		byNode[p.a] = append(byNode[p.a], candidate{other: p.z, score: s, pair: p})
		byNode[p.z] = append(byNode[p.z], candidate{other: p.a, score: s, pair: p})
	}
	keep := make(map[similarPair]bool, len(pairs))
	for _, cs := range byNode {
		if len(cs) > maxPerNode {
			slices.SortFunc(cs, func(x, y candidate) int {
				if x.score != y.score {
					if x.score > y.score {
						return -1
					}
					return 1
				}
				return strings.Compare(x.other, y.other)
			})
			cs = cs[:maxPerNode]
		}
		for _, c := range cs {
			keep[c.pair] = true
		}
	}
	var dropped []similarPair
	for p := range pairs {
		if !keep[p] {
			delete(pairs, p)
			dropped = append(dropped, p)
		}
	}
	return dropped
}

// lintNoSemanticNeighbors reports nodes whose closest neighbor falls below the
// minimum score — the PRD's "orphan with no semantic neighbors, dead concept?" finding.
// This differs from the structural orphan check: a node can be well-linked yet
// semantically isolated, or unlinked yet clearly on-topic.
func lintNoSemanticNeighbors(b *Bundle, idx SemanticIndex, minScore float64) []LintFinding {
	var out []LintFinding
	for path := range b.Nodes {
		neighbors, ok := idx[path]
		if !ok {
			continue // drift, already reported by lintStaleIndex
		}
		if len(neighbors) == 0 {
			// A single-node bundle has nothing to be similar to; that is not a
			// curation finding.
			continue
		}
		bestScore := neighbors[0].Score
		for _, nb := range neighbors {
			if nb.Score > bestScore {
				bestScore = nb.Score
			}
		}
		if bestScore < minScore {
			out = append(out, LintFinding{
				Check: CheckNoSemanticNeighbors,
				Path:  path,
				Message: fmt.Sprintf("no semantically close node (best neighbor %.2f, below %.2f) — dead concept, or missing context?",
					bestScore, minScore),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// lintStaleIndex reports bundle nodes missing from the index in ONE bundle-level
// finding. Without it, a node added since the last `index build` would simply not
// be checked, and a partial semantic pass would look identical to a clean one.
func lintStaleIndex(b *Bundle, idx SemanticIndex) []LintFinding {
	return staleIndex(b, idx, nil)
}

// StaleIndexFindings is the stale-index finding limited to the nodes in scope,
// for lint --since. The finding names no node, so the --since path filter
// would drop it, and a changed node missing from the index would get no
// semantic checks and no warning. It lists only the in-scope nodes missing
// from the index, and is empty when none are. A nil scope is the whole bundle,
// the same finding LintSemantic reports.
func StaleIndexFindings(b *Bundle, idx SemanticIndex, scope map[string]bool) []LintFinding {
	out := staleIndex(b, idx, scope)
	assignLintRuleIDs(out)
	return out
}

func staleIndex(b *Bundle, idx SemanticIndex, scope map[string]bool) []LintFinding {
	var missing []string
	for path := range b.Nodes {
		if scope != nil && !scope[path] {
			continue
		}
		if _, ok := idx[path]; !ok {
			missing = append(missing, path)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	return []LintFinding{{
		Check: CheckStaleIndex,
		Path:  "",
		Message: fmt.Sprintf("%d node(s) absent from the semantic index and not checked (%s) — rerun 'okfctl-search index build'",
			len(missing), joinPaths(missing)),
	}}
}

// joinPaths renders a bounded, deterministic path list so one very stale index
// cannot produce an unreadable multi-kilobyte finding.
func joinPaths(paths []string) string {
	const max = 5
	if len(paths) <= max {
		return joinComma(paths)
	}
	return fmt.Sprintf("%s, and %d more", joinComma(paths[:max]), len(paths)-max)
}

func joinComma(paths []string) string {
	out := ""
	for i, p := range paths {
		if i > 0 {
			out += ", "
		}
		out += p
	}
	return out
}
