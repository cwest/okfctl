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

// Package searchtest holds test fixtures shared across the packages that
// exercise okfctl-search. It is imported only from _test.go files, so nothing
// here is linked into a shipped binary.
package searchtest

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TinyVocab is the vocabulary every tiny model shares. Row i of the embedding
// matrix belongs to TinyVocab[i].
var TinyVocab = []string{"[UNK]", "red", "wine", "oak", "acid", "grape", "white"}

// WriteTinyModel writes a deterministic Model2Vec directory at dir with a
// dim-wide F32 "embeddings" matrix, vocab.txt and config.json. Element k of the
// row-major matrix is sin(2k+1). config.json carries no model_name, so the
// embedder names the model after the directory's base name: two tiny models in
// directories with the same base name share a name while differing in dim.
func WriteTinyModel(t *testing.T, dir string, dim int) string {
	t.Helper()
	if dim < 1 || dim > 64 {
		t.Fatalf("tiny model dim %d out of range [1, 64]", dim)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	n := len(TinyVocab) * dim
	data := make([]byte, 4*n)
	for k := 0; k < n; k++ {
		binary.LittleEndian.PutUint32(data[4*k:], math.Float32bits(float32(math.Sin(float64(2*k+1)))))
	}
	hdr, err := json.Marshal(map[string]any{
		"embeddings": map[string]any{
			"dtype":        "F32",
			"shape":        []int{len(TinyVocab), dim},
			"data_offsets": []int{0, len(data)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	buf := binary.LittleEndian.AppendUint64(nil, uint64(len(hdr)))
	buf = append(append(buf, hdr...), data...)
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("model.safetensors", buf)
	write("vocab.txt", []byte(strings.Join(TinyVocab, "\n")+"\n"))
	cfg, err := json.Marshal(map[string]any{"hidden_dim": dim, "normalize": true})
	if err != nil {
		t.Fatal(err)
	}
	write("config.json", cfg)
	return dir
}

// WriteWineBundle writes the two-note bundle from issue #299 (red.md and
// white.md plus a root index.md) under dir and returns dir.
func WriteWineBundle(t *testing.T, dir string) string {
	t.Helper()
	files := map[string]string{
		"index.md": "---\ntitle: Index\n---\n\n# Index\n\n- [Red](red.md)\n- [White](white.md)\n",
		"red.md":   "---\ntype: concept\ntitle: Red\n---\n\nRed wine oak.\n",
		"white.md": "---\ntype: concept\ntitle: White\n---\n\nWhite grape acid.\n",
	}
	for rel, c := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
