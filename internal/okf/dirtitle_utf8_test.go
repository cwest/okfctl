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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestDirTitle_FirstRune pins that dirTitle upper-cases the first RUNE of the
// base name, not the first byte: slicing a multi-byte lead byte off on its own
// turns it into U+FFFD and orphans the continuation byte.
func TestDirTitle_FirstRune(t *testing.T) {
	cases := map[string]string{
		"wine/red":     "Red",
		"café":         "Café",
		"über":         "Über",
		"a/über":       "Über",
		"🍷notes":       "🍷notes",
		"ßeta":         "ßeta", // ToUpper('ß') has no single-rune mapping: unchanged
		"élan/ñandú":   "Ñandú",
		"x":            "X",
		"already/Done": "Done",
	}
	for in, want := range cases {
		got := dirTitle(in)
		if got != want {
			t.Errorf("dirTitle(%q) = %q, want %q", in, got, want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("dirTitle(%q) = %q is not valid UTF-8", in, got)
		}
	}
}

// TestWriteIndex_NonASCIIDirNames_ValidUTF8 builds indexes for a bundle whose
// directories start with multi-byte runes and asserts every generated index.md
// is valid UTF-8, the headings and parent entries carry the upper-cased rune,
// link targets keep the on-disk name byte-for-byte, and index check agrees.
func TestWriteIndex_NonASCIIDirNames_ValidUTF8(t *testing.T) {
	dir := t.TempDir()
	_ = Scaffold(dir)
	writeNodeFM(t, dir, "über/note.md", "concept", "Note", "")
	writeNodeFM(t, dir, "🍷notes/pour.md", "concept", "Pour", "")
	writeNodeFM(t, dir, "café/menu.md", "concept", "Menu", "")
	writeNodeFM(t, dir, "wine/red/nebbiolo.md", "concept", "Nebbiolo", "")

	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteIndex(b); err != nil {
		t.Fatal(err)
	}

	read := func(rel string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		if !utf8.Valid(raw) {
			t.Fatalf("%s is not valid UTF-8:\n%q", rel, raw)
		}
		return string(raw)
	}

	for _, d := range IndexDirs(b) {
		rel := "index.md"
		if d != "" {
			rel = d + "/index.md"
		}
		read(rel)
	}

	headings := map[string]string{
		"über/index.md":     "# Über\n",
		"🍷notes/index.md":   "# 🍷notes\n",
		"café/index.md":     "# Café\n",
		"wine/red/index.md": "# Red\n",
	}
	for rel, h := range headings {
		if got := read(rel); !strings.HasPrefix(got, h) {
			t.Errorf("%s heading: want prefix %q, got:\n%s", rel, h, got)
		}
	}

	root := read("index.md")
	for _, entry := range []string{
		"* [Über](über/) (1 concept · concept)",
		"* [🍷notes](🍷notes/)",
		"* [Café](café/)",
	} {
		if !strings.Contains(root, entry) {
			t.Errorf("root index missing entry %q:\n%s", entry, root)
		}
	}
	if !strings.Contains(root, "](\xc3\xbcber/)") {
		t.Errorf("root index link target bytes for über/ changed:\n%q", root)
	}

	b2, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ok, msg := IndexInSync(b2); !ok {
		t.Fatalf("IndexInSync after build = false: %s", msg)
	}
}
