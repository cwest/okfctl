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

package okf_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	iokf "github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/pkg/okf"
)

// fixtures are the repo's own test bundles: a conforming one, one with an
// unparseable frontmatter block (a §11.1 conformance failure), one with an unknown
// type (§4.1: it must pass), a non-concept (§3.2 rule 2: a warning, never a
// failure), and the curation-health bundle with lint findings to compare.
var fixtures = []string{
	"../../testdata/good-bundle",
	"../../testdata/bad-frontmatter",
	"../../testdata/unknown-type",
	"../../testdata/no-type",
	"../../testdata/transcripts/curation-health/mykb",
}

// load opens one fixture through both the facade and internal/okf, so every
// parity test compares two independent loads of the same tree.
func load(t *testing.T, dir string) (*okf.Bundle, *iokf.Bundle) {
	t.Helper()
	pub, err := okf.Load(dir)
	if err != nil {
		t.Fatalf("okf.Load(%s): %v", dir, err)
	}
	in, err := iokf.Load(dir)
	if err != nil {
		t.Fatalf("internal Load(%s): %v", dir, err)
	}
	return pub, in
}

func TestFacade_LoadParity(t *testing.T) {
	for _, dir := range fixtures {
		pub, in := load(t, dir)
		w := okf.Internal(pub)
		if !reflect.DeepEqual(w.Nodes, in.Nodes) || !reflect.DeepEqual(w.NonConcepts, in.NonConcepts) ||
			!reflect.DeepEqual(w.Reserved, in.Reserved) {
			t.Errorf("%s: Load through the facade differs from internal/okf", dir)
		}
		if pub.Root() != in.Root || pub.OkfVersion() != in.OkfVersion || pub.DeclaredOkfVersion() != in.DeclaredOkfVersion ||
			!reflect.DeepEqual(pub.SkippedDirs(), in.SkippedDirs) || !reflect.DeepEqual(pub.EscapedSymlinks(), in.EscapedSymlinks) {
			t.Errorf("%s: a Bundle accessor differs from internal/okf", dir)
		}
	}
}

func TestFacade_LoadErrorParity(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	b, err := okf.Load(missing)
	_, ierr := iokf.Load(missing)
	if b != nil || err == nil || ierr == nil || err.Error() != ierr.Error() {
		t.Fatalf("Load(missing) = %v, %v; internal err %v", b, err, ierr)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Load(missing) error %v does not wrap fs.ErrNotExist", err)
	}
}

// The accessors return copies, so a caller cannot change what the next
// function in this package sees.
func TestFacade_BundleSlicesAreCopies(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := b.SkippedDirs()
	if len(got) != 1 {
		t.Fatalf("SkippedDirs = %v, want [node_modules]", got)
	}
	got[0] = "changed"
	if b.SkippedDirs()[0] != "node_modules" {
		t.Fatal("changing the slice SkippedDirs returned changed the bundle")
	}
}

func TestFacade_LoadWithNoIgnoreParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	pub, err := okf.Load(dir, okf.WithNoIgnore())
	if err != nil {
		t.Fatal(err)
	}
	in, err := iokf.Load(dir, iokf.WithNoIgnore())
	if err != nil {
		t.Fatal(err)
	}
	if len(pub.SkippedDirs()) != 0 || !reflect.DeepEqual(pub.SkippedDirs(), in.SkippedDirs) {
		t.Errorf("Load(WithNoIgnore).SkippedDirs = %v, internal = %v", pub.SkippedDirs(), in.SkippedDirs)
	}
}

// TestFacade_ValidateParity_Section11_1 compares the conformance findings
// (OKF v0.3 §11.1) and the §3.2 rule 2 non-concept warnings.
func TestFacade_ValidateParity_Section11_1(t *testing.T) {
	sawFinding := false
	for _, dir := range fixtures {
		pub, in := load(t, dir)
		got, want := okf.Validate(pub), iokf.Validate(in)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: Validate = %v, internal = %v", dir, got, want)
		}
		sawFinding = sawFinding || len(got) > 0
		if g, w := okf.ValidateWarnings(pub), iokf.ValidateWarnings(in); !reflect.DeepEqual(g, w) {
			t.Errorf("%s: ValidateWarnings = %v, internal = %v", dir, g, w)
		}
	}
	// Positive control: parity over empty results only would prove nothing.
	if !sawFinding {
		t.Fatal("no fixture produced a Validate finding; the parity check is vacuous")
	}
}

func TestFacade_LintParity(t *testing.T) {
	sawFinding := false
	for _, dir := range fixtures {
		pub, in := load(t, dir)
		for _, opts := range []okf.LintOptions{{}, {CoverageThreshold: 1, Checks: okf.OptionalLintChecks()}} {
			got, want := okf.Lint(pub, opts), iokf.Lint(in, opts)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s %+v: Lint differs from internal/okf", dir, opts)
			}
			sawFinding = sawFinding || len(got) > 0
		}
	}
	if !sawFinding {
		t.Fatal("no fixture produced a Lint finding; the parity check is vacuous")
	}
}

func TestFacade_AnalyzeParity(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1797800000") // one clock for both runs
	for _, dir := range fixtures {
		pub, in := load(t, dir)
		for _, opts := range []okf.AnalyzeOptions{okf.DefaultAnalyzeOptions(), {}} {
			if got, want := okf.Analyze(pub, opts), iokf.Analyze(in, opts); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: Analyze differs from internal/okf", dir)
			}
		}
	}
}

func TestFacade_BuildGraphParity(t *testing.T) {
	sawEdge := false
	for _, dir := range fixtures {
		pub, in := load(t, dir)
		got, want := okf.BuildGraph(pub), iokf.BuildGraph(in)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: BuildGraph differs from internal/okf", dir)
		}
		sawEdge = sawEdge || len(got.Edges) > 0
	}
	if !sawEdge {
		t.Fatal("no fixture produced a graph edge; the parity check is vacuous")
	}
}

func TestFacade_SearchParity(t *testing.T) {
	sawHit := false
	for _, dir := range fixtures {
		pub, in := load(t, dir)
		for _, f := range []okf.SearchField{okf.FieldAny, okf.FieldTitle, okf.FieldTag, okf.FieldType, okf.FieldBody} {
			for _, q := range []string{"tannin", "reference", "a", ""} {
				got, want := okf.Search(pub, q, f), iokf.Search(in, q, f)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s: Search(%q, %q) differs from internal/okf", dir, q, f)
				}
				sawHit = sawHit || len(got) > 0
			}
		}
	}
	if !sawHit {
		t.Fatal("no fixture produced a Search hit; the parity check is vacuous")
	}
}

func TestFacade_NeighborhoodParity(t *testing.T) {
	pub, in := load(t, "../../testdata/good-bundle")
	for _, start := range []string{"wine/tannin.md", "wine/acidity.md", "missing.md"} {
		for _, depth := range []int{0, 1, 2} {
			g, gok := okf.Neighborhood(pub, start, depth)
			w, wok := iokf.Neighborhood(in, start, depth)
			if gok != wok || !reflect.DeepEqual(g, w) {
				t.Errorf("Neighborhood(%q, %d) differs from internal/okf", start, depth)
			}
		}
	}
	if got, ok := okf.Neighborhood(pub, "wine/tannin.md", 1); !ok || len(got) == 0 {
		t.Fatal("tannin has no neighbors; the parity check is vacuous")
	}
}

// TestFacade_ReadOnly runs every facade function over a copy of each fixture
// and asserts the tree is byte-identical afterwards: the facade exports the
// read path only (ADR 0010).
func TestFacade_ReadOnly(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1797800000")
	for _, src := range fixtures {
		dir := t.TempDir()
		copyTree(t, src, dir)
		before := treeHash(t, dir)
		b, err := okf.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		okf.Validate(b)
		okf.ValidateWarnings(b)
		okf.Lint(b, okf.LintOptions{Checks: okf.OptionalLintChecks()})
		okf.Analyze(b, okf.DefaultAnalyzeOptions())
		okf.BuildGraph(b)
		okf.Search(b, "tannin", okf.FieldAny)
		for _, n := range okf.BuildGraph(b).Nodes {
			okf.Neighborhood(b, n.Path, 2)
		}
		if after := treeHash(t, dir); after != before {
			t.Errorf("%s: the facade changed the bundle on disk", src)
		}
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		data, err := os.ReadFile(p) //nolint:gosec // G304: test fixture
		if err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o644) //nolint:gosec // G306: test copy
	})
	if err != nil {
		t.Fatal(err)
	}
}

// treeHash hashes every path and file body under dir, so an added, removed,
// or edited file changes the result.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	var paths []string
	if err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		paths = append(paths, p)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		h.Write([]byte(p + "\x00"))
		if data, err := os.ReadFile(p); err == nil { //nolint:gosec // G304: test tree
			h.Write(data)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
