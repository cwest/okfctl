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

// EdgeKind names which of the two §6.4 edge kinds an edge is.
type EdgeKind int

const (
	// EdgeLink is a §6.1 link from one concept to another.
	EdgeLink EdgeKind = iota
	// EdgePathField is a §6.2 path field that resolves to a concept.
	EdgePathField
)

// String returns "link" or "path".
func (k EdgeKind) String() string {
	if k == EdgePathField {
		return "path"
	}
	return "link"
}

// TypedEdge is one §6.4 edge of the bundle graph with its kind.
type TypedEdge struct {
	From string
	To   string
	Kind EdgeKind
}

// TypedEdges returns every distinct edge of the bundle graph (§6.4), tagged
// with its kind and sorted by From, To, then Kind. Unlike OutboundLinks, a
// link and a path field to the same target are both reported. It resolves
// through the same §6 resolver as the graph, so the two cannot disagree on a
// target.
func (b *Bundle) TypedEdges() []TypedEdge {
	seen := map[TypedEdge]bool{}
	var out []TypedEdge
	add := func(e TypedEdge) {
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	for path, n := range b.Nodes {
		for _, l := range scanNodeLinks(b, path, n.Body) {
			add(TypedEdge{From: path, To: l.resolved, Kind: EdgeLink})
		}
		for _, tgt := range b.pathFieldConcepts(path, n) {
			add(TypedEdge{From: path, To: tgt, Kind: EdgePathField})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		if out[i].To != out[j].To {
			return out[i].To < out[j].To
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}
