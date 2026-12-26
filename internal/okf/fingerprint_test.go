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
	"sort"
	"strings"
	"testing"
	"time"
)

func mustFingerprint(t *testing.T, root string, opts ...LoadOption) string {
	t.Helper()
	fp, err := Fingerprint(root, opts...)
	if err != nil {
		t.Fatalf("Fingerprint: %v", err)
	}
	return fp
}

// bump rewrites rel with content and moves its mtime forward, so a same-size
// edit is still a different (size, mtime) pair on any filesystem clock.
func bump(t *testing.T, dir, rel, content string) {
	t.Helper()
	writeFile(t, dir, rel, content)
	p := filepath.Join(dir, filepath.FromSlash(rel))
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
}

// An unchanged bundle fingerprints the same every time (the negative control
// the live servers rely on to never reload an untouched bundle).
func TestFingerprint_StableForUnchangedBundle(t *testing.T) {
	dir := vendoredBundle(t)
	a, b := mustFingerprint(t, dir), mustFingerprint(t, dir)
	if a == "" || a != b {
		t.Fatalf("fingerprint not stable: %q vs %q", a, b)
	}
}

// Positive controls: every input Load reads moves the fingerprint, and so does
// every change to the path set the §6 resolver consults.
func TestFingerprint_ChangesWithEveryLoadInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, dir string)
	}{
		{"concept edited", func(t *testing.T, dir string) {
			bump(t, dir, "wine/tannin.md", "---\ntype: Reference\ntitle: Tannin!\n---\n# Tannin\n\nSee [acidity](acidity.md).\n")
		}},
		{"same-size concept edit", func(t *testing.T, dir string) {
			bump(t, dir, "wine/acidity.md", "---\ntype: Reference\ntitle: Acidiyt\n---\n# Acidity\n")
		}},
		{"concept added", func(t *testing.T, dir string) {
			writeFile(t, dir, "wine/oak.md", "---\ntype: Reference\n---\n# Oak\n")
		}},
		{"concept removed", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "wine/acidity.md")); err != nil {
				t.Fatal(err)
			}
		}},
		{"reserved index edited (§8)", func(t *testing.T, dir string) {
			bump(t, dir, "index.md", "---\ntype: Index\n---\n# KB edited\n")
		}},
		{"reserved log edited", func(t *testing.T, dir string) {
			bump(t, dir, "log.md", "# Log\n\n- entry\n")
		}},
		{"non-concept added (§3.2 rule 2)", func(t *testing.T, dir string) {
			writeFile(t, dir, "notes/plain.md", "# no frontmatter\n")
		}},
		{".okf sidecar written (§12)", func(t *testing.T, dir string) {
			writeFile(t, dir, ".okf", "okf_version: 0.1\n")
		}},
		{"asset added (§3.2 rule 3, a link target)", func(t *testing.T, dir string) {
			writeFile(t, dir, "wine/label.png", "png")
		}},
		{"empty directory added", func(t *testing.T, dir string) {
			if err := os.MkdirAll(filepath.Join(dir, "grapes"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := vendoredBundle(t)
			before := mustFingerprint(t, dir)
			tc.edit(t, dir)
			if after := mustFingerprint(t, dir); after == before {
				t.Fatalf("fingerprint did not change after %s", tc.name)
			}
		})
	}
}

// Negative controls: what Load never reads never moves the fingerprint. A
// dot-path is not part of the bundle (§3.2 rule 4), a skip-listed directory is
// pruned (DefaultSkipDirs), and an asset's bytes are never read (§3.2 rule 3).
func TestFingerprint_IgnoresWhatLoadIgnores(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, dir string)
	}{
		{"dot directory file", func(t *testing.T, dir string) {
			writeFile(t, dir, ".git/HEAD", "ref: refs/heads/main\n")
		}},
		{"dot file .md", func(t *testing.T, dir string) {
			writeFile(t, dir, "wine/.draft.md", "---\ntype: Concept\n---\n")
		}},
		{"file inside a skip-listed directory", func(t *testing.T, dir string) {
			bump(t, dir, "tool/venv/lib/python3.12/site-packages/somepkg/README.md", "---\ntype: Readme\n---\nchanged\n")
		}},
		{"new file under dist", func(t *testing.T, dir string) {
			writeFile(t, dir, "dist/more.md", "---\ntype: Generated\n---\n")
		}},
		{"asset bytes rewritten", func(t *testing.T, dir string) {
			writeFile(t, dir, "wine/label.png", "png")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := vendoredBundle(t)
			if tc.name == "asset bytes rewritten" {
				writeFile(t, dir, "wine/label.png", "first")
			}
			before := mustFingerprint(t, dir)
			tc.edit(t, dir)
			if after := mustFingerprint(t, dir); after != before {
				t.Fatalf("fingerprint changed after %s, which Load never reads", tc.name)
			}
		})
	}
}

// WithNoIgnore restores the full walk for Load, so it must for the fingerprint
// too: a skip-listed file Load now reads moves it.
func TestFingerprint_NoIgnoreWatchesSkippedDirs(t *testing.T) {
	dir := vendoredBundle(t)
	before := mustFingerprint(t, dir, WithNoIgnore())
	bump(t, dir, "dist/generated.md", "---\ntype: Generated\n---\n# regenerated\n")
	if after := mustFingerprint(t, dir, WithNoIgnore()); after == before {
		t.Fatal("fingerprint with WithNoIgnore did not change after a dist/ edit Load reads")
	}
}

// The fingerprint covers exactly the Markdown files Load reads: the same walk
// produces both, so the two can never disagree about scope.
func TestFingerprint_CoversExactlyTheFilesLoadReads(t *testing.T) {
	dir := vendoredBundle(t)
	writeFile(t, dir, "notes/plain.md", "# no frontmatter\n")
	writeFile(t, dir, ".hidden/x.md", "---\ntype: Concept\n---\n")
	for _, opts := range [][]LoadOption{nil, {WithNoIgnore()}} {
		b, err := Load(dir, opts...)
		if err != nil {
			t.Fatal(err)
		}
		var loaded []string
		for _, m := range []map[string]*Node{b.Nodes, b.NonConcepts, b.Reserved} {
			for p := range m {
				loaded = append(loaded, p)
			}
		}
		sort.Strings(loaded)
		entries, err := fingerprintEntries(dir, opts...)
		if err != nil {
			t.Fatal(err)
		}
		var read []string
		for _, e := range entries {
			if e.kind == 'm' {
				read = append(read, e.rel)
			}
		}
		sort.Strings(read)
		if strings.Join(read, ",") != strings.Join(loaded, ",") {
			t.Errorf("opts %v: fingerprint reads %v, Load reads %v", opts, read, loaded)
		}
	}
}

// A root that does not exist is an error, as it is for Load.
func TestFingerprint_MissingRootIsAnError(t *testing.T) {
	if _, err := Fingerprint(filepath.Join(t.TempDir(), "gone")); err == nil {
		t.Fatal("Fingerprint of a missing root returned no error")
	}
}
