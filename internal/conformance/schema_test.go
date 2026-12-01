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

package conformance

import (
	"encoding/json"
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
	if _, err := ParseSchema([]byte(`{"type":"object","oneOf":[{"type":"object"}]}`)); err == nil {
		t.Fatal("unsupported keyword oneOf must be rejected")
	}
}
