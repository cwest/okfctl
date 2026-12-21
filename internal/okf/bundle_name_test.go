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
	"testing"
)

func loadNamed(t *testing.T, base, rootIndex string) *Bundle {
	t.Helper()
	dir := filepath.Join(t.TempDir(), base)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if rootIndex != "" {
		if err := os.WriteFile(filepath.Join(dir, "index.md"), []byte(rootIndex), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// §8.1: the bundle-root index.md title is the bundle's display name.
func TestBundleName_Section8_1_DeclaredTitleWins(t *testing.T) {
	b := loadNamed(t, "acme-kb", "---\nokf_version: \"0.3\"\ntitle: Acme retail analytics\n---\n\n# Acme\n")
	if got := BundleName(b); got != "Acme retail analytics" {
		t.Errorf("BundleName = %q, want the declared title", got)
	}
}

// Negative control: no title (or no frontmatter at all, or a blank or
// non-string title) falls back to the directory's base name.
func TestBundleName_Section8_1_FallsBackToDirectoryName(t *testing.T) {
	for name, idx := range map[string]string{
		"no index":       "",
		"no frontmatter": "# Knowledge\n",
		"version only":   "---\nokf_version: \"0.3\"\n---\n\n# Knowledge\n",
		"blank title":    "---\ntitle: \"  \"\n---\n",
		"list title":     "---\ntitle: [a, b]\n---\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := BundleName(loadNamed(t, "knowledge", idx)); got != "knowledge" {
				t.Errorf("BundleName = %q, want the directory name %q", got, "knowledge")
			}
		})
	}
}

// A title spread over lines is one display name: whitespace collapses.
func TestBundleName_CollapsesWhitespace(t *testing.T) {
	b := loadNamed(t, "x", "---\ntitle: |\n  Wine\n  notes\n---\n")
	if got := BundleName(b); got != "Wine notes" {
		t.Errorf("BundleName = %q, want %q", got, "Wine notes")
	}
}

// A nested index.md carries no bundle metadata (§8.1 is bundle-root only), so
// its title never names the bundle.
func TestBundleName_Section8_1_NestedIndexIgnored(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "outer")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "index.md"), []byte("---\ntitle: Nested\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := BundleName(b); got != "outer" {
		t.Errorf("BundleName = %q, want %q", got, "outer")
	}
}

// A relative root such as "." names the directory it resolves to, never ".".
func TestBundleName_RelativeRootUsesResolvedName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "here-kb")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	b, err := Load(".")
	if err != nil {
		t.Fatal(err)
	}
	if got := BundleName(b); got != "here-kb" {
		t.Errorf("BundleName = %q, want %q", got, "here-kb")
	}
}
