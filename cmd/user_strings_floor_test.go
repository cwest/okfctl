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

package cmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// floorWord matches "floor" or "floors" as a word of its own, and inside a
// flag or field name (decay-floor, decay_floor), but not inside a longer word
// such as "flooring". The OKF spec never says "floor": its word for a bundle
// that meets its rules is "conformant" (OKF v0.3 §11.1), and a numeric lower
// limit is a minimum.
var floorWord = regexp.MustCompile(`(?i)(?:^|[^a-z])floors?(?:[^a-z]|$)`)

// deprecatedFloorNames are the old names kept working after the rename, each
// still a literal in the source that registers it. Nothing else a reader sees
// may say "floor".
var deprecatedFloorNames = map[string]bool{
	"grade-vocabulary-floor": true, // eval transparency --grade-vocabulary-floor
	"isolation-floor":        true, // lint --isolation-floor
	"decay-floor":            true, // okfctl-search --decay-floor
	"decay_floor":            true, // /api/v1/search and okf_semantic_search
	`json:"decay_floor"`:     true, // the okf_semantic_search argument
}

// TestUserStrings_NoFloor walks every non-test Go file that ships in a binary
// and fails on a string literal that says "floor": help text, flag usage,
// findings, errors, and report lines. It also reads the doc comments of
// pkg/okf, which pkg.go.dev publishes.
func TestUserStrings_NoFloor(t *testing.T) {
	root := filepath.Join("..")
	files := shippedGoFiles(t, root, "cmd", "internal", "pkg")
	seen := map[string]bool{}
	for _, p := range files {
		hits, err := floorLiterals(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			if deprecatedFloorNames[h.text] {
				seen[h.text] = true
				continue
			}
			t.Errorf("%s: a string a reader sees says floor: %q", h.pos, h.text)
		}
	}
	// Each allowed name must still be in use, so the list can't outlive an
	// alias it was written for.
	var stale []string
	for name := range deprecatedFloorNames {
		if !seen[name] {
			stale = append(stale, name)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Errorf("deprecatedFloorNames lists names no source uses any more: %q", stale)
	}

	pub := shippedGoFiles(t, root, "pkg")
	for _, p := range pub {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, cg := range f.Comments {
			if floorWord.MatchString(cg.Text()) {
				t.Errorf("%s: a published doc comment says floor: %q", fset.Position(cg.Pos()), cg.Text())
			}
		}
	}
}

// TestUserStrings_NoFloorGuardControls proves the scanner bites on planted
// strings (positive controls: help text, a finding, a flag usage) and stays
// silent on comments, on "flooring", and on an unrelated identifier
// (negative controls).
func TestUserStrings_NoFloorGuardControls(t *testing.T) {
	src := `package x

import "fmt"

// A comment may say the spec floor; comments are not literals.
func f() error {
	_ = Command{Short: "Check a bundle against the OKF spec floor"}
	c.Flags().Float64Var(&v, "x", 0, "the floor for x")
	_ = "hardwood flooring is not a match"
	_ = "minimum, lower limit, clamp"
	floor := 1
	_ = floor
	return fmt.Errorf("below the FLOOR")
}
`
	hits, err := floorLiterals("planted.go", src)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range hits {
		got = append(got, h.text)
	}
	want := []string{"Check a bundle against the OKF spec floor", "the floor for x", "below the FLOOR"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("want every planted literal and nothing else:\n got  %q\n want %q", got, want)
	}
}

// shippedGoFiles lists the non-test .go files under each dir of root,
// skipping testdata and node_modules, and fails if the walk finds too few to
// be reaching the source tree.
func shippedGoFiles(t *testing.T, root string, dirs ...string) []string {
	t.Helper()
	var files []string
	for _, dir := range dirs {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(files) < 3 {
		t.Fatalf("walked only %d Go files under %v; the walk is not reaching the source tree", len(files), dirs)
	}
	return files
}

// floorLiterals returns each string literal in the file that says "floor",
// struct tags included. src is the file content, or nil to read p.
func floorLiterals(p string, src any) ([]sectionHit, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, p, src, 0)
	if err != nil {
		return nil, err
	}
	var hits []sectionHit
	ast.Inspect(f, func(n ast.Node) bool {
		x, ok := n.(*ast.BasicLit)
		if !ok || x.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(x.Value)
		if err != nil {
			s = x.Value
		}
		if floorWord.MatchString(s) {
			hits = append(hits, sectionHit{pos: fset.Position(x.Pos()).String(), text: s})
		}
		return true
	})
	return hits, nil
}
