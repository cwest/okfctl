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

package jsonschema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

type label string

type leaf struct {
	Name    string  `json:"name"`
	Count   int     `json:"count"`
	Ratio   float64 `json:"ratio"`
	On      bool    `json:"on"`
	Label   label   `json:"label"`
	Maybe   *int    `json:"maybe"`
	Note    string  `json:"note,omitempty"`
	Zero    int     `json:"zero,omitzero"`
	Skipped string  `json:"-"`
	hidden  string  //nolint:unused // proves unexported fields are skipped
	Untag   string
}

type tree struct {
	Leaves []leaf           `json:"leaves"`
	Parent *tree            `json:"parent"`
	Tags   map[string]int   `json:"tags"`
	Any    any              `json:"any"`
	Fixed  [2]string        `json:"fixed"`
	Inline struct{ X int }  `json:"inline"`
	Nested map[string]*leaf `json:"nested,omitempty"`
}

func render(t *testing.T, n *Node) string {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReflect_ScalarsAndRequired(t *testing.T) {
	r := NewReflector()
	n, err := r.Schema(reflect.TypeFor[leaf]())
	if err != nil {
		t.Fatal(err)
	}
	if got := render(t, n); got != `{"$ref":"#/$defs/leaf"}` {
		t.Fatalf("named struct must be a $ref, got %s", got)
	}
	want := `{"type":"object","properties":{` +
		`"name":{"type":"string"},"count":{"type":"integer"},"ratio":{"type":"number"},` +
		`"on":{"type":"boolean"},"label":{"type":"string"},"maybe":{"type":["integer","null"]},` +
		`"note":{"type":"string"},"zero":{"type":"integer"},"Untag":{"type":"string"}},` +
		`"required":["name","count","ratio","on","label","maybe","Untag"]}`
	if got := render(t, r.Defs()["leaf"]); got != want {
		t.Errorf("leaf schema:\n got %s\nwant %s", got, want)
	}
}

func TestReflect_ContainersPointersAndCycles(t *testing.T) {
	r := NewReflector()
	if _, err := r.Schema(reflect.TypeFor[tree]()); err != nil {
		t.Fatal(err)
	}
	got := render(t, r.Defs()["tree"])
	for _, want := range []string{
		`"leaves":{"type":["array","null"],"items":{"$ref":"#/$defs/leaf"}}`,
		`"parent":{"anyOf":[{"$ref":"#/$defs/tree"},{"type":"null"}]}`,
		`"tags":{"type":["object","null"],"additionalProperties":{"type":"integer"}}`,
		`"any":{}`,
		`"fixed":{"type":"array","items":{"type":"string"}}`,
		`"inline":{"type":"object","properties":{"X":{"type":"integer"}},"required":["X"]}`,
		`"nested":{"type":["object","null"],"additionalProperties":{"anyOf":[{"$ref":"#/$defs/leaf"},{"type":"null"}]}}`,
		`"required":["leaves","parent","tags","any","fixed","inline"]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("tree schema missing %s\n got %s", want, got)
		}
	}
	if _, ok := r.Defs()["leaf"]; !ok {
		t.Error("a struct reached through a slice must land in $defs")
	}
}

func TestReflect_NonNullDropsNullOnlyAtTheTop(t *testing.T) {
	r := NewReflector()
	n, err := r.Schema(reflect.TypeFor[[][]int]())
	if err != nil {
		t.Fatal(err)
	}
	got := render(t, NonNull(n))
	if want := `{"type":"array","items":{"type":["array","null"],"items":{"type":"integer"}}}`; got != want {
		t.Errorf("NonNull:\n got %s\nwant %s", got, want)
	}
}

type embedded struct {
	A string `json:"a"`
}

type outer struct {
	embedded
	B string `json:"b"`
}

func TestReflect_EmbeddedStructFieldsArePromoted(t *testing.T) {
	r := NewReflector()
	if _, err := r.Schema(reflect.TypeFor[outer]()); err != nil {
		t.Fatal(err)
	}
	want := `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}},"required":["a","b"]}`
	if got := render(t, r.Defs()["outer"]); got != want {
		t.Errorf("outer:\n got %s\nwant %s", got, want)
	}
}

type custom struct{}

func (custom) MarshalJSON() ([]byte, error) { return []byte(`1`), nil }

type withStringOpt struct {
	N int `json:"n,string"`
}

type withChan struct {
	C chan int `json:"c"`
}

// Reflection describes what encoding/json does by default. A type that
// overrides marshaling, or a tag option that changes the encoding, would make
// the generated schema lie, so the reflector refuses it instead of guessing.
func TestReflect_RefusesShapesItCannotDescribe(t *testing.T) {
	for name, typ := range map[string]reflect.Type{
		"json.Marshaler":         reflect.TypeFor[custom](),
		"encoding.TextMarshaler": reflect.TypeFor[time.Time](),
		"string tag option":      reflect.TypeFor[withStringOpt](),
		"channel":                reflect.TypeFor[withChan](),
		"byte slice":             reflect.TypeFor[[]byte](),
	} {
		if _, err := NewReflector().Schema(typ); err == nil {
			t.Errorf("%s: want an error, got nil", name)
		}
	}
}

func TestReflect_RefusesTwoTypesWithOneName(t *testing.T) {
	type leaf struct {
		Other int `json:"other"`
	}
	r := NewReflector()
	if _, err := r.Schema(reflect.TypeFor[tree]()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Schema(reflect.TypeFor[leaf]()); err == nil || !strings.Contains(err.Error(), "leaf") {
		t.Errorf("a second type named leaf must be refused, got %v", err)
	}
}

// Round trip: every value encoding/json writes for a type validates, closed,
// against the schema reflected from that type.
func TestReflect_EncodedValuesValidateClosed(t *testing.T) {
	r := NewReflector()
	root, err := r.Schema(reflect.TypeFor[tree]())
	if err != nil {
		t.Fatal(err)
	}
	doc := &Node{Schema: Draft202012, Ref: root.Ref, Defs: r.Defs()}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSchema(raw)
	if err != nil {
		t.Fatalf("generated schema uses a keyword the validator lacks: %v", err)
	}
	two := 2
	for name, v := range map[string]tree{
		"zero": {},
		"full": {
			Leaves: []leaf{{Name: "n", Maybe: &two, Note: "x", Zero: 1}},
			Parent: &tree{Tags: map[string]int{"a": 1}},
			Tags:   map[string]int{},
			Any:    []any{1, "x"},
			Nested: map[string]*leaf{"k": nil, "j": {Name: "j"}},
		},
	} {
		enc, _ := json.Marshal(v)
		var decoded any
		if err := json.Unmarshal(enc, &decoded); err != nil {
			t.Fatal(err)
		}
		if errs := s.ValidateClosed(decoded); len(errs) != 0 {
			t.Errorf("%s: encoded value fails its own schema: %v\n%s", name, errs, enc)
		}
	}

	// Negative control: a document with a field the type doesn't have, or a
	// wrong type, fails.
	for name, bad := range map[string]string{
		"extra field":  `{"leaves":null,"parent":null,"tags":null,"any":null,"fixed":["",""],"inline":{"X":0},"extra":1}`,
		"wrong type":   `{"leaves":"x","parent":null,"tags":null,"any":null,"fixed":["",""],"inline":{"X":0}}`,
		"missing req":  `{"parent":null,"tags":null,"any":null,"fixed":["",""],"inline":{"X":0}}`,
		"null in leaf": `{"leaves":[null],"parent":null,"tags":null,"any":null,"fixed":["",""],"inline":{"X":0}}`,
	} {
		var decoded any
		if err := json.Unmarshal([]byte(bad), &decoded); err != nil {
			t.Fatal(err)
		}
		if errs := s.ValidateClosed(decoded); len(errs) == 0 {
			t.Errorf("%s: want a violation, got none", name)
		}
	}
}

func TestNode_MarshalKeepsKeywordAndPropertyOrder(t *testing.T) {
	ok := "ok"
	n := &Node{
		Schema: Draft202012,
		ID:     "https://example.test/s.json",
		Title:  "t",
		Type:   Types{"object"},
		Properties: NewProperties().
			Set("zeta", &Node{Type: Types{"string"}, Const: &ok}).
			Set("alpha", &Node{}),
		Required: []string{"zeta"},
	}
	want := `{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"https://example.test/s.json",` +
		`"title":"t","type":"object","properties":{"zeta":{"type":"string","const":"ok"},"alpha":{}},"required":["zeta"]}`
	if got := render(t, n); got != want {
		t.Errorf("order:\n got %s\nwant %s", got, want)
	}
}

type internalName struct {
	A string `json:"a"`
}

// Rename publishes a type under a chosen $defs name, so an unexported Go
// type can appear in a public schema under a reader-facing name.
func TestReflect_RenamePublishesAChosenName(t *testing.T) {
	r := NewReflector()
	r.Rename(reflect.TypeFor[internalName](), "Public")
	n, err := r.Schema(reflect.TypeFor[[]internalName]())
	if err != nil {
		t.Fatal(err)
	}
	if got := render(t, n); got != `{"type":["array","null"],"items":{"$ref":"#/$defs/Public"}}` {
		t.Errorf("renamed ref: %s", got)
	}
	if _, ok := r.Defs()["internalName"]; ok {
		t.Error("the Go name must not appear in $defs after a rename")
	}
	// A rename that collides with another type's name is refused.
	r2 := NewReflector()
	r2.Rename(reflect.TypeFor[internalName](), "leaf")
	if _, err := r2.Schema(reflect.TypeFor[tree]()); err != nil {
		t.Fatal(err)
	}
	if _, err := r2.Schema(reflect.TypeFor[internalName]()); err == nil {
		t.Error("a rename onto a name already in use must be refused")
	}
}
