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
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// checkConstants parses this package's non-test source and returns every
// constant named Check<Something> with its string value. A check name is only
// minted as one of these constants, so this is the full list of checks the code
// knows.
func checkConstants(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range parsePackageSource(t) {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if !strings.HasPrefix(name.Name, "Check") || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					out[name.Name] = v
				}
			}
		}
	}
	return out
}

func parsePackageSource(t *testing.T) []*ast.File {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	if len(files) < 20 {
		t.Fatalf("parsed only %d files; the scan is not reaching the package", len(files))
	}
	return files
}

// Every check constant maps to exactly one registered rule, and every rule's
// legacy check name is a constant. A check added without a rule, or a rule
// left behind when a check goes, fails here.
func TestRules_EveryCheckConstantIsRegistered(t *testing.T) {
	consts := checkConstants(t)
	if len(consts) < 20 {
		t.Fatalf("found only %d Check constants; the scan is broken", len(consts))
	}
	byValue := map[string]string{}
	for name, v := range consts {
		if prior, dup := byValue[v]; dup {
			t.Errorf("check %q is minted twice: %s and %s", v, prior, name)
		}
		byValue[v] = name
		if _, ok := RuleForCheck(v); !ok {
			t.Errorf("%s = %q has no registered rule", name, v)
		}
	}
	for _, r := range Rules() {
		if _, ok := byValue[r.Check]; !ok {
			t.Errorf("rule %s names check %q, which no Check constant declares", r.ID, r.Check)
		}
	}
}

// No finding is built with a bare string as its check: every Check field in a
// LintFinding or EvalFinding literal is a Check constant, so the constant scan
// above sees every check the code can emit.
func TestRules_NoAdHocCheckNames(t *testing.T) {
	consts := checkConstants(t)
	seen := 0
	for _, f := range parsePackageSource(t) {
		ast.Inspect(f, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			typ, ok := cl.Type.(*ast.Ident)
			if ok && typ.Name != "LintFinding" && typ.Name != "EvalFinding" {
				return true
			}
			for _, el := range cl.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok || key.Name != "Check" {
					continue
				}
				seen++
				id, ok := kv.Value.(*ast.Ident)
				if !ok {
					t.Errorf("a finding sets Check to %T, not a Check constant", kv.Value)
					continue
				}
				if _, ok := consts[id.Name]; !ok {
					t.Errorf("a finding sets Check to %s, which is not a Check constant", id.Name)
				}
			}
			return true
		})
	}
	if seen < 23 {
		t.Fatalf("saw only %d finding literals with a Check; the scan is broken", seen)
	}
}

var ruleIDShape = regexp.MustCompile(`^okf/[a-z]+/[a-z]+(-[a-z]+)*$`)

// The registry's own invariants: unique IDs and checks, a hierarchical ID, a
// note level, and a help URI that points at the rule's anchor on okfctl.dev.
func TestRules_RegistryShape(t *testing.T) {
	ids := map[string]bool{}
	checks := map[string]bool{}
	names := map[string]bool{}
	for _, r := range Rules() {
		if ids[r.ID] || checks[r.Check] || names[r.Name] {
			t.Errorf("duplicate rule entry %+v", r)
		}
		ids[r.ID], checks[r.Check], names[r.Name] = true, true, true
		if !ruleIDShape.MatchString(r.ID) {
			t.Errorf("rule ID %q is not okf/<group>/<name>", r.ID)
		}
		if r.Level != LevelNote {
			t.Errorf("rule %s level = %q; every rule is advisory (note)", r.ID, r.Level)
		}
		if want := RulesReferenceURL + "#" + r.Anchor(); r.HelpURI != want {
			t.Errorf("rule %s help URI = %q, want %q", r.ID, r.HelpURI, want)
		}
		if r.Name == "" || r.Description == "" || r.Command == "" {
			t.Errorf("rule %s is missing a name, description, or command: %+v", r.ID, r)
		}
		if strings.Contains(r.Description, "\u00a7") {
			t.Errorf("rule %s description carries a section sign", r.ID)
		}
		if got, ok := RuleForCheck(r.Check); !ok || got.ID != r.ID {
			t.Errorf("RuleForCheck(%q) = %+v, %v", r.Check, got, ok)
		}
	}
	if len(Rules()) < 23 {
		t.Errorf("registry holds %d rules; want every check", len(Rules()))
	}
}

// Rule IDs are a stability commitment (ADR 0008): renaming or dropping one
// breaks a CI config that suppresses or gates on it. This pins the full set.
// Adding a rule appends a line here; changing a line is a breaking change.
func TestRules_IDsArePinned(t *testing.T) {
	want := map[string]string{
		CheckBrokenLink:            "okf/link/broken",
		CheckMissingXref:           "okf/link/missing-xref",
		CheckOneWayLink:            "okf/link/one-way",
		CheckOrphan:                "okf/graph/orphan",
		CheckMinBacklinks:          "okf/graph/min-backlinks",
		CheckCoverageGap:           "okf/coverage/gap",
		CheckTypeHygiene:           "okf/hygiene/type",
		CheckTagHygiene:            "okf/hygiene/tag",
		CheckTitleLength:           "okf/hygiene/title-length",
		CheckTitleSubtitle:         "okf/hygiene/title-subtitle",
		CheckStatusLifecycle:       "okf/frontmatter/status-lifecycle",
		CheckSpecVersion:           "okf/frontmatter/spec-version",
		CheckSourceMissingResource: "okf/frontmatter/source-missing-resource",
		CheckTimestampForm:         "okf/frontmatter/timestamp-form",
		CheckVerifiedEvent:         "okf/frontmatter/verified-event",
		CheckSupersededBy:          "okf/frontmatter/superseded-by",
		CheckFootnoteDefinition:    "okf/footnote/definition",
		CheckFootnoteRefRepeat:     "okf/footnote/ref-repeat",
		CheckSimilarUnlinked:       "okf/semantic/similar-unlinked",
		CheckNoSemanticNeighbors:   "okf/semantic/no-neighbors",
		CheckStaleIndex:            "okf/semantic/stale-index",
		CheckSimilarUnlinkedCapped: "okf/semantic/similar-unlinked-capped",
		CheckGradeMissing:          "okf/trust/grade-missing",
		CheckGradeVocabulary:       "okf/trust/grade-vocabulary",
		CheckUncited:               "okf/trust/uncited",
		CheckCitationUnresolved:    "okf/trust/citation-unresolved",

		CheckComputationRuntime:      "okf/computation/runtime",
		CheckComputationMissing:      "okf/computation/missing",
		CheckComputationFileAndFence: "okf/computation/file-and-fence",
		CheckComputationPath:         "okf/computation/path",
		CheckComputationParameter:    "okf/computation/parameter",
	}
	got := map[string]string{}
	for _, r := range Rules() {
		got[r.Check] = r.ID
	}
	var keys []string
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if got[k] != want[k] {
			t.Errorf("check %q: rule ID %q, pinned %q", k, got[k], want[k])
		}
	}
	if len(got) != len(want) {
		t.Errorf("registry holds %d rules, pin list %d: pin the new rule's ID here", len(got), len(want))
	}
}

// Positive control: every finding a public entry point returns carries the
// rule ID its check maps to. Negative control: an unregistered check gets no
// rule ID rather than an invented one.
func TestRules_FindingsCarryRuleID(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"a.md": lintDoc("Concept", "A", "See [b](b.md) and [gone](sub/c.md)."),
		"b.md": lintDoc("Concept", "B", "Nothing here."),
		"c.md": lintDoc("Concept", "C", "x"),
	})
	fs := Lint(b, LintOptions{Checks: []string{CheckOneWayLink}})
	fs = append(fs, LintMinBacklinks(b, []string{"a.md", "b.md"}, 5)...)
	if len(fs) < 3 {
		t.Fatalf("fixture produced only %d findings: %+v", len(fs), fs)
	}
	for _, f := range fs {
		r, ok := RuleForCheck(f.Check)
		if !ok || f.RuleID != r.ID {
			t.Errorf("finding %s on %s has rule_id %q, want %q", f.Check, f.Path, f.RuleID, r.ID)
		}
	}
	for _, f := range EvalTransparency(b, EvalOptions{}) {
		r, ok := RuleForCheck(f.Check)
		if !ok || f.RuleID != r.ID {
			t.Errorf("eval finding %s on %s has rule_id %q, want %q", f.Check, f.Path, f.RuleID, r.ID)
		}
	}

	unknown := []LintFinding{{Check: "not-a-check", Path: "a.md"}}
	assignLintRuleIDs(unknown)
	if unknown[0].RuleID != "" {
		t.Errorf("an unregistered check got rule ID %q; want none", unknown[0].RuleID)
	}
}

// The registry is read-only to callers: mutating the returned slice must not
// change what the next caller sees.
func TestRules_ReturnsACopy(t *testing.T) {
	rs := Rules()
	rs[0].ID = "mutated"
	if Rules()[0].ID == "mutated" {
		t.Fatal("Rules() exposes the registry's backing array")
	}
}

// The generated reference page must exist where the help URIs point.
func TestRules_ReferenceURLIsThePublishedPage(t *testing.T) {
	if RulesReferenceURL != "https://okfctl.dev/reference/rules/" {
		t.Errorf("RulesReferenceURL = %q", RulesReferenceURL)
	}
	if _, err := os.Stat(filepath.Join("..", "..", "docs", "commands", "rules.md")); err != nil {
		t.Errorf("the rule reference page is missing: %v", err)
	}
}
