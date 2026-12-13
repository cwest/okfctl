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

// aliases is a list of strings, written like tags: each value split at
// commas, repeats collected, flow style (lint reads aliases as a list).
func TestApplyFieldSets_AliasesIsAList(t *testing.T) {
	out, err := ApplyFieldSets([]byte(srcDoc), []FieldSet{
		{Key: "aliases", Values: []string{"oak tannin, wood tannin", "ellagitannin"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "aliases: [oak tannin, wood tannin, ellagitannin]\n") {
		t.Fatalf("aliases not written as a flow list:\n%s", out)
	}
	fm, _, err := ParseFrontmatter(out)
	if err != nil {
		t.Fatal(err)
	}
	n := &Node{Frontmatter: fm}
	if got := nodeAliases(n); len(got) != 3 || got[0] != "oak tannin" || got[2] != "ellagitannin" {
		t.Fatalf("nodeAliases = %#v", got)
	}
}

// Negative control: a key that is not a list key still refuses a second
// value, so aliases did not open every key to lists.
func TestApplyFieldSets_OtherKeysStillOneValue(t *testing.T) {
	if _, err := ApplyFieldSets([]byte(srcDoc), []FieldSet{{Key: "x-acme-alias", Values: []string{"a", "b"}}}); err == nil {
		t.Fatal("a non-list key given twice must be refused")
	}
}

// §5.1: each --source is one sources entry; keys keep the order given, id
// quoting follows the value (a number-like id stays a string), and the
// result parses back as Sources with the id.
func TestApplySources_WritesEntriesWithIDs(t *testing.T) {
	out, err := ApplySources([]byte(srcDoc), []SourceEntry{
		{{"resource", "https://example.com/oak"}, {"id", "1"}, {"title", "Oak: a field guide"}},
		{{"id", "E2"}, {"resource", "all barrels in cellar B, 2026"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "sources:\n" +
		"  - resource: \"https://example.com/oak\"\n" +
		"    id: \"1\"\n" +
		"    title: \"Oak: a field guide\"\n" +
		"  - id: E2\n" +
		"    resource: \"all barrels in cellar B, 2026\"\n"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got:\n%s\nwant block:\n%s", out, want)
	}
	fm, _, err := ParseFrontmatter(out)
	if err != nil {
		t.Fatal(err)
	}
	src := (&Node{Frontmatter: fm}).Sources()
	if len(src) != 2 || src[0].ID != "1" || src[0].Title != "Oak: a field guide" || src[1].ID != "E2" || src[1].Resource != "all barrels in cellar B, 2026" {
		t.Fatalf("Sources() = %+v", src)
	}
	// Every other key keeps its bytes (§4).
	if !strings.Contains(string(out), "x-acme-owner:   team:wine # kept\n") {
		t.Fatalf("unrelated key re-serialized:\n%s", out)
	}
}

// usage_count is a count (§5.1), so it is written as an integer.
func TestApplySources_UsageCountIsAnInteger(t *testing.T) {
	out, err := ApplySources([]byte(srcDoc), []SourceEntry{{{"resource", "https://example.com/oak"}, {"usage_count", "5000"}}})
	if err != nil {
		t.Fatal(err)
	}
	fm, _, err := ParseFrontmatter(out)
	if err != nil {
		t.Fatal(err)
	}
	src := (&Node{Frontmatter: fm}).Sources()
	if len(src) != 1 || src[0].UsageCount == nil || *src[0].UsageCount != 5000 {
		t.Fatalf("usage_count not an integer: %+v\n%s", src, out)
	}
}

// An existing sources list is replaced, the same as --set sources.
func TestApplySources_ReplacesTheList(t *testing.T) {
	doc := strings.Replace(srcDoc, "tags: [a, b]\n", "tags: [a, b]\nsources:\n  - resource: https://old.example\n", 1)
	out, err := ApplySources([]byte(doc), []SourceEntry{{{"resource", "https://new.example"}, {"id", "n"}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "old.example") || !strings.Contains(string(out), "  - resource: \"https://new.example\"\n    id: n\n") {
		t.Fatalf("list not replaced:\n%s", out)
	}
}

func TestApplySources_Refusals(t *testing.T) {
	cases := map[string]SourceEntry{
		"no resource (§5.1 REQUIRED)": {{"id", "1"}, {"title", "t"}},
		"empty resource":              {{"resource", ""}, {"id", "1"}},
		"duplicate key":               {{"resource", "https://a"}, {"id", "1"}, {"id", "2"}},
		"key with a space":            {{"resource", "https://a"}, {"bad key", "x"}},
		"empty key":                   {{"resource", "https://a"}, {"", "x"}},
		"usage_count not a count":     {{"resource", "https://a"}, {"usage_count", "many"}},
	}
	for name, e := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ApplySources([]byte(srcDoc), []SourceEntry{e}); err == nil {
				t.Fatalf("expected refusal for %v", e)
			}
		})
	}
}

// Negative control for the refusals: an extension key inside an entry is
// allowed (§4.1: producers MAY add keys inside a sources entry), and an
// empty optional value just leaves that key out.
func TestApplySources_ExtensionKeyAllowed(t *testing.T) {
	out, err := ApplySources([]byte(srcDoc), []SourceEntry{{{"resource", "https://a.example"}, {"x-acme-shelf", "b2"}, {"title", ""}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "    x-acme-shelf: b2\n") || strings.Contains(string(out), "title: \"\"") {
		t.Fatalf("got:\n%s", out)
	}
}
