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
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// Draft202012 is the $schema URI of JSON Schema draft 2020-12.
const Draft202012 = "https://json-schema.org/draft/2020-12/schema"

// Node is one JSON Schema (sub)schema. Fields marshal in declaration order,
// so a generated document reads the same way every time: identity first,
// then the type, then what it contains, then $defs.
type Node struct {
	Schema               string           `json:"$schema,omitempty"`
	ID                   string           `json:"$id,omitempty"`
	Ref                  string           `json:"$ref,omitempty"`
	Title                string           `json:"title,omitempty"`
	Description          string           `json:"description,omitempty"`
	Type                 Types            `json:"type,omitempty"`
	Const                any              `json:"const,omitempty"`
	Pattern              string           `json:"pattern,omitempty"`
	Properties           *Properties      `json:"properties,omitempty"`
	Required             []string         `json:"required,omitempty"`
	AdditionalProperties *Node            `json:"additionalProperties,omitempty"`
	Items                *Node            `json:"items,omitempty"`
	AnyOf                []*Node          `json:"anyOf,omitempty"`
	OneOf                []*Node          `json:"oneOf,omitempty"`
	Defs                 map[string]*Node `json:"$defs,omitempty"`
}

// Types is the type keyword: one name marshals as a string, several as an
// array.
type Types []string

// MarshalJSON writes a single type as a bare string.
func (t Types) MarshalJSON() ([]byte, error) {
	if len(t) == 1 {
		return json.Marshal(t[0])
	}
	return json.Marshal([]string(t))
}

// Properties is the properties keyword with its insertion order kept, so a
// struct's schema lists members in the order encoding/json writes them.
type Properties struct {
	keys []string
	vals map[string]*Node
}

// NewProperties returns an empty ordered property set.
func NewProperties() *Properties {
	return &Properties{vals: map[string]*Node{}}
}

// Set adds or replaces a property, keeping the first insertion's position.
func (p *Properties) Set(name string, n *Node) *Properties {
	if _, ok := p.vals[name]; !ok {
		p.keys = append(p.keys, name)
	}
	p.vals[name] = n
	return p
}

// Get returns a property's schema.
func (p *Properties) Get(name string) (*Node, bool) {
	n, ok := p.vals[name]
	return n, ok
}

// Delete removes a property.
func (p *Properties) Delete(name string) {
	if _, ok := p.vals[name]; !ok {
		return
	}
	delete(p.vals, name)
	for i, k := range p.keys {
		if k == name {
			p.keys = append(p.keys[:i:i], p.keys[i+1:]...)
			break
		}
	}
}

// Keys returns the property names in order.
func (p *Properties) Keys() []string { return append([]string(nil), p.keys...) }

// MarshalJSON writes the properties in insertion order.
func (p *Properties) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range p.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(p.vals[k])
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// Clone returns a deep copy of n, so a caller can decorate a reflected
// schema without touching the one in $defs.
func (n *Node) Clone() *Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Type = append(Types(nil), n.Type...)
	c.Required = append([]string(nil), n.Required...)
	if n.Properties != nil {
		c.Properties = NewProperties()
		for _, k := range n.Properties.keys {
			c.Properties.Set(k, n.Properties.vals[k].Clone())
		}
	}
	c.AdditionalProperties = n.AdditionalProperties.Clone()
	c.Items = n.Items.Clone()
	c.AnyOf = cloneAll(n.AnyOf)
	c.OneOf = cloneAll(n.OneOf)
	if n.Defs != nil {
		c.Defs = make(map[string]*Node, len(n.Defs))
		for k, v := range n.Defs {
			c.Defs[k] = v.Clone()
		}
	}
	return &c
}

func cloneAll(ns []*Node) []*Node {
	if ns == nil {
		return nil
	}
	out := make([]*Node, len(ns))
	for i, n := range ns {
		out[i] = n.Clone()
	}
	return out
}

// NonNull returns a copy of n that does not admit null at the top level. A
// command that normalizes a nil slice to [] before printing uses this for its
// payload, so the schema states the [] promise. Nested values keep their
// nullability: they are printed as encoding/json writes them.
func NonNull(n *Node) *Node {
	c := n.Clone()
	if len(c.Type) > 0 {
		var ts Types
		for _, t := range c.Type {
			if t != "null" {
				ts = append(ts, t)
			}
		}
		c.Type = ts
	}
	if len(c.AnyOf) > 0 {
		var keep []*Node
		for _, a := range c.AnyOf {
			if len(a.Type) == 1 && a.Type[0] == "null" && a.Ref == "" {
				continue
			}
			keep = append(keep, a)
		}
		if len(keep) == 1 {
			return keep[0]
		}
		c.AnyOf = keep
	}
	return c
}

// Reflector turns Go types into JSON Schema describing exactly what
// encoding/json writes for them: a field's json name, required unless tagged
// omitempty or omitzero, null admitted wherever encoding/json can write null
// (nil pointers, slices, and maps). Named struct types become $defs entries
// referenced by $ref, which also handles recursive types.
//
// The reflector refuses what it cannot describe faithfully: a type with its
// own MarshalJSON or MarshalText, the ",string" tag option, channels,
// functions, complex numbers, []byte (written as base64), non-string map
// keys, and two different types that share one name. A refusal is a build
// error for the schema, never a schema that lies.
type Reflector struct {
	defs   map[string]*Node
	types  map[string]reflect.Type
	rename map[reflect.Type]string
}

// NewReflector returns a reflector with no definitions.
func NewReflector() *Reflector {
	return &Reflector{defs: map[string]*Node{}, types: map[string]reflect.Type{}, rename: map[reflect.Type]string{}}
}

// Rename publishes the named struct t under name in $defs instead of its Go
// name, so an unexported type can carry a reader-facing name. Call it before
// reflecting anything that reaches t.
func (r *Reflector) Rename(t reflect.Type, name string) {
	r.rename[t] = name
}

// Defs returns every named struct schema reflected so far, keyed by type
// name, for a document's $defs.
func (r *Reflector) Defs() map[string]*Node {
	out := make(map[string]*Node, len(r.defs))
	for k, v := range r.defs {
		out[k] = v
	}
	return out
}

// Def returns the schema for one named struct already reflected.
func (r *Reflector) Def(name string) (*Node, bool) {
	n, ok := r.defs[name]
	return n, ok
}

var (
	jsonMarshaler = reflect.TypeFor[json.Marshaler]()
	textMarshaler = reflect.TypeFor[encoding.TextMarshaler]()
)

// Schema returns the schema for t, registering any named structs it reaches.
func (r *Reflector) Schema(t reflect.Type) (*Node, error) {
	return r.schema(t, t.String())
}

func (r *Reflector) schema(t reflect.Type, at string) (*Node, error) {
	if t.Implements(jsonMarshaler) || reflect.PointerTo(t).Implements(jsonMarshaler) {
		return nil, fmt.Errorf("%s: %s has its own MarshalJSON; reflection cannot describe it", at, t)
	}
	if t.Implements(textMarshaler) || reflect.PointerTo(t).Implements(textMarshaler) {
		return nil, fmt.Errorf("%s: %s has its own MarshalText; reflection cannot describe it", at, t)
	}
	switch t.Kind() {
	case reflect.Bool:
		return &Node{Type: Types{"boolean"}}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return &Node{Type: Types{"integer"}}, nil
	case reflect.Float32, reflect.Float64:
		return &Node{Type: Types{"number"}}, nil
	case reflect.String:
		return &Node{Type: Types{"string"}}, nil
	case reflect.Interface:
		return &Node{}, nil
	case reflect.Pointer:
		elem := t.Elem()
		for elem.Kind() == reflect.Pointer {
			elem = elem.Elem()
		}
		inner, err := r.schema(elem, at)
		if err != nil {
			return nil, err
		}
		return nullable(inner), nil
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return nil, fmt.Errorf("%s: %s is written as base64; describe it explicitly", at, t)
		}
		items, err := r.schema(t.Elem(), at+"[]")
		if err != nil {
			return nil, err
		}
		return &Node{Type: Types{"array", "null"}, Items: items}, nil
	case reflect.Array:
		items, err := r.schema(t.Elem(), at+"[]")
		if err != nil {
			return nil, err
		}
		return &Node{Type: Types{"array"}, Items: items}, nil
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return nil, fmt.Errorf("%s: map key %s is not a string", at, t.Key())
		}
		vals, err := r.schema(t.Elem(), at+"{}")
		if err != nil {
			return nil, err
		}
		return &Node{Type: Types{"object", "null"}, AdditionalProperties: vals}, nil
	case reflect.Struct:
		return r.structRef(t, at)
	}
	return nil, fmt.Errorf("%s: encoding/json cannot write a %s", at, t.Kind())
}

// nullable admits null alongside n's own type.
func nullable(n *Node) *Node {
	if n.Ref != "" || len(n.Type) == 0 {
		if len(n.Type) == 0 && n.Ref == "" && n.AnyOf == nil {
			return n // {} already admits null
		}
		return &Node{AnyOf: []*Node{n, {Type: Types{"null"}}}}
	}
	for _, typ := range n.Type {
		if typ == "null" {
			return n
		}
	}
	c := n.Clone()
	c.Type = append(c.Type, "null")
	return c
}

func (r *Reflector) structRef(t reflect.Type, at string) (*Node, error) {
	name := t.Name()
	if name == "" {
		return r.structSchema(t, at)
	}
	if n, ok := r.rename[t]; ok {
		name = n
	}
	if strings.ContainsAny(name, "[]") {
		return nil, fmt.Errorf("%s: generic type %s has no stable schema name", at, t)
	}
	if prev, ok := r.types[name]; ok {
		if prev != t {
			return nil, fmt.Errorf("%s: two types share the schema name %q: %s and %s", at, name, prev, t)
		}
		return &Node{Ref: "#/$defs/" + name}, nil
	}
	r.types[name] = t
	r.defs[name] = &Node{} // placeholder: a recursive reference resolves to it
	n, err := r.structSchema(t, name)
	if err != nil {
		return nil, err
	}
	r.defs[name] = n
	return &Node{Ref: "#/$defs/" + name}, nil
}

type field struct {
	name     string
	typ      reflect.Type
	required bool
}

func (r *Reflector) structSchema(t reflect.Type, at string) (*Node, error) {
	fields, err := structFields(t, at)
	if err != nil {
		return nil, err
	}
	n := &Node{Type: Types{"object"}, Properties: NewProperties()}
	for _, f := range fields {
		fs, err := r.schema(f.typ, at+"."+f.name)
		if err != nil {
			return nil, err
		}
		n.Properties.Set(f.name, fs)
		if f.required {
			n.Required = append(n.Required, f.name)
		}
	}
	return n, nil
}

// structFields lists the members encoding/json writes for t, in order,
// promoting an untagged embedded struct's fields as encoding/json does. Two
// members with one name are refused rather than resolved, since the
// encoding/json tie-break is subtle enough to get wrong silently.
func structFields(t reflect.Type, at string) ([]field, error) {
	var out []field
	seen := map[string]bool{}
	for i := range t.NumField() {
		sf := t.Field(i)
		tag, hasTag := sf.Tag.Lookup("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if sf.Anonymous && name == "" {
			ft := sf.Type
			if ft.Kind() == reflect.Pointer {
				return nil, fmt.Errorf("%s: embedded pointer %s is not supported", at, ft)
			}
			if ft.Kind() == reflect.Struct {
				inner, err := structFields(ft, at+"."+ft.Name())
				if err != nil {
					return nil, err
				}
				for _, f := range inner {
					if seen[f.name] {
						return nil, fmt.Errorf("%s: member %q appears twice", at, f.name)
					}
					seen[f.name] = true
					out = append(out, f)
				}
				continue
			}
		}
		if !sf.IsExported() {
			continue
		}
		if !hasTag || name == "" {
			name = sf.Name
		}
		required := true
		for _, o := range strings.Split(opts, ",") {
			switch o {
			case "omitempty", "omitzero":
				required = false
			case "string":
				return nil, fmt.Errorf("%s.%s: the \",string\" tag option is not supported", at, sf.Name)
			}
		}
		if seen[name] {
			return nil, fmt.Errorf("%s: member %q appears twice", at, name)
		}
		seen[name] = true
		out = append(out, field{name: name, typ: sf.Type, required: required})
	}
	return out, nil
}
