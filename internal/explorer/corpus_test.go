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
	"os"
	"reflect"
	"sort"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

// linkParity checks, for every concept, that the concepts its rendered body
// links to are exactly its §6.1 link edges, and that those plus its §6.2
// path-field edges are exactly its outbound edges in the graph, so the
// reading pane and the graph can never disagree.
func linkParity(t *testing.T, b *okf.Bundle) int {
	t.Helper()
	links := map[string]map[string]bool{}
	paths := map[string]map[string]bool{}
	for _, e := range b.TypedEdges() {
		m := links
		if e.Kind == okf.EdgePathField {
			m = paths
		}
		if m[e.From] == nil {
			m[e.From] = map[string]bool{}
		}
		m[e.From][e.To] = true
	}
	graphOut := map[string]map[string]bool{}
	for _, e := range okf.BuildGraph(b).Edges {
		if graphOut[e.From] == nil {
			graphOut[e.From] = map[string]bool{}
		}
		graphOut[e.From][e.To] = true
	}
	checked := 0
	for p, n := range b.Nodes {
		_, targets := RenderBody(b, p, n.Body)
		rendered := map[string]bool{}
		for _, x := range targets {
			rendered[x] = true
		}
		if !sameSet(rendered, links[p]) {
			t.Errorf("%s: rendered links %v, link edges %v", p, keys(rendered), keys(links[p]))
		}
		union := map[string]bool{}
		for x := range rendered {
			union[x] = true
		}
		for x := range paths[p] {
			union[x] = true
		}
		if !sameSet(union, graphOut[p]) {
			t.Errorf("%s: rendered links + path fields %v, graph outbound %v", p, keys(union), keys(graphOut[p]))
		}
		checked++
	}
	return checked
}

func sameSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestRenderBody_LinkParityFixture(t *testing.T) {
	b := writeBundle(t, map[string]string{
		"index.md":    "# KB\n",
		"wine/a.md":   "---\ntype: Concept\nresource: ../grapes/n.md\n---\n\n[b](b.md) [b](b.md) [root](/wine/b.md) [r][x] ![img](b.md)\n\n[x]: ../grapes/n.md\n",
		"wine/b.md":   node("B", "[a](a.md) [miss](zz.md) [self](b.md)\n\n    [indented code](a.md)\n"),
		"grapes/n.md": node("N", "No links.\n"),
	})
	if n := linkParity(t, b); n != 3 {
		t.Fatalf("checked %d nodes", n)
	}
}

// Real corpus: set OKFCTL_SCHEMA_CORPUS to a bundle directory.
func TestRenderBody_LinkParityRealCorpus(t *testing.T) {
	dir := os.Getenv("OKFCTL_SCHEMA_CORPUS")
	if dir == "" {
		t.Skip("set OKFCTL_SCHEMA_CORPUS to a bundle directory")
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("link parity holds on %d nodes", linkParity(t, b))
}

// Real corpus: the compact payload is at most a quarter of /graph.json's
// bytes, and expands back to the same graph.
func TestCompact_SizeRealCorpus(t *testing.T) {
	dir := os.Getenv("OKFCTL_SCHEMA_CORPUS")
	if dir == "" {
		t.Skip("set OKFCTL_SCHEMA_CORPUS to a bundle directory")
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := okf.BuildGraph(b)
	gj, _ := json.MarshalIndent(g, "", "  ")
	gj = append(gj, '\n')
	h, err := NewHandler(b, g, Pages{Index: []byte("x"), GraphJSON: gj})
	if err != nil {
		t.Fatal(err)
	}
	graphRaw, graphGz, compactRaw, compactGz := h.Sizes()
	t.Logf("nodes=%d edges=%d pairs=%d /graph.json raw=%d gzip=%d /api/graph raw=%d gzip=%d (%.1f%% of raw)",
		len(g.Nodes), len(g.Edges), len(Compact(g).Count), graphRaw, graphGz, compactRaw, compactGz,
		100*float64(compactRaw)/float64(graphRaw))
	if compactRaw*4 > graphRaw {
		t.Errorf("/api/graph is %d bytes, more than 25%% of /graph.json's %d", compactRaw, graphRaw)
	}
	if !reflect.DeepEqual(Compact(g).Expand(), g) {
		t.Error("compact payload does not expand to the graph")
	}
}
