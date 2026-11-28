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
	"strconv"
	"strings"
	"testing"
)

// TestUserStrings_NoSectionSigns walks every non-test Go file that ships in a
// binary and fails on any string literal carrying a section sign. Findings,
// errors, and report lines reach the reader, and a bare "§6.2" tells them
// nothing: a message says the rule in plain words, or names the spec heading
// (OKF spec, "Path fields"). Section numbers stay in comments and test names,
// which readers never see; comments are not literals, so they pass.
//
// Help text is checked here too, not only by the help-text guard: that guard
// walks NewRootCmd() and never reaches the okfctl-search and okfctl-api
// binaries, whose help and flag strings live under cmd/.
func TestUserStrings_NoSectionSigns(t *testing.T) {
	root := filepath.Join("..")
	var files []string
	for _, dir := range []string{"cmd", "internal"} {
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
	files = append(files, filepath.Join(root, "main.go"))
	if len(files) < 50 {
		t.Fatalf("walked only %d Go files; the walk is not reaching the source tree", len(files))
	}
	for _, p := range files {
		hits, err := sectionSignLiterals(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			t.Errorf("%s: a string a reader sees carries a section sign: %q", h.pos, h.text)
		}
	}
}

// TestUserStrings_GuardControls proves the scanner bites on planted strings
// (positive controls: a finding message, cobra help text, flag usage) and stays
// silent on comments (negative control), so a quiet run means clean source and
// not a broken scanner.
func TestUserStrings_GuardControls(t *testing.T) {
	src := `package x

import "fmt"

// validate checks §6.2 path fields. A comment may cite the section.
func f() error {
	/* A block comment may cite §4.1 too. */
	_ = Command{Short: "s §1", Long: "a " + "§11.1 b", Example: "§8"}
	c.Flags().BoolVar(&b, "x", false, "help §4.1")
	return fmt.Errorf("broken-link: %s resolves to no node (§6.2)", "p")
}

const noIgnoreFlagUsage = "help §3.2"
`
	hits, err := sectionSignLiterals("planted.go", src)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range hits {
		got = append(got, h.text)
	}
	want := []string{"s §1", "§11.1 b", "§8", "help §4.1", "broken-link: %s resolves to no node (§6.2)", "help §3.2"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("want every planted literal and no comment:\n got  %q\n want %q", got, want)
	}
}

type sectionHit struct {
	pos  string
	text string
}

// sectionSignLiterals returns each string literal in the file that holds a
// section sign. Comments are not literals, so they never match. src is the
// file content, or nil to read p.
func sectionSignLiterals(p string, src any) ([]sectionHit, error) {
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
		if strings.Contains(s, "§") {
			hits = append(hits, sectionHit{pos: fset.Position(x.Pos()).String(), text: s})
		}
		return true
	})
	return hits, nil
}
