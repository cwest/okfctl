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
	"sort"

	"github.com/cwest/okfctl/internal/okf"
)

// Observe is okfctl's adapter: it loads the bundle at dir with okfctl's
// reader and reports what it found in the shape conformance/README.md
// defines. It reads; it never writes.
func Observe(dir string) (Observation, error) {
	b, err := okf.Load(dir)
	if err != nil {
		return Observation{}, err
	}

	violations := []Violation{}
	seen := map[Violation]bool{}
	for _, f := range okf.Validate(b) {
		v := Violation{File: f.Path, Rule: ruleFor(b, f.Path)}
		if !seen[v] {
			seen[v] = true
			violations = append(violations, v)
		}
	}
	sort.Slice(violations, func(i, j int) bool { return violations[i].String() < violations[j].String() })
	conformant := len(violations) == 0

	concepts := []string{}
	frontmatter := map[string]map[string]json.RawMessage{}
	for p, n := range b.Nodes {
		if n.Frontmatter == nil {
			continue // an unparseable block: reported as a violation, not a concept
		}
		concepts = append(concepts, p)
		keys := map[string]json.RawMessage{}
		for k, v := range n.Frontmatter {
			raw, err := json.Marshal(v)
			if err != nil {
				return Observation{}, fmt.Errorf("%s: frontmatter key %q: %w", p, k, err)
			}
			keys[k] = raw
		}
		frontmatter[p] = keys
	}
	sort.Strings(concepts)

	edges := []Edge{}
	for _, e := range b.TypedEdges() {
		edges = append(edges, Edge{From: e.From, To: e.To, Via: e.Kind.String()})
	}

	return Observation{
		Conformant:  &conformant,
		Violations:  &violations,
		Concepts:    &concepts,
		Edges:       &edges,
		Frontmatter: frontmatter,
	}, nil
}

// ruleFor names the §11.1 rule a validate finding on path breaks. Rule 1 is a
// .md file, reserved or not, whose frontmatter block does not parse as a YAML
// mapping; okfctl also fails a file that is not UTF-8 here, since such a file
// cannot be read as §4 frontmatter at all. Rule 2 is a reserved file whose
// content parses but does not agree with §8 or §9.
func ruleFor(b *okf.Bundle, path string) string {
	n, reserved := b.Reserved[path]
	if !reserved || n.Frontmatter == nil || n.InvalidUTF8 {
		return "§11.1 rule 1"
	}
	return "§11.1 rule 2"
}
