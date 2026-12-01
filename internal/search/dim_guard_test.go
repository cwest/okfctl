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

package search

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/internal/search/searchtest"
)

// Tests for #299: two models that share a name but differ in vector size must
// never be mixed in one index or compared against each other.

// tinyPair writes a 4-D and a 2-D tiny model, both in directories named
// "model" so they load under the same name, plus the two-note wine bundle.
func tinyPair(t *testing.T) (big, small *Model2VecEmbedder, bundleDir string) {
	t.Helper()
	root := t.TempDir()
	var err error
	big, err = LoadModel2VecEmbedder(searchtest.WriteTinyModel(t, filepath.Join(root, "big", "model"), 4))
	if err != nil {
		t.Fatal(err)
	}
	small, err = LoadModel2VecEmbedder(searchtest.WriteTinyModel(t, filepath.Join(root, "small", "model"), 2))
	if err != nil {
		t.Fatal(err)
	}
	if big.Name() != small.Name() {
		t.Fatalf("precondition: both models must share a name, got %q and %q", big.Name(), small.Name())
	}
	bundleDir = filepath.Join(root, "kb")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	searchtest.WriteWineBundle(t, bundleDir)
	return big, small, bundleDir
}

func loadB(t *testing.T, dir string) *okf.Bundle {
	t.Helper()
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// countingEmbedder counts every text it is asked to embed.
type countingEmbedder struct {
	Embedder
	texts int
}

func (c *countingEmbedder) Encode(texts []string) [][]float64 {
	c.texts += len(texts)
	return c.Embedder.Encode(texts)
}

func TestCosine_LengthMismatchDoesNotPanic(t *testing.T) {
	short, long := []float64{1, 0}, []float64{1, 0, 0, 1}
	for _, tc := range [][2][]float64{{short, long}, {long, short}} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("cosine(len %d, len %d) panicked: %v", len(tc[0]), len(tc[1]), r)
				}
			}()
			if got := cosine(tc[0], tc[1]); got != 0 {
				t.Errorf("cosine(len %d, len %d) = %v, want 0 (no score across sizes)", len(tc[0]), len(tc[1]), got)
			}
		}()
	}
}

// Issue scenario A: a 4-D index queried with the 2-D model of the same name.
func TestQuery_RejectsSameNameDifferentDim(t *testing.T) {
	big, small, dir := tinyPair(t)
	s := BuildIndex(loadB(t, dir), big, nil)
	res, err := Query(s, small, "red wine", 5)
	if !errors.Is(err, ErrModelMismatch) {
		t.Fatalf("Query(4-D index, 2-D model) = %v, %v; want ErrModelMismatch", res, err)
	}
	if res != nil {
		t.Errorf("a rejected query must return no ranking, got %v", res)
	}
}

// damagedStore reproduces the index issue scenario C left behind before the
// fix: header dim 2 with node vectors of lengths [2, 4].
func damagedStore(t *testing.T) (*Store, *Model2VecEmbedder) {
	t.Helper()
	big, small, dir := tinyPair(t)
	b := loadB(t, dir)
	s := BuildIndex(b, small, nil)
	bigS := BuildIndex(b, big, nil)
	for i := range s.Entries {
		if s.Entries[i].Path == "white.md" {
			s.Entries[i].Vector = bigS.Entries[i].Vector
		}
	}
	return s, small
}

// AC3: a damaged index carries the right header, so only the per-vector check
// can catch it.
func TestQuery_RejectsDamagedIndex(t *testing.T) {
	s, small := damagedStore(t)
	if _, err := Query(s, small, "red wine", 5); !errors.Is(err, ErrModelMismatch) {
		t.Errorf("Query(damaged index) = %v, want ErrModelMismatch", err)
	}
}

func TestQuery_RejectsDamagedPassage(t *testing.T) {
	_, small, dir := tinyPair(t)
	s := BuildIndex(loadB(t, dir), small, nil)
	s.Passages[0].Vector = append(s.Passages[0].Vector, 0.5)
	if _, err := Query(s, small, "red wine", 5); !errors.Is(err, ErrModelMismatch) {
		t.Errorf("Query(damaged passage) = %v, want ErrModelMismatch", err)
	}
}

func TestQuery_RejectsHeaderDimMismatch(t *testing.T) {
	_, small, dir := tinyPair(t)
	s := BuildIndex(loadB(t, dir), small, nil)
	s.Dim = 4
	if _, err := Query(s, small, "red wine", 5); !errors.Is(err, ErrModelMismatch) {
		t.Errorf("Query(header dim 4, 2-D model) = %v, want ErrModelMismatch", err)
	}
}

func TestRelated_RejectsDamagedIndex(t *testing.T) {
	s, _ := damagedStore(t)
	for _, node := range []string{"red.md", "white.md"} {
		if _, err := Related(s, node, 5); !errors.Is(err, ErrModelMismatch) {
			t.Errorf("Related(damaged index, %s) = %v, want ErrModelMismatch", node, err)
		}
	}
}

// AC2: issue scenario C. Rebuilding a 4-D index with the 2-D model after
// editing one note must re-embed the unchanged note too.
func TestBuildIndex_ReembedsVectorsOfWrongDim(t *testing.T) {
	big, small, dir := tinyPair(t)
	prev := BuildIndex(loadB(t, dir), big, nil)
	f, err := os.OpenFile(filepath.Join(dir, "red.md"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\nMore oak.\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	s := BuildIndex(loadB(t, dir), small, prev)
	if s.Dim != 2 {
		t.Fatalf("header dim = %d, want 2", s.Dim)
	}
	for _, en := range s.Entries {
		if len(en.Vector) != s.Dim {
			t.Errorf("entry %s vector length %d, want %d", en.Path, len(en.Vector), s.Dim)
		}
	}
	for _, p := range s.Passages {
		if len(p.Vector) != s.Dim {
			t.Errorf("passage %s vector length %d, want %d", p.NodePath, len(p.Vector), s.Dim)
		}
	}
	for _, node := range []string{"red.md", "white.md"} {
		if _, err := Related(s, node, 5); err != nil {
			t.Errorf("Related(rebuilt index, %s) = %v, want nil", node, err)
		}
	}
	if _, err := Query(s, small, "red wine", 5); err != nil {
		t.Errorf("Query(rebuilt index) = %v, want nil", err)
	}
}

// AC5 negative control: an unchanged rebuild with the same model embeds
// nothing.
func TestBuildIndex_UnchangedRebuildReusesEveryVector(t *testing.T) {
	_, small, dir := tinyPair(t)
	b := loadB(t, dir)
	prev := BuildIndex(b, small, nil)
	ce := &countingEmbedder{Embedder: small}
	s := BuildIndex(b, ce, prev)
	if ce.texts != 0 {
		t.Errorf("unchanged rebuild embedded %d text(s), want 0", ce.texts)
	}
	if len(s.Entries) != len(prev.Entries) || len(s.Passages) != len(prev.Passages) {
		t.Errorf("rebuild changed the index shape")
	}
}

// AC5 negative control: a clean 2-D index queried with its own model scores
// exactly as before the fix (issue scenario B).
func TestQuery_CleanIndexScoresUnchanged(t *testing.T) {
	_, small, dir := tinyPair(t)
	s := BuildIndex(loadB(t, dir), small, nil)
	res, err := Query(s, small, "red wine", 5)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		path  string
		score float64
	}{{"red.md", -0.3362}, {"white.md", -0.7718}}
	if len(res) != len(want) {
		t.Fatalf("got %d results, want %d: %v", len(res), len(want), res)
	}
	for i, w := range want {
		if res[i].Path != w.path || math.Abs(res[i].Score-w.score) > 5e-5 {
			t.Errorf("result %d = %s %.4f, want %s %.4f", i, res[i].Path, res[i].Score, w.path, w.score)
		}
	}
}
