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
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
)

// titleIndex answers "which of these titles does a body mention as a whole
// phrase?" in one pass over the body, with exactly containsWord's semantics: a
// title matches at byte offset s when the body holds the title there, the byte
// before s (if any) is not an ASCII letter or digit, and the byte after the
// title (if any) is not either. missing-xref asked containsWord once per
// (node, title) pair, which rescanned every body once per title; the index
// walks a byte trie of all titles from each valid left boundary instead, so a
// body is scanned once however many titles the bundle holds.
type titleIndex struct {
	// children maps a (node, byte) edge to the child node; node 0 is the root.
	children map[trieEdge]int
	// title[node] is the title ending at node, or "" when none does.
	title []string
}

type trieEdge struct {
	node int
	c    byte
}

func newTitleIndex(titles []string) *titleIndex {
	idx := &titleIndex{children: map[trieEdge]int{}, title: []string{""}}
	for _, t := range titles {
		if t == "" {
			continue // containsWord never matches an empty needle
		}
		cur := 0
		for i := 0; i < len(t); i++ {
			key := trieEdge{cur, t[i]}
			next, ok := idx.children[key]
			if !ok {
				next = len(idx.title)
				idx.title = append(idx.title, "")
				idx.children[key] = next
			}
			cur = next
		}
		idx.title[cur] = t
	}
	return idx
}

// matches returns the sorted, de-duplicated titles body mentions as a whole
// phrase (containsWord(body, title) for each).
func (idx *titleIndex) matches(body string) []string {
	var found map[string]bool
	for s := 0; s < len(body); s++ {
		if s > 0 && isWordByte(body[s-1]) {
			continue // left boundary fails for every title starting here
		}
		cur := 0
		for i := s; i < len(body); i++ {
			next, ok := idx.children[trieEdge{cur, body[i]}]
			if !ok {
				break
			}
			cur = next
			if t := idx.title[cur]; t != "" && (i+1 == len(body) || !isWordByte(body[i+1])) {
				if found == nil {
					found = map[string]bool{}
				}
				found[t] = true
			}
		}
	}
	out := make([]string, 0, len(found))
	for t := range found {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// proseBodies returns proseBody for every concept node, keyed by path. The
// regex passes behind proseBody dominate a lint run on a large bundle, and
// both missing-xref and coverage-gap need the result, so it is computed once
// per node and spread across CPUs. Each value is exactly proseBody(n).
func proseBodies(b *Bundle) map[string]string {
	paths := make([]string, 0, len(b.Nodes))
	for p := range b.Nodes {
		paths = append(paths, p)
	}
	bodies := make([]string, len(paths))
	ForEachIndex(len(paths), func(i int) {
		bodies[i] = proseBody(b.Nodes[paths[i]])
	})
	out := make(map[string]string, len(paths))
	for i, p := range paths {
		out[p] = bodies[i]
	}
	return out
}

// ForEachIndex calls fn(i) for every i in [0, n) across up to GOMAXPROCS
// goroutines and returns when all calls have finished. fn must only write
// state owned by index i. With one worker it runs the calls in order on the
// calling goroutine.
func ForEachIndex(n int, fn func(i int)) {
	workers := runtime.GOMAXPROCS(0)
	if workers > n {
		workers = n
	}
	if workers <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var (
		wg   sync.WaitGroup
		next atomic.Int64
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}
