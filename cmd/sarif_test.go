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

package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/jsonschema"
	"github.com/cwest/okfctl/internal/okf"
)

// sarifSchema loads the vendored SARIF 2.1.0 schema (testdata/sarif), the
// published OASIS file, so no test fetches it.
func sarifSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "sarif", "sarif-schema-2.1.0.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := jsonschema.ParseSchema(raw)
	if err != nil {
		t.Fatalf("SARIF schema: %v", err)
	}
	return s
}

func assertValidSARIF(t *testing.T, label, out string) {
	t.Helper()
	var doc any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%s: stdout is not one JSON document: %v\n%s", label, err, out)
	}
	if errs := sarifSchema(t).Validate(doc); len(errs) > 0 {
		t.Fatalf("%s: SARIF fails the 2.1.0 schema:\n  %s", label, strings.Join(errs, "\n  "))
	}
}

func decodeSARIF(t *testing.T, out string) sarifLog {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	var log sarifLog
	if err := dec.Decode(&log); err != nil {
		t.Fatalf("decode SARIF: %v\n%s", err, out)
	}
	if len(log.Runs) != 1 {
		t.Fatalf("want one run, got %d", len(log.Runs))
	}
	return log
}

// runSARIF runs lint --format sarif and checks the output is valid SARIF
// alone on stdout.
func runSARIF(t *testing.T, args ...string) (sarifLog, error) {
	t.Helper()
	out, stderr, err := runMachine(t, append([]string{"lint", "--format", "sarif"}, args...)...)
	if err != nil && !isGate(err) {
		t.Fatalf("%v: %v\n%s%s", args, err, out, stderr)
	}
	assertValidSARIF(t, strings.Join(args, " "), out)
	return decodeSARIF(t, out), err
}

func isGate(err error) bool {
	var g *gateError
	return errors.As(err, &g)
}

// Every fixture bundle under testdata/ and the all-rules bundle produce SARIF
// that validates against the published 2.1.0 schema, and every run declares
// every registered rule, not only those that fired.
func TestLintSARIF_ValidatesAgainstTheSchema(t *testing.T) {
	bundles := []string{goodBundle, badBundle, mykb, allRulesBundle(t)}
	for _, d := range []string{"empty-type", "no-type", "unknown-type"} {
		bundles = append(bundles, filepath.Join("..", "testdata", d))
	}
	for _, b := range bundles {
		log, _ := runSARIF(t, "--check", "one-way-link", b)
		if got, want := len(log.Runs[0].Tool.Driver.Rules), len(okf.Rules()); got != want {
			t.Errorf("%s: driver declares %d rules, want all %d", b, got, want)
		}
	}
}

// The schema gate bites: a log with a level SARIF does not define, a result
// with no message, and a relative artifact URI that is not a URI reference
// all fail it. Without this a validator that accepts everything would pass
// the test above.
func TestLintSARIF_SchemaRejectsMalformedLogs(t *testing.T) {
	out, _, err := runMachine(t, "lint", "--format", "sarif", mykb)
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(r map[string]any){
		"level":   func(r map[string]any) { r["level"] = "fatal" },
		"message": func(r map[string]any) { delete(r, "message") },
		"uri": func(r map[string]any) {
			loc := r["locations"].([]any)[0].(map[string]any)["physicalLocation"].(map[string]any)["artifactLocation"].(map[string]any)
			loc["uri"] = "wine/le gs.md"
		},
	} {
		var doc map[string]any
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		results := doc["runs"].([]any)[0].(map[string]any)["results"].([]any)
		mutate(results[len(results)-1].(map[string]any))
		if errs := sarifSchema(t).Validate(doc); len(errs) == 0 {
			t.Errorf("%s: a malformed log passed the schema", name)
		}
	}
	// The committed malformed log CI's full validator must reject is
	// rejected here too.
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "sarif", "invalid.sarif"))
	if err != nil {
		t.Fatal(err)
	}
	var bad any
	if err := json.Unmarshal(raw, &bad); err != nil {
		t.Fatal(err)
	}
	if errs := sarifSchema(t).Validate(bad); len(errs) == 0 {
		t.Error("testdata/sarif/invalid.sarif passed the schema")
	}
}

// TestLintSARIF_WriteAllRulesLogs writes the all-rules bundle's SARIF logs to
// $OKFCTL_SARIF_ALL_RULES_DIR for CI's full JSON Schema validator (the sarif
// job). Without the variable it is skipped.
func TestLintSARIF_WriteAllRulesLogs(t *testing.T) {
	out := os.Getenv("OKFCTL_SARIF_ALL_RULES_DIR")
	if out == "" {
		t.Skip("OKFCTL_SARIF_ALL_RULES_DIR not set")
	}
	dir := allRulesBundle(t)
	for name, args := range map[string][]string{
		"all-rules":         {"--check", "one-way-link", "--check", "title-length", "--check", "title-subtitle", "--semantic", "--similarity-threshold", "0.5", "--max-similar-per-node", "1", dir},
		"all-rules-since":   {"--since", "base", "--min-backlinks", "5", dir},
		"all-rules-strict":  {"--strict-rules", "okf/link/*", "--strict-rules", "okf/frontmatter/**", dir},
		"all-rules-ignored": {"--ignore-rules", "okf/**", dir},
	} {
		stdout, _, err := runMachine(t, append([]string{"lint", "--format", "sarif"}, args...)...)
		if err != nil && !isGate(err) {
			t.Fatalf("%s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(out, name+".sarif"), []byte(stdout), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// One fixture reaches every rule lint can emit, and each comes out as a
// SARIF result naming its rule. The four okf/trust rules belong to eval
// transparency, which writes no SARIF; lint declares them but never fires
// them.
func TestLintSARIF_EveryLintRuleBecomesAResult(t *testing.T) {
	dir := allRulesBundle(t)
	var results []sarifResult
	for _, args := range [][]string{
		{"--check", "one-way-link", "--check", "title-length", "--check", "title-subtitle", "--semantic", "--similarity-threshold", "0.5", "--max-similar-per-node", "1", dir},
		{"--since", "base", "--min-backlinks", "5", dir},
	} {
		log, _ := runSARIF(t, args...)
		rules := log.Runs[0].Tool.Driver.Rules
		for _, r := range log.Runs[0].Results {
			if r.RuleIndex < 0 || r.RuleIndex >= len(rules) || rules[r.RuleIndex].ID != r.RuleID {
				t.Errorf("result %s has ruleIndex %d, which names another rule", r.RuleID, r.RuleIndex)
			}
			if r.Message.Text == "" {
				t.Errorf("result %s has no message", r.RuleID)
			}
		}
		results = append(results, log.Runs[0].Results...)
	}
	hit := map[string]bool{}
	for _, r := range results {
		hit[r.RuleID] = true
	}
	var missed []string
	for _, r := range okf.Rules() {
		if r.Command == "okfctl eval transparency" {
			if hit[r.ID] {
				t.Errorf("lint emitted eval-only rule %s", r.ID)
			}
			continue
		}
		if !hit[r.ID] {
			missed = append(missed, r.ID)
		}
	}
	if len(missed) > 0 {
		t.Errorf("no SARIF result for these lint rules:\n  %s", strings.Join(missed, "\n  "))
	}
}

// Every lint rule defaults to note (ADR 0008), and a SARIF result without
// --strict-rules keeps that level, --strict included: --strict is an exit
// decision, not a severity.
func TestLintSARIF_DefaultLevelIsNote(t *testing.T) {
	log, err := runSARIF(t, "--strict", mykb)
	if !isGate(err) {
		t.Fatalf("lint --strict on mykb must exit non-zero, got %v", err)
	}
	for _, r := range log.Runs[0].Tool.Driver.Rules {
		if r.DefaultConfiguration.Level != "note" {
			t.Errorf("rule %s defaults to %q", r.ID, r.DefaultConfiguration.Level)
		}
	}
	for _, r := range log.Runs[0].Results {
		if r.Level != "note" {
			t.Errorf("result %s is %q without --strict-rules", r.RuleID, r.Level)
		}
	}
}

// Positive control: a finding about a node gets one file-level location, its
// bundle-relative path, resolved against the bundle root. Negative control: a
// finding about the whole bundle (type-hygiene, empty path) gets none, never
// a made-up one.
func TestLintSARIF_LocationsAreFileLevelAndNeverInvented(t *testing.T) {
	log, _ := runSARIF(t, mykb)
	var sawNode, sawBundle bool
	for _, r := range log.Runs[0].Results {
		if r.RuleID == "okf/hygiene/type" {
			sawBundle = true
			if r.Locations != nil {
				t.Errorf("bundle-level finding got a location: %+v", r.Locations)
			}
			continue
		}
		sawNode = true
		if len(r.Locations) != 1 {
			t.Fatalf("%s: want exactly one location, got %+v", r.RuleID, r.Locations)
		}
		a := r.Locations[0].PhysicalLocation.ArtifactLocation
		if a.URIBaseID != sarifBundleRoot || !strings.HasPrefix(a.URI, "wine/") || !strings.HasSuffix(a.URI, ".md") {
			t.Errorf("%s: location %+v, want a bundle-relative node path", r.RuleID, a)
		}
		if !strings.Contains(r.Message.Text, a.URI) {
			t.Errorf("%s: location %s is not the node the message names: %s", r.RuleID, a.URI, r.Message.Text)
		}
	}
	if !sawNode || !sawBundle {
		t.Fatalf("mykb must yield node and bundle findings (node=%v bundle=%v)", sawNode, sawBundle)
	}
	// The raw JSON has no "locations" key at all on the bundle finding.
	out, _, _ := runMachine(t, "lint", "--format", "sarif", mykb)
	var doc struct {
		Runs []struct {
			Results []map[string]json.RawMessage `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	for _, r := range doc.Runs[0].Results {
		if strings.Contains(string(r["ruleId"]), "okf/hygiene/type") {
			if _, has := r["locations"]; has {
				t.Error("bundle-level result carries a locations key")
			}
		}
	}
}

// A node path is written as a URI reference: a space is percent-encoded and
// a leading segment with a colon cannot read as a scheme.
func TestLintSARIF_URIsAreReferences(t *testing.T) {
	for path, want := range map[string]string{
		"wine/oak.md":     "wine/oak.md",
		"wine/old oak.md": "wine/old%20oak.md",
		"c:d.md":          "./c:d.md",
		"notes/50%.md":    "notes/50%25.md",
	} {
		if got := sarifURI(path); got != want {
			t.Errorf("sarifURI(%q) = %q, want %q", path, got, want)
		}
	}
	dir := writeLintFixture(t, map[string]string{
		"index.md":   "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n",
		"a.md":       doc("Concept", "A", "Alpha."),
		"old oak.md": doc("Concept", "Old Oak", "Nobody links here."),
		"c:colon.md": doc("Concept", "Colon", "Nobody links here either."),
	})
	log, _ := runSARIF(t, dir)
	var uris []string
	for _, r := range log.Runs[0].Results {
		for _, l := range r.Locations {
			uris = append(uris, l.PhysicalLocation.ArtifactLocation.URI)
		}
	}
	sort.Strings(uris)
	if strings.Join(uris, " ") != "./c:colon.md old%20oak.md" {
		t.Errorf("orphan URIs = %v", uris)
	}
}

// A clean bundle is a log with an empty results list, so a code-scanning
// upload closes alerts the last run raised.
func TestLintSARIF_CleanBundleHasEmptyResults(t *testing.T) {
	out, _, err := runMachine(t, "lint", "--format", "sarif", goodBundle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"results": []`) {
		t.Errorf("clean bundle must print \"results\": []:\n%s", out)
	}
}

// Ignoring every registered rule still yields a schema-valid log: the
// driver's rules is an empty array, never null (toolComponent.rules has
// type "array" in the SARIF 2.1.0 schema).
func TestLintSARIF_IgnoringEveryRuleKeepsRulesAnArray(t *testing.T) {
	for _, b := range []string{goodBundle, allRulesBundle(t)} {
		out, stderr, err := runMachine(t, "lint", "--format", "sarif", "--ignore-rules", "okf/**", b)
		if err != nil {
			t.Fatalf("%s: %v\n%s%s", b, err, out, stderr)
		}
		assertValidSARIF(t, b, out)
		if !strings.Contains(out, `"rules": []`) {
			t.Errorf("%s: want \"rules\": [], got:\n%s", b, out)
		}
		if strings.Contains(out, "null") {
			t.Errorf("%s: SARIF log contains null:\n%s", b, out)
		}
		log := decodeSARIF(t, out)
		if n := len(log.Runs[0].Results); n != 0 {
			t.Errorf("%s: %d results survived ignoring every rule", b, n)
		}
	}
}

// Under SARIF a failure is prose on stderr and nothing on stdout: an error
// envelope there would be JSON of the wrong shape for a SARIF reader.
func TestLintSARIF_FailureLeavesStdoutEmpty(t *testing.T) {
	for _, args := range [][]string{
		{"lint", "--format", "sarif", filepath.Join(t.TempDir(), "missing")},
		{"lint", "--format", "sarif", "--strict-rules", "okf/nope/*", goodBundle},
	} {
		stdout, _, err := runMachine(t, args...)
		if err == nil {
			t.Fatalf("%v: want an error", args)
		}
		if stdout != "" {
			t.Errorf("%v: stdout must stay empty, got:\n%s", args, stdout)
		}
		if ErrorReported(err) {
			t.Errorf("%v: the error must be left for main to print", args)
		}
	}
}

// --format sarif is lint's alone; the other envelope commands reject it with
// the unknown_format code, and say what they accept.
func TestLintSARIF_OnlyLintAcceptsIt(t *testing.T) {
	for _, tc := range []struct {
		command string
		args    []string
	}{
		{"analyze", []string{"analyze", goodBundle}},
		{"search", []string{"search", "tannin", goodBundle}},
		{"eval transparency", []string{"eval", "transparency", goodBundle}},
	} {
		stdout, stderr, err := runMachine(t, append(tc.args, "--format", "sarif")...)
		assertErrorEnvelope(t, stdout, stderr, err, tc.command, envelope.CodeUnknownFormat)
		if !strings.Contains(stdout, "want text or json") {
			t.Errorf("%v: error should list text or json:\n%s", tc.args, stdout)
		}
	}
	stdout, stderr, err := runMachine(t, "lint", "--format", "yaml", goodBundle)
	assertErrorEnvelope(t, stdout, stderr, err, "lint", envelope.CodeUnknownFormat)
	if !strings.Contains(stdout, "want text, json, or sarif") {
		t.Errorf("lint should list sarif among its formats:\n%s", stdout)
	}
}

// linkOrphanBundle has one broken link (a.md → sub/b.md, b.md exists) and one
// orphan (c.md).
func linkOrphanBundle(t *testing.T) string {
	return writeLintFixture(t, map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n- [B](b.md)\n",
		"a.md":     doc("Concept", "Alpha Node", "See [the other one](sub/b.md)."),
		"b.md":     doc("Concept", "Bravo Node", "Body."),
		"c.md":     doc("Concept", "Charlie Node", "Nobody links here."),
	})
}

func orphanOnlyBundle(t *testing.T) string {
	return writeLintFixture(t, map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n",
		"a.md":     doc("Concept", "Alpha Node", "Alpha."),
		"c.md":     doc("Concept", "Charlie Node", "Nobody links here."),
	})
}

// Positive control: --strict-rules okf/link/* fails on a broken link, in
// every output mode, and the error counts only matching findings. Negative
// control: on a bundle whose only finding is an orphan (okf/graph/orphan, a
// link-graph rule outside okf/link/), the same flag exits 0.
func TestLintStrictRules_LinkGlobGatesBrokenLinkNotOrphan(t *testing.T) {
	broken, orphan := linkOrphanBundle(t), orphanOnlyBundle(t)
	for _, mode := range [][]string{nil, {"--json"}, {"--format", "json"}, {"--format", "sarif"}} {
		args := append(append([]string{"lint", "--strict-rules", "okf/link/*"}, mode...), broken)
		_, _, err := runMachine(t, args...)
		if err == nil {
			t.Errorf("%v: a broken link under --strict-rules okf/link/* must exit non-zero", args)
		} else if !strings.Contains(err.Error(), "1 lint finding(s) from a --strict-rules rule") {
			t.Errorf("%v: error %q should count the one matching finding", args, err)
		}
		args = append(append([]string{"lint", "--strict-rules", "okf/link/*"}, mode...), orphan)
		out, _, err := runMachine(t, args...)
		if err != nil {
			t.Errorf("%v: an orphan is outside okf/link/*, so lint must exit 0; got %v", args, err)
		}
		if !strings.Contains(out, "orphan") {
			t.Errorf("%v: the orphan finding must still be reported:\n%s", args, out)
		}
	}
}

// In SARIF a strict-matched rule's results are error; the rest stay note.
func TestLintStrictRules_PromotesMatchedResultsToError(t *testing.T) {
	log, err := runSARIF(t, "--strict-rules", "okf/link/*", linkOrphanBundle(t))
	if !isGate(err) {
		t.Fatalf("want a strict exit, got %v", err)
	}
	levels := map[string]string{}
	for _, r := range log.Runs[0].Results {
		levels[r.RuleID] = r.Level
	}
	if levels["okf/link/broken"] != "error" || levels["okf/graph/orphan"] != "note" {
		t.Errorf("levels = %v; want broken-link error, orphan note", levels)
	}
	// The rule descriptors keep their default: strictness is this run's
	// setting, carried on the result.
	for _, r := range log.Runs[0].Tool.Driver.Rules {
		if r.DefaultConfiguration.Level != "note" {
			t.Errorf("rule %s default changed to %q", r.ID, r.DefaultConfiguration.Level)
		}
	}
}

// --strict still fails on any finding when --strict-rules matches none of
// them; the two flags each add a reason to fail.
func TestLintStrictRules_StrictStillFailsOnAny(t *testing.T) {
	_, err := runOKF(t, "lint", "--strict", "--strict-rules", "okf/link/*", orphanOnlyBundle(t))
	if err == nil || err.Error() != "1 lint finding(s)" {
		t.Errorf("--strict with an unmatched --strict-rules must fail on the orphan; got %v", err)
	}
}

// Positive control: --ignore-rules drops a rule from text, --json, the
// envelope, and SARIF (results and the driver's rule list). Negative control:
// the other findings stay, byte for byte the same objects.
func TestLintIgnoreRules_DropsTheRuleFromEveryFormat(t *testing.T) {
	b := linkOrphanBundle(t)
	text, err := runOKF(t, "lint", "--ignore-rules", "okf/graph/*", b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "orphan") || !strings.Contains(text, "broken-link") || !strings.Contains(text, "1 lint finding(s)") {
		t.Errorf("text:\n%s", text)
	}

	var all, kept []okf.LintFinding
	full, _, _ := runMachine(t, "lint", "--json", b)
	ign, _, _ := runMachine(t, "lint", "--json", "--ignore-rules", "okf/graph/*", b)
	if err := json.Unmarshal([]byte(full), &all); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(ign), &kept); err != nil {
		t.Fatal(err)
	}
	var want []okf.LintFinding
	for _, f := range all {
		if f.Check != okf.CheckOrphan {
			want = append(want, f)
		}
	}
	if len(all) != 2 || len(kept) != 1 || kept[0] != want[0] {
		t.Errorf("--json: all=%+v kept=%+v", all, kept)
	}

	env := envelopeFindings(t, "lint", "--ignore-rules", "okf/graph/*", b)
	if len(env) != 1 || env[0].RuleID != "okf/link/broken" {
		t.Errorf("--format json: %+v", env)
	}

	log, _ := runSARIF(t, "--ignore-rules", "okf/graph/*", b)
	for _, r := range log.Runs[0].Results {
		if strings.HasPrefix(r.RuleID, "okf/graph/") {
			t.Errorf("SARIF kept ignored result %s", r.RuleID)
		}
	}
	if len(log.Runs[0].Results) != 1 {
		t.Errorf("SARIF results = %+v", log.Runs[0].Results)
	}
	for _, r := range log.Runs[0].Tool.Driver.Rules {
		if strings.HasPrefix(r.ID, "okf/graph/") {
			t.Errorf("SARIF still declares ignored rule %s", r.ID)
		}
	}
	if got, want := len(log.Runs[0].Tool.Driver.Rules), len(okf.Rules())-2; got != want {
		t.Errorf("SARIF declares %d rules, want %d", got, want)
	}
}

// Ignoring every finding a bundle has prints what a clean bundle prints, and
// an ignored rule cannot fail --strict or --strict-rules.
func TestLintIgnoreRules_IgnoredFindingsCannotFailTheGate(t *testing.T) {
	b := orphanOnlyBundle(t)
	for _, args := range [][]string{
		{"lint", "--strict", "--ignore-rules", "okf/graph/orphan", b},
		{"lint", "--strict-rules", "okf/**", "--ignore-rules", "okf/graph/orphan", b},
	} {
		out, err := runOKF(t, args...)
		if err != nil {
			t.Errorf("%v: %v", args, err)
		}
		if out != "OK: no lint findings\n" {
			t.Errorf("%v: got %q", args, out)
		}
	}
	out, _, err := runMachine(t, "lint", "--json", "--ignore-rules", "okf/graph/orphan", b)
	if err != nil || out != "[]\n" {
		t.Errorf("--json with every finding ignored: %q, %v", out, err)
	}
}

// A pattern that selects no registered rule is a usage error naming the flag,
// in human mode and, under --format json, as a usage envelope.
func TestLintRuleFlags_UnknownPatternIsAUsageError(t *testing.T) {
	for _, flag := range []string{"--strict-rules", "--ignore-rules"} {
		_, err := runOKF(t, "lint", flag, "okf/linx/*", goodBundle)
		if err == nil || !strings.Contains(err.Error(), flag+`: rule pattern "okf/linx/*" matches no registered rule`) {
			t.Errorf("%s: got %v", flag, err)
		}
		stdout, stderr, err := runMachine(t, "lint", flag, "okf/linx/*", "--format", "json", goodBundle)
		assertErrorEnvelope(t, stdout, stderr, err, "lint", envelope.CodeUsage)
	}
}

// Negative control, the load-bearing one: with none of the new flags, lint's
// text report, its --json array, and its exit code are byte-identical to
// main @ 7c994a0 (testdata/lint-text holds the text, testdata/machine-output
// the --json goldens TestOutput_LegacyJSONByteIdenticalToMain checks).
func TestLint_NoNewFlagsMatchesMain(t *testing.T) {
	for _, tc := range []struct {
		golden string
		dir    string
	}{
		{"lint", badBundle},
		{"lint-clean", goodBundle},
		{"lint-mykb", mykb},
	} {
		want, err := os.ReadFile(filepath.Join("..", "testdata", "lint-text", tc.golden+".golden"))
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := runMachine(t, "lint", tc.dir)
		if err != nil {
			t.Errorf("%s: lint without --strict must exit 0, got %v", tc.golden, err)
		}
		if out != string(want) {
			t.Errorf("%s: text drifted from main:\n--- want\n%s--- got\n%s", tc.golden, want, out)
		}
		if got := readGolden(t, tc.golden); got == "" {
			t.Errorf("%s: missing --json golden", tc.golden)
		}
		js, _, err := runMachine(t, "lint", "--json", tc.dir)
		if err != nil || js != readGolden(t, tc.golden) {
			t.Errorf("%s: --json drifted from main (err %v)", tc.golden, err)
		}
		// --strict exits 1 exactly when main did: on any finding.
		_, _, err = runMachine(t, "lint", "--strict", tc.dir)
		if hasFindings := tc.golden != "lint-clean"; (err != nil) != hasFindings {
			t.Errorf("%s: --strict exit changed (err %v)", tc.golden, err)
		} else if err != nil && err.Error() != strings.TrimSuffix(lastLine(string(want)), "\n") {
			t.Errorf("%s: --strict error %q, main printed %q", tc.golden, err, lastLine(string(want)))
		}
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	return lines[len(lines)-1]
}
