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

import "sync"

// derivedMemo holds values derived from a loaded bundle that every read of
// the graph or the text recomputes otherwise: inbound link counts, the
// undirected adjacency, the lexical search index, and the full graph. A
// one-shot CLI run computes each at most once either way; a long-running
// reader that keeps one loaded bundle (okfctl mcp serve) pays for them once
// per load instead of once per call. Each value is computed on first use
// under its own sync.Once, so concurrent readers of one bundle share it.
//
// The values are read-only once built. OverlayNode, the one method that
// changes a loaded bundle, replaces the memo so nothing stale survives it.
type derivedMemo struct {
	inboundOnce sync.Once
	inbound     map[string]int

	adjOnce sync.Once
	adj     map[string][]string

	searchOnce sync.Once
	search     *SearchIndex

	graphOnce sync.Once
	graph     Graph
}

// memo returns the bundle's current memo, creating it on first use.
func (b *Bundle) memo() *derivedMemo {
	if m := b.derived.Load(); m != nil {
		return m
	}
	b.derived.CompareAndSwap(nil, &derivedMemo{})
	return b.derived.Load()
}

// resetMemo drops every derived value; the next reader recomputes them from
// the bundle as it is now.
func (b *Bundle) resetMemo() { b.derived.Store(&derivedMemo{}) }

// inboundCounts is computeInboundCounts, once per bundle. The map is shared:
// callers read it and never write it.
func inboundCounts(b *Bundle) map[string]int {
	m := b.memo()
	m.inboundOnce.Do(func() { m.inbound = computeInboundCounts(b) })
	return m.inbound
}

// undirectedAdjacency is computeUndirectedAdjacency, once per bundle. The map
// and its slices are shared: callers read them and never write them.
func undirectedAdjacency(b *Bundle) map[string][]string {
	m := b.memo()
	m.adjOnce.Do(func() { m.adj = computeUndirectedAdjacency(b) })
	return m.adj
}

// bundleSearchIndex is NewSearchIndex, once per bundle. A SearchIndex is
// read-only and safe for concurrent use.
func bundleSearchIndex(b *Bundle) *SearchIndex {
	m := b.memo()
	m.searchOnce.Do(func() { m.search = NewSearchIndex(b) })
	return m.search
}

// fullGraph is buildGraph, once per bundle. The graph is shared; BuildGraph
// hands each caller its own copy.
func fullGraph(b *Bundle) Graph {
	m := b.memo()
	m.graphOnce.Do(func() { m.graph = buildGraph(b) })
	return m.graph
}
