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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/internal/search"
	"github.com/cwest/okfctl/internal/search/searchtest"
)

// tinyIndexedBundle writes the #299 wine bundle and indexes it with a 2-D tiny
// model, returning the bundle dir and the index path.
func tinyIndexedBundle(t *testing.T) (dir, idx string) {
	t.Helper()
	root := t.TempDir()
	dir = filepath.Join(root, "kb")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	searchtest.WriteWineBundle(t, dir)
	e, err := search.LoadModel2VecEmbedder(searchtest.WriteTinyModel(t, filepath.Join(root, "small", "model"), 2))
	if err != nil {
		t.Fatal(err)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	idx = semanticIndexPath(dir)
	if err := os.MkdirAll(filepath.Dir(idx), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := search.BuildIndex(b, e, nil).Save(idx); err != nil {
		t.Fatal(err)
	}
	return dir, idx
}

// AC3 (#299): lint --semantic on an index with header dim 2 and vector lengths
// [2, 4] fails with the mismatch error. It must not panic, and it must not
// report the damaged nodes as merely absent from the index.
func TestLint_SemanticDamagedIndexRejected(t *testing.T) {
	dir, idx := tinyIndexedBundle(t)
	s, err := search.Load(idx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range s.Entries {
		if s.Entries[i].Path == "white.md" {
			s.Entries[i].Vector = append(s.Entries[i].Vector, 0.1, 0.2)
		}
	}
	if err := s.Save(idx); err != nil {
		t.Fatal(err)
	}
	out, err := runOKF(t, "lint", "--semantic", dir)
	if err == nil || !strings.Contains(err.Error(), "index model does not match") {
		t.Errorf("lint --semantic on a damaged index = %v (output %q), want the mismatch error", err, out)
	}
}

// Negative control: a clean tiny-model index lints without error.
func TestLint_SemanticCleanTinyIndexOK(t *testing.T) {
	dir, _ := tinyIndexedBundle(t)
	if out, err := runOKF(t, "lint", "--semantic", dir); err != nil {
		t.Errorf("lint --semantic on a clean index: %v\n%s", err, out)
	}
}
