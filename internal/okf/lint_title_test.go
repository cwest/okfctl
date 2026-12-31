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
	"strings"
	"testing"
)

// titleDoc writes a concept whose title is quoted, so separators such as ": "
// stay inside the YAML string.
func titleDoc(title string) string {
	return "---\ntype: Concept\ntitle: \"" + title + "\"\n---\n\n# T\n\nBody.\n"
}

func titleLengthOpts(n int) LintOptions {
	return LintOptions{Checks: []string{CheckTitleLength}, TitleMaxChars: n}
}

var titleSubtitleOpts = LintOptions{Checks: []string{CheckTitleSubtitle}}

// Positive control: 61 runes against a limit of 60 is one finding that gives
// the length and the limit.
func TestLint_TitleLength_OverLimitFires(t *testing.T) {
	b := mkLintBundle(t, map[string]string{"a.md": titleDoc(strings.Repeat("a", 61))})
	got := findingsFor(Lint(b, titleLengthOpts(60)), CheckTitleLength)
	want := []LintFinding{{
		Check:   CheckTitleLength,
		RuleID:  "okf/hygiene/title-length",
		Path:    "a.md",
		Message: "title-length: a.md title is 61 characters, over the limit of 60",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// Negative controls: exactly at the limit, and a title of 60 multi-byte runes
// (180 bytes), are silent. Length counts runes, not bytes.
func TestLint_TitleLength_AtLimitAndMultiByteSilent(t *testing.T) {
	multi := strings.Repeat("é", 30) + strings.Repeat("日", 30)
	if len(multi) <= 60 {
		t.Fatalf("control is not multi-byte: %d bytes", len(multi))
	}
	b := mkLintBundle(t, map[string]string{
		"a.md": titleDoc(strings.Repeat("a", 60)),
		"m.md": titleDoc(multi),
	})
	if got := findingsFor(Lint(b, titleLengthOpts(60)), CheckTitleLength); len(got) != 0 {
		t.Fatalf("want silent, got %+v", got)
	}
}

// A check named without a limit uses the default of 60.
func TestLint_TitleLength_DefaultLimit(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"a.md": titleDoc(strings.Repeat("a", 61)),
		"b.md": titleDoc(strings.Repeat("b", 60)),
	})
	got := findingsFor(Lint(b, titleLengthOpts(0)), CheckTitleLength)
	if len(got) != 1 || got[0].Path != "a.md" {
		t.Fatalf("want one a.md finding at the default limit, got %+v", got)
	}
}

// A node with no title has nothing to measure: the filename a consumer MAY
// fall back to (OKF v0.3 §4.1) is not a title the author wrote.
func TestLint_TitleLength_NoTitleSilent(t *testing.T) {
	long := strings.Repeat("x", 80)
	b := mkLintBundle(t, map[string]string{long + ".md": "---\ntype: Concept\n---\n\nBody.\n"})
	if got := findingsFor(Lint(b, titleLengthOpts(60)), CheckTitleLength); len(got) != 0 {
		t.Fatalf("want silent, got %+v", got)
	}
}

func TestLint_TitleSubtitle_SeparatorsFire(t *testing.T) {
	for _, sep := range []string{" — ", " – ", ": ", "; "} {
		t.Run(sep, func(t *testing.T) {
			b := mkLintBundle(t, map[string]string{"a.md": titleDoc("k7" + sep + "project page")})
			got := findingsFor(Lint(b, titleSubtitleOpts), CheckTitleSubtitle)
			want := []LintFinding{{
				Check:   CheckTitleSubtitle,
				RuleID:  "okf/hygiene/title-subtitle",
				Path:    "a.md",
				Message: "title-subtitle: a.md title has a subtitle after \"" + sep + "\"; the rest belongs in description",
			}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v\nwant %+v", got, want)
			}
		})
	}
}

// Negative controls: a hyphenated name, a time, a URL scheme, and a closed-up
// dash are not subtitles.
func TestLint_TitleSubtitle_LookalikesSilent(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"a.md": titleDoc("llm-d"),
		"b.md": titleDoc("Standup at 10:30"),
		"c.md": titleDoc("https://x"),
		"d.md": titleDoc("word—word"),
	})
	if got := findingsFor(Lint(b, titleSubtitleOpts), CheckTitleSubtitle); len(got) != 0 {
		t.Fatalf("want silent, got %+v", got)
	}
}

// Off by default: with neither check named, a long subtitled title is silent.
func TestLint_TitleChecks_OffByDefault(t *testing.T) {
	b := mkLintBundle(t, map[string]string{"a.md": titleDoc(strings.Repeat("a", 70) + ": sub")})
	for _, f := range Lint(b, LintOptions{}) {
		if f.Check == CheckTitleLength || f.Check == CheckTitleSubtitle {
			t.Fatalf("opt-in check ran by default: %+v", f)
		}
	}
}

func writeSidecar(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, ".okf"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTitleRulesFromSidecar(t *testing.T) {
	cases := []struct {
		name, sidecar string
		want          TitleRules
	}{
		{"no sidecar", "", TitleRules{}},
		{"unrelated keys", "okf_version: 0.2\n", TitleRules{}},
		{"limit", "title_max_chars: 60\n", TitleRules{MaxChars: 60}},
		{"forbid", "title_subtitle: forbid\n", TitleRules{ForbidSubtitle: true}},
		{"allow", "title_subtitle: allow\n", TitleRules{}},
		{"both", "title_max_chars: 40\ntitle_subtitle: forbid\n", TitleRules{MaxChars: 40, ForbidSubtitle: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := TitleRulesFromSidecar(writeSidecar(t, c.sidecar))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// A value that can't be read is an error, never a silently disabled gate.
func TestTitleRulesFromSidecar_BadValues(t *testing.T) {
	for _, s := range []string{"title_max_chars: sixty\n", "title_max_chars: 0\n", "title_max_chars: -1\n", "title_subtitle: forbidden\n"} {
		if _, err := TitleRulesFromSidecar(writeSidecar(t, s)); err == nil {
			t.Errorf("%q: want an error", s)
		}
	}
}

func TestTitleProblems(t *testing.T) {
	r := TitleRules{MaxChars: 10, ForbidSubtitle: true}
	if got := TitleProblems("short", r); len(got) != 0 {
		t.Fatalf("want none, got %v", got)
	}
	got := TitleProblems("a long title: sub", r)
	want := []TitleProblem{
		{"title_max_chars", "title is 17 characters, over the limit of 10"},
		{"title_subtitle", "title has a subtitle after \": \"; the rest belongs in description"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if got := TitleProblems("a long title: sub", TitleRules{}); len(got) != 0 {
		t.Fatalf("no rules: want none, got %v", got)
	}
}
