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

// Package jsonschema is okfctl's own small JSON Schema (draft 2020-12)
// toolkit: a reflector that generates a schema from a Go type, and a
// validator for the subset of keywords okfctl's schemas use. It has no
// dependency outside the standard library.
//
// The validator checks conformance/case.schema.json, the machine-output
// schemas, and okfctl's SARIF output against the vendored SARIF 2.1.0 schema
// (draft-04) offline from `go test ./...`. CI also runs a full JSON Schema
// validator over the same files; when the two disagree, the full validator
// wins. ParseSchema rejects any keyword it does not implement, so a schema
// change can never silently stop being checked.
package jsonschema

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Schema is a parsed schema document, ready to validate values.
type Schema struct {
	root map[string]any
}

var supportedKeywords = map[string]bool{
	// checked
	"type": true, "required": true, "properties": true, "additionalProperties": true,
	"items": true, "enum": true, "const": true, "pattern": true, "minItems": true,
	"minProperties": true, "$ref": true, "anyOf": true, "oneOf": true,
	// checked, for the draft-04 SARIF 2.1.0 schema (testdata/sarif)
	"uniqueItems": true, "minimum": true, "maximum": true, "format": true,
	// annotations and containers, no check of their own
	"$schema": true, "$id": true, "$defs": true, "title": true, "description": true,
	// the draft-04 spellings of $id and $defs, and default
	"id": true, "definitions": true, "default": true,
}

// checkedFormats are the format values Validate checks. Any other format is a
// parse error, for the same reason an unknown keyword is.
var checkedFormats = map[string]bool{"uri": true, "uri-reference": true, "date-time": true}

// ParseSchema parses a schema document and checks that it uses only the
// supported keywords.
func ParseSchema(raw []byte) (*Schema, error) {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	if err := checkKeywords(root, "#"); err != nil {
		return nil, err
	}
	return &Schema{root: root}, nil
}

func checkKeywords(s map[string]any, at string) error {
	for k, v := range s {
		if !supportedKeywords[k] {
			return fmt.Errorf("%s: unsupported schema keyword %q", at, k)
		}
		switch k {
		case "properties", "$defs", "definitions":
			m, _ := v.(map[string]any)
			for name, sub := range m {
				if sm, ok := sub.(map[string]any); ok {
					if err := checkKeywords(sm, at+"/"+k+"/"+name); err != nil {
						return err
					}
				}
			}
		case "items", "additionalProperties":
			if sm, ok := v.(map[string]any); ok {
				if err := checkKeywords(sm, at+"/"+k); err != nil {
					return err
				}
			}
		case "anyOf", "oneOf":
			list, _ := v.([]any)
			for i, sub := range list {
				if sm, ok := sub.(map[string]any); ok {
					if err := checkKeywords(sm, fmt.Sprintf("%s/%s/%d", at, k, i)); err != nil {
						return err
					}
				}
			}
		case "format":
			if f, _ := v.(string); !checkedFormats[f] {
				return fmt.Errorf("%s: unsupported format %q", at, f)
			}
		}
	}
	return nil
}

// Validate returns one message per violation of the schema by doc (a value
// decoded by encoding/json). An empty result means doc is valid.
func (s *Schema) Validate(doc any) []string {
	var errs []string
	s.validate(s.root, doc, "", false, &errs)
	return errs
}

// ValidateClosed is Validate with one stricter reading: an object schema
// that lists properties and says nothing about additionalProperties admits
// no other member. JSON Schema leaves such an object open, and the published
// schemas stay open so a reader ignores members it doesn't know; a test uses
// this mode to prove the document okfctl emits carries no member its schema
// fails to describe.
func (s *Schema) ValidateClosed(doc any) []string {
	var errs []string
	s.validate(s.root, doc, "", true, &errs)
	return errs
}

func (s *Schema) resolve(ref string) (map[string]any, bool) {
	if ref == "#" {
		return s.root, true
	}
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	var cur any = s.root
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur = m[part]
	}
	m, ok := cur.(map[string]any)
	return m, ok
}

func (s *Schema) validate(sch map[string]any, v any, at string, closed bool, errs *[]string) {
	where := at
	if where == "" {
		where = "/"
	}
	fail := func(format string, args ...any) {
		*errs = append(*errs, where+": "+fmt.Sprintf(format, args...))
	}
	if ref, ok := sch["$ref"].(string); ok {
		target, ok := s.resolve(ref)
		if !ok {
			fail("cannot resolve $ref %q", ref)
			return
		}
		s.validate(target, v, at, closed, errs)
	}
	switch t := sch["type"].(type) {
	case string:
		if !hasType(v, t) {
			fail("expected %s, got %s", t, typeName(v))
			return
		}
	case []any:
		matched := false
		var names []string
		for _, one := range t {
			name, _ := one.(string)
			names = append(names, name)
			if hasType(v, name) {
				matched = true
			}
		}
		if !matched {
			fail("expected %s, got %s", strings.Join(names, " or "), typeName(v))
			return
		}
	}
	if c, ok := sch["const"]; ok && !reflect.DeepEqual(c, v) {
		fail("%s is not %s", mustJSON(v), mustJSON(c))
	}
	if enum, ok := sch["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if reflect.DeepEqual(e, v) {
				found = true
				break
			}
		}
		if !found {
			fail("%s is not one of %s", mustJSON(v), mustJSON(enum))
		}
	}
	if list, ok := sch["anyOf"].([]any); ok {
		if n, why := s.countMatches(list, v, at, closed); n == 0 {
			fail("matches no anyOf alternative: %s", strings.Join(why, "; "))
		}
	}
	if list, ok := sch["oneOf"].([]any); ok {
		switch n, why := s.countMatches(list, v, at, closed); {
		case n == 0:
			fail("matches no oneOf alternative: %s", strings.Join(why, "; "))
		case n > 1:
			fail("matches %d oneOf alternatives, want exactly one", n)
		}
	}
	if p, ok := sch["pattern"].(string); ok {
		if str, isStr := v.(string); isStr {
			re, err := regexp.Compile(p)
			switch {
			case err != nil:
				fail("bad pattern %q: %v", p, err)
			case !re.MatchString(str):
				fail("%q does not match %s", str, p)
			}
		}
	}
	if f, ok := sch["format"].(string); ok {
		if str, isStr := v.(string); isStr {
			if why := formatViolation(f, str); why != "" {
				fail("%q is not %s", str, why)
			}
		}
	}
	if n, ok := v.(float64); ok {
		if lim, ok := sch["minimum"].(float64); ok && n < lim {
			fail("%v is less than the minimum %v", n, lim)
		}
		if lim, ok := sch["maximum"].(float64); ok && n > lim {
			fail("%v is greater than the maximum %v", n, lim)
		}
	}
	switch val := v.(type) {
	case []any:
		if n, ok := sch["minItems"].(float64); ok && float64(len(val)) < n {
			fail("expected at least %d item(s), got %d", int(n), len(val))
		}
		if u, _ := sch["uniqueItems"].(bool); u {
		unique:
			for i := range val {
				for j := i + 1; j < len(val); j++ {
					if reflect.DeepEqual(val[i], val[j]) {
						fail("items %d and %d are equal", i, j)
						break unique
					}
				}
			}
		}
		if items, ok := sch["items"].(map[string]any); ok {
			for i, item := range val {
				s.validate(items, item, fmt.Sprintf("%s/%d", at, i), closed, errs)
			}
		}
	case map[string]any:
		if n, ok := sch["minProperties"].(float64); ok && float64(len(val)) < n {
			fail("expected at least %d property(ies), got %d", int(n), len(val))
		}
		if req, ok := sch["required"].([]any); ok {
			for _, r := range req {
				if name, _ := r.(string); name != "" {
					if _, present := val[name]; !present {
						fail("missing required property %q", name)
					}
				}
			}
		}
		props, hasProps := sch["properties"].(map[string]any)
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if ps, ok := props[k].(map[string]any); ok {
				s.validate(ps, val[k], at+"/"+k, closed, errs)
				continue
			}
			switch ap := sch["additionalProperties"].(type) {
			case bool:
				if !ap {
					fail("property %q is not allowed", k)
				}
			case map[string]any:
				s.validate(ap, val[k], at+"/"+k, closed, errs)
			case nil:
				if closed && hasProps {
					fail("property %q is not described by the schema", k)
				}
			}
		}
	}
}

// countMatches reports how many alternatives v satisfies, with the first
// violation of each alternative it fails, for the error message.
func (s *Schema) countMatches(list []any, v any, at string, closed bool) (int, []string) {
	n := 0
	var why []string
	for i, alt := range list {
		am, _ := alt.(map[string]any)
		var sub []string
		s.validate(am, v, at, closed, &sub)
		if len(sub) == 0 {
			n++
			continue
		}
		why = append(why, fmt.Sprintf("[%d] %s", i, sub[0]))
	}
	return n, why
}

// uriForbidden are the characters RFC 3986 never allows unencoded in a URI.
const uriForbidden = " \"<>\\^`{|}"

// formatViolation checks str against a format and names what it should have
// been, or returns "" when it conforms: "uri" is an absolute URI (RFC 3986,
// with a scheme), "uri-reference" an absolute URI or a relative reference,
// "date-time" an RFC 3339 date-time.
func formatViolation(format, str string) string {
	switch format {
	case "uri", "uri-reference":
		want := "a URI reference"
		if format == "uri" {
			want = "an absolute URI"
		}
		if strings.ContainsAny(str, uriForbidden) || strings.ContainsFunc(str, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return want
		}
		u, err := url.Parse(str)
		if err != nil || (format == "uri" && !u.IsAbs()) {
			return want
		}
	case "date-time":
		if _, err := time.Parse(time.RFC3339Nano, str); err != nil {
			return "an RFC 3339 date-time"
		}
	}
	return ""
}

func hasType(v any, t string) bool {
	switch t {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == float64(int64(f))
	case "null":
		return v == nil
	}
	return false
}

func typeName(v any) string {
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case nil:
		return "null"
	}
	return fmt.Sprintf("%T", v)
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
