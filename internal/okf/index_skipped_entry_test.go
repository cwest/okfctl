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
)

// skippedEntryBundle writes a bundle with authored content under build/ (a
// DefaultSkipDirs name, nested two deep so the subtree total renders) and a
// guides/ node, then builds the index with the full walk and adds a curator
// description to the build/ line. It returns the root.
func skippedEntryBundle(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "log.md", "# Change Log\n")
	writeFile(t, dir, "build/make.md", "---\ntype: Concept\ntitle: Make\n---\n\nBody.\n")
	writeFile(t, dir, "build/ci/runner.md", "---\ntype: Tool\ntitle: Runner\n---\n\nBody.\n")
	writeFile(t, dir, "guides/start.md", "---\ntype: Concept\ntitle: Start\n---\n\nBody.\n")
	full, err := Load(dir, WithNoIgnore())
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteIndex(full); err != nil {
		t.Fatal(err)
	}
	idx := filepath.Join(dir, "index.md")
	src, err := os.ReadFile(idx)
	if err != nil {
		t.Fatal(err)
	}
	bare := "* [Build](build/) (1 concept · Concept) · 2 in subtree"
	if !strings.Contains(string(src), bare) {
		t.Fatalf("fixture: no bare build/ line:\n%s", src)
	}
	described := strings.Replace(string(src), "* [Build](build/)", "* [Build](build/) - Build tools.", 1)
	if err := os.WriteFile(idx, []byte(described), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// OKF v0.3 §8: the subdirectory description is curator-owned. A render under
// the default walk, which does not read build/, keeps the entry the index
// already carries for it byte for byte, so it equals the full-walk render.
func TestRenderDirIndex_DefaultWalkKeepsListedSkippedEntry(t *testing.T) {
	dir := skippedEntryBundle(t)
	full, err := Load(dir, WithNoIgnore())
	if err != nil {
		t.Fatal(err)
	}
	def, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(def.SkippedDirs) != 1 || def.SkippedDirs[0] != "build" {
		t.Fatalf("SkippedDirs = %v, want [build]", def.SkippedDirs)
	}
	want := RenderDirIndex(full, "")
	got := RenderDirIndex(def, "")
	if got != want {
		t.Fatalf("default render differs from full-walk render:\nGOT:\n%s\nWANT:\n%s", got, want)
	}
	if !strings.Contains(got, "* [Build](build/) - Build tools. (1 concept · Concept) · 2 in subtree\n") {
		t.Fatalf("described build/ line not kept:\n%s", got)
	}
	if ok, report := IndexInSync(def); !ok {
		t.Fatalf("default walk reports the kept entry as drift: %s", report)
	}
	// build/ itself carries an index only under the full walk. The default
	// walk neither writes nor prunes it: build/ is not walked, so its
	// index.md is not in Reserved.
	if _, ok := def.Reserved["build/index.md"]; ok {
		t.Fatal("default walk read build/index.md")
	}
}

// Negative control: a skipped directory the index does not list gains no
// entry, and its parent gains no index (vendored content never enters).
func TestRenderDirIndex_DefaultWalkAddsNoUnlistedSkippedEntry(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "guides/start.md", "---\ntype: Concept\ntitle: Start\n---\n")
	writeFile(t, dir, "web/node_modules/pkg/README.md", "---\ntype: Readme\n---\n")
	writeFile(t, dir, "index.md", "# Knowledge Base\n\n## Subdirectories\n\n* [Guides](guides/) (1 concept · Concept)\n")
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := keptSkippedEntries(b); len(got) != 0 {
		t.Fatalf("keptSkippedEntries = %v, want none", got)
	}
	for _, d := range IndexDirs(b) {
		if d == "web" || strings.HasPrefix(d, "web/") {
			t.Fatalf("IndexDirs includes %q for a dir holding only a skipped subtree", d)
		}
	}
	if got := RenderDirIndex(b, ""); strings.Contains(got, "web/") || strings.Contains(got, "node_modules") {
		t.Fatalf("render invented an entry:\n%s", got)
	}
}

// A listed entry whose directory is gone is not kept: the directory is no
// longer skipped (it is not there to skip), so the entry drops as before.
func TestRenderDirIndex_RemovedSkippedDirEntryDrops(t *testing.T) {
	dir := skippedEntryBundle(t)
	if err := os.RemoveAll(filepath.Join(dir, "build")); err != nil {
		t.Fatal(err)
	}
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := RenderDirIndex(b, ""); strings.Contains(got, "build/") {
		t.Fatalf("entry for a removed dir kept:\n%s", got)
	}
}

// keptEntryConceptCount reads the subtree total when present, else the own
// count, else 0 (a bare or --no-shape entry).
func TestKeptEntryConceptCount(t *testing.T) {
	cases := map[string]int{
		"* [Build](build/) - Tools. (1 concept · Concept) · 4 in subtree": 4,
		"* [Build](build/) (3 concepts · Concept, Tool)":                  3,
		"* [Build](build/) (0 concepts) · 2 in subtree":                   2,
		"* [Build](build/) - Tools (draft)":                               0,
		"* [Build](build/)":                                               0,
	}
	for line, want := range cases {
		if got := keptEntryConceptCount(line); got != want {
			t.Errorf("keptEntryConceptCount(%q) = %d, want %d", line, got, want)
		}
	}
}
