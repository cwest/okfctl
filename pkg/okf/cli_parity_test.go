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
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cwest/okfctl/cmd"
	"github.com/cwest/okfctl/pkg/okf"
)

// runCLI runs one okfctl command in process and returns its stdout.
func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	root := cmd.NewRootCmd()
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	root.SetArgs(args)
	_ = root.Execute() // validate and lint --strict exit non-zero on findings; stdout is what is compared
	return out.String()
}

// marshal encodes v the way okfctl's --json output does: two-space indent and
// a trailing newline.
func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// TestFacade_ValidateMatchesCLI_Section11_1: the FAIL and non-concept warning
// lines okfctl validate prints are the facade's Validate and ValidateWarnings
// findings, in order.
func TestFacade_ValidateMatchesCLI_Section11_1(t *testing.T) {
	for _, dir := range fixtures {
		b, err := okf.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, f := range okf.Validate(b) {
			want = append(want, fmt.Sprintf("FAIL %s: %s", f.Path, f.Message))
		}
		for _, w := range okf.ValidateWarnings(b) {
			want = append(want, fmt.Sprintf("warning %s: %s", w.Path, w.Message))
		}
		var got []string
		for _, line := range strings.Split(runCLI(t, "validate", dir), "\n") {
			if strings.HasPrefix(line, "FAIL ") || strings.HasPrefix(line, "warning ") {
				got = append(got, line)
			}
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: okfctl validate printed\n%s\nthe facade gives\n%s", dir, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// The JSON okfctl prints for lint, analyze, graph export, and search is the
// facade's value marshaled. A null/[] difference in an empty result is part
// of what this pins.
func TestFacade_JSONMatchesCLI(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1797800000")
	for _, dir := range fixtures {
		b, err := okf.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name string
			got  string
			want any
		}{
			{"analyze", runCLI(t, "analyze", "--json", dir), okf.Analyze(b, okf.AnalyzeOptions{})},
			{"graph export", runCLI(t, "graph", "export", "--format", "json", dir), okf.BuildGraph(b)},
		} {
			if w := marshal(t, tc.want); tc.got != w {
				t.Errorf("%s %s: okfctl printed\n%s\nthe facade marshals to\n%s", tc.name, dir, tc.got, w)
			}
		}
		// lint --json and search --json print [] for no results where a nil
		// slice marshals as null (the CLI adds that, the facade returns what
		// okfctl's checks return), so compare decoded values.
		var gotLint []okf.LintFinding
		if err := json.Unmarshal([]byte(runCLI(t, "lint", "--json", dir)), &gotLint); err != nil {
			t.Fatal(err)
		}
		if wantLint := okf.Lint(b, okf.LintOptions{}); fmt.Sprint(gotLint) != fmt.Sprint(stripRuleIDs(wantLint)) {
			t.Errorf("lint %s: okfctl printed %v, the facade gives %v", dir, gotLint, wantLint)
		}
		var got, want []okf.SearchResult
		if err := json.Unmarshal([]byte(runCLI(t, "search", "--json", "tannin", dir)), &got); err != nil {
			t.Fatal(err)
		}
		want = okf.Search(b, "tannin", okf.FieldAny)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("search %s: okfctl printed %v, the facade gives %v", dir, got, want)
		}
	}
}

// stripRuleIDs clears RuleID, which --json leaves out (json:"-"; ADR 0008
// puts rule_id in the --format json envelope only).
func stripRuleIDs(fs []okf.LintFinding) []okf.LintFinding {
	out := make([]okf.LintFinding, len(fs))
	for i, f := range fs {
		f.RuleID = ""
		out[i] = f
	}
	return out
}
