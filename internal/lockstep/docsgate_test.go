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

package lockstep

import (
	"reflect"
	"strings"
	"testing"
)

const baseCL = `# Changelog

## [Unreleased]

### Fixed

- an old fix

## [0.11.0] - 2026-11-28

### Added

- a released feature
`

// headCL adds a Changed entry (with a continuation line) under Unreleased.
const headCL = `# Changelog

## [Unreleased]

### Changed

- ` + "`lint`" + ` reports a new thing,
  across two lines.

### Fixed

- an old fix

## [0.11.0] - 2026-11-28

### Added

- a released feature
`

func TestBehaviourEntries(t *testing.T) {
	got := BehaviourEntries([]byte(headCL))
	want := []string{"Changed: `lint` reports a new thing, across two lines."}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("BehaviourEntries = %q, want %q", got, want)
	}
	// Fixed entries and released sections are not behaviour entries.
	if got := BehaviourEntries([]byte(baseCL)); len(got) != 0 {
		t.Errorf("BehaviourEntries(base) = %q, want none", got)
	}
}

func TestDocsGate(t *testing.T) {
	const okBody = "Summary.\n\nDocs: none needed, because the flag is internal-only.\n"
	cases := []struct {
		name    string
		head    string
		changed []string
		body    string
		wantErr string // substring; "" means pass
	}{
		// Positive control: a behaviour entry with no docs change fails.
		{"entry without docs fails", headCL, []string{"CHANGELOG.md", "cmd/lint.go"}, "Summary.", "adds a CHANGELOG entry"},
		// Negative controls.
		{"entry with a guide change passes", headCL, []string{"CHANGELOG.md", "cmd/lint.go", "docs/guides/curation-health.md"}, "", ""},
		{"entry with a site change passes", headCL, []string{"CHANGELOG.md", "site/src/pages/index.astro"}, "", ""},
		{"entry with only the generated reference passes", headCL, []string{"CHANGELOG.md", "docs/commands/README.md"}, "", ""},
		{"entry with a README change passes", headCL, []string{"CHANGELOG.md", "README.md"}, "", ""},
		{"entry with the opt-out line passes", headCL, []string{"CHANGELOG.md", "cmd/lint.go"}, okBody, ""},
		{"no new entry passes", baseCL, []string{"cmd/lint.go"}, "", ""},
		// The opt-out needs a reason, on a line of its own.
		{"opt-out without a reason fails", headCL, []string{"CHANGELOG.md"}, "Docs: none needed, because\n", "adds a CHANGELOG entry"},
		{"opt-out mid-line fails", headCL, []string{"CHANGELOG.md"}, "see Docs: none needed, because reasons\n", "adds a CHANGELOG entry"},
		// Design records are not reader docs.
		{"entry with only a plan doc fails", headCL, []string{"CHANGELOG.md", "docs/plans/x.md", "docs/specs/y.md", "docs/adr/z.md", "docs/PRD.md"}, "", "adds a CHANGELOG entry"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := DocsGate([]byte(baseCL), []byte(c.head), c.changed, c.body)
			switch {
			case c.wantErr == "" && err != nil:
				t.Errorf("want pass, got %v", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Errorf("want error containing %q, got %v", c.wantErr, err)
			}
		})
	}
}

// The failure names the entries and both ways out.
func TestDocsGate_ErrorIsActionable(t *testing.T) {
	err := DocsGate([]byte(baseCL), []byte(headCL), []string{"CHANGELOG.md"}, "")
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"`lint` reports a new thing", "docs/", "site/", "Docs: none needed, because <reason>"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err, want)
		}
	}
}
