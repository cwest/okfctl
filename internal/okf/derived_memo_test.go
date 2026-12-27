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
	"reflect"
	"sync"
	"testing"
)

func memoFixture(t *testing.T) *Bundle {
	t.Helper()
	return mkGraphBundle(t, map[string]string{
		"index.md": "# Index\n\n- [A](a.md)\n",
		"a.md":     "---\ntype: Concept\ntitle: Alpha\n---\nSee [B](b.md) about wine.\n",
		"b.md":     "---\ntype: Concept\ntitle: Beta\n---\nBack to [A](a.md).\n",
		"c.md":     "---\ntype: Concept\ntitle: Gamma\n---\nNo links.\n",
	})
}

// A loaded bundle answers BuildGraph, Search, and Neighborhood from values it
// derives once: the second call reuses the first call's work, so a
// long-running reader (okfctl mcp serve) pays for them once per load.
func TestDerivedMemo_ComputedOncePerBundle(t *testing.T) {
	b := memoFixture(t)
	_ = BuildGraph(b)
	_ = Search(b, "wine", FieldAny)
	_, _ = Neighborhood(b, "a.md", 1)
	m := b.memo()
	ix, adj, inbound := m.search, m.adj, m.inbound
	if ix == nil || adj == nil || inbound == nil {
		t.Fatalf("memo not populated: search=%v adj=%v inbound=%v", ix, adj, inbound)
	}
	_ = BuildGraph(b)
	_ = Search(b, "beta", FieldTitle)
	_, _ = Neighborhood(b, "b.md", 2)
	if b.memo().search != ix {
		t.Error("Search built a second index for an unchanged bundle")
	}
	if reflect.ValueOf(b.memo().adj).Pointer() != reflect.ValueOf(adj).Pointer() {
		t.Error("Neighborhood rebuilt the adjacency for an unchanged bundle")
	}
	if reflect.ValueOf(b.memo().inbound).Pointer() != reflect.ValueOf(inbound).Pointer() {
		t.Error("BuildGraph recounted inbound links for an unchanged bundle")
	}
}

// The graph BuildGraph returns belongs to the caller: changing it never
// changes what the next call returns.
func TestDerivedMemo_BuildGraphReturnsCallerOwnedCopy(t *testing.T) {
	b := memoFixture(t)
	want := BuildGraph(b)
	g := BuildGraph(b)
	g.Nodes[0].Title = "changed"
	g.Edges[0].To = "changed"
	g.Nodes = g.Nodes[:1]
	if got := BuildGraph(b); !reflect.DeepEqual(got, want) {
		t.Fatalf("mutating a returned graph changed the next one\n got: %+v\nwant: %+v", got, want)
	}
}

// Negative control for the memo: an empty bundle still exports nil node and
// edge slices (JSON null), exactly as before the memo existed.
func TestDerivedMemo_EmptyBundleGraphUnchanged(t *testing.T) {
	b := mkGraphBundle(t, map[string]string{"index.md": "# Index\n"})
	g := BuildGraph(b)
	if g.Nodes != nil || g.Edges != nil {
		t.Fatalf("empty bundle graph = %+v, want nil slices", g)
	}
}

// OverlayNode, the one mutator, drops the memo: the graph, search, and
// neighborhood see the overlaid node, not the one loaded from disk.
func TestDerivedMemo_OverlayNodeResets(t *testing.T) {
	b := memoFixture(t)
	_ = BuildGraph(b)
	_ = Search(b, "zinfandel", FieldAny)
	_, _ = Neighborhood(b, "c.md", 1)

	b.OverlayNode("c.md", []byte("---\ntype: Concept\ntitle: Gamma Prime\n---\nZinfandel, see [A](a.md).\n"))

	g := BuildGraph(b)
	var title string
	for _, n := range g.Nodes {
		if n.Path == "c.md" {
			title = n.Title
		}
	}
	if title != "Gamma Prime" {
		t.Errorf("graph title for c.md = %q, want the overlaid title", title)
	}
	found := false
	for _, e := range g.Edges {
		if e.From == "c.md" && e.To == "a.md" {
			found = true
		}
	}
	if !found {
		t.Error("graph lacks the overlaid c.md -> a.md edge")
	}
	if rs := Search(b, "zinfandel", FieldAny); len(rs) != 1 || rs[0].Path != "c.md" {
		t.Errorf("Search after overlay = %+v, want c.md", rs)
	}
	near, _ := Neighborhood(b, "c.md", 1)
	if len(near) != 1 || near[0].Path != "a.md" {
		t.Errorf("Neighborhood after overlay = %+v, want a.md", near)
	}
}

// One bundle shared by concurrent readers (a server's snapshot) computes each
// value once and every reader sees the same answer. Run under -race.
func TestDerivedMemo_ConcurrentReaders(t *testing.T) {
	b := memoFixture(t)
	want := BuildGraph(memoFixture(t))
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := BuildGraph(b); !reflect.DeepEqual(got, want) {
				t.Errorf("concurrent BuildGraph = %+v", got)
			}
			_ = Search(b, "wine", FieldAny)
			_, _ = Neighborhood(b, "a.md", 2)
		}()
	}
	wg.Wait()
}
