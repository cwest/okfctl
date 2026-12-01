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
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeBundle(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestObserve_ConceptsEdgesAndFrontmatter(t *testing.T) {
	dir := writeBundle(t, map[string]string{
		"index.md":      "---\nokf_version: \"0.3\"\n---\n\n# KB\n",
		"oak.md":        "---\ntype: Wood\n---\n\n# Oak\n",
		"README.md":     "# not a concept\n",
		"guide/wine.md": "---\ntype: Wine\ntags: \"red, white\"\nsources:\n  - resource: /oak.md\n---\n\nSee [oak](/oak.md).\n",
	})
	o, err := Observe(dir)
	if err != nil {
		t.Fatal(err)
	}
	if o.Conformant == nil || !*o.Conformant {
		t.Fatalf("conformant: %v", o.Conformant)
	}
	if o.Violations == nil || len(*o.Violations) != 0 {
		t.Fatalf("violations: %v", o.Violations)
	}
	if o.Concepts == nil || !reflect.DeepEqual(*o.Concepts, []string{"guide/wine.md", "oak.md"}) {
		t.Fatalf("concepts: %v", o.Concepts)
	}
	wantEdges := []Edge{
		{From: "guide/wine.md", To: "oak.md", Via: "link"},
		{From: "guide/wine.md", To: "oak.md", Via: "path"},
	}
	if o.Edges == nil || !reflect.DeepEqual(*o.Edges, wantEdges) {
		t.Fatalf("edges: %v", o.Edges)
	}
	var tags []string
	if err := json.Unmarshal(o.Frontmatter["guide/wine.md"]["tags"], &tags); err != nil || !reflect.DeepEqual(tags, []string{"red, white"}) {
		t.Fatalf("tags: %s (%v)", o.Frontmatter["guide/wine.md"]["tags"], err)
	}
	if _, ok := o.Frontmatter["README.md"]; ok {
		t.Fatal("a non-concept has no frontmatter entry")
	}
}

func TestObserve_ViolationRules(t *testing.T) {
	dir := writeBundle(t, map[string]string{
		"index.md":       "---\nokf_version: \"0.3\"\n---\n\n# KB\n",
		"bad.md":         "---\ntype: [unclosed\n---\n\n# Bad\n",
		"guide/index.md": "---\ntitle: Guide\n---\n\n# Guide\n",
		"guide/log.md":   "---\ntitle: [unclosed\n---\n\n# Log\n",
	})
	o, err := Observe(dir)
	if err != nil {
		t.Fatal(err)
	}
	if o.Conformant == nil || *o.Conformant {
		t.Fatal("bundle with an unparseable block must not be conformant")
	}
	// §11.1 rule 1 covers every .md frontmatter block, reserved files too;
	// rule 2 covers a reserved file whose block parses but breaks §8 or §9.
	want := []Violation{
		{File: "bad.md", Rule: "§11.1 rule 1"},
		{File: "guide/index.md", Rule: "§11.1 rule 2"},
		{File: "guide/log.md", Rule: "§11.1 rule 1"},
	}
	if o.Violations == nil || !reflect.DeepEqual(*o.Violations, want) {
		t.Fatalf("violations: %v", o.Violations)
	}
}
