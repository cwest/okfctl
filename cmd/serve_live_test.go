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
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/livebundle"
	"github.com/cwest/okfctl/internal/okf"
)

// serveClock is a settable interval clock for the live serve handler.
type serveClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *serveClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *serveClock) tick() {
	c.mu.Lock()
	c.t = c.t.Add(livebundle.DefaultInterval)
	c.mu.Unlock()
}

// liveServe builds the live serve handler with a counting loader and, when
// clk is non-nil, a settable clock (nil runs on real time).
func liveServe(t *testing.T, dir string, clk *serveClock) (http.Handler, *atomic.Int64) {
	t.Helper()
	var loads atomic.Int64
	cfg := serveConfig{load: func(root string, opts ...okf.LoadOption) (*okf.Bundle, error) {
		loads.Add(1)
		return okf.Load(root, opts...)
	}}
	if clk != nil {
		cfg.now = clk.now
	}
	h, err := newLiveServeHandler(dir, cfg)
	if err != nil {
		t.Fatalf("newLiveServeHandler: %v", err)
	}
	return h, &loads
}

// liveFixture is a two-node bundle whose a.md title the tests edit.
func liveFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeServeFile(t, dir, "wine/a.md", "---\ntype: Concept\ntitle: Alpha\n---\n# Alpha\n\nSee [Beta](b.md).\n")
	writeServeFile(t, dir, "wine/b.md", "---\ntype: Concept\ntitle: Beta\n---\n# Beta\n")
	return dir
}

func writeServeFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// editNode rewrites rel and pushes its mtime forward, so the edit is visible
// to the fingerprint even when the size is unchanged.
func editNode(t *testing.T, dir, rel, content string) {
	t.Helper()
	writeServeFile(t, dir, rel, content)
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(rel)), future, future); err != nil {
		t.Fatal(err)
	}
}

func versionOf(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := serveGet(t, h, "/api/version", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/version = %d: %s", rec.Code, rec.Body.String())
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.Version == "" {
		t.Fatalf("/api/version body %q: %v", rec.Body.String(), err)
	}
	return v.Version
}

// Positive control: an edit shows up on every data route at the first request
// after one interval, the version moves, and no restart is involved.
func TestLiveServe_EditIsServedAfterOneInterval(t *testing.T) {
	dir := liveFixture(t)
	clk := &serveClock{t: time.Unix(1797000000, 0)}
	h, loads := liveServe(t, dir, clk)
	v0 := versionOf(t, h)
	if !strings.Contains(serveGet(t, h, "/graph.json", nil).Body.String(), `"Alpha"`) {
		t.Fatal("graph.json missing the starting title")
	}
	editNode(t, dir, "wine/a.md", "---\ntype: Concept\ntitle: Alpha Edited\n---\n# Alpha\n\nSee [Beta](b.md).\n")
	clk.tick()
	for _, target := range []string{"/graph.json", "/api/graph", "/api/node?path=wine/a.md", "/api/search?q=edited"} {
		if body := serveGet(t, h, target, nil).Body.String(); !strings.Contains(body, "Alpha Edited") {
			t.Errorf("%s after the edit: %s", target, body)
		}
	}
	if v1 := versionOf(t, h); v1 == v0 {
		t.Errorf("version did not move after an edit: %q", v1)
	}
	if got := loads.Load(); got != 2 {
		t.Errorf("loads = %d, want 2 (startup + one reload)", got)
	}
}

// Negative control: an unchanged bundle is loaded once (at startup) across
// many requests to every route and many fingerprint intervals.
func TestLiveServe_UnchangedBundleNeverReloads(t *testing.T) {
	dir := liveFixture(t)
	clk := &serveClock{t: time.Unix(1797000000, 0)}
	h, loads := liveServe(t, dir, clk)
	v0 := versionOf(t, h)
	targets := []string{"/", "/graph.json", "/api/graph", "/api/node?path=wine/a.md", "/api/search?q=alpha", "/api/version"}
	for i := 0; i < 400; i++ {
		if i%9 == 0 {
			clk.tick()
		}
		if rec := serveGet(t, h, targets[i%len(targets)], nil); rec.Code != http.StatusOK {
			t.Fatalf("request %d %s = %d", i, targets[i%len(targets)], rec.Code)
		}
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("loads = %d across 400 requests on an unchanged bundle, want 1", got)
	}
	if v := versionOf(t, h); v != v0 {
		t.Fatalf("version moved on an unchanged bundle: %q -> %q", v0, v)
	}
}

// /api/version is tiny and revalidates with a 304, so the page's poll costs
// no body while nothing has changed.
func TestLiveServe_VersionRevalidates(t *testing.T) {
	h, _ := liveServe(t, liveFixture(t), &serveClock{t: time.Unix(1797000000, 0)})
	rec := serveGet(t, h, "/api/version", nil)
	tag := rec.Header().Get("ETag")
	if tag == "" || rec.Header().Get("Cache-Control") != "no-cache" || rec.Body.Len() > 128 {
		t.Fatalf("ETag %q Cache-Control %q body %d bytes", tag, rec.Header().Get("Cache-Control"), rec.Body.Len())
	}
	if rec := serveGet(t, h, "/api/version", map[string]string{"If-None-Match": tag}); rec.Code != http.StatusNotModified {
		t.Fatalf("revalidation = %d, want 304", rec.Code)
	}
}

// Single flight: concurrent requests across routes during one change cause
// exactly one reload.
func TestLiveServe_ConcurrentRequestsDuringChangeReloadOnce(t *testing.T) {
	dir := liveFixture(t)
	clk := &serveClock{t: time.Unix(1797000000, 0)}
	h, loads := liveServe(t, dir, clk)
	editNode(t, dir, "wine/b.md", "---\ntype: Concept\ntitle: Beta Edited\n---\n# Beta\n")
	clk.tick()
	targets := []string{"/graph.json", "/api/graph", "/api/node?path=wine/b.md", "/api/version"}
	var wg sync.WaitGroup
	codes := make([]int, 64)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = serveGet(t, h, targets[i%len(targets)], nil).Code
		}(i)
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("request %d = %d", i, c)
		}
	}
	if got := loads.Load(); got != 2 {
		t.Fatalf("loads = %d for 64 concurrent requests during one change, want 2", got)
	}
}

// On real time, with the production interval: an edit is on the data route
// within two seconds.
func TestLiveServe_EditVisibleWithinTwoSecondsRealTime(t *testing.T) {
	dir := liveFixture(t)
	h, _ := liveServe(t, dir, nil)
	serveGet(t, h, "/api/graph", nil)
	editNode(t, dir, "wine/a.md", "---\ntype: Concept\ntitle: Alpha Live\n---\n# Alpha\n")
	start := time.Now()
	for time.Since(start) < 2*time.Second {
		if strings.Contains(serveGet(t, h, "/api/graph", nil).Body.String(), "Alpha Live") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("edit not served within 2 s")
}

// A bundle that cannot be loaded at startup refuses to start, as before.
func TestLiveServe_MissingBundleFailsAtStartup(t *testing.T) {
	if _, err := newLiveServeHandler(filepath.Join(t.TempDir(), "missing"), serveConfig{}); err == nil {
		t.Fatal("newLiveServeHandler on a missing bundle returned no error")
	}
}

// For an unchanged bundle the live handler serves the same bytes as the
// one-shot handler on every route, so live reload changes nothing a client
// sees until the bundle changes.
func TestLiveServe_SameBytesAsSnapshotHandler(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	static := newServeHandler(b)
	live, _ := liveServe(t, dir, &serveClock{t: time.Unix(1797000000, 0)})
	for _, target := range []string{"/", "/graph.json", "/api/graph", "/api/search?q=a", "/nope"} {
		for _, enc := range []string{"", "gzip"} {
			hdr := map[string]string{"Accept-Encoding": enc}
			a, l := serveGet(t, static, target, hdr), serveGet(t, live, target, hdr)
			if a.Code != l.Code || a.Body.String() != l.Body.String() || a.Header().Get("ETag") != l.Header().Get("ETag") {
				t.Errorf("%s (%q): static %d %s, live %d %s", target, enc, a.Code, a.Header().Get("ETag"), l.Code, l.Header().Get("ETag"))
			}
		}
	}
}

// The real corpus: copy it, serve the copy, edit one node, and the data route
// reflects the edit within two seconds. Set OKFCTL_SCHEMA_CORPUS to a bundle.
func TestLiveServe_RealCorpusEdit(t *testing.T) {
	src := os.Getenv("OKFCTL_SCHEMA_CORPUS")
	if src == "" {
		t.Skip("set OKFCTL_SCHEMA_CORPUS to a bundle directory")
	}
	dir := filepath.Join(t.TempDir(), "kb")
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var target string
	for p := range b.Nodes {
		if target == "" || p < target {
			target = p
		}
	}
	h, loads := liveServe(t, dir, nil)
	serveGet(t, h, "/api/graph", nil)
	p := filepath.Join(dir, filepath.FromSlash(target))
	src0, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	const marker = "okfctl live reload marker"
	if err := os.WriteFile(p, append(src0, []byte("\n"+marker+"\n")...), fs.FileMode(0o644)); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for time.Since(start) < 2*time.Second {
		if strings.Contains(serveGet(t, h, "/api/node?path="+target, nil).Body.String(), marker) {
			t.Logf("%d nodes; edit to %s served after %v with %d loads", len(b.Nodes), target, time.Since(start).Round(time.Millisecond), loads.Load())
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("edit to %s not served within 2 s", target)
}
