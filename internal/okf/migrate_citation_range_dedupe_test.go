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

// rangeSharedNode is the reported reproduction: entry [2] names its own page
// and source [3]'s page, so a bare [2] cites both sources (§4.2, §5.1). The
// range [1]–[3] then names source 3 twice, once through [2] and once as [3].
const rangeSharedNode = "---\ntype: Note\ntitle: N\ndescription: d\n---\n\n# Body\n\n" +
	"Claim one [1], two [2], three [3].\n\n" +
	"# Citations\n\n" +
	"[1] One. <https://example.com/one>\n\n" +
	"[2] Two. <https://example.com/two> and <https://example.com/three>\n\n" +
	"[3] Three. <https://example.com/three>\n\n" +
	"# Source notes\n\n" +
	"Tied to the facts in [1]–[3].\n"

// §4.2: a reference cites each source once. A range or list whose entries
// share a source expands to each footnote once, in first-occurrence order;
// a bare reference to the sharing entry still cites both of its sources.
func TestConformance_MigrateSourceIDs_Section4_2_RangeDedupesSharedSource(t *testing.T) {
	dir, _ := migrateOnce(t, kb(rangeSharedNode))
	out := readRel(t, dir, "a.md")
	wantIn(t, out,
		"Claim one [^1], two [^2][^3], three [^3].",
		"Tied to the facts in [^1][^2][^3].")
	if strings.Contains(out, "[^3][^3]") {
		t.Errorf("a range must not repeat a footnote:\n%s", out)
	}
	mustValidate(t, dir)
}

// The same rule for a comma list and for a range whose shared source sits
// at its start: `[2, 3]` and `[3]–[4]` with [4] also naming source 3 (a bare [4] keeps its own id first).
func TestConformance_MigrateSourceIDs_Section4_2_ListAndRangeDedupeFirstOccurrence(t *testing.T) {
	node := "---\ntype: Note\ntitle: N\ndescription: d\n---\n\n# Body\n\n" +
		"List [2, 3]. Range [3]–[4]. Bare [4].\n\n" +
		"# Citations\n\n" +
		"[1] One. <https://example.com/one>\n\n" +
		"[2] Two. <https://example.com/two> and <https://example.com/three>\n\n" +
		"[3] Three. <https://example.com/three>\n\n" +
		"[4] Four. <https://example.com/three> and <https://example.com/four>\n"
	dir, _ := migrateOnce(t, kb(node))
	out := readRel(t, dir, "a.md")
	wantIn(t, out, "List [^2][^3].", "Range [^3][^4].", "Bare [^4][^3].")
	mustValidate(t, dir)
}

// A run of adjacent references rewritten together is one citation: `[2][3]`
// and `[1]–[2][3]` cite source 3 once. References split by text are separate
// citations and keep their own footnotes. The run is planned as one rewrite,
// so apply and re-plan agree.
func TestConformance_MigrateSourceIDs_Section4_2_AdjacentRunDedupes(t *testing.T) {
	node := "---\ntype: Note\ntitle: N\ndescription: d\n---\n\n# Body\n\n" +
		"Pair [2][3]. Run [1]–[2][3]. Split [2] and [3].\n\n" +
		"# Citations\n\n" +
		"[1] One. <https://example.com/one>\n\n" +
		"[2] Two. <https://example.com/two> and <https://example.com/three>\n\n" +
		"[3] Three. <https://example.com/three>\n"
	dir, plan := migrateOnce(t, kb(node))
	out := readRel(t, dir, "a.md")
	wantIn(t, out,
		"Pair [^2][^3].",
		"Run [^1][^2][^3].",
		"Split [^2][^3] and [^3].")
	nm := findNodeMigration(t, plan, "a.md")
	var merged bool
	for _, r := range nm.Refs {
		if r.Old == "[2][3]" && r.New == "[^2][^3]" {
			merged = true
		}
	}
	if !merged {
		t.Errorf("the run [2][3] must be planned as one rewrite; got %+v", nm.Refs)
	}
	mustValidate(t, dir)
	if _, again := planFor(t, dir, "", false); len(again.Nodes) != 0 {
		t.Fatalf("re-plan must plan 0 edits, got %+v", again.Nodes)
	}
}

// Negative control: a run with no repeated source keeps one rewrite per
// reference, so plans for bundles without shared sources do not change.
func TestConformance_MigrateSourceIDs_Section4_2_RunWithoutRepeatUnmerged(t *testing.T) {
	var cites strings.Builder
	for i := 1; i <= 3; i++ {
		cites.WriteString("[" + string(rune('0'+i)) + "] VERIFIED — src https://s" + string(rune('0'+i)) + ".example/\n")
	}
	node := "---\ntype: Concept\n---\n\n# Def\n\nPair claim [1][2]. Range [1]–[3].\n\n# Citations\n\n" + cites.String()
	_, plan := planFor(t, mkMigrateBundle(t, kb(node)), "", false)
	nm := findNodeMigration(t, plan, "a.md")
	got := map[string]string{}
	for _, r := range nm.Refs {
		got[r.Old] = r.New
	}
	if got["[1]"] != "[^1]" || got["[2]"] != "[^2]" || got["[1]–[3]"] != "[^1][^2][^3]" {
		t.Errorf("runs without a repeat must stay per-reference; got %+v", nm.Refs)
	}
	if _, ok := got["[1][2]"]; ok {
		t.Errorf("a run without a repeat must not be merged; got %+v", nm.Refs)
	}
}

// Negative control: the citations-kept check lists every body reference that
// still cites the list one by one. It scans with one placeholder id for every
// key, so merging repeating runs there would join `[1][2][1]` into one item.
func TestConformance_MigrateSourceIDs_Section4_2_KeptListNamesEachReference(t *testing.T) {
	node := "---\ntype: Note\ntitle: N\ndescription: d\n---\n\n# Body\n\n" +
		"A local claim [1][2][1].\n\n" +
		"# Citations\n\n" +
		"[1] VERIFIED — local measurement, no URL.\n\n" +
		"[2] VERIFIED — another local probe, no URL.\n"
	_, plan := planFor(t, mkMigrateBundle(t, kb(node)), "", false)
	var ctx string
	for _, j := range plan.Judgment {
		if j.Path == "a.md" && j.Kind == JudgmentCitationsKept {
			ctx = j.Context
		}
	}
	if !strings.Contains(ctx, "body reference [1] still cites the list; body reference [2] still cites the list") {
		t.Errorf("each reference must be named on its own; got %q", ctx)
	}
}

// A reference next to a footnote already in place is one run with it:
// `[^1][4]`, where entry [4] also names source 1's page, cites source 1 once
// (`[^1][^4][^4-2]`, not `[^1][^4][^4-2][^1]`). The footnote in place keeps
// its position; only the rewritten reference changes.
func TestConformance_MigrateSourceIDs_Section4_2_RunWithFootnoteInPlaceDedupes(t *testing.T) {
	node := "---\ntype: Note\ntitle: N\ndescription: d\nsources:\n  - id: \"1\"\n    resource: https://example.com/one\n---\n\n# Body\n\n" +
		"Already cited [^1]. A run [^1][4]. Alone [4].\n\n" +
		"[^1]: One. <https://example.com/one>\n\n" +
		"# Citations\n\n" +
		"[4] Four. <https://example.com/four> and <https://example.com/five> and <https://example.com/one>\n"
	dir, _ := migrateOnce(t, kb(node))
	out := readRel(t, dir, "a.md")
	wantIn(t, out, "Already cited [^1]. A run [^1][^4][^4-2].", "Alone [^4][^4-2][^1].")
	mustValidate(t, dir)
	if _, again := planFor(t, dir, "", false); len(again.Nodes) != 0 {
		t.Fatalf("re-plan must plan 0 edits, got %+v", again.Nodes)
	}
}
