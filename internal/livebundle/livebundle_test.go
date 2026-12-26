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

package livebundle

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/okf"
)

// fakeClock is a settable clock for interval tests.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Unix(1797000000, 0)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func writeFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// Move mtime forward so a same-size rewrite is visible on any clock.
	future := time.Now().Add(time.Duration(len(content)) * time.Second)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
}

func testBundle(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "wine/a.md", "---\ntype: Concept\ntitle: Alpha\n---\n# Alpha\n\nSee [b](b.md).\n")
	writeFile(t, dir, "wine/b.md", "---\ntype: Concept\ntitle: Beta\n---\n# Beta\n")
	return dir
}

// countingCache builds a Cache whose loader counts calls and whose value is
// the title of wine/a.md.
func countingCache(t *testing.T, dir string, clk *fakeClock) (*Cache[string], *atomic.Int64) {
	t.Helper()
	var loads atomic.Int64
	c := New(Config[string]{
		Root:     dir,
		Interval: time.Second,
		Now:      clk.Now,
		Load: func(root string, opts ...okf.LoadOption) (*okf.Bundle, error) {
			loads.Add(1)
			return okf.Load(root, opts...)
		},
		Build: func(b *okf.Bundle) (string, error) {
			n := b.Nodes["wine/a.md"]
			if n == nil {
				return "", nil
			}
			return title(n), nil
		},
	})
	return c, &loads
}

// title is the node's frontmatter title.
func title(n *okf.Node) string {
	s, _ := n.Frontmatter["title"].(string)
	return s
}

func mustGet(t *testing.T, c *Cache[string]) *Snapshot[string] {
	t.Helper()
	s, err := c.Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return s
}

// Negative control: an unchanged bundle is loaded once, however many requests
// arrive and however many intervals pass.
func TestCache_UnchangedBundleLoadsOnce(t *testing.T) {
	clk := newFakeClock()
	c, loads := countingCache(t, testBundle(t), clk)
	first := mustGet(t, c)
	for i := 0; i < 500; i++ {
		if i%10 == 0 {
			clk.Advance(1500 * time.Millisecond) // a fingerprint check is due
		}
		if s := mustGet(t, c); s != first {
			t.Fatalf("request %d: snapshot replaced for an unchanged bundle", i)
		}
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("loads = %d across 500 requests on an unchanged bundle, want 1", got)
	}
}

// Positive control: an edit is picked up at the first request after the
// interval, with one reload, a new fingerprint, and a higher generation.
func TestCache_EditReloadsAfterInterval(t *testing.T) {
	clk := newFakeClock()
	dir := testBundle(t)
	c, loads := countingCache(t, dir, clk)
	before := mustGet(t, c)
	if before.Value != "Alpha" {
		t.Fatalf("value = %q, want Alpha", before.Value)
	}
	writeFile(t, dir, "wine/a.md", "---\ntype: Concept\ntitle: Alpha edited\n---\n# Alpha\n")

	// Within the interval the cache does not even look.
	if s := mustGet(t, c); s != before {
		t.Fatal("snapshot changed before the interval elapsed")
	}
	clk.Advance(time.Second)
	after := mustGet(t, c)
	if after.Value != "Alpha edited" {
		t.Fatalf("value after interval = %q, want the edit", after.Value)
	}
	if after.Fingerprint == before.Fingerprint || after.Generation != before.Generation+1 {
		t.Fatalf("fingerprint %q→%q generation %d→%d; want a new fingerprint and generation+1",
			before.Fingerprint, after.Fingerprint, before.Generation, after.Generation)
	}
	if got := loads.Load(); got != 2 {
		t.Fatalf("loads = %d, want 2 (startup + one reload)", got)
	}
}

// Single flight: many concurrent requests that all find a check due during a
// change cause exactly one reload, and all get the new snapshot.
func TestCache_ConcurrentRequestsDuringChangeReloadOnce(t *testing.T) {
	clk := newFakeClock()
	dir := testBundle(t)
	var loads atomic.Int64
	release := make(chan struct{})
	c := New(Config[string]{
		Root: dir, Interval: time.Second, Now: clk.Now,
		Load: func(root string, opts ...okf.LoadOption) (*okf.Bundle, error) {
			if loads.Add(1) > 1 {
				<-release // hold the reload open while the others pile up
			}
			return okf.Load(root, opts...)
		},
		Build: func(b *okf.Bundle) (string, error) { return title(b.Nodes["wine/a.md"]), nil },
	})
	mustGet(t, c)
	writeFile(t, dir, "wine/a.md", "---\ntype: Concept\ntitle: Concurrent\n---\n# A\n")
	clk.Advance(2 * time.Second)

	const n = 64
	var wg sync.WaitGroup
	results := make([]string, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s, err := c.Get()
			errs[i] = err
			if s != nil {
				results[i] = s.Value
			}
		}(i)
	}
	time.Sleep(50 * time.Millisecond) // let every goroutine reach the cache
	close(release)
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i] != "Concurrent" {
			t.Fatalf("request %d: value %q err %v, want the reloaded value", i, results[i], errs[i])
		}
	}
	if got := loads.Load(); got != 2 {
		t.Fatalf("loads = %d for %d concurrent requests during one change, want 2 (startup + one)", got, n)
	}
}

// A bundle that disappears is an error at the next check, not the old
// snapshot; when it comes back unchanged the old snapshot is reused.
func TestCache_MissingBundleIsAnErrorUntilItReturns(t *testing.T) {
	clk := newFakeClock()
	parent := t.TempDir()
	dir := filepath.Join(parent, "kb")
	writeFile(t, dir, "wine/a.md", "---\ntype: Concept\ntitle: Alpha\n---\n# Alpha\n")
	c, loads := countingCache(t, dir, clk)
	first := mustGet(t, c)

	moved := filepath.Join(parent, "moved")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Second)
	if _, err := c.Get(); err == nil {
		t.Fatal("Get on a missing bundle returned no error")
	}
	// The error is cached for the interval, like a snapshot.
	if _, err := c.Get(); err == nil {
		t.Fatal("second Get within the interval returned no error")
	}
	if err := os.Rename(moved, dir); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Second)
	if s := mustGet(t, c); s != first {
		t.Fatal("bundle restored unchanged, but the snapshot was rebuilt")
	}
	if got := loads.Load(); got != 1 {
		t.Fatalf("loads = %d, want 1", got)
	}
}

// A Build error is reported, and a later fix is picked up.
func TestCache_BuildErrorIsReported(t *testing.T) {
	clk := newFakeClock()
	dir := testBundle(t)
	boom := errors.New("boom")
	fail := true
	c := New(Config[string]{
		Root: dir, Interval: time.Second, Now: clk.Now,
		Build: func(b *okf.Bundle) (string, error) {
			if fail {
				return "", boom
			}
			return "ok", nil
		},
	})
	if _, err := c.Get(); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	fail = false
	writeFile(t, dir, "wine/c.md", "---\ntype: Concept\n---\n# C\n")
	clk.Advance(time.Second)
	if s := mustGet(t, c); s.Value != "ok" {
		t.Fatalf("value = %q after the fix, want ok", s.Value)
	}
}

// The default interval is one second and the default clock is real time.
func TestCache_Defaults(t *testing.T) {
	c := New(Config[string]{Root: testBundle(t), Build: func(*okf.Bundle) (string, error) { return "", nil }})
	if c.cfg.Interval != DefaultInterval || DefaultInterval != time.Second {
		t.Fatalf("interval = %v, want %v", c.cfg.Interval, time.Second)
	}
	mustGet(t, c)
}

// SOURCE_DATE_EPOCH pins the timestamps okfctl writes, not the interval this
// cache measures: with it set, the default clock still advances, so an edit
// is still picked up. A pinned interval clock would never see a second pass
// and would serve the startup snapshot forever.
func TestCache_SourceDateEpochDoesNotFreezeTheInterval(t *testing.T) {
	t.Setenv(clock.EnvVar, "1797000000")
	dir := testBundle(t)
	c := New(Config[string]{
		Root:     dir,
		Interval: 20 * time.Millisecond,
		Build:    func(b *okf.Bundle) (string, error) { return title(b.Nodes["wine/a.md"]), nil },
	})
	mustGet(t, c)
	writeFile(t, dir, "wine/a.md", "---\ntype: Concept\ntitle: Pinned Epoch\n---\n# A\n")
	for i := 0; i < 200; i++ {
		if mustGet(t, c).Value == "Pinned Epoch" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("edit never picked up with SOURCE_DATE_EPOCH set: the interval clock is pinned")
}
