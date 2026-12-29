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
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/internal/search"
)

// loadSemanticIndexSerial is the one-node-at-a-time loop the parallel loader
// replaced, kept as the specification it must match.
func loadSemanticIndexSerial(t *testing.T, bundleDir string, b *okf.Bundle) okf.SemanticIndex {
	t.Helper()
	s, err := search.Load(semanticIndexPath(bundleDir))
	if err != nil {
		t.Fatal(err)
	}
	idx := make(okf.SemanticIndex, len(b.Nodes))
	for path := range b.Nodes {
		res, err := search.Related(s, path, len(b.Nodes))
		if err != nil {
			continue
		}
		neighbors := make([]okf.Neighbor, 0, len(res))
		for _, r := range res {
			neighbors = append(neighbors, okf.Neighbor{Path: r.Path, Score: r.Score})
		}
		idx[path] = neighbors
	}
	return idx
}

// The loader ranks nodes across CPUs; the neighbor sets it returns are the
// serial loop's, node for node, including nodes the index has never seen.
func TestLoadSemanticIndex_EqualsSerialLoop(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 60; i++ {
		body := fmt.Sprintf("---\ntitle: N%d\ntype: concept\n---\n\nword%d word%d shared grip structure %d\n", i, i%7, i%11, i)
		p := filepath.Join(dir, fmt.Sprintf("d%d", i%3), fmt.Sprintf("n%02d.md", i))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	buildTestIndex(t, dir)
	// A node added after the index was built is absent from it.
	if err := os.WriteFile(filepath.Join(dir, "late.md"), []byte("---\ntitle: Late\ntype: concept\n---\n\nlate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := loadSemanticIndex(dir, b)
	if err != nil {
		t.Fatal(err)
	}
	want := loadSemanticIndexSerial(t, dir, b)
	if _, ok := got["late.md"]; ok {
		t.Error("a node absent from the index must stay absent from the neighbor sets")
	}
	if len(want) != 60 || !reflect.DeepEqual(got, want) {
		t.Fatalf("parallel loader differs from the serial loop (%d vs %d entries)", len(got), len(want))
	}
}
