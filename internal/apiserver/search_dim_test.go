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
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/internal/search"
	"github.com/cwest/okfctl/internal/search/searchtest"
)

// AC4 (#299): a query whose embedder shares the index's model name but has a
// longer vector used to panic inside the handler, so the client got an empty
// reply. It must get a 503 carrying the mismatch guidance instead.
func TestSearch_DimMismatch503NotEmptyReply(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "kb")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	searchtest.WriteWineBundle(t, dir)
	small, err := search.LoadModel2VecEmbedder(searchtest.WriteTinyModel(t, filepath.Join(root, "small", "model"), 2))
	if err != nil {
		t.Fatal(err)
	}
	big, err := search.LoadModel2VecEmbedder(searchtest.WriteTinyModel(t, filepath.Join(root, "big", "model"), 4))
	if err != nil {
		t.Fatal(err)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".okfctl"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := search.BuildIndex(b, small, nil).Save(filepath.Join(dir, ".okfctl", "index.db")); err != nil {
		t.Fatal(err)
	}

	h := NewHandler(loadBundle(t, dir), big) // 4-D query vector, 2-D index
	rec := doSearch(t, h, "/api/v1/search?q=red+wine")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("dim-mismatched query = %d %q, want 503", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "rebuild with 'okfctl-search index build'") {
		t.Errorf("503 body should carry the rebuild guidance, got %q", rec.Body.String())
	}

	// Negative control: the matching model answers normally.
	ok := doSearch(t, NewHandler(loadBundle(t, dir), small), "/api/v1/search?q=red+wine")
	if ok.Code != http.StatusOK {
		t.Errorf("matching-model query = %d %q, want 200", ok.Code, ok.Body.String())
	}
}
