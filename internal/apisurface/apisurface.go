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

// Package apisurface renders the exported API of a facade package as stable
// text, so a committed copy turns every public API change into a diff in
// review (ADR 0010).
//
// A facade that re-exports types as aliases publishes more than its own
// declarations: every exported field and method of an aliased type is public
// API too, and it changes when the aliased package changes. go doc prints an
// alias as one line and hides all of that, so this package walks the alias
// targets and lists their exported fields and methods as well.
package apisurface

import (
	"bytes"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"sort"
	"strings"
)

// The facade this repo publishes, the package it wraps, and the committed
// listing of its surface, relative to the module root.
const (
	FacadePath = "github.com/cwest/okfctl/pkg/okf"
	InnerPath  = "github.com/cwest/okfctl/internal/okf"
	FacadeFile = "pkg/okf/api.txt"
)

// Package type-checks the package at path from source and renders it. inner is
// the import path of the package the facade wraps. dir is the directory the
// import is resolved from; any directory inside the module works.
func Package(path, inner, dir string) (surface string, leaks []string, err error) {
	imp, ok := importer.ForCompiler(token.NewFileSet(), "source", nil).(types.ImporterFrom)
	if !ok {
		return "", nil, fmt.Errorf("source importer does not resolve from a directory")
	}
	pkg, err := imp.ImportFrom(path, dir, 0)
	if err != nil {
		return "", nil, fmt.Errorf("type-check %s: %w", path, err)
	}
	s, l := Render(pkg, inner)
	return s, l, nil
}

// Render lists pkg's exported constants, variables, functions, and types, one
// declaration per line and sorted, and under each type its exported fields and
// method set. A type from inner prints by its alias name in pkg.
//
// leaks names the types from inner that the surface reaches (through a
// signature, a field, or a method) but that pkg gives no alias. A caller can
// hold a value of such a type and cannot name it, which is a hole in the API.
func Render(pkg *types.Package, inner string) (surface string, leaks []string) {
	aliasOf := map[*types.TypeName]string{} // inner type -> its alias name in pkg
	scope := pkg.Scope()
	names := scope.Names() // sorted
	for _, n := range names {
		if tn, ok := scope.Lookup(n).(*types.TypeName); ok && tn.Exported() && tn.IsAlias() {
			if named, ok := types.Unalias(tn.Type()).(*types.Named); ok && objPath(named.Obj()) == inner {
				aliasOf[named.Obj()] = n
			}
		}
	}
	qf := func(p *types.Package) string {
		if p == pkg || p.Path() == inner {
			return ""
		}
		return p.Name()
	}
	r := &renderer{inner: inner, aliasOf: aliasOf, seen: map[*types.TypeName]bool{}, qf: qf}

	var consts, vars, funcs, typs bytes.Buffer
	for _, n := range names {
		obj := scope.Lookup(n)
		if !obj.Exported() {
			continue
		}
		switch o := obj.(type) {
		case *types.Const:
			fmt.Fprintf(&consts, "const %s %s = %s\n", n, r.typ(o.Type()), o.Val().ExactString())
		case *types.Var:
			fmt.Fprintf(&vars, "var %s %s\n", n, r.typ(o.Type()))
		case *types.Func:
			fmt.Fprintf(&funcs, "func %s%s\n", n, r.sig(o.Type().(*types.Signature)))
		case *types.TypeName:
			r.typeDecl(&typs, o)
		}
	}
	// Walk every inner type the surface reaches, to find the ones with no
	// alias. Members of a leaked type are walked too: they are reachable.
	for len(r.queue) > 0 {
		tn := r.queue[0]
		r.queue = r.queue[1:]
		r.members(nil, tn.Type().(*types.Named))
	}
	sort.Strings(r.leaks)

	var out bytes.Buffer
	out.WriteString("package " + pkg.Name() + " // import \"" + pkg.Path() + "\"\n")
	for _, b := range []*bytes.Buffer{&consts, &vars, &funcs, &typs} {
		if b.Len() > 0 {
			out.WriteString("\n")
			out.Write(b.Bytes())
		}
	}
	return out.String(), r.leaks
}

type renderer struct {
	inner   string
	aliasOf map[*types.TypeName]string
	seen    map[*types.TypeName]bool
	queue   []*types.TypeName
	leaks   []string
	qf      types.Qualifier
}

// typ prints t and records every inner named type it mentions.
func (r *renderer) typ(t types.Type) string {
	r.reach(t)
	return types.TypeString(t, r.qf)
}

func (r *renderer) sig(s *types.Signature) string {
	r.reach(s)
	var b bytes.Buffer
	types.WriteSignature(&b, s, r.qf)
	return b.String()
}

func (r *renderer) typeDecl(w *bytes.Buffer, tn *types.TypeName) {
	t := types.Unalias(tn.Type())
	named, isNamed := t.(*types.Named)
	switch {
	case tn.IsAlias() && isNamed && named.Obj().Pkg() != nil:
		fmt.Fprintf(w, "type %s = %s.%s\n", tn.Name(), named.Obj().Pkg().Path(), named.Obj().Name())
	case tn.IsAlias():
		fmt.Fprintf(w, "type %s = %s\n", tn.Name(), r.typ(t))
	default:
		fmt.Fprintf(w, "type %s\n", tn.Name())
	}
	if !isNamed {
		return
	}
	if objPath(named.Obj()) == r.inner {
		r.seen[named.Obj()] = true
	}
	r.members(w, named)
}

// members writes (when w is non-nil) and walks the underlying type, exported
// fields, and method set of named.
func (r *renderer) members(w *bytes.Buffer, named *types.Named) {
	line := func(format string, a ...any) {
		if w != nil {
			fmt.Fprintf(w, "\t"+format+"\n", a...)
		}
	}
	if st, ok := named.Underlying().(*types.Struct); ok {
		line("struct")
		for i := 0; i < st.NumFields(); i++ {
			f := st.Field(i)
			if !f.Exported() {
				continue
			}
			kind := "field"
			if f.Embedded() {
				kind = "embedded"
			}
			tag := ""
			if st.Tag(i) != "" {
				tag = " `" + st.Tag(i) + "`"
			}
			line("%s %s %s%s", kind, f.Name(), r.typ(f.Type()), tag)
		}
	} else {
		line("%s", r.typ(named.Underlying()))
	}
	if _, isIface := named.Underlying().(*types.Interface); isIface {
		return
	}
	ms := types.NewMethodSet(types.NewPointer(named))
	var methods []string
	for i := 0; i < ms.Len(); i++ {
		fn := ms.At(i).Obj().(*types.Func)
		if !fn.Exported() {
			continue
		}
		s := fn.Type().(*types.Signature)
		methods = append(methods, fmt.Sprintf("method (%s) %s%s", r.typ(s.Recv().Type()), fn.Name(), r.sig(s)))
	}
	sort.Strings(methods)
	for _, m := range methods {
		line("%s", m)
	}
}

// reach records the inner named types t mentions: aliased ones are already
// rendered, the rest are leaks, and both have members to walk.
func (r *renderer) reach(t types.Type) {
	switch t := t.(type) {
	case *types.Alias:
		r.reach(types.Unalias(t))
	case *types.Named:
		obj := t.Obj()
		if objPath(obj) == r.inner && !r.seen[obj] {
			r.seen[obj] = true
			if _, ok := r.aliasOf[obj]; !ok && obj.Exported() {
				r.leaks = append(r.leaks, obj.Name())
			}
			r.queue = append(r.queue, obj)
		}
		if args := t.TypeArgs(); args != nil {
			for i := 0; i < args.Len(); i++ {
				r.reach(args.At(i))
			}
		}
	case *types.Pointer:
		r.reach(t.Elem())
	case *types.Slice:
		r.reach(t.Elem())
	case *types.Array:
		r.reach(t.Elem())
	case *types.Chan:
		r.reach(t.Elem())
	case *types.Map:
		r.reach(t.Key())
		r.reach(t.Elem())
	case *types.Signature:
		for _, tup := range []*types.Tuple{t.Params(), t.Results()} {
			for i := 0; i < tup.Len(); i++ {
				r.reach(tup.At(i).Type())
			}
		}
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if t.Field(i).Exported() {
				r.reach(t.Field(i).Type())
			}
		}
	case *types.Interface:
		for i := 0; i < t.NumMethods(); i++ {
			r.reach(t.Method(i).Type())
		}
	}
}

func objPath(o types.Object) string {
	if o.Pkg() == nil {
		return ""
	}
	return o.Pkg().Path()
}

// Diff lists the lines only in want (prefixed "-") and only in got ("+"), in
// order, so a drift failure shows what changed without a diff tool. Lines are
// counted as a multiset: a line that appears twice in want and three times in
// got shows once as added, so a change to a repeated line is never hidden.
func Diff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	return unmatched("- ", w, g) + unmatched("+ ", g, w)
}

// unmatched prints, with prefix, each line of a that has no copy left in b,
// using up one copy of b per matched line.
func unmatched(prefix string, a, b []string) string {
	left := map[string]int{}
	for _, l := range b {
		left[l]++
	}
	var sb strings.Builder
	for _, l := range a {
		if left[l] > 0 {
			left[l]--
			continue
		}
		sb.WriteString(prefix + l + "\n")
	}
	return sb.String()
}
