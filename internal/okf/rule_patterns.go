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
	"fmt"
	"regexp"
	"strings"
)

// RuleMatcher selects rules by ID with glob patterns, for --strict-rules and
// --ignore-rules. The zero value matches nothing.
//
// A pattern is a rule ID in which * matches any run of characters within one
// "/"-separated segment, ** matches any run including "/", and ? matches one
// character other than "/". Every other character is literal.
type RuleMatcher struct {
	res []*regexp.Regexp
}

// ErrRulePattern marks a pattern that is empty or selects no registered rule.
type ErrRulePattern struct {
	Pattern string
	Reason  string
}

func (e *ErrRulePattern) Error() string {
	if e.Pattern == "" {
		return "rule pattern is empty"
	}
	return fmt.Sprintf("rule pattern %q %s", e.Pattern, e.Reason)
}

// CompileRulePatterns compiles patterns into a matcher. A pattern that selects
// no registered rule is an error rather than a no-op, so a typo can never
// quietly turn a strict rule back into advice or keep an ignored one.
func CompileRulePatterns(patterns []string) (RuleMatcher, error) {
	var m RuleMatcher
	for _, p := range patterns {
		if p == "" {
			return RuleMatcher{}, &ErrRulePattern{}
		}
		re := regexp.MustCompile("^" + globToRegexp(p) + "$")
		if !matchesAnyRule(re) {
			return RuleMatcher{}, &ErrRulePattern{Pattern: p, Reason: noMatchReason(p)}
		}
		m.res = append(m.res, re)
	}
	return m, nil
}

func globToRegexp(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		switch {
		case strings.HasPrefix(p[i:], "**"):
			b.WriteString(".*")
			i++
		case p[i] == '*':
			b.WriteString("[^/]*")
		case p[i] == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(p[i : i+1]))
		}
	}
	return b.String()
}

func matchesAnyRule(re *regexp.Regexp) bool {
	for _, r := range rules {
		if re.MatchString(r.ID) {
			return true
		}
	}
	return false
}

// noMatchReason explains the two likely mistakes: a check name where a rule
// ID belongs, and a * expected to cross a "/".
func noMatchReason(p string) string {
	const base = "matches no registered rule"
	if _, ok := rulesByCheck[p]; ok {
		return base + " (patterns match rule IDs, not check names: " + p + " is " + rulesByCheck[p].ID + ")"
	}
	if strings.Contains(p, "*") && !strings.Contains(p, "**") {
		wide := regexp.MustCompile("^" + globToRegexp(strings.ReplaceAll(p, "*", "**")) + "$")
		if matchesAnyRule(wide) {
			return base + " (* stays within one segment of a rule ID; use ** to cross it)"
		}
	}
	return base + " (okfctl's rule reference lists every rule ID)"
}

// Empty reports whether the matcher has no patterns.
func (m RuleMatcher) Empty() bool { return len(m.res) == 0 }

// Match reports whether a rule ID matches any pattern.
func (m RuleMatcher) Match(id string) bool {
	for _, re := range m.res {
		if re.MatchString(id) {
			return true
		}
	}
	return false
}

// DropLintFindings returns the findings whose rule m does not match, in order.
// An empty matcher returns fs unchanged.
func DropLintFindings(fs []LintFinding, m RuleMatcher) []LintFinding {
	if m.Empty() {
		return fs
	}
	out := fs[:0:0]
	for _, f := range fs {
		if !m.Match(f.RuleID) {
			out = append(out, f)
		}
	}
	return out
}
