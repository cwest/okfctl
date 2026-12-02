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
	"strings"
	"testing"
	"time"
)

const srcDoc = "---\ntype: Concept\ntitle: Tannin\ncreated: 2026-01-01T00:00:00Z\nmodified: 2026-01-01T00:00:00Z\ntags: [a, b]\nx-acme-owner:   team:wine # kept\n---\n\n# Tannin\n\nOld body.\n"

// The body is replaced; the frontmatter block, comments and padding included,
// is kept byte for byte (OKF v0.3 §4: do not re-serialize unchanged values).
func TestReplaceBody_KeepsFrontmatterVerbatim(t *testing.T) {
	out, err := ReplaceBody([]byte(srcDoc), []byte("# New\n\nNew body.\n"))
	if err != nil {
		t.Fatal(err)
	}
	fm := srcDoc[:strings.Index(srcDoc, "---\n\n")+4]
	if !strings.HasPrefix(string(out), fm) {
		t.Fatalf("frontmatter block changed:\n%s", out)
	}
	_, body, err := ParseFrontmatter(out)
	if err != nil {
		t.Fatal(err)
	}
	if body != "# New\n\nNew body.\n" {
		t.Fatalf("parsed body = %q", body)
	}
}

// An empty body is allowed: the node is frontmatter only.
func TestReplaceBody_EmptyBody(t *testing.T) {
	out, err := ReplaceBody([]byte(srcDoc), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, body, err := ParseFrontmatter(out)
	if err != nil || body != "" {
		t.Fatalf("body = %q, err = %v", body, err)
	}
}

// A file with no frontmatter block has no body boundary to replace at.
func TestReplaceBody_NoFrontmatterIsAnError(t *testing.T) {
	if _, err := ReplaceBody([]byte("# just prose\n"), []byte("x")); err == nil {
		t.Fatal("expected an error for a file with no frontmatter block")
	}
}

// --set updates only the named keys, in place, and keeps every other key and
// its bytes (§4, §4.1: keep keys the producer does not know).
func TestApplyFieldSets_UpdatesOnlyNamedKeys(t *testing.T) {
	out, err := ApplyFieldSets([]byte(srcDoc), []FieldSet{
		{Key: "status", Values: []string{"stable"}},
		{Key: "tags", Values: []string{"c,d", "e"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	want := "---\ntype: Concept\ntitle: Tannin\ncreated: 2026-01-01T00:00:00Z\nmodified: 2026-01-01T00:00:00Z\ntags: [c, d, e]\nx-acme-owner:   team:wine # kept\nstatus: stable\n---\n\n# Tannin\n\nOld body.\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// sources: each value is one entry's resource, never split at commas (a §5.1
// resource may be a scope descriptor with commas in it).
func TestApplyFieldSets_Sources(t *testing.T) {
	out, err := ApplyFieldSets([]byte(srcDoc), []FieldSet{
		{Key: "sources", Values: []string{"https://example.com/a", "all queries in project X, Y"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fm, _, err := ParseFrontmatter(out)
	if err != nil {
		t.Fatal(err)
	}
	n := &Node{Frontmatter: fm}
	src := n.Sources()
	if len(src) != 2 || src[0].Resource != "https://example.com/a" || src[1].Resource != "all queries in project X, Y" {
		t.Fatalf("sources = %+v\n%s", src, out)
	}
}

// A number- or boolean-looking value is written quoted so it stays a string
// (§4: producers SHOULD quote such values).
func TestApplyFieldSets_QuotesNumberLikeValues(t *testing.T) {
	out, err := ApplyFieldSets([]byte(srcDoc), []FieldSet{
		{Key: "x-acme-rank", Values: []string{"1"}},
		{Key: "x-acme-live", Values: []string{"true"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fm, _, err := ParseFrontmatter(out)
	if err != nil {
		t.Fatal(err)
	}
	if fm["x-acme-rank"] != "1" || fm["x-acme-live"] != "true" {
		t.Fatalf("values not kept as strings: %#v\n%s", fm, out)
	}
}

// An empty value removes the key (§11.2 rule 1: empty is the same as absent).
func TestApplyFieldSets_EmptyValueRemovesKey(t *testing.T) {
	out, err := ApplyFieldSets([]byte(srcDoc), []FieldSet{{Key: "tags", Values: []string{""}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "tags:") {
		t.Fatalf("tags not removed:\n%s", out)
	}
}

func TestApplyFieldSets_Refusals(t *testing.T) {
	doc := srcDoc + ""
	nested := strings.Replace(doc, "tags: [a, b]\n", "tags: [a, b]\nx-acme-map:\n  k: v\n", 1)
	cases := []struct {
		name string
		raw  string
		set  FieldSet
	}{
		{"created is immutable", doc, FieldSet{Key: "created", Values: []string{"2020-01-01"}}},
		{"modified is stamped by okfctl", doc, FieldSet{Key: "modified", Values: []string{"2020-01-01"}}},
		{"mapping family", doc, FieldSet{Key: "generated", Values: []string{"x"}}},
		{"mapping list family", doc, FieldSet{Key: "verified", Values: []string{"x"}}},
		{"existing non-scalar value", nested, FieldSet{Key: "x-acme-map", Values: []string{"x"}}},
		{"empty key", doc, FieldSet{Key: "", Values: []string{"x"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ApplyFieldSets([]byte(c.raw), []FieldSet{c.set}); err == nil {
				t.Fatalf("expected refusal for %s", c.set.Key)
			}
		})
	}
}

// Negative control for the refusals: an unknown extension key is allowed
// (§4.1: producers MAY add keys).
func TestApplyFieldSets_UnknownKeyAllowed(t *testing.T) {
	out, err := ApplyFieldSets([]byte(srcDoc), []FieldSet{{Key: "x-acme-team", Values: []string{"cellar"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "x-acme-team: cellar\n") {
		t.Fatalf("unknown key not added:\n%s", out)
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// TouchModified is the in-memory form of TouchModifiedFile.
func TestTouchModified_MatchesFileForm(t *testing.T) {
	at := mustTime(t, "2026-07-26T10:00:00Z")
	mem, err := TouchModified([]byte(srcDoc), at)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "a.md")
	if err := os.WriteFile(p, []byte(srcDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := TouchModifiedFile(p, at); err != nil {
		t.Fatal(err)
	}
	disk, _ := os.ReadFile(p)
	if string(mem) != string(disk) {
		t.Fatalf("in-memory and file forms differ:\n%s\n---\n%s", mem, disk)
	}
}

// OverlayNode makes Validate see candidate bytes without them touching disk.
func TestOverlayNode_ValidateSeesCandidate(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "a.md")
	if err := os.WriteFile(p, []byte(srcDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	b.OverlayNode("a.md", []byte("---\ntype: Concept\n---\n\xff\n"))
	if fs := Validate(b); len(fs) != 1 || !strings.Contains(fs[0].Message, "UTF-8") {
		t.Fatalf("findings = %+v", fs)
	}
	b.OverlayNode("a.md", []byte("---\ntype: \"\"\n---\n"))
	if _, ok := b.NonConcepts["a.md"]; !ok {
		t.Fatal("a type-less candidate must classify as a non-concept (§3.2 rule 2)")
	}
	if _, ok := b.Nodes["a.md"]; ok {
		t.Fatal("stale concept entry left behind")
	}
	disk, _ := os.ReadFile(p)
	if string(disk) != srcDoc {
		t.Fatal("OverlayNode touched disk")
	}
}

func TestRenderNewNode_BodyReplacesSkeleton(t *testing.T) {
	root := t.TempDir()
	body := "Oak adds tannin.\n"
	tmpl := Template{RequiredFields: []string{"title", "owner"}, BodySections: []string{"Steps"}}
	abs, content, err := RenderNewNode(root, "ops/oak", "Playbook", "Oak", tmpl, &body)
	if err != nil {
		t.Fatal(err)
	}
	if abs != filepath.Join(root, "ops", "oak.md") {
		t.Fatalf("abs = %s", abs)
	}
	fm, got, err := ParseFrontmatter(content)
	if err != nil {
		t.Fatal(err)
	}
	if got != body {
		t.Fatalf("body = %q", got)
	}
	if fm["owner"] != "TODO" {
		t.Fatalf("template field not stubbed: %#v", fm)
	}
	if _, err := os.Stat(filepath.Join(root, "ops")); !os.IsNotExist(err) {
		t.Fatal("RenderNewNode must not touch disk")
	}
}
