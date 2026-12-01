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
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// suiteDir is the language-neutral suite, relative to this package.
var suiteDir = filepath.Join("..", "..", "conformance")

// knownDivergences lists the cases okfctl is known to fail, keyed by case ID,
// each with the reason. A listed case still runs, and the test fails if it
// starts to pass, so the entry has to be removed when okfctl is fixed. Never
// change a case's expected result to match okfctl; list it here instead.
var knownDivergences = map[string]string{
	"12.1-body-link-v0.2-no-fallback": "okfctl extends the §12.1 bundle-root fallback from path fields to body links in 0.2 and undeclared bundles (internal/okf/resolve.go, ResolveLink), so it keeps the edge the spec's link rule leaves broken",
}

// suiteCase is one case directory, decoded.
type suiteCase struct {
	ID         string      `json:"id"`
	Spec       []string    `json:"spec"`
	Kind       string      `json:"kind"`
	Desc       string      `json:"description"`
	ControlFor []string    `json:"control_for"`
	Expect     Expectation `json:"expect"`

	dir string
	raw []byte
}

func loadCases(t *testing.T) []suiteCase {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(suiteDir, "cases"))
	if err != nil {
		t.Fatalf("read suite: %v", err)
	}
	var cases []suiteCase
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(suiteDir, "cases", e.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "case.json"))
		if err != nil {
			t.Fatalf("case %s: %v", e.Name(), err)
		}
		var c suiteCase
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("case %s: case.json: %v", e.Name(), err)
		}
		c.dir, c.raw = dir, raw
		cases = append(cases, c)
	}
	if len(cases) == 0 {
		t.Fatal("the suite has no cases")
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	return cases
}

func loadSchema(t *testing.T) *Schema {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(suiteDir, "case.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSchema(raw)
	if err != nil {
		t.Fatalf("case.schema.json: %v", err)
	}
	return s
}

// TestConformanceSuite_CasesMatchSchema checks every case.json against
// case.schema.json, and the layout rules the schema cannot express.
func TestConformanceSuite_CasesMatchSchema(t *testing.T) {
	s := loadSchema(t)
	for _, c := range loadCases(t) {
		name := filepath.Base(c.dir)
		t.Run(name, func(t *testing.T) {
			var doc any
			if err := json.Unmarshal(c.raw, &doc); err != nil {
				t.Fatal(err)
			}
			for _, e := range s.Validate(doc) {
				t.Errorf("case %s: case.json: %s", name, e)
			}
			if c.ID != name {
				t.Errorf("case %s: id %q must equal the directory name", name, c.ID)
			}
			if st, err := os.Stat(filepath.Join(c.dir, "bundle")); err != nil || !st.IsDir() {
				t.Errorf("case %s: no bundle/ directory", name)
			}
		})
	}
}

// TestConformanceSuite_SchemaRejectsBadCase is the negative control for the
// schema check: a case.json that breaks the format must be rejected.
func TestConformanceSuite_SchemaRejectsBadCase(t *testing.T) {
	s := loadSchema(t)
	// The fixture CI feeds the full JSON Schema validator as its negative
	// control must fail here too, so the two validators cannot drift apart.
	raw, err := os.ReadFile(filepath.Join("testdata", "invalid-case.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture any
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if errs := s.Validate(fixture); len(errs) < 4 {
		t.Errorf("testdata/invalid-case.json breaks four rules; the schema check found %d: %v", len(errs), errs)
	}
	for name, doc := range map[string]string{
		"no kind":         `{"id":"6-x","spec":["§6"],"expect":{"conformant":true}}`,
		"producer kind":   `{"id":"6-x","spec":["§6"],"kind":"producer","expect":{"conformant":true}}`,
		"no spec clause":  `{"id":"6-x","spec":[],"kind":"consumer","expect":{"conformant":true}}`,
		"bad clause":      `{"id":"6-x","spec":["section 6"],"kind":"consumer","expect":{"conformant":true}}`,
		"no conformant":   `{"id":"6-x","spec":["§6"],"kind":"consumer","expect":{}}`,
		"bad via":         `{"id":"6-x","spec":["§6"],"kind":"consumer","expect":{"conformant":true,"edges":[{"from":"a.md","to":"b.md","via":"wikilink"}]}}`,
		"bad rule":        `{"id":"6-x","spec":["§6"],"kind":"consumer","expect":{"conformant":false,"violations":[{"file":"a.md","rule":"missing type"}]}}`,
		"one alternative": `{"id":"6-x","spec":["§6"],"kind":"consumer","expect":{"conformant":true,"any_of":[{"edges":[]}]}}`,
		"unknown expect":  `{"id":"6-x","spec":["§6"],"kind":"consumer","expect":{"conformant":true,"warnings":[]}}`,
		"rooted path":     `{"id":"6-x","spec":["§6"],"kind":"consumer","expect":{"conformant":true,"concepts":["/a.md"]}}`,
	} {
		var v any
		if err := json.Unmarshal([]byte(doc), &v); err != nil {
			t.Fatal(err)
		}
		if errs := s.Validate(v); len(errs) == 0 {
			t.Errorf("%s: the schema accepted %s", name, doc)
		}
	}
}

// TestConformanceSuite_EveryRuleHasAControl keeps each rule paired with a
// control: every control_for entry names a case in the suite, and every case
// is either a control or has one.
func TestConformanceSuite_EveryRuleHasAControl(t *testing.T) {
	cases := loadCases(t)
	ids := map[string]bool{}
	for _, c := range cases {
		ids[c.ID] = true
	}
	controlled := map[string]bool{}
	for _, c := range cases {
		for _, target := range c.ControlFor {
			if !ids[target] {
				t.Errorf("case %s is a control for %q, which is not a case", c.ID, target)
			}
			controlled[target] = true
		}
	}
	for _, c := range cases {
		if len(c.ControlFor) == 0 && !controlled[c.ID] {
			t.Errorf("case %s has no control: add a similar case that must pass, with control_for: [%q]", c.ID, c.ID)
		}
	}
}

// TestConformanceSuite_Okfctl runs every case through okfctl's reader. A
// failure names the case ID and prints the expected and actual results.
func TestConformanceSuite_Okfctl(t *testing.T) {
	for _, c := range loadCases(t) {
		t.Run(c.ID, func(t *testing.T) {
			got, err := Observe(filepath.Join(c.dir, "bundle"))
			if err != nil {
				t.Fatalf("case %s: okfctl could not read the bundle: %v", c.ID, err)
			}
			diffs := Compare(c.Expect, got)
			reason, divergent := knownDivergences[c.ID]
			switch {
			case divergent && len(diffs) == 0:
				t.Fatalf("case %s now passes; remove it from knownDivergences", c.ID)
			case divergent:
				t.Logf("case %s: known divergence: %s", c.ID, reason)
			case len(diffs) != 0:
				t.Fatalf("case %s (%s) failed:\n  %s\n%s", c.ID, strings.Join(c.Spec, ", "),
					strings.Join(diffs, "\n  "), sideBySide(c.raw, got))
			}
		})
	}
}

// TestConformanceSuite_DivergencesNameRealCases keeps the divergence list from
// going stale: every entry must name a case in the suite.
func TestConformanceSuite_DivergencesNameRealCases(t *testing.T) {
	ids := map[string]bool{}
	for _, c := range loadCases(t) {
		ids[c.ID] = true
	}
	for id := range knownDivergences {
		if !ids[id] {
			t.Errorf("knownDivergences lists %q, which is not a case", id)
		}
	}
}

func sideBySide(caseJSON []byte, got Observation) string {
	var c struct {
		Expect json.RawMessage `json:"expect"`
	}
	_ = json.Unmarshal(caseJSON, &c)
	act, _ := json.MarshalIndent(got, "  ", "  ")
	return fmt.Sprintf("expected:\n  %s\nactual:\n  %s", indentJSON(c.Expect), act)
}

func indentJSON(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, err := json.MarshalIndent(v, "  ", "  ")
	if err != nil {
		return string(raw)
	}
	return string(b)
}
