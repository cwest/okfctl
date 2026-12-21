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

package okf

import (
	"strings"
	"testing"
)

func matchedIDs(t *testing.T, patterns ...string) []string {
	t.Helper()
	m, err := CompileRulePatterns(patterns)
	if err != nil {
		t.Fatalf("%v: %v", patterns, err)
	}
	var out []string
	for _, r := range Rules() {
		if m.Match(r.ID) {
			out = append(out, r.ID)
		}
	}
	return out
}

// Positive control: okf/link/* selects the three link rules. Negative control:
// okf/graph/orphan, a link-graph rule outside the link group, stays out.
func TestRulePatterns_SegmentGlob(t *testing.T) {
	got := strings.Join(matchedIDs(t, "okf/link/*"), " ")
	want := "okf/link/broken okf/link/missing-xref okf/link/one-way"
	if got != want {
		t.Errorf("okf/link/* matched %q, want %q", got, want)
	}
	if strings.Contains(got, "orphan") {
		t.Error("okf/link/* must not match okf/graph/orphan")
	}
}

func TestRulePatterns_ExactAndRepeatable(t *testing.T) {
	got := strings.Join(matchedIDs(t, "okf/graph/orphan", "okf/hygiene/t?g"), " ")
	if got != "okf/graph/orphan okf/hygiene/tag" {
		t.Errorf("got %q", got)
	}
}

// ** crosses "/", so it selects every registered rule; * never does.
func TestRulePatterns_DoubleStarCrossesSegments(t *testing.T) {
	if got := len(matchedIDs(t, "**")); got != len(Rules()) {
		t.Errorf("** matched %d rules, want all %d", got, len(Rules()))
	}
	if got := len(matchedIDs(t, "okf/**")); got != len(Rules()) {
		t.Errorf("okf/** matched %d rules, want all %d", got, len(Rules()))
	}
}

// A pattern that selects no registered rule is an error, so a typo can never
// quietly turn a strict rule back into advice. The message names the pattern
// and says why.
func TestRulePatterns_NoMatchIsAnError(t *testing.T) {
	for pattern, hint := range map[string]string{
		"okf/links/*": "matches no registered rule",
		"broken-link": "rule IDs, not check names",
		"*":           "use ** to cross it",
		"okf/*":       "use ** to cross it",
		"":            "empty",
	} {
		_, err := CompileRulePatterns([]string{"okf/graph/orphan", pattern})
		if err == nil {
			t.Errorf("%q: want an error", pattern)
			continue
		}
		if !strings.Contains(err.Error(), hint) {
			t.Errorf("%q: error %q does not say %q", pattern, err, hint)
		}
		if pattern != "" && !strings.Contains(err.Error(), "\""+pattern+"\"") {
			t.Errorf("%q: error %q does not name the pattern", pattern, err)
		}
	}
}

// Regexp metacharacters in a pattern are literal.
func TestRulePatterns_MetacharactersAreLiteral(t *testing.T) {
	if _, err := CompileRulePatterns([]string{"okf/link/.*"}); err == nil {
		t.Error("okf/link/.* must be literal and match nothing")
	}
}

// No patterns: a matcher that matches nothing.
func TestRulePatterns_EmptyMatchesNothing(t *testing.T) {
	m, err := CompileRulePatterns(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Empty() {
		t.Error("no patterns must give an empty matcher")
	}
	for _, r := range Rules() {
		if m.Match(r.ID) {
			t.Errorf("empty matcher matched %s", r.ID)
		}
	}
}

// The filter drops findings whose rule matches and keeps the rest in order.
func TestFilterRules_DropsMatchingRules(t *testing.T) {
	m, err := CompileRulePatterns([]string{"okf/link/*"})
	if err != nil {
		t.Fatal(err)
	}
	fs := []LintFinding{
		{Check: CheckBrokenLink, RuleID: "okf/link/broken", Path: "a.md"},
		{Check: CheckOrphan, RuleID: "okf/graph/orphan", Path: "b.md"},
		{Check: CheckMissingXref, RuleID: "okf/link/missing-xref", Path: "c.md"},
		{Check: CheckTypeHygiene, RuleID: "okf/hygiene/type"},
	}
	got := DropLintFindings(fs, m)
	if len(got) != 2 || got[0].Path != "b.md" || got[1].Check != CheckTypeHygiene {
		t.Errorf("got %+v", got)
	}
	if len(DropLintFindings(fs, RuleMatcher{})) != len(fs) {
		t.Error("an empty matcher must drop nothing")
	}
}
