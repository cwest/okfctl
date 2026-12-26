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

package apiserver

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/livebundle"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/internal/search"
)

// testClock is the settable interval clock the live handler checks the
// fingerprint against.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// tick moves the clock one fingerprint interval forward, so the next request
// looks at the disk again.
func (c *testClock) tick() {
	c.mu.Lock()
	c.t = c.t.Add(livebundle.DefaultInterval)
	c.mu.Unlock()
}

// liveHandler is NewHandler with a counting bundle loader and a settable
// interval clock.
func liveHandler(t *testing.T, dir string) (http.Handler, *testClock, *atomic.Int64) {
	t.Helper()
	clk := &testClock{t: time.Unix(1797000000, 0)}
	var loads atomic.Int64
	h := newHandler(loadBundle(t, dir), nil, handlerConfig{
		load: search.Load,
		loadBundle: func(root string, opts ...okf.LoadOption) (*okf.Bundle, error) {
			loads.Add(1)
			return okf.Load(root, opts...)
		},
		now: clk.now,
	})
	return h, clk, &loads
}

func statsOf(t *testing.T, h http.Handler) statsResponse {
	t.Helper()
	code, body := get(t, h, "/api/v1/stats")
	if code != http.StatusOK {
		t.Fatalf("GET /api/v1/stats = %d: %s", code, body)
	}
	var s statsResponse
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatalf("stats not JSON: %v\n%s", err, body)
	}
	return s
}

func graphOf(t *testing.T, h http.Handler) graphResponse {
	t.Helper()
	code, body := get(t, h, "/api/v1/graph")
	if code != http.StatusOK {
		t.Fatalf("GET /api/v1/graph = %d: %s", code, body)
	}
	var g graphResponse
	if err := json.Unmarshal([]byte(body), &g); err != nil {
		t.Fatalf("graph not JSON: %v", err)
	}
	return g
}

// touch rewrites rel and moves its mtime forward, so the fingerprint sees a
// same-size edit on any filesystem clock.
func touch(t *testing.T, dir, rel, content string) {
	t.Helper()
	writeFiles(t, dir, map[string]string{rel: content})
	p := filepath.Join(dir, filepath.FromSlash(rel))
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
}

// Negative control: an unchanged bundle is loaded once across many /stats and
// /graph requests and many fingerprint intervals, so /stats no longer pays a
// full okf.Load per call.
func TestLive_UnchangedBundleLoadsOnce(t *testing.T) {
	dir := writeBundle(t)
	buildIndexes(t, dir)
	h, clk, loads := liveHandler(t, dir)
	for i := 0; i < 300; i++ {
		if i%7 == 0 {
			clk.tick()
		}
		target := "/api/v1/stats"
		if i%2 == 1 {
			target = "/api/v1/graph"
		}
		if code, body := get(t, h, target); code != http.StatusOK {
			t.Fatalf("request %d %s = %d: %s", i, target, code, body)
		}
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("bundle loads = %d across 300 requests on an unchanged bundle, want 1", got)
	}
}

// Issue #360 through the cache: an index.md edited out of sync flips
// index_current to false within one interval, with the drift `okfctl index
// check` reports (OKF §8), and the next rebuild flips it back.
func TestLive_IndexEditedOutOfSyncFlipsWithinOneInterval(t *testing.T) {
	dir := writeBundle(t)
	buildIndexes(t, dir)
	h, clk, loads := liveHandler(t, dir)
	if s := statsOf(t, h); !s.IndexCurrent {
		t.Fatalf("index_current = false at start (drift %q)", s.IndexDrift)
	}

	// Edit the generated index by hand, keeping its generated marker, so it
	// no longer matches what `okfctl index build` writes.
	idx, err := os.ReadFile(filepath.Join(dir, "wine", "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	touch(t, dir, "wine/index.md", string(idx)+"\n- [Stray](stray.md)\n")
	ok, report := okf.IndexInSync(loadBundle(t, dir))
	if ok {
		t.Fatal("fixture: index check passes after editing wine/index.md")
	}
	clk.tick()
	stale := statsOf(t, h)
	if stale.IndexCurrent || stale.IndexHealthy || stale.IndexDrift != report {
		t.Fatalf("after one interval: index_current=%v index_healthy=%v drift=%q; index check reports %q",
			stale.IndexCurrent, stale.IndexHealthy, stale.IndexDrift, report)
	}

	buildIndexes(t, dir)
	clk.tick()
	if s := statsOf(t, h); !s.IndexCurrent || s.IndexDrift != "" {
		t.Fatalf("after rebuild: index_current=%v drift=%q", s.IndexCurrent, s.IndexDrift)
	}
	if got := loads.Load(); got != 3 {
		t.Fatalf("loads = %d, want 3 (start, the edit, the rebuild)", got)
	}
}

// /stats and /graph describe one load: after a node is added, both report it
// at the same request, and the counts agree.
func TestLive_StatsAndGraphShareOneSnapshot(t *testing.T) {
	dir := writeBundle(t)
	h, clk, _ := liveHandler(t, dir)
	before := statsOf(t, h)
	if g := graphOf(t, h); len(g.Nodes) != before.NodeCount {
		t.Fatalf("graph nodes %d, stats node_count %d", len(g.Nodes), before.NodeCount)
	}
	writeFiles(t, dir, map[string]string{"wine/c.md": "---\ntype: Concept\ntitle: Gamma\n---\n\n# Gamma\n\nSee [Alpha](a.md).\n"})
	clk.tick()
	g := graphOf(t, h)
	s := statsOf(t, h)
	if s.NodeCount != before.NodeCount+1 || len(g.Nodes) != s.NodeCount || len(g.Edges) != s.EdgeCount {
		t.Fatalf("after add: stats nodes=%d edges=%d, graph nodes=%d edges=%d (before %d nodes)",
			s.NodeCount, s.EdgeCount, len(g.Nodes), len(g.Edges), before.NodeCount)
	}
}

// Single flight: concurrent /stats and /graph requests during a change cause
// exactly one reload.
func TestLive_ConcurrentRequestsDuringChangeReloadOnce(t *testing.T) {
	dir := writeBundle(t)
	h, clk, loads := liveHandler(t, dir)
	get(t, h, "/api/v1/stats")
	writeFiles(t, dir, map[string]string{"wine/c.md": "---\ntype: Concept\ntitle: Gamma\n---\n\n# Gamma\n"})
	clk.tick()
	var wg sync.WaitGroup
	codes := make([]int, 48)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			target := "/api/v1/stats"
			if i%2 == 1 {
				target = "/api/v1/graph"
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
			codes[i] = rec.Code
		}(i)
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("request %d = %d", i, c)
		}
	}
	if got := loads.Load(); got != 2 {
		t.Fatalf("loads = %d for 48 concurrent requests during one change, want 2", got)
	}
}

// Both routes send a strong ETag, answer a matching If-None-Match with 304,
// and gzip for a client that accepts it, through internal/httpcache.
func TestLive_GzipETagAnd304(t *testing.T) {
	t.Setenv(clock.EnvVar, "1797000000") // pin generated_at so /stats has a stable tag
	dir := writeBundle(t)
	h, _, _ := liveHandler(t, dir)
	for _, target := range []string{"/api/v1/stats", "/api/v1/graph"} {
		t.Run(target, func(t *testing.T) {
			_, identity := get(t, h, target)

			req := httptest.NewRequest(http.MethodGet, target, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			tag := rec.Header().Get("ETag")
			if rec.Code != http.StatusOK || tag == "" || rec.Header().Get("Vary") != "Accept-Encoding" {
				t.Fatalf("code %d ETag %q Vary %q", rec.Code, tag, rec.Header().Get("Vary"))
			}
			if rec.Header().Get("Content-Encoding") == "gzip" {
				zr, err := gzip.NewReader(rec.Body)
				if err != nil {
					t.Fatal(err)
				}
				plain, err := io.ReadAll(zr)
				if err != nil {
					t.Fatal(err)
				}
				if string(plain) != identity {
					t.Fatal("gzip body does not decode to the identity body")
				}
			} else if target == "/api/v1/graph" {
				t.Fatal("graph was not gzipped for a client that accepts gzip")
			}

			req = httptest.NewRequest(http.MethodGet, target, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			req.Header.Set("If-None-Match", tag)
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
				t.Fatalf("revalidation = %d with %d body bytes, want 304 and none", rec.Code, rec.Body.Len())
			}
		})
	}
}

// The graph ETag rolls when the bundle changes, so a client holding the old
// tag gets the new body.
func TestLive_GraphETagRollsOnChange(t *testing.T) {
	dir := writeBundle(t)
	h, clk, _ := liveHandler(t, dir)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/graph", nil))
	old := rec.Header().Get("ETag")
	writeFiles(t, dir, map[string]string{"wine/c.md": "---\ntype: Concept\ntitle: Gamma\n---\n\n# Gamma\n"})
	clk.tick()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/graph", nil)
	req.Header.Set("If-None-Match", old)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == old {
		t.Fatalf("after a change: code %d ETag %q (old %q), want 200 and a new tag", rec.Code, rec.Header().Get("ETag"), old)
	}
}

// semantic_index_present is a stat of .okfctl/index.db, a dot-path outside the
// bundle and so outside the fingerprint; it is still read per request, so it
// flips on a long-running server with no reload.
func TestLive_SemanticIndexPresenceFlipsWithoutReload(t *testing.T) {
	dir := writeBundle(t)
	h, _, loads := liveHandler(t, dir)
	if statsOf(t, h).SemanticIndexPresent {
		t.Fatal("semantic_index_present = true with no index")
	}
	writeFiles(t, dir, map[string]string{".okfctl/index.db": "x"})
	if !statsOf(t, h).SemanticIndexPresent {
		t.Fatal("semantic_index_present = false after index.db appeared")
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("loads = %d, want 1: index.db is not a bundle file", got)
	}
}

// For an unchanged bundle the cached route writes exactly what StatsJSON
// computes from a fresh load, every time (ADR 0009 parity through the cache).
func TestLive_StatsEqualsStatsJSONOfAFreshLoad(t *testing.T) {
	t.Setenv(clock.EnvVar, "1797000000")
	dir := writeBundle(t)
	buildIndexes(t, dir)
	h, clk, _ := liveHandler(t, dir)
	for i := 0; i < 3; i++ {
		clk.tick()
		_, body := get(t, h, "/api/v1/stats")
		want, err := StatsJSON(loadBundle(t, dir))
		if err != nil {
			t.Fatal(err)
		}
		if body != string(want) {
			t.Fatalf("round %d: route body differs from StatsJSON\n got: %s\nwant: %s", i, body, want)
		}
	}
}
