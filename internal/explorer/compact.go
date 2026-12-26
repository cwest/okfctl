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

package explorer

import (
	"encoding/json"
	"sort"

	"github.com/cwest/okfctl/internal/okf"
)

// CompactGraph is the explorer's graph payload (GET /api/graph): the graph
// /graph.json carries, in columns. Node i is Paths[i], Titles[i],
// Types[Type[i]], Hoods[Hood[i]], Orphan[i] (1 or 0), and Degree[i], the
// number of distinct other nodes it links to or is linked from. Edges holds
// the distinct directed pairs as flat node-index pairs (from, to, from, to,
// ...), in /graph.json's edge order, and Count[k] says how many /graph.json
// edges pair k stands for: a note that links to the same target three times
// is one pair with count 3. Expand rebuilds /graph.json's graph exactly.
//
// OKF is the okf_version the bundle declares (§8.1, §12), omitted when it
// declares none. It describes the bundle, not the graph, so Compact leaves it
// empty and BundleCompactJSON, which has the bundle, sets it.
type CompactGraph struct {
	Version int      `json:"v"`
	OKF     string   `json:"okf,omitempty"`
	Types   []string `json:"types"`
	Hoods   []string `json:"hoods"`
	Paths   []string `json:"p"`
	Titles  []string `json:"t"`
	Type    []int    `json:"ty"`
	Hood    []int    `json:"h"`
	Orphan  []int    `json:"o"`
	Degree  []int    `json:"d"`
	Edges   []int    `json:"e"`
	Count   []int    `json:"m"`
}

// CompactVersion is the CompactGraph layout version, sent as "v".
const CompactVersion = 1

// Compact derives the compact payload from a graph BuildGraph produced (nodes
// sorted by path, edges by from then to). Every column is non-nil.
func Compact(g okf.Graph) CompactGraph {
	n := len(g.Nodes)
	c := CompactGraph{
		Version: CompactVersion,
		Paths:   make([]string, n),
		Titles:  make([]string, n),
		Type:    make([]int, n),
		Hood:    make([]int, n),
		Orphan:  make([]int, n),
		Degree:  make([]int, n),
		Edges:   []int{},
		Count:   []int{},
	}
	c.Types = vocabulary(g.Nodes, func(x okf.GraphNode) string { return x.Type })
	c.Hoods = vocabulary(g.Nodes, func(x okf.GraphNode) string { return x.Neighborhood })
	typeIdx, hoodIdx := indexOf(c.Types), indexOf(c.Hoods)
	idx := make(map[string]int, n)
	for i, x := range g.Nodes {
		idx[x.Path] = i
		c.Paths[i], c.Titles[i] = x.Path, x.Title
		c.Type[i], c.Hood[i] = typeIdx[x.Type], hoodIdx[x.Neighborhood]
		if x.Orphan {
			c.Orphan[i] = 1
		}
	}
	type pair struct{ a, b int }
	neighbors := map[pair]bool{}
	last := pair{-1, -1}
	for _, e := range g.Edges {
		from, okF := idx[e.From]
		to, okT := idx[e.To]
		if !okF || !okT {
			continue // BuildGraph never emits one; a hand-built graph might.
		}
		if p := (pair{from, to}); p == last {
			c.Count[len(c.Count)-1]++
		} else {
			c.Edges = append(c.Edges, from, to)
			c.Count = append(c.Count, 1)
			last = p
		}
		if from != to {
			lo, hi := min(from, to), max(from, to)
			if !neighbors[pair{lo, hi}] {
				neighbors[pair{lo, hi}] = true
				c.Degree[lo]++
				c.Degree[hi]++
			}
		}
	}
	return c
}

// Expand rebuilds the graph Compact was given.
func (c CompactGraph) Expand() okf.Graph {
	g := okf.Graph{}
	for i, p := range c.Paths {
		g.Nodes = append(g.Nodes, okf.GraphNode{
			Path:         p,
			Title:        c.Titles[i],
			Type:         c.Types[c.Type[i]],
			Neighborhood: c.Hoods[c.Hood[i]],
			Orphan:       c.Orphan[i] == 1,
		})
	}
	for k, n := range c.Count {
		e := okf.GraphEdge{From: c.Paths[c.Edges[2*k]], To: c.Paths[c.Edges[2*k+1]]}
		for range n {
			g.Edges = append(g.Edges, e)
		}
	}
	return g
}

// CompactJSON marshals Compact(g) as compact JSON. encoding/json writes <, >,
// and & as \u003c, \u003e, and \u0026, so the bytes are safe to inline in a
// <script type="application/json"> element.
func CompactJSON(g okf.Graph) ([]byte, error) {
	return json.Marshal(Compact(g))
}

// BundleCompactJSON is CompactJSON with the okf_version b declares, the bytes
// serve sends at /api/graph and the html export inlines. g must be
// okf.BuildGraph(b) or a graph scoped from it.
func BundleCompactJSON(b *okf.Bundle, g okf.Graph) ([]byte, error) {
	c := Compact(g)
	c.OKF = b.DeclaredOkfVersion
	return json.Marshal(c)
}

func vocabulary(nodes []okf.GraphNode, key func(okf.GraphNode) string) []string {
	set := map[string]bool{}
	for _, x := range nodes {
		set[key(x)] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func indexOf(xs []string) map[string]int {
	m := make(map[string]int, len(xs))
	for i, s := range xs {
		m[s] = i
	}
	return m
}
