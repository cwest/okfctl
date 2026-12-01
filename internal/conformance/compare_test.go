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

package conformance

import (
	"encoding/json"
	"strings"
	"testing"
)

func mustExpect(t *testing.T, s string) Expectation {
	t.Helper()
	var e Expectation
	if err := json.Unmarshal([]byte(s), &e); err != nil {
		t.Fatalf("expectation %s: %v", s, err)
	}
	return e
}

func mustObserve(t *testing.T, s string) Observation {
	t.Helper()
	var o Observation
	if err := json.Unmarshal([]byte(s), &o); err != nil {
		t.Fatalf("observation %s: %v", s, err)
	}
	return o
}

func TestCompare_SetsIgnoreOrderAndDuplicates(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true,
		"concepts": ["a.md", "b.md"],
		"edges": [{"from":"a.md","to":"b.md","via":"link"},{"from":"b.md","to":"a.md","via":"path"}]}`)
	got := mustObserve(t, `{"conformant": true,
		"concepts": ["b.md", "a.md"],
		"edges": [{"from":"b.md","to":"a.md","via":"path"},{"from":"a.md","to":"b.md","via":"link"},{"from":"a.md","to":"b.md","via":"link"}]}`)
	if d := Compare(exp, got); len(d) != 0 {
		t.Fatalf("order and duplicate occurrences must not matter; got diffs %v", d)
	}
}

func TestCompare_ExtraOutputIgnored(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true}`)
	got := mustObserve(t, `{"conformant": true, "warnings": ["README.md: not a concept"],
		"concepts": ["a.md"], "edges": [], "frontmatter": {"a.md": {"type": "X"}}}`)
	if d := Compare(exp, got); len(d) != 0 {
		t.Fatalf("fields the case does not name, and warnings, must be ignored; got %v", d)
	}
}

func TestCompare_MissingAndExtraEdgeReported(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true, "edges": [{"from":"a.md","to":"b.md","via":"link"}]}`)
	got := mustObserve(t, `{"conformant": true, "edges": [{"from":"a.md","to":"c.md","via":"link"}]}`)
	d := strings.Join(Compare(exp, got), "\n")
	for _, want := range []string{"edges", "a.md -> b.md (link)", "a.md -> c.md (link)"} {
		if !strings.Contains(d, want) {
			t.Errorf("diff must name %q; got:\n%s", want, d)
		}
	}
}

func TestCompare_ViaIsPartOfTheEdge(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true, "edges": [{"from":"a.md","to":"b.md","via":"path"}]}`)
	got := mustObserve(t, `{"conformant": true, "edges": [{"from":"a.md","to":"b.md","via":"link"}]}`)
	if d := Compare(exp, got); len(d) == 0 {
		t.Fatal("a link edge must not satisfy an expected path-field edge")
	}
}

func TestCompare_Conformant(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true}`)
	got := mustObserve(t, `{"conformant": false, "violations": [{"file":"a.md","rule":"§11.1 rule 1"}]}`)
	if d := Compare(exp, got); len(d) == 0 {
		t.Fatal("conformant mismatch must fail")
	}
}

func TestCompare_ViolationsAsSet(t *testing.T) {
	exp := mustExpect(t, `{"conformant": false, "violations": [{"file":"a.md","rule":"§11.1 rule 1"}]}`)
	same := mustObserve(t, `{"conformant": false, "violations": [{"file":"a.md","rule":"§11.1 rule 1"},{"file":"a.md","rule":"§11.1 rule 1"}]}`)
	if d := Compare(exp, same); len(d) != 0 {
		t.Fatalf("a repeated violation is the same violation; got %v", d)
	}
	wrongRule := mustObserve(t, `{"conformant": false, "violations": [{"file":"a.md","rule":"§11.1 rule 2"}]}`)
	if d := Compare(exp, wrongRule); len(d) == 0 {
		t.Fatal("a violation must name the right §11.1 rule")
	}
}

func TestCompare_FrontmatterPartialAndExact(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true, "frontmatter": {"wine.md": {"tags": ["red, white"]}}}`)
	ok := mustObserve(t, `{"conformant": true, "frontmatter": {"wine.md": {"type": "Wine", "tags": ["red, white"]}}}`)
	if d := Compare(exp, ok); len(d) != 0 {
		t.Fatalf("only named keys are compared; got %v", d)
	}
	split := mustObserve(t, `{"conformant": true, "frontmatter": {"wine.md": {"tags": ["red", "white"]}}}`)
	if d := Compare(exp, split); len(d) == 0 {
		t.Fatal("a split scalar tag must fail")
	}
	missingFile := mustObserve(t, `{"conformant": true, "frontmatter": {}}`)
	if d := Compare(exp, missingFile); len(d) == 0 {
		t.Fatal("a file absent from the output frontmatter must fail")
	}
}

func TestCompare_FrontmatterNullMeansAbsent(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true, "frontmatter": {"a.md": {"description": null}}}`)
	if d := Compare(exp, mustObserve(t, `{"conformant": true, "frontmatter": {"a.md": {"type": "X"}}}`)); len(d) != 0 {
		t.Fatalf("expected null is satisfied by an absent key; got %v", d)
	}
	if d := Compare(exp, mustObserve(t, `{"conformant": true, "frontmatter": {"a.md": {"description": "x"}}}`)); len(d) == 0 {
		t.Fatal("expected null must fail on a present value")
	}
}

func TestCompare_AnyOfAlternatives(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true, "concepts": ["a.md", "b.md"], "any_of": [
		{"edges": [{"from":"a.md","to":"b.md","via":"path"}]},
		{"edges": []}]}`)
	for _, got := range []string{
		`{"conformant": true, "concepts": ["a.md","b.md"], "edges": [{"from":"a.md","to":"b.md","via":"path"}]}`,
		`{"conformant": true, "concepts": ["a.md","b.md"], "edges": []}`,
	} {
		if d := Compare(exp, mustObserve(t, got)); len(d) != 0 {
			t.Errorf("permitted alternative %s must pass; got %v", got, d)
		}
	}
	bad := mustObserve(t, `{"conformant": true, "concepts": ["a.md","b.md"], "edges": [{"from":"a.md","to":"b.md","via":"link"}]}`)
	d := Compare(exp, bad)
	if len(d) == 0 {
		t.Fatal("an outcome matching no alternative must fail")
	}
	if !strings.Contains(strings.Join(d, "\n"), "any_of") {
		t.Errorf("diff must say no alternative matched; got %v", d)
	}
	// The shared fields still apply on top of the alternatives.
	wrongConcepts := mustObserve(t, `{"conformant": true, "concepts": ["a.md"], "edges": []}`)
	if d := Compare(exp, wrongConcepts); len(d) == 0 {
		t.Fatal("fields outside any_of must still be checked")
	}
}

func TestCompare_ExpectedFieldMissingFromOutput(t *testing.T) {
	exp := mustExpect(t, `{"conformant": true, "edges": []}`)
	got := mustObserve(t, `{"conformant": true}`)
	if d := Compare(exp, got); len(d) == 0 {
		t.Fatal("an adapter that omits a field the case checks must fail, not pass vacuously")
	}
}
