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
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// passageFixture is a bundle whose nodes split into several passages, so a
// round trip exercises the passage layer, not just whole-node entries.
func passageFixture(t *testing.T) *Store {
	t.Helper()
	b, _ := writeBundle(t, map[string]string{
		"index.md":        "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](wine/tannin.md)\n",
		"wine/tannin.md":  node("Concept", "Tannin", "Tannin gives structure.\n\n## Grip\n\nDrying grip — astringent.\n\n## Balance\n\nAgainst acidity."),
		"wine/acidity.md": node("Concept", "Acidity", "Acidity gives freshness and lift to wine."),
	})
	s := BuildIndex(b, NewHashEmbedder(), nil)
	if len(s.Passages) < 3 {
		t.Fatalf("precondition: want >= 3 passages, got %d", len(s.Passages))
	}
	return s
}

// sameStore compares two stores field by field, vectors bit for bit (so -0 and
// +0 differ), treating a nil and an empty passage list as equal.
func sameStore(t *testing.T, got, want *Store) {
	t.Helper()
	if got.Model != want.Model || got.Dim != want.Dim {
		t.Fatalf("header = %q/%d, want %q/%d", got.Model, got.Dim, want.Model, want.Dim)
	}
	if len(got.Entries) != len(want.Entries) || len(got.Passages) != len(want.Passages) {
		t.Fatalf("counts = %d/%d, want %d/%d", len(got.Entries), len(got.Passages), len(want.Entries), len(want.Passages))
	}
	for i := range want.Entries {
		g, w := got.Entries[i], want.Entries[i]
		if g.Path != w.Path || g.Hash != w.Hash {
			t.Errorf("entry %d = %s/%s, want %s/%s", i, g.Path, g.Hash, w.Path, w.Hash)
		}
		sameBits(t, w.Path, g.Vector, w.Vector)
	}
	for i := range want.Passages {
		g, w := got.Passages[i], want.Passages[i]
		if g.NodePath != w.NodePath || g.HeadingPath != w.HeadingPath || g.Hash != w.Hash || g.Text != w.Text {
			t.Errorf("passage %d = %+v, want %+v", i, g, w)
		}
		sameBits(t, w.NodePath, g.Vector, w.Vector)
	}
}

func sameBits(t *testing.T, label string, got, want []float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: vector len %d, want %d", label, len(got), len(want))
		return
	}
	for j := range want {
		if math.Float64bits(got[j]) != math.Float64bits(want[j]) {
			t.Errorf("%s: vector[%d] = %v, want %v (bit-exact)", label, j, got[j], want[j])
			return
		}
	}
}

func saveLoad(t *testing.T, s *Store) (*Store, []byte) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "index.db")
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return got, data
}

func TestStore_SaveWritesCompactFormat(t *testing.T) {
	s := passageFixture(t)
	_, data := saveLoad(t, s)
	if !bytes.HasPrefix(data, []byte(indexMagic)) {
		t.Fatalf("Save did not write the compact format; first bytes %q", data[:min(16, len(data))])
	}
	legacy, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if len(data) >= len(legacy) {
		t.Errorf("compact index %d B is not smaller than the indented JSON %d B", len(data), len(legacy))
	}
}

func TestStore_CompactRoundTripIsBitExact(t *testing.T) {
	s := passageFixture(t)
	// Values a decimal round trip could disturb: -0, a subnormal, the extremes.
	s.Entries[0].Vector[0] = math.Copysign(0, -1)
	s.Entries[0].Vector[1] = math.SmallestNonzeroFloat64
	s.Entries[0].Vector[2] = math.MaxFloat64
	s.Passages[0].Vector[0] = 0.1 + 0.2
	got, _ := saveLoad(t, s)
	sameStore(t, got, s)
}

func TestStore_CompactRoundTripNoPassages(t *testing.T) {
	b, _ := fixtureBundle(t)
	s := BuildIndex(b, NewHashEmbedder(), nil)
	s.Passages = nil // a legacy, entries-only store
	got, _ := saveLoad(t, s)
	sameStore(t, got, s)
}

// The passage metadata is split into fixed-size blocks decoded in parallel.
// Shrinking the block size forces several blocks, including a short last one,
// and the round trip must still be exact and in order.
func TestStore_CompactRoundTripManyPassageBlocks(t *testing.T) {
	old := passageBlockSize
	passageBlockSize = 2
	t.Cleanup(func() { passageBlockSize = old })
	s := passageFixture(t)
	if len(s.Passages)%passageBlockSize == 0 {
		s.Passages = s.Passages[:len(s.Passages)-1] // leave a short last block
	}
	got, _ := saveLoad(t, s)
	sameStore(t, got, s)
}

func TestStore_LoadRejectsImpossibleBlockTable(t *testing.T) {
	s := passageFixture(t)
	_, good := saveLoad(t, s)
	bad := bytes.Clone(good)
	binary.LittleEndian.PutUint32(bad[len(indexMagic)+4:], 1<<31) // block count
	p := filepath.Join(t.TempDir(), "index.db")
	if err := os.WriteFile(p, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Error("Load accepted a block count larger than the file")
	}
}

// Positive control: an index written by an older okfctl (indented JSON, and
// compact JSON) still loads, unchanged, until the next build rewrites it.
func TestStore_LoadsLegacyJSON(t *testing.T) {
	s := passageFixture(t)
	indented, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	compact, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"indented": append(indented, '\n'), "compact": compact} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "index.db")
			if err := os.WriteFile(p, data, 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := Load(p)
			if err != nil {
				t.Fatalf("Load legacy %s JSON: %v", name, err)
			}
			sameStore(t, got, s)
		})
	}
}

// Negative control: a compact index still refuses a model it was not built
// under, by name and by vector size.
func TestStore_CompactKeepsModelMismatchGuard(t *testing.T) {
	s := passageFixture(t)
	s.Model = "some-other-model"
	got, _ := saveLoad(t, s)
	if _, err := Query(got, NewHashEmbedder(), "tannin", 3); !errors.Is(err, ErrModelMismatch) {
		t.Errorf("Query on a reloaded other-model index = %v, want ErrModelMismatch", err)
	}

	s = passageFixture(t)
	s.Passages[1].Vector = s.Passages[1].Vector[:len(s.Passages[1].Vector)-1] // one short vector
	got, _ = saveLoad(t, s)
	if _, err := Query(got, NewHashEmbedder(), "tannin", 3); !errors.Is(err, ErrModelMismatch) {
		t.Errorf("Query on a reloaded index with a short vector = %v, want ErrModelMismatch", err)
	}
}

func TestStore_LoadRejectsDamagedCompactIndex(t *testing.T) {
	s := passageFixture(t)
	_, good := saveLoad(t, s)
	futureVersion := bytes.Clone(good)
	binary.LittleEndian.PutUint32(futureVersion[len(indexMagic):], 99)
	cases := map[string][]byte{
		"magic only":      []byte(indexMagic),
		"truncated meta":  good[:len(indexMagic)+20],
		"truncated tail":  good[:len(good)-8],
		"trailing bytes":  append(bytes.Clone(good), 0, 0, 0, 0, 0, 0, 0, 0),
		"future version":  futureVersion,
		"corrupt payload": append(bytes.Clone(good[:len(indexMagic)+16]), bytes.Repeat([]byte{0xff}, 64)...),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "index.db")
			if err := os.WriteFile(p, data, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(p); err == nil {
				t.Errorf("Load accepted a damaged index (%s)", name)
			}
		})
	}
}

// FuzzLoadCompact: a damaged or hostile index file may be rejected, but Load
// must never panic or hand back a store whose vectors overrun their slices.
func FuzzLoadCompact(f *testing.F) {
	b, _ := writeBundle(f, map[string]string{
		"wine/tannin.md": node("Concept", "Tannin", "Tannin gives structure.\n\n## Grip\n\nDrying grip."),
	})
	good, err := BuildIndex(b, NewHashEmbedder(), nil).marshalCompact()
	if err != nil {
		f.Fatal(err)
	}
	f.Add(good)
	f.Add(good[:len(good)/2])
	f.Add([]byte(indexMagic))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := parseStore(data)
		if err != nil {
			return
		}
		n := 0
		for _, en := range s.Entries {
			n += len(en.Vector)
		}
		for _, ps := range s.Passages {
			n += len(ps.Vector)
		}
		if n > len(data)/8 {
			t.Errorf("loaded %d floats from a %d-byte file", n, len(data))
		}
	})
}

// A damaged block reports both the damage and its cause: errors.Is reaches the
// errBadIndex sentinel and the underlying gzip error.
func TestStore_DamagedIndexWrapsCause(t *testing.T) {
	s := passageFixture(t)
	good, err := s.marshalCompact()
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Clone(good)
	// Block 0 starts after the prefix and a one-entry length table; break its
	// gzip magic.
	nBlocks := int(binary.LittleEndian.Uint32(bad[len(indexMagic)+4:]))
	bad[indexPrefixLen+8*nBlocks] ^= 0xff
	_, err = parseStore(bad)
	if !errors.Is(err, errBadIndex) {
		t.Fatalf("err = %v, want errBadIndex", err)
	}
	if !errors.Is(err, gzip.ErrHeader) {
		t.Errorf("err = %v, want it to wrap gzip.ErrHeader", err)
	}
}
