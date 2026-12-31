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
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

// allRulesBundle writes one bundle that trips every registered rule, commits
// it as "base" in a git repo, builds a semantic index, then adds fresh.md
// (untracked, not in the index) so the --since and stale-index rules have
// something to find.
func allRulesBundle(t *testing.T) string {
	t.Helper()
	c := func(typ, title, extra, body string) string {
		return "---\ntype: " + typ + "\ntitle: " + title + "\n" + extra + "---\n\n# " + title + "\n\n" + body + "\n"
	}
	dir := writeLintFixture(t, map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n" +
			"- [Alpha](alpha.md)\n- [Bravo Node](bravo.md)\n- [Deploy](deploy.md)\n- [Z](z.md)\n" +
			"- [C1](c1.md)\n- [C2](c2.md)\n- [C3](c3.md)\n- [Fm](fm.md)\n- [Fn](fn.md)\n" +
			"- [Tannin](tannin.md)\n- [Astringency](astringency.md)\n- [Mouthfeel](grip.md)\n- [Lonely](lonely.md)\n",
		// broken-link (./sub/deploy.md is missing, deploy.md exists),
		// missing-xref (names "Bravo Node" without a link), one-way-link
		// (links deploy.md, which does not link back).
		"alpha.md": c("Concept", "Alpha", "epistemic: observed\n",
			"See the [deploy notes](./sub/deploy.md) and [deploy](deploy.md). Bravo Node matters."),
		"bravo.md":  c("Concept", "Bravo Node", "epistemic: observed\n", "Back to [Alpha](alpha.md)."),
		"deploy.md": c("Concept", "Deploy", "epistemic: observed\n", "How to deploy."),
		// orphan: nothing links here. Its title also trips title-length
		// (over 60 characters) and title-subtitle (after " — ").
		"orphan.md": c("Concept", "Orphan — a node nobody links to, with a title well past sixty characters", "epistemic: observed\n", "Nobody links here."),
		// coverage-gap: three nodes mention an alias z.md declares.
		"z.md":  c("Concept", "Information Architecture", "epistemic: observed\naliases: [Card Sorting]\n", "IA basics."),
		"c1.md": c("Concept", "C1", "epistemic: observed\n", "We used Card Sorting here."),
		"c2.md": c("Concept", "C2", "epistemic: observed\n", "Card Sorting revealed it."),
		// type-hygiene (Reference vs reference), tag-hygiene (runbook vs
		// runbooks).
		"c3.md": c("reference", "C3", "epistemic: observed\ntags: [runbook]\n", "Run a Card Sorting study."),
		"fm.md": c("Reference", "Fm", "epistemic: observed\ntags: [runbooks]\n"+
			// status-lifecycle, spec-version, source-missing-resource,
			// timestamp-form, verified-event, superseded-by.
			"status: verified\nokf_spec_version: \"0.2\"\n"+
			"sources:\n  - { id: s1, title: No resource }\n"+
			"stale_after: not-a-date\nverified: { by: \"human:x\" }\nsuperseded_by: /nowhere.md\n",
			"Frontmatter defects."),
		// footnote-definition (empty definition), footnote-ref-repeat.
		"fn.md": c("Concept", "Fn", "epistemic: observed\nsources:\n  - id: \"1\"\n    resource: https://one.example/\n",
			"A claim [^1][^1].\n\n[^1]: one\n\n[^2]:"),
		// grade-missing + uncited: no grade, no sources, no links.
		"ungraded.md": c("Concept", "Ungraded", "", "Plain."),
		// grade-vocabulary (a value one node uses) + citation-unresolved.
		"typo.md": c("Concept", "Typo", "epistemic: obsevred\nsources:\n  - { resource: /missing.md }\n", "Body."),
		// similar-unlinked: same words, no link between them.
		"tannin.md":      c("Concept", "Tannin", "epistemic: observed\n", "astringent polyphenol grip structure"),
		"astringency.md": c("Concept", "Astringency", "epistemic: observed\n", "astringent polyphenol grip structure"),
		// similar-unlinked-capped: a third node with the same words gives each
		// of the three two candidates, so --max-similar-per-node 1 drops one.
		"grip.md": c("Concept", "Mouthfeel", "epistemic: observed\n", "astringent polyphenol grip structure"),
		// no-semantic-neighbors: words no other node uses.
		"lonely.md": c("Concept", "Lonely", "epistemic: observed\n", "zebra xylophone quasar"),
		// The five Attested Computation rules. ac1: no runtime, a computation
		// path that finds no file, and a parameters entry with no type. ac2:
		// no computation at all. ac3: a computation file and a fenced block.
		"ac1.md": c("Attested Computation", "Ac1", "epistemic: observed\ncomputation: gone.sql\n"+
			"parameters:\n  - { name: year }\n", "Prose."),
		"ac2.md": c("Attested Computation", "Ac2", "epistemic: observed\nruntime: bigquery\n", "Prose."),
		"ac3.md": c("Attested Computation", "Ac3", "epistemic: observed\nruntime: bigquery\ncomputation: q.sql\n",
			"## Computation\n\n```sql\nSELECT 1\n```"),
		"q.sql": "SELECT 1\n",
	})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "config", "tag.gpgsign", "false")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	git(t, dir, "tag", "base")
	buildTestIndex(t, dir)
	// min-backlinks (added since base, nothing links it) and stale-index (not
	// in the index built above).
	if err := os.WriteFile(filepath.Join(dir, "fresh.md"),
		[]byte(c("Concept", "Fresh", "epistemic: observed\n", "New and unlinked.")), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// envelopeFindings runs a command with --format json and returns each
// finding's check and rule_id. It fails on any member the envelope's finding
// shape does not declare.
func envelopeFindings(t *testing.T, args ...string) []lintFindingData {
	t.Helper()
	out, _, err := runMachine(t, append(args, "--format", "json")...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	env := decodeEnvelope(t, out)
	dec := json.NewDecoder(strings.NewReader(string(env.Data)))
	dec.DisallowUnknownFields()
	var fs []lintFindingData
	if err := dec.Decode(&fs); err != nil {
		t.Fatalf("%v: data is not a finding list: %v", args, err)
	}
	return fs
}

func assertRegisteredRuleIDs(t *testing.T, label string, fs []lintFindingData) {
	t.Helper()
	for _, f := range fs {
		r, ok := okf.RuleForCheck(f.Check)
		if !ok {
			t.Errorf("%s: finding with check %q has no registered rule", label, f.Check)
			continue
		}
		if f.RuleID != r.ID {
			t.Errorf("%s: finding %q carries rule_id %q, want %q", label, f.Check, f.RuleID, r.ID)
		}
	}
}

// Positive control: every registered rule is reachable from a fixture through
// the shipped CLI, and each finding names its rule. A rule no fixture can
// trigger is either dead or untested, and fails here.
func TestRules_EveryRuleIsReachableFromAFixture(t *testing.T) {
	dir := allRulesBundle(t)
	var all []lintFindingData
	// The hash embedder scores title plus body, so the distinct titles keep the
	// tannin/astringency pair under the 0.80 default; the default threshold is
	// covered by the semantic lint tests, and this run only proves reachability.
	all = append(all, envelopeFindings(t, "lint", "--check", "one-way-link", "--check", "title-length", "--check", "title-subtitle", "--semantic",
		"--similarity-threshold", "0.5", "--max-similar-per-node", "1", dir)...)
	all = append(all, envelopeFindings(t, "lint", "--since", "base", "--min-backlinks", "5", dir)...)
	all = append(all, envelopeFindings(t, "eval", "transparency", dir)...)
	assertRegisteredRuleIDs(t, "all-rules fixture", all)

	hit := map[string]bool{}
	for _, f := range all {
		hit[f.RuleID] = true
	}
	var missed []string
	for _, r := range okf.Rules() {
		if !hit[r.ID] {
			missed = append(missed, r.ID+" ("+r.Check+")")
		}
	}
	if len(missed) > 0 {
		t.Errorf("no fixture reaches these rules:\n  %s", strings.Join(missed, "\n  "))
	}
}

// Every finding emitted across the committed fixture corpus maps to a
// registered rule. Each bundle under testdata/ is linted (with the opt-in
// check) and evaluated.
func TestRules_FixtureCorpusFindingsAreRegistered(t *testing.T) {
	root := filepath.Join("..", "testdata")
	var bundles []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if _, err := os.Stat(filepath.Join(p, "index.md")); err == nil {
				// The bundle root is the topmost dir with an index.md.
				for _, b := range bundles {
					if strings.HasPrefix(p, b+string(filepath.Separator)) {
						return nil
					}
				}
				bundles = append(bundles, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(bundles)
	if len(bundles) < 8 {
		t.Fatalf("found only %d fixture bundles: %v", len(bundles), bundles)
	}
	total := 0
	for _, b := range bundles {
		lint := envelopeFindings(t, "lint", "--check", "one-way-link", b)
		eval := envelopeFindings(t, "eval", "transparency", b)
		assertRegisteredRuleIDs(t, b, lint)
		assertRegisteredRuleIDs(t, b, eval)
		total += len(lint) + len(eval)
	}
	if total < 20 {
		t.Errorf("the fixture corpus produced only %d findings; the sweep is not exercising the checks", total)
	}
}
