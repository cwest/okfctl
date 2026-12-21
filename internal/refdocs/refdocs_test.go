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

package refdocs

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// repoRoot is the module root, two levels above this package.
const repoRoot = "../.."

func readGoreleaser(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestShippedBinaries_ReadsBuildsInOrder(t *testing.T) {
	yml := []byte(`version: 2
builds:
  - id: a
    binary: okfctl
  - id: b
    main: ./cmd/okfctl-search
    binary: okfctl-search
  - id: c
    binary: okfctl-search
archives:
  - id: x
`)
	got, err := ShippedBinaries(yml)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"okfctl", "okfctl-search"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ShippedBinaries = %v, want %v (deduped, file order)", got, want)
	}
}

// A goreleaser build with no `binary:` key ships a binary named after its id
// (goreleaser's default), so the id is what reaches users.
func TestShippedBinaries_DefaultsBinaryToID(t *testing.T) {
	got, err := ShippedBinaries([]byte("builds:\n  - id: okfctl-extra\n    main: ./cmd/okfctl-extra\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"okfctl-extra"}) {
		t.Errorf("ShippedBinaries = %v, want [okfctl-extra]", got)
	}
}

func TestShippedBinaries_RejectsNoBuilds(t *testing.T) {
	if _, err := ShippedBinaries([]byte("version: 2\n")); err == nil {
		t.Error("want an error for a goreleaser file with no builds, got nil")
	}
}

// The real release config ships okfctl and okfctl-search, and not okfctl-api.
func TestShippedBinaries_RealConfig(t *testing.T) {
	got, err := ShippedBinaries(readGoreleaser(t))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"okfctl", "okfctl-search"}) {
		t.Errorf("ShippedBinaries(.goreleaser.yaml) = %v, want [okfctl okfctl-search]", got)
	}
}

func TestPath(t *testing.T) {
	for bin, want := range map[string]string{
		"okfctl":        "docs/commands/README.md",
		"okfctl-search": "docs/commands/okfctl-search.md",
	} {
		if got := Path(bin); got != want {
			t.Errorf("Path(%q) = %q, want %q", bin, got, want)
		}
	}
}

// A binary the release ships but no command tree is registered for cannot get
// a reference page, so Generate must refuse rather than skip it silently.
func TestGenerate_UnregisteredBinaryFails(t *testing.T) {
	_, err := Generate("okfctl-not-registered")
	if err == nil || !strings.Contains(err.Error(), "okfctl-not-registered") {
		t.Errorf("Generate(unregistered) err = %v, want an error naming the binary", err)
	}
}

func TestGenerate_PluginReferenceCoversItsTree(t *testing.T) {
	ref, err := Generate("okfctl-search")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# okfctl-search command reference\n",
		"\n## okfctl-search\n",
		"\n### okfctl-search index build\n",
		"\n## okfctl-search related\n",
		"--semantic string",
		"--embedder string",
	} {
		if !strings.Contains(ref, want) {
			t.Errorf("okfctl-search reference is missing %q", want)
		}
	}
	if !strings.HasSuffix(ref, "\n") || strings.HasSuffix(ref, "\n\n") {
		t.Error("reference must end with exactly one newline (end-of-file-fixer agrees)")
	}
}

func TestGenerate_IsDeterministic(t *testing.T) {
	for _, bin := range []string{"okfctl", "okfctl-search"} {
		a, err := Generate(bin)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := Generate(bin)
		if a != b {
			t.Errorf("Generate(%q) is not deterministic", bin)
		}
	}
}

// TestCommandReference_NoDrift is the CI drift gate for EVERY binary the
// release ships, read from .goreleaser.yaml. Each committed reference must
// equal a fresh render of that binary's cobra tree; a new build entry with no
// registered tree or no committed reference fails here too.
func TestCommandReference_NoDrift(t *testing.T) {
	bins, err := ShippedBinaries(readGoreleaser(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, bin := range bins {
		t.Run(bin, func(t *testing.T) {
			generated, err := Generate(bin)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(repoRoot, Path(bin))
			committed, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read committed reference for %s: %v\nRegenerate with: go run ./cmd/gendocs", bin, err)
			}
			if string(committed) != generated {
				t.Errorf("committed reference %s is out of date with the %s command tree.\n"+
					"Regenerate it with:\n\n    go run ./cmd/gendocs\n\n"+
					"(or: go generate ./cmd). Never hand-edit the committed file.", Path(bin), bin)
			}
		})
	}
}

// TestSchemas_NoDrift is the CI drift gate for the published JSON Schemas.
// Each committed copy under site/public/schemas/v1/ must equal a fresh
// render from the Go types, so a payload type that changes without a
// regenerate fails here. A stray file in the directory (a command that lost
// its schema) fails too.
func TestSchemas_NoDrift(t *testing.T) {
	files, err := SchemaFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 2 {
		t.Fatalf("SchemaFiles returned %d files, want one per command plus all.schema.json", len(files))
	}
	for path, generated := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			committed, err := os.ReadFile(filepath.Join(repoRoot, path))
			if err != nil {
				t.Fatalf("read committed schema %s: %v\nRegenerate with: go run ./cmd/gendocs", path, err)
			}
			if string(committed) != string(generated) {
				t.Errorf("committed schema %s is out of date with the Go types.\n"+
					"Regenerate it with:\n\n    go run ./cmd/gendocs\n\n"+
					"Never hand-edit the committed file.", path)
			}
		})
	}
	entries, err := os.ReadDir(filepath.Join(repoRoot, SchemaDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if _, ok := files[SchemaDir+"/"+e.Name()]; !ok {
			t.Errorf("%s/%s is not a generated schema: delete it, or run go run ./cmd/gendocs", SchemaDir, e.Name())
		}
	}
}

func TestSchemaFiles_OnePerCommandPlusAll(t *testing.T) {
	files, err := SchemaFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"site/public/schemas/v1/all.schema.json",
		"site/public/schemas/v1/lint.schema.json",
		"site/public/schemas/v1/eval-transparency.schema.json",
		"site/public/schemas/v1/graph-export.schema.json",
	} {
		if _, ok := files[want]; !ok {
			t.Errorf("SchemaFiles has no %s", want)
		}
	}
}
