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
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The serve page's force layout lives between these markers in
// assets/index.html so it can run outside a browser. The page has no build
// step (ADR 0006), so the test runs the embedded source as-is under node.
const (
	layoutBegin = "// layout:begin"
	layoutEnd   = "// layout:end"
)

// layoutSource returns the marked layout block from the embedded page.
func layoutSource(t *testing.T) string {
	t.Helper()
	page := string(indexHTML)
	i := strings.Index(page, layoutBegin)
	j := strings.Index(page, layoutEnd)
	if i < 0 || j < i {
		t.Fatalf("assets/index.html has no %q ... %q block holding createLayout", layoutBegin, layoutEnd)
	}
	return page[i:j]
}

// nodeBin finds node. Local runs without it skip, but CI must never skip
// quietly, so under CI a missing node fails the test.
func nodeBin(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("node not found on PATH; the layout test needs it in CI: %v", err)
		}
		t.Skip("node not on PATH; skipping the layout run")
	}
	return p
}

// layoutReport is what the harness prints after running a layout to rest.
type layoutReport struct {
	Nodes        int     `json:"nodes"`
	Edges        int     `json:"edges"`
	Steps        int     `json:"steps"`
	Rested       bool    `json:"rested"`
	NonFinite    int     `json:"nonFinite"`
	MaxSpeed     float64 `json:"maxSpeed"`
	OnCanvas     int     `json:"onCanvas"`
	MovedAtRest  bool    `json:"movedAtRest"`
	Spread       float64 `json:"spread"`
	VisibleCount int     `json:"visibleCount"`
}

// The harness feeds a graph to createLayout, steps it to rest (or the step
// budget), and checks every coordinate on every step. "On canvas" means the
// fitted screen position lies inside the canvas the page would draw on.
const layoutHarness = `
const spec = JSON.parse(require('fs').readFileSync(process.argv[2], 'utf8'));
spec.nodes = spec.nodes || []; spec.edges = spec.edges || [];
const W = spec.width, H = spec.height, BUDGET = spec.budget;
const hidden = new Set(spec.hidden || []);
const L = createLayout(spec.nodes, spec.edges, { visible: n => !hidden.has(n.path) });
let steps = 0, nonFinite = 0, maxSpeed = 0, rested = false;
for (; steps < BUDGET; steps++) {
  const before = L.sim.map(s => [s.x, s.y]);
  const running = L.step();
  L.sim.forEach((s, i) => {
    if (!Number.isFinite(s.x) || !Number.isFinite(s.y)) nonFinite++;
    const d = Math.hypot(s.x - before[i][0], s.y - before[i][1]);
    if (d > maxSpeed || !Number.isFinite(d)) maxSpeed = Number.isFinite(d) ? d : Infinity;
  });
  if (!running) { rested = true; steps++; break; }
}
// Once at rest, further steps must not move anything.
const snap = L.sim.map(s => [s.x, s.y]);
for (let i = 0; i < 5; i++) L.step();
const movedAtRest = L.sim.some((s, i) => s.x !== snap[i][0] || s.y !== snap[i][1]);
const vis = L.sim.filter(s => !hidden.has(s.node.path));
const v = L.fit(W, H);
let onCanvas = 0;
for (const s of vis) {
  const sx = s.x * v.k + v.tx, sy = s.y * v.k + v.ty;
  if (Number.isFinite(sx) && Number.isFinite(sy) && sx >= 0 && sx <= W && sy >= 0 && sy <= H) onCanvas++;
}
let x0 = Infinity, x1 = -Infinity;
for (const s of vis) { x0 = Math.min(x0, s.x); x1 = Math.max(x1, s.x); }
console.log(JSON.stringify({
  nodes: spec.nodes.length, edges: spec.edges.length, steps, rested, nonFinite,
  maxSpeed: Number.isFinite(maxSpeed) ? maxSpeed : 1e308, onCanvas, movedAtRest,
  spread: vis.length ? x1 - x0 : 0, visibleCount: vis.length,
}));
`

type layoutGraph struct {
	Nodes  []map[string]string `json:"nodes"`
	Edges  []map[string]string `json:"edges"`
	Width  int                 `json:"width"`
	Height int                 `json:"height"`
	Budget int                 `json:"budget"`
	Hidden []string            `json:"hidden,omitempty"`
}

func runLayout(t *testing.T, g layoutGraph) layoutReport {
	t.Helper()
	node := nodeBin(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "layout.js")
	if err := os.WriteFile(script, []byte(layoutSource(t)+"\n"+layoutHarness), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(dir, "graph.json")
	if err := os.WriteFile(specPath, spec, 0o600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	cmd := exec.Command(node, script, specPath)
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node harness: %v\n%s", err, stderr.String())
	}
	var r layoutReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("harness output %q: %v", out.String(), err)
	}
	t.Logf("layout: %+v", r)
	return r
}

// hubGraph builds a graph shaped like a real knowledge base that broke the
// page: 590 nodes, one hub with ~1,000 links (links both ways, as a "watch"
// page and its subjects do), a few 50-100 degree hubs, a sparse remainder,
// and some orphans. A fixed LCG keeps it the same on every run.
func hubGraph() layoutGraph {
	const n = 590
	g := layoutGraph{Width: 756, Height: 425, Budget: 1000}
	path := func(i int) string { return "n" + itoa(i) + ".md" }
	for i := 0; i < n; i++ {
		g.Nodes = append(g.Nodes, map[string]string{"path": path(i), "title": "Node " + itoa(i)})
	}
	edge := func(a, b int) { g.Edges = append(g.Edges, map[string]string{"from": path(a), "to": path(b)}) }
	seed := uint32(12345)
	rnd := func(m int) int { seed = seed*1664525 + 1013904223; return int(seed>>8) % m }
	// The big hub: links to and from 500 nodes, 1,000 edges.
	for i := 1; i <= 500; i++ {
		edge(0, i)
		edge(i, 0)
	}
	// Four mid hubs of degree 50-100.
	for h, deg := range []int{100, 80, 60, 50} {
		hub := 1 + h
		for k := 0; k < deg; k++ {
			edge(hub, 5+rnd(n-5))
		}
	}
	// A sparse remainder; the last 40 nodes stay orphans.
	for k := 0; k < 300; k++ {
		edge(5+rnd(n-45), 5+rnd(n-45))
	}
	return g
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// assertStable is the contract a layout must meet on any graph: finite
// coordinates on every step, a bounded per-step move, a rest reached inside
// the budget with nothing moving after it, and every visible node inside the
// canvas once fitted.
func assertStable(t *testing.T, r layoutReport, maxSteps int) {
	t.Helper()
	if r.NonFinite != 0 {
		t.Errorf("%d non-finite coordinates seen during the run", r.NonFinite)
	}
	if r.MaxSpeed > 100 {
		t.Errorf("a node moved %.3g px in one step; the layout is diverging (cap is 100)", r.MaxSpeed)
	}
	if !r.Rested || r.Steps > maxSteps {
		t.Errorf("layout did not come to rest within %d steps (rested=%v steps=%d)", maxSteps, r.Rested, r.Steps)
	}
	if r.MovedAtRest {
		t.Errorf("nodes still move after the layout reports rest")
	}
	if r.OnCanvas != r.VisibleCount {
		t.Errorf("%d of %d visible nodes are on the canvas after fitting", r.OnCanvas, r.VisibleCount)
	}
}

func TestServeLayout_HubGraphStaysFiniteOnCanvasAndRests(t *testing.T) {
	r := runLayout(t, hubGraph())
	assertStable(t, r, 500)
	// Fitting must not hide a collapse: the nodes have to spread out.
	if r.Spread < 50 {
		t.Errorf("layout collapsed: horizontal spread %.3g layout units", r.Spread)
	}
}

func TestServeLayout_HubGraphWithFilterRests(t *testing.T) {
	g := hubGraph()
	// Hide the big hub and every other node, as a type filter might.
	for i := 0; i < len(g.Nodes); i += 2 {
		g.Hidden = append(g.Hidden, g.Nodes[i]["path"])
	}
	r := runLayout(t, g)
	assertStable(t, r, 500)
}

func TestServeLayout_TinyGraphsAreSafe(t *testing.T) {
	for name, g := range map[string]layoutGraph{
		"empty":      {},
		"one node":   {Nodes: []map[string]string{{"path": "a.md"}}},
		"two linked": {Nodes: []map[string]string{{"path": "a.md"}, {"path": "b.md"}}, Edges: []map[string]string{{"from": "a.md", "to": "b.md"}}},
		"dangling":   {Nodes: []map[string]string{{"path": "a.md"}}, Edges: []map[string]string{{"from": "a.md", "to": "gone.md"}, {"from": "a.md", "to": "a.md"}}},
	} {
		t.Run(name, func(t *testing.T) {
			g.Width, g.Height, g.Budget = 756, 425, 1000
			assertStable(t, runLayout(t, g), 500)
		})
	}
}
