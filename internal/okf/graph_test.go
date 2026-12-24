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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mkGraphBundle writes rel->full-file-content under a temp dir and loads it.
func mkGraphBundle(t *testing.T, files map[string]string) *Bundle {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	b, err := Load(dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	return b
}

func gnode(typ, title, body string) string {
	return "---\ntype: " + typ + "\ntitle: " + title + "\n---\n\n# " + title + "\n\n" + body + "\n"
}

// index links A; A links B; C is orphaned (no inbound).
func graphFixture(t *testing.T) *Bundle {
	return mkGraphBundle(t, map[string]string{
		"index.md":  "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](wine/a.md)\n",
		"wine/a.md": gnode("Concept", "Alpha", "See [Beta](b.md)."),
		"wine/b.md": gnode("Concept", "Beta", "Body of Beta."),
		"wine/c.md": gnode("Concept", "Gamma", "Nobody links here."),
	})
}

func TestBuildGraph_NodesSortedWithFields(t *testing.T) {
	g := BuildGraph(graphFixture(t))
	if len(g.Nodes) != 3 {
		t.Fatalf("expected 3 concept nodes (reserved excluded), got %d: %+v", len(g.Nodes), g.Nodes)
	}
	// sorted by path: wine/a.md, wine/b.md, wine/c.md
	wantPaths := []string{"wine/a.md", "wine/b.md", "wine/c.md"}
	for i, w := range wantPaths {
		if g.Nodes[i].Path != w {
			t.Fatalf("node[%d].Path = %q, want %q (sorted by path)", i, g.Nodes[i].Path, w)
		}
	}
	a := g.Nodes[0]
	if a.Title != "Alpha" || a.Type != "Concept" || a.Neighborhood != "wine" {
		t.Fatalf("node A fields wrong: %+v", a)
	}
}

func TestBuildGraph_OrphanFlagMatchesInbound(t *testing.T) {
	g := BuildGraph(graphFixture(t))
	orphan := map[string]bool{}
	for _, n := range g.Nodes {
		orphan[n.Path] = n.Orphan
	}
	if orphan["wine/a.md"] {
		t.Errorf("A is linked from index → not orphan")
	}
	if orphan["wine/b.md"] {
		t.Errorf("B is linked from A → not orphan")
	}
	if !orphan["wine/c.md"] {
		t.Errorf("C has no inbound → should be orphan")
	}
}

func TestBuildGraph_EdgesSortedInBundleOnly(t *testing.T) {
	g := BuildGraph(graphFixture(t))
	// Concept-node edges only (reserved index.md is not a graph node): A->B.
	if len(g.Edges) != 1 {
		t.Fatalf("expected 1 concept edge (A->B), got %d: %+v", len(g.Edges), g.Edges)
	}
	e := g.Edges[0]
	if e.From != "wine/a.md" || e.To != "wine/b.md" {
		t.Fatalf("edge = %+v, want wine/a.md -> wine/b.md", e)
	}
}

func TestBuildGraph_Deterministic(t *testing.T) {
	b := graphFixture(t)
	g1 := BuildGraph(b)
	g2 := BuildGraph(b)
	if len(g1.Nodes) != len(g2.Nodes) || len(g1.Edges) != len(g2.Edges) {
		t.Fatalf("nondeterministic sizes")
	}
	for i := range g1.Nodes {
		if g1.Nodes[i] != g2.Nodes[i] {
			t.Fatalf("node[%d] differs between runs: %+v vs %+v", i, g1.Nodes[i], g2.Nodes[i])
		}
	}
	for i := range g1.Edges {
		if g1.Edges[i] != g2.Edges[i] {
			t.Fatalf("edge[%d] differs between runs", i)
		}
	}
}

// chainFixture: a -> b -> c -> d, plus e -> a, and f isolated. Undirected
// distances from b: a=1, c=1, e=2, d=2; f is unreachable.
func chainFixture(t *testing.T) *Bundle {
	return mkGraphBundle(t, map[string]string{
		"index.md":  "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](wine/a.md)\n",
		"wine/a.md": gnode("Concept", "Alpha", "See [Beta](b.md)."),
		"wine/b.md": gnode("Concept", "Beta", "See [Gamma](c.md)."),
		"wine/c.md": gnode("Concept", "Gamma", "See [Delta](d.md)."),
		"wine/d.md": gnode("Concept", "Delta", "End."),
		"wine/e.md": gnode("Concept", "Epsilon", "See [Alpha](a.md)."),
		"wine/f.md": gnode("Concept", "Phi", "Alone."),
	})
}

func graphPaths(g Graph) []string {
	var out []string
	for _, n := range g.Nodes {
		out = append(out, n.Path)
	}
	return out
}

// Positive control: a scoped graph holds the start node and every node within
// depth links of it (either direction, as Neighborhood counts them), and only
// the edges between two of those nodes.
func TestScopedGraph_NeighbourhoodOnly(t *testing.T) {
	b := chainFixture(t)
	g, ok := ScopedGraph(b, "wine/b.md", 1)
	if !ok {
		t.Fatal("ScopedGraph reported wine/b.md missing")
	}
	if got, want := strings.Join(graphPaths(g), ","), "wine/a.md,wine/b.md,wine/c.md"; got != want {
		t.Fatalf("depth 1 nodes = %s, want %s", got, want)
	}
	if len(g.Edges) != 2 || g.Edges[0] != (GraphEdge{"wine/a.md", "wine/b.md"}) || g.Edges[1] != (GraphEdge{"wine/b.md", "wine/c.md"}) {
		t.Fatalf("depth 1 edges = %+v, want a->b, b->c", g.Edges)
	}
	g2, _ := ScopedGraph(b, "wine/b.md", 2)
	if got, want := strings.Join(graphPaths(g2), ","), "wine/a.md,wine/b.md,wine/c.md,wine/d.md,wine/e.md"; got != want {
		t.Fatalf("depth 2 nodes = %s, want %s", got, want)
	}
	if len(g2.Edges) != 4 {
		t.Fatalf("depth 2 edges = %+v, want a->b, b->c, c->d, e->a", g2.Edges)
	}
}

// The scoped graph agrees with the full one: each node keeps the fields,
// including the orphan flag, BuildGraph gives it, and each edge is one of
// BuildGraph's edges, so a scope never invents a link or an orphan.
func TestScopedGraph_SubsetOfBuildGraph(t *testing.T) {
	b := chainFixture(t)
	full := BuildGraph(b)
	nodes := map[string]GraphNode{}
	for _, n := range full.Nodes {
		nodes[n.Path] = n
	}
	edges := map[GraphEdge]bool{}
	for _, e := range full.Edges {
		edges[e] = true
	}
	g, _ := ScopedGraph(b, "wine/e.md", 1)
	for _, n := range g.Nodes {
		if nodes[n.Path] != n {
			t.Errorf("scoped node %+v differs from BuildGraph's %+v", n, nodes[n.Path])
		}
	}
	for _, e := range g.Edges {
		if !edges[e] {
			t.Errorf("scoped edge %+v is not in BuildGraph", e)
		}
	}
	if !slicesSorted(graphPaths(g)) {
		t.Errorf("scoped nodes not sorted by path: %v", graphPaths(g))
	}
}

func slicesSorted(s []string) bool {
	for i := 1; i < len(s); i++ {
		if s[i-1] > s[i] {
			return false
		}
	}
	return true
}

// Negative controls: an unknown start reports false, as Neighborhood does; an
// isolated node's scope is the node alone with no edges; depth below 1 is 1.
func TestScopedGraph_UnknownIsolatedAndDepthClamp(t *testing.T) {
	b := chainFixture(t)
	if _, ok := ScopedGraph(b, "wine/nope.md", 1); ok {
		t.Error("unknown start reported ok")
	}
	if _, ok := ScopedGraph(b, "index.md", 1); ok {
		t.Error("reserved index.md is not a graph node; want not ok")
	}
	g, ok := ScopedGraph(b, "wine/f.md", 3)
	if !ok || strings.Join(graphPaths(g), ",") != "wine/f.md" || len(g.Edges) != 0 {
		t.Errorf("isolated scope = %+v, want f alone", g)
	}
	g0, _ := ScopedGraph(b, "wine/b.md", 0)
	g1, _ := ScopedGraph(b, "wine/b.md", 1)
	if strings.Join(graphPaths(g0), ",") != strings.Join(graphPaths(g1), ",") {
		t.Errorf("depth 0 = %v, want depth 1's %v", graphPaths(g0), graphPaths(g1))
	}
}

// Positive control, §6.4 graph scoped then capped: LimitedScopedGraph keeps the start
// node and the limit-1 nodes nearest it (by depth, then path, the order
// Neighborhood returns), only the edges among those, and reports the counts
// before the cut so a reader knows the graph was cut.
func TestLimitedScopedGraph_KeepsNearestAndReportsTotals(t *testing.T) {
	b := chainFixture(t)
	_, ok := ScopedGraph(b, "wine/b.md", 2)
	if !ok {
		t.Fatal("ScopedGraph: wine/b.md missing")
	}
	lg, ok := LimitedScopedGraph(b, "wine/b.md", 2, 3)
	if !ok {
		t.Fatal("LimitedScopedGraph: wine/b.md missing")
	}
	if got, want := strings.Join(graphPaths(lg), ","), "wine/a.md,wine/b.md,wine/c.md"; got != want {
		t.Fatalf("limit 3 nodes = %s, want %s (start plus the two at depth 1)", got, want)
	}
	if len(lg.Edges) != 2 {
		t.Fatalf("limit 3 edges = %+v, want a->b, b->c", lg.Edges)
	}
	if lg.TotalNodes == nil || *lg.TotalNodes != 5 || lg.TotalEdges == nil || *lg.TotalEdges != 4 || lg.Truncated == nil || !*lg.Truncated {
		t.Fatalf("totals = %v/%v/%v, want 5 nodes, 4 edges, truncated", lg.TotalNodes, lg.TotalEdges, lg.Truncated)
	}
}

// Negative controls: a limit at or above the scope's size cuts nothing but
// still reports the totals with truncated false; limit 1 is the start alone;
// limit 0 returns the graph untouched with no totals at all.
func TestLimitedScopedGraph_NoCutAndZero(t *testing.T) {
	b := chainFixture(t)
	g, _ := ScopedGraph(b, "wine/b.md", 2)
	lg, _ := LimitedScopedGraph(b, "wine/b.md", 2, 5)
	if strings.Join(graphPaths(lg), ",") != strings.Join(graphPaths(g), ",") || len(lg.Edges) != len(g.Edges) {
		t.Fatalf("limit 5 changed a 5-node scope: %+v", lg)
	}
	if lg.Truncated == nil || *lg.Truncated || *lg.TotalNodes != 5 {
		t.Fatalf("limit 5: truncated %v total %v, want false and 5", lg.Truncated, lg.TotalNodes)
	}
	one, _ := LimitedScopedGraph(b, "wine/b.md", 2, 1)
	if strings.Join(graphPaths(one), ",") != "wine/b.md" || len(one.Edges) != 0 {
		t.Fatalf("limit 1 = %+v, want b alone", one)
	}
	zero, _ := LimitedScopedGraph(b, "wine/b.md", 2, 0)
	if zero.TotalNodes != nil || zero.TotalEdges != nil || zero.Truncated != nil || len(zero.Nodes) != 5 {
		t.Fatalf("limit 0 = %+v, want the graph as is", zero)
	}
}
