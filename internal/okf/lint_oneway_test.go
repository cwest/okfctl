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
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

var oneWayOpts = LintOptions{Checks: []string{CheckOneWayLink}}

// AC1 positive control: A links B (§6.4 graph edge), B has no edge back.
func TestLint_OneWayLink_Fires(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"a.md": lintDoc("Concept", "A", "See [b](b.md)."),
		"b.md": lintDoc("Concept", "B", "Nothing here."),
	})
	got := findingsFor(Lint(b, oneWayOpts), CheckOneWayLink)
	want := []LintFinding{{
		Check:   CheckOneWayLink,
		RuleID:  "okf/link/one-way",
		Path:    "a.md",
		Message: "one-way-link: a.md links to b.md, but b.md does not link back",
		From:    "a.md",
		To:      "b.md",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// AC1 negative control: the reciprocal edge silences the finding.
func TestLint_OneWayLink_ReciprocatedIsSilent(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"a.md": lintDoc("Concept", "A", "See [b](b.md)."),
		"b.md": lintDoc("Concept", "B", "Back to [a](a.md)."),
	})
	if got := findingsFor(Lint(b, oneWayOpts), CheckOneWayLink); len(got) != 0 {
		t.Fatalf("reciprocated pair must be silent, got %+v", got)
	}
}

// AC2: the check is opt-in. Without it in Checks it never runs.
func TestLint_OneWayLink_OffByDefault(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"a.md": lintDoc("Concept", "A", "See [b](b.md)."),
		"b.md": lintDoc("Concept", "B", "Nothing here."),
	})
	if got := findingsFor(Lint(b, LintOptions{}), CheckOneWayLink); len(got) != 0 {
		t.Fatalf("one-way-link must be off by default, got %+v", got)
	}
}

// AC3: a §6.2 path-field edge (superseded_by, sources[].resource) back to A is
// a graph edge, so it reciprocates a body link.
func TestLint_OneWayLink_PathFieldBacklinkReciprocates(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"a.md": lintDoc("Concept", "A", "See [b](b.md)."),
		"b.md": "---\ntype: Concept\ntitle: B\nsources:\n  - resource: a.md\n---\n\n# B\n\nNo body link.\n",
		"c.md": "---\ntype: Concept\ntitle: C\nstatus: deprecated\nsuperseded_by: d.md\n---\n\n# C\n",
		"d.md": lintDoc("Concept", "D", "Replaces [c](c.md)."),
	})
	if got := findingsFor(Lint(b, oneWayOpts), CheckOneWayLink); len(got) != 0 {
		t.Fatalf("path-field backlinks must reciprocate, got %+v", got)
	}
}

// AC3: a backlink written in another §6 form (root-absolute, reference-style,
// percent-encoded, with a fragment) resolves to the same node, so it counts.
func TestLint_OneWayLink_AlternateLinkFormReciprocates(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"x/a b.md": lintDoc("Concept", "A", "See [b](../y/b.md)."),
		"y/b.md":   lintDoc("Concept", "B", "Back to [a][ref].\n\n[ref]: /x/a%20b.md#top"),
	})
	if got := findingsFor(Lint(b, oneWayOpts), CheckOneWayLink); len(got) != 0 {
		t.Fatalf("alternate-form backlink must reciprocate, got %+v", got)
	}
}

// Unresolved targets, self-links, external URLs and reserved files never
// produce one-way findings.
func TestLint_OneWayLink_ExcludesUnresolvedSelfAndReserved(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n",
		"log.md":   "# Log\n\n## 2026-01-01\n\n- Added [a](a.md)\n",
		"a.md":     lintDoc("Concept", "A", "Self [a](a.md), [ghost](ghost.md), [web](https://example.com), [idx](index.md)."),
	})
	if got := findingsFor(Lint(b, oneWayOpts), CheckOneWayLink); len(got) != 0 {
		t.Fatalf("want no one-way findings, got %+v", got)
	}
}

// Several links from A to B are one pair: one finding. Findings for one source
// come out sorted by target.
func TestLint_OneWayLink_OneFindingPerPairSorted(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"a.md": lintDoc("Concept", "A", "[c](c.md) [b](b.md) [b again](b.md)"),
		"b.md": lintDoc("Concept", "B", "x"),
		"c.md": lintDoc("Concept", "C", "x"),
	})
	got := findingsFor(Lint(b, oneWayOpts), CheckOneWayLink)
	if len(got) != 2 || got[0].To != "b.md" || got[1].To != "c.md" {
		t.Fatalf("want a.md->b.md then a.md->c.md, got %+v", got)
	}
}

// --min-backlinks: an added node with fewer inbound concept links than N gets a
// finding; a node meeting N is silent; index.md links do not count.
func TestLintMinBacklinks(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [N](n.md)\n- [M](m.md)\n",
		"a.md":     lintDoc("Concept", "A", "[m](m.md) [n](n.md)"),
		"b.md":     lintDoc("Concept", "B", "[m](m.md)"),
		"m.md":     lintDoc("Concept", "M", "[m](m.md)"),
		"n.md":     lintDoc("Concept", "N", "x"),
	})
	got := LintMinBacklinks(b, []string{"n.md", "m.md", "gone.md"}, 2)
	want := []LintFinding{{
		Check:   CheckMinBacklinks,
		RuleID:  "okf/graph/min-backlinks",
		Path:    "n.md",
		Message: "min-backlinks: n.md has 1 inbound link from other nodes, fewer than 2",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestLintChecksFromSidecar(t *testing.T) {
	dir := t.TempDir()
	if got := LintChecksFromSidecar(dir); len(got) != 0 {
		t.Fatalf("no sidecar: want none, got %v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, ".okf"), []byte("okf_version: 0.2\nlint_checks: one-way-link, , other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LintChecksFromSidecar(dir); !reflect.DeepEqual(got, []string{"one-way-link", "other"}) {
		t.Fatalf("got %v", got)
	}
}
