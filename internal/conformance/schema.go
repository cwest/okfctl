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
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

// Schema is the subset of JSON Schema 2020-12 that conformance/case.schema.json
// uses, enough to check every case.json offline from `go test ./...`. CI also
// runs a full JSON Schema validator over the same files; when the two
// disagree, the full validator wins. ParseSchema rejects any keyword it does
// not implement, so a schema change can never silently stop being checked.
type Schema struct {
	root map[string]any
}

var supportedKeywords = map[string]bool{
	// checked
	"type": true, "required": true, "properties": true, "additionalProperties": true,
	"items": true, "enum": true, "pattern": true, "minItems": true, "minProperties": true,
	"$ref": true,
	// annotations and containers, no check of their own
	"$schema": true, "$id": true, "$defs": true, "title": true, "description": true,
}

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
		case "properties", "$defs":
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
		}
	}
	return nil
}

// Validate returns one message per violation of the schema by doc (a value
// decoded by encoding/json). An empty result means doc is valid.
func (s *Schema) Validate(doc any) []string {
	var errs []string
	s.validate(s.root, doc, "", &errs)
	return errs
}

func (s *Schema) resolve(ref string) (map[string]any, bool) {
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

func (s *Schema) validate(sch map[string]any, v any, at string, errs *[]string) {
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
		s.validate(target, v, at, errs)
	}
	if t, ok := sch["type"].(string); ok && !hasType(v, t) {
		fail("expected %s, got %s", t, typeName(v))
		return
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
	switch val := v.(type) {
	case []any:
		if n, ok := sch["minItems"].(float64); ok && float64(len(val)) < n {
			fail("expected at least %d item(s), got %d", int(n), len(val))
		}
		if items, ok := sch["items"].(map[string]any); ok {
			for i, item := range val {
				s.validate(items, item, fmt.Sprintf("%s/%d", at, i), errs)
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
		props, _ := sch["properties"].(map[string]any)
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if ps, ok := props[k].(map[string]any); ok {
				s.validate(ps, val[k], at+"/"+k, errs)
				continue
			}
			switch ap := sch["additionalProperties"].(type) {
			case bool:
				if !ap {
					fail("property %q is not allowed", k)
				}
			case map[string]any:
				s.validate(ap, val[k], at+"/"+k, errs)
			}
		}
	}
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
