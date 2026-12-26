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
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/okf"
)

// writeSyntheticBundle writes a bundle of n concepts in 12 top-level folders
// with about linksPer links each, for the scale harness. Link targets are
// skewed: a quarter of all links go to one hub, and a further share to a few
// dozen secondary hubs, with repeated links to the same target as real notes
// have. The seed is fixed, so the same arguments write the same bundle.
func writeSyntheticBundle(tb testing.TB, dir string, n, linksPer int) {
	tb.Helper()
	r := rand.New(rand.NewPCG(1, 2))
	hoods := []string{"concepts", "people", "tools", "papers", "projects", "wine", "grapes", "regions",
		"methods", "playbooks", "notes", "glossary"}
	types := []string{"Concept", "Person", "Tool", "Paper", "Project", "Playbook", "Glossary"}
	paths := make([]string, n)
	for i := range n {
		paths[i] = fmt.Sprintf("%s/node-%05d.md", hoods[i%len(hoods)], i)
	}
	words := strings.Fields("knowledge format bundle graph link source verify concept tannin acidity " +
		"search index status draft stable review curator schema export render page node edge")
	var index strings.Builder
	index.WriteString("# Synthetic\n\n")
	for i, p := range paths {
		var body strings.Builder
		fmt.Fprintf(&body, "---\ntype: %s\ntitle: Node %05d %s\ntags: [%s, %s]\n",
			types[i%len(types)], i, words[i%len(words)], words[(i+3)%len(words)], hoods[i%len(hoods)])
		if i%5 == 0 {
			body.WriteString("sources:\n  - resource: https://example.com/src\n    title: Example\n")
		}
		fmt.Fprintf(&body, "---\n\n# Node %05d\n\n", i)
		k := linksPer/2 + r.IntN(linksPer+1)
		for j := range k {
			var t int
			switch x := r.Float64(); {
			case x < 0.25:
				t = 0 // the hub
			case x < 0.45:
				t = 1 + r.IntN(40) // secondary hubs
			default:
				t = r.IntN(n)
			}
			fmt.Fprintf(&body, "%s %s [%s](/%s). ", words[r.IntN(len(words))], words[r.IntN(len(words))],
				words[j%len(words)], paths[t])
			if j%8 == 7 {
				body.WriteString("\n\n")
			}
		}
		body.WriteString("\n\n```go\nfmt.Println(\"<script>\")\n```\n")
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body.String()), 0o644); err != nil {
			tb.Fatal(err)
		}
		if i%3 == 0 {
			fmt.Fprintf(&index, "- [Node %05d](%s)\n", i, p)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "index.md"), []byte(index.String()), 0o644); err != nil {
		tb.Fatal(err)
	}
}

type scaleFixture struct {
	b *okf.Bundle
	g okf.Graph
	h *Handler
}

func loadScale(tb testing.TB, dir string) scaleFixture {
	tb.Helper()
	b, err := okf.Load(dir)
	if err != nil {
		tb.Fatal(err)
	}
	g := okf.BuildGraph(b)
	gj, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		tb.Fatal(err)
	}
	h, err := NewHandler(b, g, Pages{Index: []byte(strings.Repeat("<p>page</p>\n", 900)), GraphJSON: append(gj, '\n')})
	if err != nil {
		tb.Fatal(err)
	}
	return scaleFixture{b: b, g: g, h: h}
}

// scaleDir is the bundle the scale harness reads: OKFCTL_SCALE_BUNDLE when
// set (point it at a real corpus), otherwise a synthetic ~6,000-node,
// ~120,000-edge bundle written to a temp dir.
func scaleDir(tb testing.TB) string {
	if d := os.Getenv("OKFCTL_SCALE_BUNDLE"); d != "" {
		return d
	}
	dir := tb.TempDir()
	writeSyntheticBundle(tb, dir, 6000, 20)
	return dir
}

// TestWriteScaleBundle writes the synthetic scale bundle to
// OKFCTL_SCALE_WRITE, so okfctl serve can be pointed at it to measure the
// explorer page at that size. It runs only when that variable is set.
func TestWriteScaleBundle(t *testing.T) {
	dir := os.Getenv("OKFCTL_SCALE_WRITE")
	if dir == "" {
		t.Skip("set OKFCTL_SCALE_WRITE=<empty dir> to write the 6,000-node synthetic bundle")
	}
	writeSyntheticBundle(t, dir, 6000, 20)
}

func timeRoute(h http.Handler, target string, gz bool, runs int) time.Duration {
	start := time.Now()
	for range runs {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if gz {
			req.Header.Set("Accept-Encoding", "gzip")
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	return time.Since(start) / time.Duration(runs)
}

// TestScaleReport prints the numbers the PR pins: cold load, per-route
// latency, and payload bytes raw and gzip. It runs only with OKFCTL_SCALE=1,
// since writing 6,000 files is slow for the default suite.
func TestScaleReport(t *testing.T) {
	if os.Getenv("OKFCTL_SCALE") == "" {
		t.Skip("set OKFCTL_SCALE=1 (and optionally OKFCTL_SCALE_BUNDLE) for the scale report")
	}
	dir := scaleDir(t)
	start := time.Now()
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	loaded := time.Since(start)
	f := loadScale(t, dir)
	cold := time.Since(start)
	graphRaw, graphGz, compactRaw, compactGz := f.h.Sizes()
	hub, hubDeg := "", 0
	c := Compact(f.g)
	for i, d := range c.Degree {
		if d > hubDeg {
			hub, hubDeg = c.Paths[i], d
		}
	}
	t.Logf("nodes=%d edges=%d distinct_pairs=%d max_distinct_degree=%d (%s)", len(f.g.Nodes), len(f.g.Edges), len(c.Count), hubDeg, hub)
	t.Logf("cold: okf.Load %v; Load+BuildGraph+marshal+gzip all routes %v", loaded.Round(time.Millisecond), cold.Round(time.Millisecond))
	t.Logf("/graph.json raw=%d gzip=%d; /api/graph raw=%d gzip=%d (%.1f%% of /graph.json raw)",
		graphRaw, graphGz, compactRaw, compactGz, 100*float64(compactRaw)/float64(graphRaw))
	_ = b
	first := time.Now()
	serve := func(target string) {
		f.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
	}
	serve("/api/node?path=" + url.QueryEscape(hub))
	t.Logf("/api/node first request (render+marshal+gzip) for the hub: %v", time.Since(first).Round(time.Microsecond))
	for _, rt := range []string{"/", "/graph.json", "/api/graph", "/api/node?path=" + url.QueryEscape(hub),
		"/api/search?field=title&q=node%2000", "/api/search?q=" + url.QueryEscape(c.Paths[1][:8]), "/api/search?q=tannin"} {
		t.Logf("%-50s identity %-10v gzip %v", rt, timeRoute(f.h, rt, false, 30).Round(time.Microsecond), timeRoute(f.h, rt, true, 30).Round(time.Microsecond))
	}
	req := httptest.NewRequest(http.MethodGet, "/api/graph", nil)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	etag := rec.Header().Get("ETag")
	start = time.Now()
	for range 1000 {
		r := httptest.NewRequest(http.MethodGet, "/api/graph", nil)
		r.Header.Set("If-None-Match", etag)
		f.h.ServeHTTP(httptest.NewRecorder(), r)
	}
	t.Logf("/api/graph 304 revalidation: %v", (time.Since(start) / 1000).Round(time.Microsecond))
}

func BenchmarkServe(b *testing.B) {
	dir := scaleDir(b)
	b.Run("ColdLoad", func(b *testing.B) {
		for b.Loop() {
			loadScale(b, dir)
		}
	})
	f := loadScale(b, dir)
	c := Compact(f.g)
	hub := c.Paths[0]
	for i, d := range c.Degree {
		if d > c.Degree[0] {
			hub = c.Paths[i]
		}
	}
	for name, target := range map[string]string{
		"GraphJSON":   "/graph.json",
		"APIGraph":    "/api/graph",
		"APINodeHub":  "/api/node?path=" + url.QueryEscape(hub),
		"SearchTitle": "/api/search?field=title&q=node%2000",
		"SearchAny":   "/api/search?q=tannin",
	} {
		b.Run(name+"Gzip", func(b *testing.B) {
			for b.Loop() {
				req := httptest.NewRequest(http.MethodGet, target, nil)
				req.Header.Set("Accept-Encoding", "gzip")
				f.h.ServeHTTP(httptest.NewRecorder(), req)
			}
		})
	}
}

// The generator writes the scale it claims: about 6,000 nodes and 120,000
// edges with one hub far above the rest. Run on a small instance so the
// default suite stays fast.
func TestSyntheticBundle_Shape(t *testing.T) {
	dir := t.TempDir()
	writeSyntheticBundle(t, dir, 300, 20)
	f := loadScale(t, dir)
	if len(f.g.Nodes) != 300 {
		t.Fatalf("nodes = %d", len(f.g.Nodes))
	}
	if e := len(f.g.Edges); e < 300*15 || e > 300*25 {
		t.Fatalf("edges = %d, want about %d", e, 300*20)
	}
	c := Compact(f.g)
	if c.Degree[0] < 3*c.Degree[len(c.Degree)-1] {
		t.Errorf("hub degree %d is not skewed above a leaf's %d", c.Degree[0], c.Degree[len(c.Degree)-1])
	}
}
