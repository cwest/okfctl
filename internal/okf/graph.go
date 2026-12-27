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

import "sort"

// Graph is a serializable view of a bundle's concept-node link graph. Reserved
// files (index.md/log.md) are not graph nodes, but their outbound links confer
// inbound reachability for orphan detection (consistent with lint).
//
// TotalNodes, TotalEdges, and Truncated are set only by LimitedScopedGraph
// with a limit: the size of the scope before the cut, and whether the cut
// dropped anything. Every other graph leaves them nil, so its JSON is
// unchanged.
type Graph struct {
	Nodes      []GraphNode `json:"nodes"`
	Edges      []GraphEdge `json:"edges"`
	TotalNodes *int        `json:"total_nodes,omitempty"`
	TotalEdges *int        `json:"total_edges,omitempty"`
	Truncated  *bool       `json:"truncated,omitempty"`
}

// GraphNode is a single concept node in the graph.
type GraphNode struct {
	Path         string `json:"path"`
	Title        string `json:"title"`
	Type         string `json:"type"`
	Neighborhood string `json:"neighborhood"`
	Orphan       bool   `json:"orphan"`
}

// GraphEdge is a resolved in-bundle link from one concept node to another.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// BuildGraph derives the serializable graph from a loaded bundle. Nodes are
// sorted by path; edges by (from, to). The orphan flag reuses inboundCounts —
// the same inbound source of truth lint uses — so graph and lint can never
// disagree about what is orphaned.
//
// The graph is computed once per loaded bundle; each call returns its own
// copy of the node and edge slices, so a caller may change what it gets.
func BuildGraph(b *Bundle) Graph {
	g := fullGraph(b)
	return Graph{
		Nodes: append([]GraphNode(nil), g.Nodes...),
		Edges: append([]GraphEdge(nil), g.Edges...),
	}
}

// buildGraph computes BuildGraph's result.
func buildGraph(b *Bundle) Graph {
	inbound := inboundCounts(b)

	paths := make([]string, 0, len(b.Nodes))
	for p := range b.Nodes {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	g := Graph{}
	for _, p := range paths {
		n := b.Nodes[p]
		g.Nodes = append(g.Nodes, GraphNode{
			Path:         p,
			Title:        nodeTitle(n),
			Type:         n.Type(),
			Neighborhood: neighborhood(p),
			Orphan:       inbound[p] == 0,
		})
	}

	for _, from := range paths {
		outs := append([]string(nil), b.OutboundLinks(from)...)
		sort.Strings(outs)
		for _, to := range outs {
			// Only edges between concept nodes (targets that are real nodes).
			if _, ok := b.Nodes[to]; !ok {
				continue
			}
			g.Edges = append(g.Edges, GraphEdge{From: from, To: to})
		}
	}
	sort.Slice(g.Edges, func(i, j int) bool {
		if g.Edges[i].From != g.Edges[j].From {
			return g.Edges[i].From < g.Edges[j].From
		}
		return g.Edges[i].To < g.Edges[j].To
	})

	return g
}

// ScopedGraph is the part of BuildGraph's graph around one node: start and
// every concept node within depth links of it, counted the way Neighborhood
// counts them (either direction), with only the edges whose two ends are both
// in that set. Each node keeps the fields BuildGraph gives it, including the
// orphan flag, which still reflects the whole bundle. depth < 1 is treated as
// 1. An unknown start returns (Graph{}, false).
func ScopedGraph(b *Bundle, start string, depth int) (Graph, bool) {
	near, ok := Neighborhood(b, start, depth)
	if !ok {
		return Graph{}, false
	}
	keep := map[string]bool{start: true}
	for _, n := range near {
		keep[n.Path] = true
	}
	full := fullGraph(b) // read only; the kept values are copied out
	g := Graph{}
	for _, n := range full.Nodes {
		if keep[n.Path] {
			g.Nodes = append(g.Nodes, n)
		}
	}
	for _, e := range full.Edges {
		if keep[e.From] && keep[e.To] {
			g.Edges = append(g.Edges, e)
		}
	}
	return g, true
}

// LimitedScopedGraph is ScopedGraph cut to at most limit nodes: start, then
// the nearest of the rest in the order Neighborhood returns them (by depth,
// then path), with only the edges among the nodes kept. It also reports the
// scope's node and edge counts before the cut and whether anything was
// dropped, so a reader knows the graph is partial. Nodes stay sorted by path
// and edges by (from, to), as in BuildGraph. limit <= 0 is ScopedGraph
// itself, with no counts.
func LimitedScopedGraph(b *Bundle, start string, depth, limit int) (Graph, bool) {
	g, ok := ScopedGraph(b, start, depth)
	if !ok || limit <= 0 {
		return g, ok
	}
	totalNodes, totalEdges := len(g.Nodes), len(g.Edges)
	truncated := totalNodes > limit
	if truncated {
		near, _ := Neighborhood(b, start, depth)
		keep := map[string]bool{start: true}
		for _, n := range near[:limit-1] {
			keep[n.Path] = true
		}
		cut := Graph{}
		for _, n := range g.Nodes {
			if keep[n.Path] {
				cut.Nodes = append(cut.Nodes, n)
			}
		}
		for _, e := range g.Edges {
			if keep[e.From] && keep[e.To] {
				cut.Edges = append(cut.Edges, e)
			}
		}
		g = cut
	}
	g.TotalNodes, g.TotalEdges, g.Truncated = &totalNodes, &totalEdges, &truncated
	return g, true
}
