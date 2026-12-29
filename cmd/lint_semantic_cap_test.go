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
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
)

const capRuleID = "okf/semantic/similar-unlinked-capped"

// capBundle copies testdata/semantic-cap, nine nodes with the same body and
// no links between them, so every node has eight similar-unlinked candidates,
// and builds a hash-embedder index over the copy.
func capBundle(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "testdata", "semantic-cap")
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = string(raw)
	}
	dir := writeLintFixture(t, files)
	buildTestIndex(t, dir)
	return dir
}

func readTestdata(t *testing.T, parts ...string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(append([]string{"..", "testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// With --max-similar-per-node 0, lint --semantic prints what v0.22.0 printed:
// the goldens were captured from the released v0.22.0 binary on the same
// bundle and an index built the same way. SARIF results match too; the driver
// gains the new rule, as it declares every registered rule.
func TestLint_SemanticCapZeroMatchesV022(t *testing.T) {
	dir := capBundle(t)

	text, _, err := runMachine(t, "lint", "--semantic", "--max-similar-per-node", "0", dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := readTestdata(t, "lint-text", "lint-semantic-cap.golden"); text != want {
		t.Errorf("text drifted from v0.22.0:\n--- want\n%s--- got\n%s", want, text)
	}
	js, _, err := runMachine(t, "lint", "--semantic", "--max-similar-per-node", "0", "--json", dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := readGolden(t, "lint-semantic-cap"); js != want {
		t.Errorf("--json drifted from v0.22.0:\n--- want\n%s--- got\n%s", want, js)
	}
	log, err := runSARIF(t, "--semantic", "--max-similar-per-node", "0", dir)
	if err != nil {
		t.Fatal(err)
	}
	var old sarifLog
	if err := json.Unmarshal([]byte(readTestdata(t, "sarif", "lint-semantic-cap-v0.22.0.sarif")), &old); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(log.Runs[0].Results, old.Runs[0].Results) {
		t.Errorf("SARIF results drifted from v0.22.0:\n got %+v\nwant %+v", log.Runs[0].Results, old.Runs[0].Results)
	}
}

// similarCounts splits text output into kept similar-unlinked lines and the
// capped line.
func similarCounts(text string) (kept int, capped []string) {
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.Contains(line, "semantically similar to"):
			kept++
		case strings.Contains(line, "beyond the top"):
			capped = append(capped, line)
		}
	}
	return kept, capped
}

// Positive control: by default each node keeps its top five pairs, and one
// bundle-level finding counts the rest, the same in text, JSON, and SARIF.
func TestLint_SemanticCapDefaultsToFive(t *testing.T) {
	dir := capBundle(t)
	all, _ := similarCounts(readTestdata(t, "lint-text", "lint-semantic-cap.golden"))
	if all != 36 {
		t.Fatalf("fixture should hold 36 pairs, golden has %d", all)
	}

	text, _, err := runMachine(t, "lint", "--semantic", dir)
	if err != nil {
		t.Fatal(err)
	}
	kept, capped := similarCounts(text)
	if kept >= all || kept < 9*5/2 {
		t.Errorf("default cap kept %d of %d pairs; want fewer than all and at least 23", kept, all)
	}
	wantMsg := fmt.Sprintf("%d similar-unlinked pair(s) beyond the top 5 per node not shown; --max-similar-per-node 0 shows all", all-kept)
	if len(capped) != 1 || capped[0] != wantMsg {
		t.Errorf("want one capped line %q, got %q", wantMsg, capped)
	}
	// A different cap moves the count, and the message names the cap.
	text3, _, _ := runMachine(t, "lint", "--semantic", "--max-similar-per-node", "3", dir)
	kept3, capped3 := similarCounts(text3)
	if kept3 >= kept || len(capped3) != 1 || !strings.Contains(capped3[0], fmt.Sprintf("%d similar-unlinked pair(s) beyond the top 3 per node", all-kept3)) {
		t.Errorf("cap 3: kept %d (cap 5 kept %d), capped %q", kept3, kept, capped3)
	}

	var envCapped []lintFindingData
	for _, f := range envelopeFindings(t, "lint", "--semantic", dir) {
		if f.Check == okf.CheckSimilarUnlinkedCapped {
			envCapped = append(envCapped, f)
		}
	}
	if len(envCapped) != 1 || envCapped[0].RuleID != capRuleID || envCapped[0].Path != "" || envCapped[0].Message != wantMsg {
		t.Errorf("--format json capped finding: %+v", envCapped)
	}

	log, err := runSARIF(t, "--semantic", dir)
	if err != nil {
		t.Fatal(err)
	}
	var sarifCapped []sarifResult
	for _, r := range log.Runs[0].Results {
		if r.RuleID == capRuleID {
			sarifCapped = append(sarifCapped, r)
		}
	}
	if len(sarifCapped) != 1 || sarifCapped[0].Level != "note" || len(sarifCapped[0].Locations) != 0 || sarifCapped[0].Message.Text != wantMsg {
		t.Errorf("SARIF capped result: %+v", sarifCapped)
	}
}

// Negative control: a bundle whose nodes each have at most five candidates
// prints every pair and no capped finding.
func TestLint_SemanticCapUnderLimitAddsNothing(t *testing.T) {
	dir := semanticBundle(t)
	buildTestIndex(t, dir)
	capped, _, err := runMachine(t, "lint", "--semantic", dir)
	if err != nil {
		t.Fatal(err)
	}
	uncapped, _, err := runMachine(t, "lint", "--semantic", "--max-similar-per-node", "0", dir)
	if err != nil {
		t.Fatal(err)
	}
	if capped != uncapped {
		t.Errorf("under the cap, output should not change:\n--- cap 5\n%s--- cap 0\n%s", capped, uncapped)
	}
	if strings.Contains(capped, "beyond the top") {
		t.Errorf("nothing dropped, want no capped finding:\n%s", capped)
	}
}

// The capped finding is a note: plain lint exits 0, and only --strict-rules
// naming it, or --strict, makes it fail. --ignore-rules drops it.
func TestLint_SemanticCapIsANoteAndGlobbable(t *testing.T) {
	dir := capBundle(t)
	if _, _, err := runMachine(t, "lint", "--semantic", dir); err != nil {
		t.Errorf("advisory lint must exit 0, got %v", err)
	}
	_, _, err := runMachine(t, "lint", "--semantic", "--strict-rules", capRuleID, dir)
	if err == nil || !strings.Contains(err.Error(), "from a --strict-rules rule") {
		t.Errorf("--strict-rules %s must gate, got %v", capRuleID, err)
	}
	out, _, err := runMachine(t, "lint", "--semantic", "--ignore-rules", capRuleID, dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "beyond the top") {
		t.Errorf("--ignore-rules should drop the capped finding:\n%s", out)
	}
}

// --since keeps the capped finding, counting only the dropped pairs that the
// scoped run would otherwise show, so a scoped capped run says what it left
// out too. Editing n6.md puts the three pairs reported on it (with n7, n8,
// and n9) in scope; the bundle-wide cap drops all three, since n6..n9 rank
// last for every node they pair with.
func TestLint_SemanticCapSurvivesSince(t *testing.T) {
	dir := capBundle(t)
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	raw, err := os.ReadFile(filepath.Join(dir, "n6.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "n6.md"), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	scoped := func(args ...string) (kept int, capped []string) {
		t.Helper()
		out, _, err := runMachine(t, append([]string{"lint", "--semantic", "--since", "HEAD"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return similarCounts(out)
	}
	all, none := scoped("--max-similar-per-node", "0", dir)
	if all != 3 || len(none) != 0 {
		t.Fatalf("cap 0 under --since: want n6's 3 pairs and no capped line, got %d, %q", all, none)
	}
	kept, capped := scoped(dir)
	if kept >= all {
		t.Fatalf("default cap should drop some of n6's pairs, kept %d of %d", kept, all)
	}
	wantMsg := fmt.Sprintf("%d similar-unlinked pair(s) beyond the top 5 per node not shown; --max-similar-per-node 0 shows all", all-kept)
	if len(capped) != 1 || capped[0] != wantMsg {
		t.Errorf("want one capped line %q under --since, got %q", wantMsg, capped)
	}

	var envCapped []lintFindingData
	for _, f := range envelopeFindings(t, "lint", "--semantic", "--since", "HEAD", dir) {
		if f.Check == okf.CheckSimilarUnlinkedCapped {
			envCapped = append(envCapped, f)
		}
	}
	if len(envCapped) != 1 || envCapped[0].Message != wantMsg {
		t.Errorf("--format json under --since: capped %+v", envCapped)
	}
	log, err := runSARIF(t, "--semantic", "--since", "HEAD", dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range log.Runs[0].Results {
		if r.RuleID == capRuleID && r.Message.Text == wantMsg {
			n++
		}
	}
	if n != 1 {
		t.Errorf("SARIF under --since: want one capped result, got %d", n)
	}
}

// A negative cap is a usage error, reported before the bundle loads.
func TestLint_SemanticCapRejectsNegative(t *testing.T) {
	stdout, stderr, err := runMachine(t, "lint", "--semantic", "--max-similar-per-node", "-1", "--format", "json", goodBundle)
	assertErrorEnvelope(t, stdout, stderr, err, "lint", envelope.CodeUsage)
	if !strings.Contains(stdout, "--max-similar-per-node") {
		t.Errorf("error should name the flag:\n%s", stdout)
	}
}
