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

package apisurface

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"
)

const innerPath = "example.com/m/internal/inner"

// innerSrc stands in for internal/okf: an exported struct with a method that
// returns a second named type, which a facade alias drags into its surface.
const innerSrc = `package inner

import "time"

type Bundle struct {
	Root  string
	Nodes map[string]*Node
	hidden int
}

func (b *Bundle) Node(p string) *Node { return b.Nodes[p] }
func (b *Bundle) private() {}

type Node struct {
	Path string ` + "`json:\"path\"`" + `
	At   time.Time
}

func (n Node) Ref() Ref { return Ref{} }

type Ref struct{ Target string }

type Kind string

func Load(root string) (*Bundle, error) { return nil, nil }
`

const facadeHead = `package facade

import inner "example.com/m/internal/inner"

`

// check type-checks the inner package and a facade over it, in memory.
func check(t *testing.T, facadeBody string) *types.Package {
	t.Helper()
	fset := token.NewFileSet()
	std := importer.Default()
	parse := func(name, src string) *ast.File {
		f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	innerPkg, err := (&types.Config{Importer: std}).Check(innerPath, fset, []*ast.File{parse("inner.go", innerSrc)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	imp := importerFunc(func(path string) (*types.Package, error) {
		if path == innerPath {
			return innerPkg, nil
		}
		return std.Import(path)
	})
	pkg, err := (&types.Config{Importer: imp}).Check("example.com/m/pkg/facade", fset, []*ast.File{parse("facade.go", facadeHead+facadeBody)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

type importerFunc func(string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

const fullFacade = `
type Bundle = inner.Bundle
type Node = inner.Node
type Ref = inner.Ref
type Kind = inner.Kind

const KindA Kind = "a"

func Load(root string) (*Bundle, error) { return inner.Load(root) }
`

func TestRender_ListsFunctionsAliasesFieldsAndMethods(t *testing.T) {
	got, leaks := Render(check(t, fullFacade), innerPath)
	if len(leaks) != 0 {
		t.Fatalf("leaks = %v, want none", leaks)
	}
	for _, want := range []string{
		"const KindA Kind = \"a\"",
		"func Load(root string) (*Bundle, error)",
		"type Bundle = example.com/m/internal/inner.Bundle",
		"	struct",
		"\tfield Root string",
		"\tfield Nodes map[string]*Node",
		"\tmethod (*Bundle) Node(p string) *Node",
		"type Node = example.com/m/internal/inner.Node",
		"	field Path string `json:\"path\"`",
		"	field At time.Time",
		"	method (Node) Ref() Ref",
		"type Kind = example.com/m/internal/inner.Kind",
		"	string",
	} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("surface is missing %q\n--- got ---\n%s", want, got)
		}
	}
	// Negative control: unexported fields and methods are not API.
	for _, bad := range []string{"hidden", "private"} {
		if strings.Contains(got, bad) {
			t.Errorf("surface lists unexported %q:\n%s", bad, got)
		}
	}
}

func TestRender_IsDeterministic(t *testing.T) {
	a, _ := Render(check(t, fullFacade), innerPath)
	for i := 0; i < 5; i++ {
		if b, _ := Render(check(t, fullFacade), innerPath); a != b {
			t.Fatal("two renders of one package differ")
		}
	}
}

// TestRender_InternalChangeChangesSurface is why aliases need this gate: a
// field added to the internal type becomes public API with no edit to the
// facade, and the committed surface must show it.
func TestRender_InternalChangeChangesSurface(t *testing.T) {
	before, _ := Render(check(t, fullFacade), innerPath)
	fset := token.NewFileSet()
	src := strings.Replace(innerSrc, "\tRoot  string\n", "\tRoot  string\n\tExtra bool\n", 1)
	f, err := parser.ParseFile(fset, "inner.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	innerPkg, err := (&types.Config{Importer: importer.Default()}).Check(innerPath, fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ff, err := parser.ParseFile(fset, "facade.go", facadeHead+fullFacade, 0)
	if err != nil {
		t.Fatal(err)
	}
	imp := importerFunc(func(path string) (*types.Package, error) {
		if path == innerPath {
			return innerPkg, nil
		}
		return importer.Default().Import(path)
	})
	pkg, err := (&types.Config{Importer: imp}).Check("example.com/m/pkg/facade", fset, []*ast.File{ff}, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := Render(pkg, innerPath)
	if before == after {
		t.Fatal("adding an exported field to an aliased internal type did not change the surface")
	}
	if !strings.Contains(after, "\tfield Extra bool\n") {
		t.Fatalf("new field missing from surface:\n%s", after)
	}
}

func TestRender_ReportsUnaliasedInternalTypes(t *testing.T) {
	// Node is reachable through Bundle but has no alias; neither does Ref,
	// reachable through Node.Ref.
	_, leaks := Render(check(t, "type Bundle = inner.Bundle\n"), innerPath)
	if strings.Join(leaks, ",") != "Node,Ref" {
		t.Fatalf("leaks = %v, want [Node Ref]", leaks)
	}
}

// An unexported type reached through a signature (a functional option's
// parameter) cannot be named or built by a caller, so it is opaque, not a
// hole; it is still printed in the surface.
func TestRender_UnexportedReachedTypeIsNotALeak(t *testing.T) {
	src := "type Opt = inner.Opt\nfunc With() Opt { return inner.With() }\n"
	fset := token.NewFileSet()
	innerWithOpt := innerSrc + "\ntype config struct{ on bool }\ntype Opt func(*config)\nfunc With() Opt { return nil }\n"
	f, err := parser.ParseFile(fset, "inner.go", innerWithOpt, 0)
	if err != nil {
		t.Fatal(err)
	}
	innerPkg, err := (&types.Config{Importer: importer.Default()}).Check(innerPath, fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ff, err := parser.ParseFile(fset, "facade.go", facadeHead+src, 0)
	if err != nil {
		t.Fatal(err)
	}
	imp := importerFunc(func(path string) (*types.Package, error) {
		if path == innerPath {
			return innerPkg, nil
		}
		return importer.Default().Import(path)
	})
	pkg, err := (&types.Config{Importer: imp}).Check("example.com/m/pkg/facade", fset, []*ast.File{ff}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, leaks := Render(pkg, innerPath)
	if len(leaks) != 0 {
		t.Fatalf("leaks = %v, want none: an unexported type is opaque", leaks)
	}
	if !strings.Contains(got, "	func(*config)\n") {
		t.Fatalf("surface does not show the option's underlying type:\n%s", got)
	}
}

// A line that repeats in the surface (a field like Path string, which many
// types share) still shows in the diff when one copy is added or removed.
func TestDiff_ShowsAddedAndRemovedRepeatedLines(t *testing.T) {
	base := "type A\n\tfield Path string\ntype B\n\tfield Path string\n"
	added := base + "type C\n\tfield Path string\n"
	if got, want := Diff(base, added), "+ type C\n+ \tfield Path string\n"; got != want {
		t.Fatalf("added: Diff = %q, want %q", got, want)
	}
	if got, want := Diff(added, base), "- type C\n- \tfield Path string\n"; got != want {
		t.Fatalf("removed: Diff = %q, want %q", got, want)
	}
	if got := Diff(base, base); got != "" {
		t.Fatalf("equal: Diff = %q, want empty", got)
	}
}
