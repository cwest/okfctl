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

package clock

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// wallClockFuncs are the package time functions that read the wall clock. A
// shipped file that names one bypasses SOURCE_DATE_EPOCH.
var wallClockFuncs = map[string]bool{"Now": true, "Since": true, "Until": true}

// wallClockRefs reports every reference to time.Now, time.Since, or
// time.Until in one Go source file, through whatever name the file imports
// package time under. A reference (var now = time.Now) bypasses the resolver
// as surely as a call, so both count. Comments and string literals are not
// references, and a .Now on anything other than package time (clock.Now,
// s.now) is not either.
func wallClockRefs(path string, src any) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if p != "time" {
			continue
		}
		name := "time"
		if imp.Name != nil {
			name = imp.Name.Name
		}
		names[name] = true
	}
	if len(names) == 0 {
		return nil, nil
	}
	var hits []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if ok && names[id.Name] && wallClockFuncs[sel.Sel.Name] {
			hits = append(hits, fmt.Sprintf("%s: %s.%s", fset.Position(sel.Pos()), id.Name, sel.Sel.Name))
		}
		return true
	})
	return hits, nil
}

// TestNoDirectWallClockOutsideClock is the guard: every non-test Go file that
// ships in a binary (main.go, cmd/, internal/) reads the time through this
// package, so SOURCE_DATE_EPOCH reaches every timestamp okfctl writes. Only
// this package may touch the wall clock.
func TestNoDirectWallClockOutsideClock(t *testing.T) {
	root := filepath.Join("..", "..")
	self := filepath.Join(root, "internal", "clock")
	files := []string{filepath.Join(root, "main.go")}
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p == self || d.Name() == "testdata" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(files) < 50 {
		t.Fatalf("walked only %d Go files; the walk is not reaching the source tree", len(files))
	}
	for _, p := range files {
		hits, err := wallClockRefs(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			t.Errorf("%s reads the wall clock directly; use clock.Now() so SOURCE_DATE_EPOCH applies", h)
		}
	}
}

// TestWallClockGuard_Controls proves the scanner bites (positive controls: a
// call, a function-value reference, Since and Until, an aliased import) and
// stays silent on look-alikes (negative controls: comments, string literals,
// a .Now on another package or a value, time.Date, and a file that does not
// import package time but has a local named time). A quiet guard run then
// means clean source, not a broken scanner.
func TestWallClockGuard_Controls(t *testing.T) {
	positive := `package x

import (
	"time"
	tm "time"
)

var now = time.Now

func a() { _ = time.Now() }
func b(t0 time.Time) { _ = time.Since(t0); _ = time.Until(t0) }
func c() { _ = tm.Now() }
`
	hits, err := wallClockRefs("positive.go", positive)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 5 {
		t.Fatalf("positive control: want 5 hits (reference, call, Since, Until, aliased call), got %d: %v", len(hits), hits)
	}

	negative := `package x

import (
	"time"

	"github.com/cwest/okfctl/internal/clock"
)

// time.Now() in a comment is not a read.
type svc struct{ now func() time.Time }

func a(s svc) {
	_ = "time.Now()"
	_ = clock.Now()
	_ = s.now()
	_ = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_ = time.Duration(5) * time.Second
}
`
	if hits, err := wallClockRefs("negative.go", negative); err != nil || len(hits) != 0 {
		t.Fatalf("negative control: want 0 hits, got %v (err %v)", hits, err)
	}

	noImport := `package x

type clockish struct{}

func (clockish) Now() int { return 0 }

func a() { var time clockish; _ = time.Now() }
`
	if hits, err := wallClockRefs("noimport.go", noImport); err != nil || len(hits) != 0 {
		t.Fatalf("negative control (no time import): want 0 hits, got %v (err %v)", hits, err)
	}
}
