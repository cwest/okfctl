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

package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
)

func writeGraphFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"index.md":  "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](wine/a.md)\n",
		"wine/a.md": "---\ntype: Concept\ntitle: Alpha\n---\n\n# Alpha\n\nSee [Beta](b.md).\n",
		"wine/b.md": "---\ntype: Concept\ntitle: Beta\n---\n\n# Beta\n\nBody.\n",
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	return dir
}

func TestGraphExport_JSONDefault(t *testing.T) {
	dir := writeGraphFixture(t)
	out, err := runOKF(t, "graph", "export", dir)
	if err != nil {
		t.Fatalf("graph export (default json) errored: %v\n%s", err, out)
	}
	var g struct {
		Nodes []map[string]any `json:"nodes"`
		Edges []map[string]any `json:"edges"`
	}
	if err := json.Unmarshal([]byte(out), &g); err != nil {
		t.Fatalf("default output is not valid JSON: %v\n%s", err, out)
	}
	if len(g.Nodes) != 2 {
		t.Fatalf("expected 2 concept nodes, got %d", len(g.Nodes))
	}
	if len(g.Edges) != 1 {
		t.Fatalf("expected 1 edge (A->B), got %d", len(g.Edges))
	}
}

func TestGraphExport_JSONDeterministic(t *testing.T) {
	dir := writeGraphFixture(t)
	out1, _ := runOKF(t, "graph", "export", dir, "--format", "json")
	out2, _ := runOKF(t, "graph", "export", dir, "--format", "json")
	if out1 != out2 {
		t.Fatalf("graph export json not byte-identical across runs")
	}
}

func TestGraphExport_DOT(t *testing.T) {
	dir := writeGraphFixture(t)
	out, err := runOKF(t, "graph", "export", dir, "--format", "dot")
	if err != nil {
		t.Fatalf("graph export dot errored: %v\n%s", err, out)
	}
	if !strings.Contains(out, "digraph") {
		t.Fatalf("dot output missing 'digraph':\n%s", out)
	}
	if !strings.Contains(out, "wine/a.md") || !strings.Contains(out, "wine/b.md") {
		t.Fatalf("dot output missing node ids:\n%s", out)
	}
}

func TestGraphExport_UnknownFormatErrors(t *testing.T) {
	dir := writeGraphFixture(t)
	_, err := runOKF(t, "graph", "export", dir, "--format", "xml")
	if err == nil {
		t.Fatalf("unknown --format should exit non-zero")
	}
}

func TestGraphExport_SVGFormatNamesGraphvizPipe(t *testing.T) {
	dir := writeGraphFixture(t)
	_, err := runOKF(t, "graph", "export", dir, "--format", "svg")
	if err == nil {
		t.Fatalf("--format svg should exit non-zero (no native svg format)")
	}
	msg := err.Error()
	if !strings.Contains(msg, "dot -Tsvg") {
		t.Fatalf("svg error should name the Graphviz pipe (dot -Tsvg), got: %q", msg)
	}
}

// graph export --node scopes the export to that node's neighborhood: the
// JSON is exactly okf.ScopedGraph serialized as graphJSON serializes the
// whole graph.
func TestGraphExport_NodeScopesJSON(t *testing.T) {
	dir := writeLimitFixture(t)
	out, err := runOKF(t, "graph", "export", "--node", "grape/a.md", "--depth", "1", dir)
	if err != nil {
		t.Fatalf("graph export --node: %v\n%s", err, out)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := okf.ScopedGraph(b, "grape/a.md", 1)
	if !ok {
		t.Fatal("ScopedGraph: grape/a.md missing")
	}
	want, err := graphJSON(g)
	if err != nil {
		t.Fatal(err)
	}
	if out != want+"\n" {
		t.Fatalf("scoped export differs\n got: %s\nwant: %s", out, want)
	}
	if !strings.Contains(out, "grape/hub.md") || strings.Contains(out, "grape/b.md") {
		t.Fatalf("depth 1 from a should hold hub but not b:\n%s", out)
	}
}

// The scope applies before the format, so every format shows the same nodes.
func TestGraphExport_NodeScopesDOT(t *testing.T) {
	dir := writeLimitFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "dot", "--node", "grape/a.md", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, `"grape/hub.md"`) || strings.Contains(out, `"grape/b.md"`) || strings.Contains(out, `"other/far.md"`) {
		t.Fatalf("dot export not scoped to a's neighborhood:\n%s", out)
	}
}

func TestGraphExport_UnknownNodeErrors(t *testing.T) {
	dir := writeLimitFixture(t)
	_, err := runOKF(t, "graph", "export", "--node", "grape/nope.md", dir)
	if err == nil || !strings.Contains(err.Error(), "node not found: grape/nope.md") {
		t.Fatalf("err = %v, want node not found", err)
	}
	if code, _ := envelope.CodeOf(err); code != envelope.CodeNodeNotFound {
		t.Fatalf("code = %s, want node_not_found", code)
	}
}

// --depth means nothing without --node; it is refused rather than ignored.
func TestGraphExport_DepthNeedsNode(t *testing.T) {
	dir := writeLimitFixture(t)
	_, err := runOKF(t, "graph", "export", "--depth", "2", dir)
	if err == nil || !strings.Contains(err.Error(), "--node") {
		t.Fatalf("err = %v, want a usage error naming --node", err)
	}
	if code, _ := envelope.CodeOf(err); code != envelope.CodeUsage {
		t.Fatalf("code = %s, want usage", code)
	}
}

// Negative control: without --node the export is the whole graph, unchanged.
func TestGraphExport_NoNodeIsWholeGraph(t *testing.T) {
	dir := writeLimitFixture(t)
	out, err := runOKF(t, "graph", "export", dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := graphJSON(okf.BuildGraph(b))
	if out != want+"\n" {
		t.Fatalf("unscoped export differs from BuildGraph")
	}
}

// graph export --node --limit N keeps at most N nodes, the start first and
// then the nearest, and its JSON says how big the scope was and that it was
// cut. In text-only formats a note on stderr says so instead.
func TestGraphExport_NodeLimitCutsAndReportsTotals(t *testing.T) {
	dir := writeLimitFixture(t)
	out, err := runOKF(t, "graph", "export", "--node", "grape/hub.md", "--limit", "3", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var g okf.Graph
	if err := json.Unmarshal([]byte(out), &g); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(g.Nodes) != 3 || g.TotalNodes == nil || *g.TotalNodes != 5 || g.Truncated == nil || !*g.Truncated {
		t.Fatalf("limit 3 of hub: %d nodes, totals %v/%v/%v; want 3 of 5, truncated", len(g.Nodes), g.TotalNodes, g.TotalEdges, g.Truncated)
	}
	if *g.TotalEdges != 4 || len(g.Edges) != 2 {
		t.Fatalf("edges %d of %d, want 2 of 4", len(g.Edges), *g.TotalEdges)
	}
	stdout, stderr, err := runMachine(t, "graph", "export", "--format", "dot", "--node", "grape/hub.md", "--limit", "3", dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(stdout, "->") != 2 || !strings.Contains(stderr, "showing 3 of 5 nodes") {
		t.Fatalf("dot with limit: stdout\n%s\nstderr %q", stdout, stderr)
	}
}

// --limit bounds a neighborhood, so it needs --node, and it can't be negative.
func TestGraphExport_LimitUsageErrors(t *testing.T) {
	dir := writeLimitFixture(t)
	for _, args := range [][]string{
		{"graph", "export", "--limit", "3", dir},
		{"graph", "export", "--node", "grape/hub.md", "--limit", "-1", dir},
	} {
		_, err := runOKF(t, args...)
		if code, _ := envelope.CodeOf(err); code != envelope.CodeUsage {
			t.Errorf("%v: err %v code %s, want usage", args, err, code)
		}
	}
}

// Negative control: a scope without --limit carries no totals.
func TestGraphExport_NodeWithoutLimitHasNoTotals(t *testing.T) {
	dir := writeLimitFixture(t)
	out, err := runOKF(t, "graph", "export", "--node", "grape/hub.md", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"total_nodes", "total_edges", "truncated"} {
		if strings.Contains(out, k) {
			t.Fatalf("scope without --limit carries %s:\n%s", k, out)
		}
	}
}
