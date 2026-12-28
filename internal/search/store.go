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
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"sort"
	"sync"

	"github.com/cwest/okfctl/internal/okf"
)

// ErrModelMismatch is returned when a query embedder's model does not match the
// model a store was built under. Vectors are never comparable across models, so
// the guard refuses rather than returning meaningless similarities.
var ErrModelMismatch = errors.New("index model does not match the active embedder; rebuild with 'okfctl-search index build'")

// checkDims returns ErrModelMismatch unless the header Dim and the length of
// every stored vector (entries and passages) equal want. Two models can share a
// name, so the name check alone cannot tell their vectors apart (#299). Every
// vector is checked, not just the header, because an index rebuilt before this
// guard existed can carry the right header over vectors of the old size.
func (s *Store) checkDims(want int) error {
	if s.Dim != want {
		return fmt.Errorf("%w (index dim %d, expected %d)", ErrModelMismatch, s.Dim, want)
	}
	for _, en := range s.Entries {
		if len(en.Vector) != want {
			return fmt.Errorf("%w (%s has a %d-dim vector, expected %d)", ErrModelMismatch, en.Path, len(en.Vector), want)
		}
	}
	for _, p := range s.Passages {
		if len(p.Vector) != want {
			return fmt.Errorf("%w (a passage of %s has a %d-dim vector, expected %d)", ErrModelMismatch, p.NodePath, len(p.Vector), want)
		}
	}
	return nil
}

// Entry is one concept node's embedding record: its bundle-relative path, the
// content hash keying re-embed decisions, and the vector itself.
type Entry struct {
	Path   string    `json:"path"`
	Hash   string    `json:"hash"`
	Vector []float64 `json:"vector"`
}

// PassageEntry is one heading-delimited passage's embedding record. NodePath ties
// it back to its concept node (Entry.Path), HeadingPath is the section heading it
// came from ("" for the node's preamble text), Hash keys per-passage re-embed
// decisions, Text is the passage snippet returned to the caller, and Vector is
// its embedding. Passages are an ADDITIVE layer alongside Entries: whole-node
// vectors (Entries) still drive Related and the model-mismatch guard unchanged,
// while Passages let Query rank on the sub-node section that actually answers a
// query on long, multi-section nodes.
type PassageEntry struct {
	NodePath    string    `json:"node_path"`
	HeadingPath string    `json:"heading_path"`
	Hash        string    `json:"hash"`
	Text        string    `json:"text"`
	Vector      []float64 `json:"vector"`
}

// Store is the flat vector index persisted at .okfctl/index.db. It records the
// embedder Model + Dim (the §8.5 reproducibility discipline) so a query can
// refuse a model-mismatched store, one Entry per concept node, and one
// PassageEntry per heading-delimited passage. Passages is additive and may be
// empty (a legacy index): Query falls back to Entries when it is.
type Store struct {
	Model    string         `json:"model"`
	Dim      int            `json:"dim"`
	Entries  []Entry        `json:"entries"`
	Passages []PassageEntry `json:"passages,omitempty"`
}

// contentHash keys re-embedding: a node whose title+body is unchanged since the
// last build keeps its prior vector.
func contentHash(n *okf.Node) string {
	title, _ := n.Frontmatter["title"].(string)
	sum := sha256.Sum256([]byte(title + "\x00" + n.Body))
	return hex.EncodeToString(sum[:])
}

// embedText is what a node contributes to the vector: its title plus body.
func embedText(n *okf.Node) string {
	title, _ := n.Frontmatter["title"].(string)
	return title + " " + n.Body
}

// passageContentHash keys per-passage re-embedding: a passage keyed by node title
// and its own text is not re-embedded when unchanged across a rebuild.
func passageContentHash(title, passageText string) string {
	sum := sha256.Sum256([]byte(title + "\x00" + passageText))
	return hex.EncodeToString(sum[:])
}

// passageEmbedText is what a passage contributes to its vector: the node title
// (for topical context — a bare section heading is often too terse to embed well)
// plus the passage text. This mirrors embedText prepending the title.
func passageEmbedText(title, passageText string) string {
	return title + " " + passageText
}

// BuildIndex embeds every concept node in b under embedder e, reusing an entry
// from prev when the node's content hash is unchanged and its vector has e's
// dim (no re-embed). A stored vector of any other length came from a different
// model that shares e's name, so it is re-embedded rather than mixed in (#299).
// It also builds an additive passage layer: each node body is split on markdown headings
// (chunkByHeadings) and every passage is embedded, again reusing an unchanged
// passage's prior vector. Entries and passages are sorted deterministically so
// the serialization is stable for a fixed embedder.
func BuildIndex(b *okf.Bundle, e Embedder, prev *Store) *Store {
	prevByPath := map[string]Entry{}
	prevPassageByKey := map[string]PassageEntry{}
	if prev != nil && prev.Model == e.Name() {
		for _, en := range prev.Entries {
			prevByPath[en.Path] = en
		}
		for _, p := range prev.Passages {
			prevPassageByKey[passageKey(p.NodePath, p.Hash)] = p
		}
	}

	paths := make([]string, 0, len(b.Nodes))
	for p := range b.Nodes {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	// Batch every text that actually needs embedding — whole-node and passage —
	// into a single Encode call so the plugin makes one pass over the embedder.
	var toEmbed []string
	entries := make([]Entry, 0, len(paths))
	passages := make([]PassageEntry, 0, len(paths))
	// pending records where each freshly-embedded vector lands: into an entry
	// (passageIdx < 0) or a passage slot.
	type slot struct {
		entryIdx   int
		passageIdx int
	}
	var pending []slot

	for _, p := range paths {
		n := b.Nodes[p]
		title, _ := n.Frontmatter["title"].(string)

		// Whole-node entry (unchanged: keep Related and the model guard intact).
		h := contentHash(n)
		entryIdx := len(entries)
		if old, ok := prevByPath[p]; ok && old.Hash == h && len(old.Vector) == e.Dim() {
			entries = append(entries, old) // unchanged: reuse vector
		} else {
			entries = append(entries, Entry{Path: p, Hash: h}) // vector filled below
			toEmbed = append(toEmbed, embedText(n))
			pending = append(pending, slot{entryIdx: entryIdx, passageIdx: -1})
		}

		// Additive passage layer.
		for _, ch := range chunkByHeadings(n.Body) {
			ph := passageContentHash(title, ch.Text)
			passageIdx := len(passages)
			if old, ok := prevPassageByKey[passageKey(p, ph)]; ok && len(old.Vector) == e.Dim() {
				passages = append(passages, old) // unchanged: reuse vector
				continue
			}
			passages = append(passages, PassageEntry{
				NodePath:    p,
				HeadingPath: ch.Heading,
				Hash:        ph,
				Text:        ch.Text,
			})
			toEmbed = append(toEmbed, passageEmbedText(title, ch.Text))
			pending = append(pending, slot{entryIdx: -1, passageIdx: passageIdx})
		}
	}

	if len(toEmbed) > 0 {
		vecs := e.Encode(toEmbed)
		for i, s := range pending {
			if s.passageIdx >= 0 {
				passages[s.passageIdx].Vector = vecs[i]
			} else {
				entries[s.entryIdx].Vector = vecs[i]
			}
		}
	}
	return &Store{Model: e.Name(), Dim: e.Dim(), Entries: entries, Passages: passages}
}

// passageKey identifies a passage for prev-store reuse: node path plus content
// hash. The hash already folds in the title and passage text, so a passage whose
// heading was renamed but text is otherwise identical still reuses its vector.
func passageKey(nodePath, hash string) string {
	return nodePath + "\x00" + hash
}

// The compact index format. index.db is okfctl's own derived cache, not part of
// OKF, so its layout is ours to choose. Version 1 is, all integers
// little-endian:
//
//	magic     8 bytes      "OKFCTLIX"
//	version   uint32       1
//	blocks    uint32       number of metadata blocks, B >= 1
//	lengths   B x uint64   byte length of each metadata block
//	metadata  B blocks     each one gzipped JSON
//	vectors   the rest     every vector's float64s, entries then passages, in
//	                       store order
//
// Block 0 holds {"model", "dim", "entries"}; every later block is a JSON array
// of up to passageBlockSize passages. Each entry and passage records its vector
// length as "n" in place of the vector itself. Vectors stay float64 so a
// reloaded index scores bit for bit like the one that was saved. Metadata is
// gzipped because passage text dominates it; the vectors are not, since
// float64 noise does not compress. Passages are split into blocks so Load can
// gunzip and parse them in parallel, which is most of its time.
//
// A file that does not start with the magic is read as the original JSON
// store, so an index written by an older okfctl keeps working until the next
// build rewrites it.
const (
	indexMagic         = "OKFCTLIX"
	indexFormatVersion = 1
	indexPrefixLen     = len(indexMagic) + 4 + 4
)

// passageBlockSize is the number of passages per metadata block. It is fixed
// so the same store always writes the same bytes; a variable only so a test
// can force many blocks out of a small fixture.
var passageBlockSize = 512

type entryMeta struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	N    int    `json:"n"`
}

type passageMeta struct {
	NodePath    string `json:"node_path"`
	HeadingPath string `json:"heading_path"`
	Hash        string `json:"hash"`
	Text        string `json:"text"`
	N           int    `json:"n"`
}

type headerMeta struct {
	Model   string      `json:"model"`
	Dim     int         `json:"dim"`
	Entries []entryMeta `json:"entries"`
}

// Save writes the store in the compact format. The output is deterministic for
// a given store: entries and passages are already sorted, the block size and
// compression level are fixed, and the gzip header carries no name or time.
func (s *Store) Save(path string) error {
	data, err := s.marshalCompact()
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644) //nolint:gosec // G306: the search index is a tool-managed cache file; 0o644 is intended
}

func gzipJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Store) marshalCompact() ([]byte, error) {
	h := headerMeta{Model: s.Model, Dim: s.Dim, Entries: make([]entryMeta, len(s.Entries))}
	for i, en := range s.Entries {
		h.Entries[i] = entryMeta{Path: en.Path, Hash: en.Hash, N: len(en.Vector)}
	}
	first, err := gzipJSON(h)
	if err != nil {
		return nil, err
	}
	blocks := [][]byte{first}
	for start := 0; start < len(s.Passages); start += passageBlockSize {
		chunk := s.Passages[start:min(start+passageBlockSize, len(s.Passages))]
		pm := make([]passageMeta, len(chunk))
		for i, p := range chunk {
			pm[i] = passageMeta{NodePath: p.NodePath, HeadingPath: p.HeadingPath, Hash: p.Hash, Text: p.Text, N: len(p.Vector)}
		}
		b, err := gzipJSON(pm)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, b)
	}

	// No capacity hint: append's growth is cheap next to embedding, and a size
	// computed from lengths is an overflow-shaped allocation.
	var out []byte
	out = append(out, indexMagic...)
	out = binary.LittleEndian.AppendUint32(out, indexFormatVersion)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(blocks))) //nolint:gosec // G115: one block per passageBlockSize passages, far below 2^32
	for _, b := range blocks {
		out = binary.LittleEndian.AppendUint64(out, uint64(len(b)))
	}
	for _, b := range blocks {
		out = append(out, b...)
	}
	put := func(v []float64) {
		for _, x := range v {
			out = binary.LittleEndian.AppendUint64(out, math.Float64bits(x))
		}
	}
	for _, en := range s.Entries {
		put(en.Vector)
	}
	for _, p := range s.Passages {
		put(p.Vector)
	}
	return out, nil
}

// Load reads a store from path, in the compact format or the original JSON.
func Load(path string) (*Store, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: reading the tool's own index path is intended
	if err != nil {
		return nil, err
	}
	return parseStore(data)
}

// parseStore decodes index bytes in the compact format or the original JSON.
func parseStore(data []byte) (*Store, error) {
	if bytes.HasPrefix(data, []byte(indexMagic)) {
		return unmarshalCompact(data)
	}
	var s Store
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

var errBadIndex = errors.New("search index is damaged; rebuild with 'okfctl-search index build'")

func gunzipJSON(b []byte, v any) error {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func unmarshalCompact(data []byte) (*Store, error) {
	if len(data) < indexPrefixLen {
		return nil, fmt.Errorf("%w (truncated header)", errBadIndex)
	}
	if v := binary.LittleEndian.Uint32(data[len(indexMagic):]); v != indexFormatVersion {
		return nil, fmt.Errorf("search index format version %d is not supported by this okfctl; rebuild with 'okfctl-search index build'", v)
	}
	nBlocks := uint64(binary.LittleEndian.Uint32(data[len(indexMagic)+4:]))
	rest := data[indexPrefixLen:]
	if nBlocks == 0 || nBlocks > uint64(len(rest))/8 {
		return nil, fmt.Errorf("%w (bad metadata block count %d)", errBadIndex, nBlocks)
	}
	table := rest[:8*nBlocks]
	rest = rest[8*nBlocks:]
	blocks := make([][]byte, nBlocks)
	for i := range blocks {
		n := binary.LittleEndian.Uint64(table[8*i:])
		if n > uint64(len(rest)) {
			return nil, fmt.Errorf("%w (truncated metadata)", errBadIndex)
		}
		blocks[i], rest = rest[:n], rest[n:]
	}
	vecBytes := rest

	// The metadata blocks are independent; decode them concurrently, at most
	// GOMAXPROCS at a time so a damaged block count cannot fan out unbounded.
	var h headerMeta
	parts := make([][]passageMeta, nBlocks-1)
	errs := make([]error, nBlocks)
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i := range blocks {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if i == 0 {
				errs[i] = gunzipJSON(blocks[0], &h)
			} else {
				errs[i] = gunzipJSON(blocks[i], &parts[i-1])
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("%w (%w)", errBadIndex, err)
		}
	}

	if len(vecBytes)%8 != 0 {
		return nil, fmt.Errorf("%w (vector block is %d bytes, not a multiple of 8)", errBadIndex, len(vecBytes))
	}
	total := len(vecBytes) / 8
	want := 0
	claim := func(n int) error {
		if n < 0 || n > total-want {
			return fmt.Errorf("%w (vector lengths exceed the vector block)", errBadIndex)
		}
		want += n
		return nil
	}
	for _, en := range h.Entries {
		if err := claim(en.N); err != nil {
			return nil, err
		}
	}
	nPassages := 0
	for _, part := range parts {
		nPassages += len(part)
		for _, p := range part {
			if err := claim(p.N); err != nil {
				return nil, err
			}
		}
	}
	if want != total {
		return nil, fmt.Errorf("%w (%d floats stored, %d described)", errBadIndex, total, want)
	}

	// One backing array for every vector; each record gets a capped slice of it.
	floats := make([]float64, total)
	for i := range floats {
		floats[i] = math.Float64frombits(binary.LittleEndian.Uint64(vecBytes[8*i:]))
	}
	next := func(n int) []float64 {
		v := floats[:n:n]
		floats = floats[n:]
		return v
	}
	s := &Store{Model: h.Model, Dim: h.Dim, Entries: make([]Entry, len(h.Entries))}
	for i, en := range h.Entries {
		s.Entries[i] = Entry{Path: en.Path, Hash: en.Hash, Vector: next(en.N)}
	}
	if nPassages > 0 {
		s.Passages = make([]PassageEntry, 0, nPassages)
	}
	for _, part := range parts {
		for _, p := range part {
			s.Passages = append(s.Passages, PassageEntry{NodePath: p.NodePath, HeadingPath: p.HeadingPath, Hash: p.Hash, Text: p.Text, Vector: next(p.N)})
		}
	}
	return s, nil
}
