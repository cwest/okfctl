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

package envelope

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestOK_WrapsPayloadUnchanged(t *testing.T) {
	payload := []map[string]string{{"check": "orphan", "path": "c.md"}}
	out, err := OK(Meta{Command: "lint", Version: "v1.2.3"}, payload)
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Okfctl map[string]string `json:"okfctl"`
		Status string            `json:"status"`
		Data   json.RawMessage   `json:"data"`
		Error  json.RawMessage   `json:"error"`
	}
	if err := json.Unmarshal(out, &env); err != nil {
		t.Fatalf("envelope is not JSON: %v\n%s", err, out)
	}
	if env.Okfctl["schema"] != Schema || env.Okfctl["command"] != "lint" || env.Okfctl["version"] != "v1.2.3" {
		t.Errorf("okfctl block = %v", env.Okfctl)
	}
	if env.Status != "ok" || env.Error != nil {
		t.Errorf("status = %q, error = %s; want ok and no error", env.Status, env.Error)
	}
	want, _ := json.MarshalIndent(payload, "", "  ")
	if got := reindent(t, env.Data); !bytes.Equal(got, want) {
		t.Errorf("data changed:\n got %s\nwant %s", got, want)
	}
}

// The key order is part of the contract a human reads first: who emitted it,
// whether it worked, then the payload.
func TestOK_KeyOrder(t *testing.T) {
	out, err := OK(Meta{Command: "lint", Version: "dev"}, []int{})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	iO, iS, iD := strings.Index(s, `"okfctl"`), strings.Index(s, `"status"`), strings.Index(s, `"data"`)
	if iO < 0 || iO >= iS || iS >= iD {
		t.Errorf("key order okfctl, status, data broken:\n%s", s)
	}
	if !strings.Contains(s, `"data": []`) {
		t.Errorf("an empty result must stay [] in data:\n%s", s)
	}
}

func TestFail_CarriesCodeMessagePath(t *testing.T) {
	err := WithCode(CodeBundleNotFound, "./missing", errors.New("load bundle: lstat ./missing: no such file or directory"))
	out, mErr := Fail(Meta{Command: "lint", Version: "dev"}, err)
	if mErr != nil {
		t.Fatal(mErr)
	}
	var env struct {
		Status string          `json:"status"`
		Data   json.RawMessage `json:"data"`
		Error  *Error          `json:"error"`
	}
	if err := json.Unmarshal(out, &env); err != nil {
		t.Fatal(err)
	}
	if env.Status != "error" || env.Data != nil {
		t.Errorf("status = %q data = %s; want error and no data", env.Status, env.Data)
	}
	if env.Error == nil || env.Error.Code != CodeBundleNotFound || env.Error.Path != "./missing" ||
		env.Error.Message != "load bundle: lstat ./missing: no such file or directory" {
		t.Errorf("error = %+v", env.Error)
	}
}

// An error nobody classified still gets an envelope, under the registered
// fallback code, never an empty or invented one.
func TestFail_UncodedErrorIsInternal(t *testing.T) {
	out, err := Fail(Meta{Command: "lint", Version: "dev"}, errors.New("boom"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"code": "internal"`) {
		t.Errorf("want code internal:\n%s", out)
	}
}

func TestWithCode_KeepsMessageAndChain(t *testing.T) {
	base := fmt.Errorf("load bundle: %w", fs.ErrNotExist)
	err := WithCode(CodeBundleNotFound, "x", base)
	if err.Error() != base.Error() {
		t.Errorf("message changed: %q", err.Error())
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Error("WithCode broke the error chain")
	}
	if c, p := CodeOf(fmt.Errorf("outer: %w", err)); c != CodeBundleNotFound || p != "x" {
		t.Errorf("CodeOf through a wrap = %q %q", c, p)
	}
	if WithCode(CodeUsage, "", nil) != nil {
		t.Error("WithCode(nil) must stay nil")
	}
}

// TestRegistry_EveryCodeConstantIsRegistered is the "every emitted code is
// registered" gate. Codes reach the envelope only as Code values, and the only
// Code values that exist are the constants declared here; this test fails when
// a constant is declared without a registry entry, or a registry entry has no
// constant. cmd's TestOutput_NoAdHocErrorCodes closes the other door: nothing
// outside this package mints a Code from a string.
func TestRegistry_EveryCodeConstantIsRegistered(t *testing.T) {
	declared := map[Code]bool{}
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				if id, ok := vs.Type.(*ast.Ident); !ok || id.Name != "Code" {
					continue
				}
				for i := range vs.Names {
					lit := vs.Values[i].(*ast.BasicLit)
					declared[Code(strings.Trim(lit.Value, `"`))] = true
				}
			}
		}
	}
	if len(declared) < 5 {
		t.Fatalf("found only %d Code constants; the scan is broken", len(declared))
	}
	reg := map[Code]bool{}
	for _, e := range Codes() {
		if reg[e.Code] {
			t.Errorf("code %q registered twice", e.Code)
		}
		reg[e.Code] = true
		if strings.TrimSpace(e.Meaning) == "" {
			t.Errorf("code %q has no meaning", e.Code)
		}
		if !declared[e.Code] {
			t.Errorf("registered code %q has no constant", e.Code)
		}
	}
	for c := range declared {
		if !reg[c] {
			t.Errorf("code constant %q is not in the registry", c)
		}
	}
}

// Codes are snake_case so every caller can branch on them the same way.
func TestRegistry_CodesAreSnakeCase(t *testing.T) {
	for _, e := range Codes() {
		for _, r := range string(e.Code) {
			if (r < 'a' || r > 'z') && r != '_' {
				t.Errorf("code %q is not snake_case", e.Code)
				break
			}
		}
	}
}

func TestRegistry_SortedForStableOutput(t *testing.T) {
	cs := Codes()
	for i := 1; i < len(cs); i++ {
		if cs[i-1].Code >= cs[i].Code {
			t.Errorf("Codes() not sorted: %q before %q", cs[i-1].Code, cs[i].Code)
		}
	}
}

// reindent compacts raw JSON and indents it the way --json prints, so a test
// can compare an envelope's data with the bare payload byte for byte.
func reindent(t *testing.T, raw []byte) []byte {
	t.Helper()
	var c, out bytes.Buffer
	if err := json.Compact(&c, raw); err != nil {
		t.Fatalf("compact: %v", err)
	}
	if err := json.Indent(&out, c.Bytes(), "", "  "); err != nil {
		t.Fatalf("indent: %v", err)
	}
	return out.Bytes()
}

// Negative control: OK never writes a warnings member, so every envelope
// printed before warnings existed keeps its bytes.
func TestOK_NoWarningsMember(t *testing.T) {
	out, err := OK(Meta{Command: "search", Version: "dev"}, []int{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "warnings") {
		t.Errorf("OK wrote a warnings member:\n%s", out)
	}
	out, err = OKWithWarnings(Meta{Command: "search", Version: "dev"}, []int{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "warnings") {
		t.Errorf("no warnings must mean no warnings member:\n%s", out)
	}
}

// Positive control: warnings ride beside data in an ok envelope, after it.
func TestOKWithWarnings_CarriesWarnings(t *testing.T) {
	ws := []Warning{{Code: CodeNotABundle, Message: "holds no Markdown files, so it is not a bundle", Path: "./assets"}}
	out, err := OKWithWarnings(Meta{Command: "search", Version: "dev"}, []int{1}, ws)
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Status   string    `json:"status"`
		Warnings []Warning `json:"warnings"`
	}
	if err := json.Unmarshal(out, &env); err != nil {
		t.Fatal(err)
	}
	if env.Status != StatusOK || len(env.Warnings) != 1 || env.Warnings[0] != ws[0] {
		t.Errorf("envelope = %+v", env)
	}
	s := string(out)
	if strings.Index(s, `"data"`) > strings.Index(s, `"warnings"`) {
		t.Errorf("warnings must follow data:\n%s", s)
	}
}

// Positive control: a cut result carries total, the count before the cut,
// right after data.
func TestOKResult_CarriesTotalAfterData(t *testing.T) {
	total := 5
	out, err := OKResult(Meta{Command: "search", Version: "dev"}, []int{1, 2}, &total, nil)
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Total *int `json:"total"`
	}
	if err := json.Unmarshal(out, &env); err != nil {
		t.Fatal(err)
	}
	if env.Total == nil || *env.Total != 5 {
		t.Fatalf("total = %v, want 5:\n%s", env.Total, out)
	}
	s := string(out)
	if strings.Index(s, `"data"`) >= strings.Index(s, `"total"`) {
		t.Errorf("total must follow data:\n%s", s)
	}
}

// Negative control: with no total and no warnings, OKResult prints exactly
// what OK prints, so every envelope printed before total existed keeps its
// bytes.
func TestOKResult_NoTotalIsOK(t *testing.T) {
	m := Meta{Command: "search", Version: "dev"}
	a, _ := OK(m, []int{1})
	b, err := OKResult(m, []int{1}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("OKResult without total differs from OK\n got: %s\nwant: %s", b, a)
	}
	if strings.Contains(string(b), "total") {
		t.Fatalf("no total must mean no total member:\n%s", b)
	}
}
