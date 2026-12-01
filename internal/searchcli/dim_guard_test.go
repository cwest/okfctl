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

package searchcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/search"
	"github.com/cwest/okfctl/internal/search/searchtest"
)

// Tests for #299 through the okfctl-search command surface, using two tiny
// models that share the name "model" but differ in dim.

type tinyCLI struct {
	big, small, kb string
}

func newTinyCLI(t *testing.T) tinyCLI {
	t.Helper()
	isolateConfig(t)
	root := t.TempDir()
	kb := filepath.Join(root, "kb")
	if err := os.MkdirAll(kb, 0o755); err != nil {
		t.Fatal(err)
	}
	return tinyCLI{
		big:   searchtest.WriteTinyModel(t, filepath.Join(root, "big", "model"), 4),
		small: searchtest.WriteTinyModel(t, filepath.Join(root, "small", "model"), 2),
		kb:    searchtest.WriteWineBundle(t, kb),
	}
}

func (c tinyCLI) build(t *testing.T, model string) {
	t.Helper()
	if out, err := runPlugin(t, "index", "build", "--embedder", "model2vec", "--model-path", model, c.kb); err != nil {
		t.Fatalf("index build: %v\n%s", err, out)
	}
}

// AC1: issue scenario A through the CLI.
func TestPlugin_SemanticRejectsSameNameDifferentDim(t *testing.T) {
	c := newTinyCLI(t)
	c.build(t, c.big)
	out, err := runPlugin(t, "--semantic", "red wine", "--embedder", "model2vec", "--model-path", c.small, c.kb)
	if err == nil {
		t.Fatalf("query with a 2-D model against a 4-D index must fail; got output %q", out)
	}
	if !strings.Contains(err.Error(), "rebuild with 'okfctl-search index build'") {
		t.Errorf("error should carry the rebuild guidance, got %v", err)
	}
	if strings.Contains(out, "red.md") || strings.Contains(out, "white.md") {
		t.Errorf("a rejected query must print no ranking, got %q", out)
	}
}

// AC2: issue scenario C through the CLI. After the rebuild every vector has
// the header's dim and related works on both notes.
func TestPlugin_RebuildWithSameNameDifferentDimReembeds(t *testing.T) {
	c := newTinyCLI(t)
	c.build(t, c.big)
	f, err := os.OpenFile(filepath.Join(c.kb, "red.md"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\nMore oak.\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	c.build(t, c.small)

	s, err := search.Load(indexPath(c.kb))
	if err != nil {
		t.Fatal(err)
	}
	if s.Dim != 2 {
		t.Fatalf("header dim = %d, want 2", s.Dim)
	}
	for _, en := range s.Entries {
		if len(en.Vector) != s.Dim {
			t.Errorf("entry %s vector length %d, want %d", en.Path, len(en.Vector), s.Dim)
		}
	}
	for _, node := range []string{"red.md", "white.md"} {
		if out, err := runPlugin(t, "related", node, c.kb); err != nil {
			t.Errorf("related %s on the rebuilt index: %v\n%s", node, err, out)
		}
	}
}

// AC3: an index damaged before the fix (header dim 2, vector lengths [2, 4])
// is rejected by query and related with the mismatch error, not a panic.
func TestPlugin_DamagedIndexRejected(t *testing.T) {
	c := newTinyCLI(t)
	c.build(t, c.small)
	s, err := search.Load(indexPath(c.kb))
	if err != nil {
		t.Fatal(err)
	}
	for i := range s.Entries {
		if s.Entries[i].Path == "white.md" {
			s.Entries[i].Vector = append(s.Entries[i].Vector, 0.1, 0.2)
		}
	}
	if err := s.Save(indexPath(c.kb)); err != nil {
		t.Fatal(err)
	}

	runs := [][]string{
		{"--semantic", "red wine", "--embedder", "model2vec", "--model-path", c.small, c.kb},
		{"related", "red.md", c.kb},
		{"related", "white.md", c.kb},
	}
	for _, args := range runs {
		out, err := runPlugin(t, args...)
		if err == nil || !strings.Contains(err.Error(), "index model does not match") {
			t.Errorf("%v on a damaged index = %v (output %q), want the mismatch error", args, err, out)
		}
	}
}
