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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tinySchema = `{
  "type": "object",
  "required": ["id", "kind"],
  "additionalProperties": false,
  "properties": {
    "id": {"type": "string", "pattern": "^[0-9]+-[a-z]+$"},
    "kind": {"enum": ["consumer"]},
    "spec": {"type": "array", "minItems": 1, "items": {"$ref": "#/$defs/clause"}},
    "expect": {"type": "object", "minProperties": 1, "additionalProperties": {"type": "boolean"}}
  },
  "$defs": {"clause": {"type": "string", "pattern": "^§"}}
}`

func validateString(t *testing.T, schema, doc string) []string {
	t.Helper()
	s, err := ParseSchema([]byte(schema))
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var v any
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		t.Fatal(err)
	}
	return s.Validate(v)
}

func TestSchema_AcceptsValid(t *testing.T) {
	if errs := validateString(t, tinySchema, `{"id":"6-links","kind":"consumer","spec":["§6"],"expect":{"x":true}}`); len(errs) != 0 {
		t.Fatalf("valid doc rejected: %v", errs)
	}
}

func TestSchema_RejectsEachKeyword(t *testing.T) {
	for name, tc := range map[string]struct{ doc, want string }{
		"required":             {`{"id":"6-links"}`, `missing required property "kind"`},
		"additionalProperties": {`{"id":"6-links","kind":"consumer","extra":1}`, `"extra" is not allowed`},
		"type":                 {`{"id":6,"kind":"consumer"}`, `/id: expected string`},
		"pattern":              {`{"id":"links","kind":"consumer"}`, `/id: "links" does not match`},
		"enum":                 {`{"id":"6-links","kind":"producer"}`, `/kind: "producer" is not one of`},
		"minItems":             {`{"id":"6-links","kind":"consumer","spec":[]}`, `/spec: expected at least 1 item`},
		"ref+items":            {`{"id":"6-links","kind":"consumer","spec":["6"]}`, `/spec/0: "6" does not match`},
		"minProperties":        {`{"id":"6-links","kind":"consumer","expect":{}}`, `/expect: expected at least 1 propert`},
		"additionalSchema":     {`{"id":"6-links","kind":"consumer","expect":{"x":1}}`, `/expect/x: expected boolean`},
	} {
		errs := strings.Join(validateString(t, tinySchema, tc.doc), "\n")
		if !strings.Contains(errs, tc.want) {
			t.Errorf("%s: want error containing %q, got:\n%s", name, tc.want, errs)
		}
	}
}

func TestSchema_UnsupportedKeywordIsAnError(t *testing.T) {
	// A keyword this validator does not implement must not be skipped
	// silently, or a schema change could stop being checked.
	if _, err := ParseSchema([]byte(`{"type":"object","patternProperties":{"^x":{"type":"string"}}}`)); err == nil {
		t.Fatal("unsupported keyword patternProperties must be rejected")
	}
	// Nested inside a combinator too.
	if _, err := ParseSchema([]byte(`{"anyOf":[{"not":{"type":"object"}}]}`)); err == nil {
		t.Fatal("unsupported keyword not inside anyOf must be rejected")
	}
}

const combinedSchema = `{
  "oneOf": [
    {"type": "object", "required": ["status", "data"],
     "properties": {"status": {"const": "ok"}, "data": {"type": ["array", "null"], "items": {"type": "integer"}}}},
    {"type": "object", "required": ["status", "error"],
     "properties": {"status": {"const": "error"}, "error": {"type": "string"}}}
  ],
  "$defs": {"either": {"anyOf": [{"type": "string"}, {"type": "integer"}]}}
}`

func TestSchema_ConstTypeListAndCombinators(t *testing.T) {
	for doc, wantOK := range map[string]bool{
		`{"status":"ok","data":[1,2]}`:              true,
		`{"status":"ok","data":null}`:               true,
		`{"status":"error","error":"x"}`:            true,
		`{"status":"ok","data":"x"}`:                false, // type list
		`{"status":"ok","error":"x"}`:               false, // ok branch needs data; error branch needs status error
		`{"status":"maybe","data":[]}`:              false, // const
		`{"status":"error","data":[],"x":1}`:        false,
		`{"status":"ok","data":[1,"two",3]}`:        false,
		`{"status":"error","error":"x","data":[1]}`: true, // open: extra members are allowed
	} {
		errs := validateString(t, combinedSchema, doc)
		if (len(errs) == 0) != wantOK {
			t.Errorf("%s: valid=%v, want %v (%v)", doc, len(errs) == 0, wantOK, errs)
		}
	}
	anyOf := `{"$ref":"#/$defs/either","$defs":{"either":{"anyOf":[{"type":"string"},{"type":"integer"}]}}}`
	for doc, wantOK := range map[string]bool{`"x"`: true, `3`: true, `true`: false} {
		if errs := validateString(t, anyOf, doc); (len(errs) == 0) != wantOK {
			t.Errorf("anyOf %s: valid=%v, want %v (%v)", doc, len(errs) == 0, wantOK, errs)
		}
	}
	// oneOf means exactly one: a value both branches accept fails.
	both := `{"oneOf":[{"type":"integer"},{"type":"number"}]}`
	if errs := validateString(t, both, `3`); len(errs) == 0 {
		t.Error("oneOf: a value matching two branches must fail")
	}
}

// ValidateClosed treats an object schema with properties and no
// additionalProperties as closed, so a test can prove the emitted document
// carries no member the schema leaves undescribed. Validate stays open, as a
// JSON Schema validator is.
func TestSchema_ValidateClosedRejectsUndescribedMembers(t *testing.T) {
	s, err := ParseSchema([]byte(combinedSchema))
	if err != nil {
		t.Fatal(err)
	}
	var v any
	_ = json.Unmarshal([]byte(`{"status":"error","error":"x","data":[1]}`), &v)
	if errs := s.Validate(v); len(errs) != 0 {
		t.Fatalf("open validation must accept an extra member: %v", errs)
	}
	errs := s.ValidateClosed(v)
	if len(errs) == 0 {
		t.Fatal("closed validation must reject the undescribed data member")
	}
	_ = json.Unmarshal([]byte(`{"status":"ok","data":[1]}`), &v)
	if errs := s.ValidateClosed(v); len(errs) != 0 {
		t.Fatalf("closed validation rejected a described document: %v", errs)
	}
}

// draft04Schema uses the draft-04 keywords the SARIF 2.1.0 schema relies on
// beyond the 2020-12 subset: id, definitions, default, uniqueItems, minimum,
// maximum, and three formats.
const draft04Schema = `{
  "$schema": "http://json-schema.org/draft-04/schema#",
  "id": "https://example.test/s.json",
  "type": "object",
  "properties": {
    "runs":  {"type": ["array", "null"], "uniqueItems": true, "items": {"$ref": "#/definitions/run"}},
    "count": {"type": "integer", "minimum": 0, "maximum": 3, "default": 0},
    "uri":   {"type": "string", "format": "uri"},
    "ref":   {"type": "string", "format": "uri-reference"},
    "at":    {"type": "string", "format": "date-time"}
  },
  "definitions": {"run": {"type": "string"}}
}`

func TestSchema_Draft04KeywordsAcceptValid(t *testing.T) {
	for _, doc := range []string{
		`{"runs":["a","b"],"count":3,"uri":"https://x.test/a","ref":"wine/oak.md","at":"2026-06-30T14:00:00Z"}`,
		`{"runs":null,"count":0,"ref":"https://x.test/","at":"2026-06-30T14:00:00.5+02:00"}`,
		`{"ref":"wine/old%20oak.md"}`,
	} {
		if errs := validateString(t, draft04Schema, doc); len(errs) != 0 {
			t.Errorf("valid doc rejected: %s\n%v", doc, errs)
		}
	}
}

func TestSchema_Draft04KeywordsRejectEach(t *testing.T) {
	for name, tc := range map[string]struct{ doc, want string }{
		"uniqueItems":   {`{"runs":["a","a"]}`, `/runs: items 0 and 1 are equal`},
		"definitions":   {`{"runs":[1]}`, `/runs/0: expected string`},
		"minimum":       {`{"count":-1}`, `/count: -1 is less than the minimum 0`},
		"maximum":       {`{"count":4}`, `/count: 4 is greater than the maximum 3`},
		"format uri":    {`{"uri":"wine/oak.md"}`, `/uri: "wine/oak.md" is not an absolute URI`},
		"format uriref": {`{"ref":"a b"}`, `/ref: "a b" is not a URI reference`},
		"format date":   {`{"at":"2026-06-30 14:00"}`, `/at: "2026-06-30 14:00" is not an RFC 3339 date-time`},
	} {
		errs := strings.Join(validateString(t, draft04Schema, tc.doc), "\n")
		if !strings.Contains(errs, tc.want) {
			t.Errorf("%s: want error containing %q, got:\n%s", name, tc.want, errs)
		}
	}
}

// A format this validator does not check is a parse error, like an unknown
// keyword: "email" must not pass every string unchecked.
func TestSchema_UnsupportedFormatIsAnError(t *testing.T) {
	if _, err := ParseSchema([]byte(`{"properties":{"a":{"type":"string","format":"email"}}}`)); err == nil {
		t.Fatal("unsupported format email must be rejected")
	}
}

// The vendored SARIF 2.1.0 schema parses: every keyword and format it uses is
// one this validator checks or knows to be an annotation.
func TestSchema_ParsesTheVendoredSARIFSchema(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "sarif", "sarif-schema-2.1.0.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSchema(raw); err != nil {
		t.Fatalf("SARIF 2.1.0 schema: %v", err)
	}
}
