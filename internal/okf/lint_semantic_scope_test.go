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

// staleScopeFixture has two nodes absent from the index: a/new.md and a/old.md.
func staleScopeFixture(t *testing.T) (*Bundle, SemanticIndex) {
	t.Helper()
	b := semBundle(t, map[string]string{
		"a/indexed.md": "Wine.",
		"a/other.md":   "Wine.",
		"a/new.md":     "Added since the last index build.",
		"a/old.md":     "Also never indexed.",
	})
	idx := SemanticIndex{
		"a/indexed.md": {{Path: "a/other.md", Score: 0.5}},
		"a/other.md":   {{Path: "a/indexed.md", Score: 0.5}},
	}
	return b, idx
}

// A changed node absent from the index yields one stale-index finding naming
// only the changed missing node, with the registered rule ID.
func TestStaleIndexFindings_ScopedNamesOnlyChangedMissing(t *testing.T) {
	b, idx := staleScopeFixture(t)
	got := StaleIndexFindings(b, idx, map[string]bool{"a/new.md": true, "a/indexed.md": true})
	if len(got) != 1 {
		t.Fatalf("want one stale-index finding, got %d: %+v", len(got), got)
	}
	f := got[0]
	if f.Check != CheckStaleIndex || f.RuleID != "okf/semantic/stale-index" || f.Path != "" {
		t.Errorf("want bundle-level stale-index with its rule ID, got %+v", f)
	}
	if !strings.Contains(f.Message, "1 node(s)") || !strings.Contains(f.Message, "a/new.md") {
		t.Errorf("want the message to name a/new.md and count 1, got %q", f.Message)
	}
	if strings.Contains(f.Message, "a/old.md") {
		t.Errorf("an unchanged missing node is out of scope, got %q", f.Message)
	}
}

// A missing node that did not change stays out of scope, and a scope whose
// nodes are all indexed yields nothing.
func TestStaleIndexFindings_ScopedNegative(t *testing.T) {
	b, idx := staleScopeFixture(t)
	if got := StaleIndexFindings(b, idx, map[string]bool{"a/indexed.md": true}); len(got) != 0 {
		t.Errorf("every changed node is indexed: want no finding, got %+v", got)
	}
	if got := StaleIndexFindings(b, idx, map[string]bool{}); len(got) != 0 {
		t.Errorf("empty scope: want no finding, got %+v", got)
	}
}

// A nil scope is the whole bundle: the same finding LintSemantic reports.
func TestStaleIndexFindings_NilScopeMatchesLintSemantic(t *testing.T) {
	b, idx := staleScopeFixture(t)
	got := StaleIndexFindings(b, idx, nil)
	want := findingsFor(LintSemantic(b, idx, SemanticOptions{}), CheckStaleIndex)
	if len(got) != 1 || len(want) != 1 || got[0] != want[0] {
		t.Fatalf("nil scope must match the full run:\n got %+v\nwant %+v", got, want)
	}
	if !strings.Contains(got[0].Message, "2 node(s)") {
		t.Errorf("full run names both missing nodes, got %q", got[0].Message)
	}
}
