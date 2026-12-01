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

// Package conformance runs the language-neutral OKF conformance suite in the
// repository's conformance/ directory against okfctl's reader. The suite's
// format and comparison rules are defined by conformance/README.md; this
// package implements that contract in Go and depends on it, never the reverse.
package conformance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
)

// Edge is one edge of the bundle graph (OKF §6.4). Via is "link" for a §6.1
// link and "path" for a §6.2 path field.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Via  string `json:"via"`
}

func (e Edge) String() string { return fmt.Sprintf("%s -> %s (%s)", e.From, e.To, e.Via) }

// Violation names a file and the §11.1 rule it breaks.
type Violation struct {
	File string `json:"file"`
	Rule string `json:"rule"`
}

func (v Violation) String() string { return fmt.Sprintf("%s: %s", v.File, v.Rule) }

// Alternative is the set of checks one permitted outcome makes. A nil field is
// not checked.
type Alternative struct {
	Concepts    *[]string                             `json:"concepts,omitempty"`
	Edges       *[]Edge                               `json:"edges,omitempty"`
	Violations  *[]Violation                          `json:"violations,omitempty"`
	Frontmatter map[string]map[string]json.RawMessage `json:"frontmatter,omitempty"`
}

// Expectation is a case's `expect` object.
type Expectation struct {
	Conformant *bool `json:"conformant"`
	Alternative
	// AnyOf lists the permitted outcomes where the spec says MAY. The
	// observation must match at least one, on top of the fields above.
	AnyOf []Alternative `json:"any_of,omitempty"`
}

// Observation is what an adapter prints for one bundle.
type Observation struct {
	Conformant  *bool                                 `json:"conformant"`
	Violations  *[]Violation                          `json:"violations"`
	Concepts    *[]string                             `json:"concepts"`
	Edges       *[]Edge                               `json:"edges"`
	Frontmatter map[string]map[string]json.RawMessage `json:"frontmatter"`
}

// Compare checks an observation against an expectation per the contract in
// conformance/README.md and returns one line per difference. An empty result
// is a pass. Lists compare as sets, fields the expectation does not name are
// ignored, and anything else the adapter prints (warnings) is ignored.
func Compare(exp Expectation, got Observation) []string {
	var diffs []string
	switch {
	case exp.Conformant == nil:
		diffs = append(diffs, "expect.conformant is required")
	case got.Conformant == nil:
		diffs = append(diffs, "conformant: missing from the adapter output")
	case *exp.Conformant != *got.Conformant:
		diffs = append(diffs, fmt.Sprintf("conformant: expected %v, got %v", *exp.Conformant, *got.Conformant))
	}
	diffs = append(diffs, compareAlternative(exp.Alternative, got)...)
	if len(exp.AnyOf) == 0 {
		return diffs
	}
	var alts []string
	for i, a := range exp.AnyOf {
		d := compareAlternative(a, got)
		if len(d) == 0 {
			return diffs
		}
		for _, line := range d {
			alts = append(alts, fmt.Sprintf("  any_of[%d]: %s", i, line))
		}
	}
	diffs = append(diffs, "any_of: the output matches no permitted alternative")
	return append(diffs, alts...)
}

func compareAlternative(a Alternative, got Observation) []string {
	var diffs []string
	if a.Concepts != nil {
		diffs = append(diffs, compareSet("concepts", *a.Concepts, got.Concepts, func(s string) string { return s })...)
	}
	if a.Edges != nil {
		diffs = append(diffs, compareSet("edges", *a.Edges, got.Edges, Edge.String)...)
	}
	if a.Violations != nil {
		diffs = append(diffs, compareSet("violations", *a.Violations, got.Violations, Violation.String)...)
	}
	diffs = append(diffs, compareFrontmatter(a.Frontmatter, got.Frontmatter)...)
	return diffs
}

func compareSet[T any](field string, want []T, got *[]T, key func(T) string) []string {
	if got == nil {
		return []string{field + ": missing from the adapter output"}
	}
	w, g := keySet(want, key), keySet(*got, key)
	var diffs []string
	for _, k := range sortedKeys(w) {
		if !g[k] {
			diffs = append(diffs, fmt.Sprintf("%s: missing %s", field, k))
		}
	}
	for _, k := range sortedKeys(g) {
		if !w[k] {
			diffs = append(diffs, fmt.Sprintf("%s: unexpected %s", field, k))
		}
	}
	return diffs
}

func keySet[T any](xs []T, key func(T) string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[key(x)] = true
	}
	return m
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// compareFrontmatter checks each named key of each named file. A file the
// expectation names must be in the output. An expected null means the key is
// absent (§11.2 rule 1); any other value must be equal as JSON.
func compareFrontmatter(want, got map[string]map[string]json.RawMessage) []string {
	var diffs []string
	for _, file := range sortedKeys(want) {
		gotKeys, ok := got[file]
		if !ok {
			diffs = append(diffs, fmt.Sprintf("frontmatter: %s missing from the adapter output", file))
			continue
		}
		for _, key := range sortedKeys(want[file]) {
			wv := want[file][key]
			gv, present := gotKeys[key]
			if isNull(wv) {
				if present && !isNull(gv) {
					diffs = append(diffs, fmt.Sprintf("frontmatter: %s %s: expected absent, got %s", file, key, compact(gv)))
				}
				continue
			}
			if !present {
				diffs = append(diffs, fmt.Sprintf("frontmatter: %s %s: expected %s, got absent", file, key, compact(wv)))
				continue
			}
			if !jsonEqual(wv, gv) {
				diffs = append(diffs, fmt.Sprintf("frontmatter: %s %s: expected %s, got %s", file, key, compact(wv), compact(gv)))
			}
		}
	}
	return diffs
}

func isNull(r json.RawMessage) bool { return len(r) == 0 || string(bytes.TrimSpace(r)) == "null" }

func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func compact(r json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, r) != nil {
		return string(r)
	}
	return buf.String()
}
