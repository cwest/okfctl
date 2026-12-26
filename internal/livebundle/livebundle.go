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

// Package livebundle keeps a long-running server's view of a bundle current
// without loading it on every request. A Cache holds one loaded bundle and
// whatever the server derives from it (precomputed response bodies, say),
// keyed on okf.Fingerprint. A request checks the fingerprint at most once per
// interval; when it has changed, exactly one request reloads the bundle and
// rebuilds the value while the others wait for that result. An unchanged
// bundle is never reloaded. It uses only the standard library: polling a
// stat-only fingerprint works on every filesystem, where change notification
// does not.
package livebundle

import (
	"sync"
	"time"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/okf"
)

// DefaultInterval is how long a fingerprint check stays good: within it, a
// request reuses the last answer without touching the disk.
const DefaultInterval = time.Second

// Config describes a Cache. Root and Build are required.
type Config[T any] struct {
	// Root is the bundle directory.
	Root string
	// Options are the okf.LoadOption values passed to both Load and
	// okf.Fingerprint, so the two agree on which files make up the bundle.
	Options []okf.LoadOption
	// Interval is how long a fingerprint check stays good. Zero means
	// DefaultInterval.
	Interval time.Duration
	// Now is the clock the interval is measured on. Nil means clock.Elapsed,
	// the real wall clock even under SOURCE_DATE_EPOCH.
	Now func() time.Time
	// Load loads the bundle. Nil means okf.Load; tests inject a counter.
	Load func(root string, opts ...okf.LoadOption) (*okf.Bundle, error)
	// Build derives the cached value from a freshly loaded bundle.
	Build func(*okf.Bundle) (T, error)
}

// Snapshot is one load of the bundle and the value built from it. A Snapshot
// is never modified after it is published, so callers may share it.
type Snapshot[T any] struct {
	Bundle *okf.Bundle
	Value  T
	// Fingerprint is the okf.Fingerprint taken just before the load. A file
	// changed during the load leaves the next check's fingerprint different,
	// so a change is reloaded late rather than missed.
	Fingerprint string
	// Generation counts the snapshots this Cache has built, starting at 1.
	Generation uint64
}

// Cache is a fingerprint-keyed, single-flight cache of one bundle. It is safe
// for concurrent use.
type Cache[T any] struct {
	cfg Config[T]

	mu      sync.Mutex
	cur     *Snapshot[T]
	err     error
	checked time.Time
	valid   bool // checked/cur/err hold a completed check
	gen     uint64
}

// New returns a Cache. It loads nothing until the first Get.
func New[T any](cfg Config[T]) *Cache[T] {
	if cfg.Interval <= 0 {
		cfg.Interval = DefaultInterval
	}
	if cfg.Now == nil {
		cfg.Now = clock.Elapsed
	}
	if cfg.Load == nil {
		cfg.Load = okf.Load
	}
	return &Cache[T]{cfg: cfg}
}

// Get returns the snapshot for the bundle as it is on disk now, to within one
// interval. Within the interval since the last check it returns that check's
// answer without touching the disk. After it, the first caller fingerprints
// the bundle and, if the fingerprint differs from the snapshot's, reloads and
// rebuilds; every caller arriving meanwhile waits for that one result. An
// error (the bundle is gone, Load or Build failed) is returned, and cached for
// the interval, in place of a snapshot that no longer describes the disk.
func (c *Cache[T]) Get() (*Snapshot[T], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.cfg.Now()
	if c.valid && now.Sub(c.checked) < c.cfg.Interval {
		return c.cur, c.err
	}
	c.refresh()
	c.checked, c.valid = now, true
	return c.cur, c.err
}

// refresh runs one fingerprint check and, when needed, one reload. c.mu is
// held, which is what makes the reload single-flight.
func (c *Cache[T]) refresh() {
	fp, err := okf.Fingerprint(c.cfg.Root, c.cfg.Options...)
	if err != nil {
		c.err = err
		return
	}
	if c.cur != nil && fp == c.cur.Fingerprint {
		c.err = nil
		return
	}
	b, err := c.cfg.Load(c.cfg.Root, c.cfg.Options...)
	if err != nil {
		c.err = err
		return
	}
	v, err := c.cfg.Build(b)
	if err != nil {
		c.err = err
		return
	}
	c.gen++
	c.cur = &Snapshot[T]{Bundle: b, Value: v, Fingerprint: fp, Generation: c.gen}
	c.err = nil
}
