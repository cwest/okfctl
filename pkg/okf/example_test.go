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

package okf_test

import (
	"fmt"
	"log"
	"strings"

	"github.com/cwest/okfctl/pkg/okf"
)

// Load a bundle, check that it conforms to the spec, and walk its link graph.
func Example() {
	b, err := okf.Load("../../testdata/good-bundle")
	if err != nil {
		log.Fatal(err)
	}
	findings := okf.Validate(b)
	fmt.Println("conforms:", len(findings) == 0)
	for _, e := range okf.BuildGraph(b).Edges {
		fmt.Println(e.From, "->", e.To)
	}
	// Output:
	// conforms: true
	// wine/tannin.md -> wine/acidity.md
}

// A frontmatter block that does not parse as YAML fails spec conformance.
func ExampleValidate() {
	b, err := okf.Load("../../testdata/bad-frontmatter")
	if err != nil {
		log.Fatal(err)
	}
	for _, f := range okf.Validate(b) {
		fmt.Println(f.Path)
	}
	// Output:
	// broken.md
}

// Lint findings are curation advice. Each carries a stable rule ID.
func ExampleLint() {
	b, err := okf.Load("../../testdata/transcripts/curation-health/mykb")
	if err != nil {
		log.Fatal(err)
	}
	for _, f := range okf.Lint(b, okf.LintOptions{}) {
		fmt.Println(strings.TrimSpace(f.RuleID + " " + f.Path))
	}
	// Output:
	// okf/hygiene/type
	// okf/frontmatter/status-lifecycle wine/acidity.md
	// okf/link/broken wine/legs.md
	// okf/link/missing-xref wine/legs.md
	// okf/frontmatter/timestamp-form wine/legs.md
	// okf/link/missing-xref wine/oak.md
}

// A Markdown file with no type is not a concept. It is a warning, never a
// conformance failure.
func ExampleValidateWarnings() {
	b, err := okf.Load("../../testdata/no-type")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("findings:", len(okf.Validate(b)))
	for _, w := range okf.ValidateWarnings(b) {
		fmt.Println("warning:", w.Path)
	}
	// Output:
	// findings: 0
	// warning: orphan.md
}

func ExampleSearch() {
	b, err := okf.Load("../../testdata/good-bundle")
	if err != nil {
		log.Fatal(err)
	}
	for _, r := range okf.Search(b, "tannin", okf.FieldTitle) {
		fmt.Println(r.Path, r.MatchedOn)
	}
	// Output:
	// wine/tannin.md [title]
}
