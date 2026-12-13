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
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

// handWrittenFields is the aliases and sources block of a hand-written node
// from a production bundle, byte for byte. A node created in one call must
// reproduce it exactly.
const handWrittenFields = "aliases: [goal gradient effect, endowed progress effect, artificial advancement, never start at zero, progress meter motivation, illusory progress]\n" +
	"sources:\n" +
	"  - resource: \"https://doi.org/10.1037/h0072640\"\n" +
	"    id: \"1\"\n" +
	"    title: \"The goal-gradient hypothesis and maze learning\"\n" +
	"  - resource: \"https://doi.org/10.1086/500480\"\n" +
	"    id: \"2\"\n" +
	"    title: \"The Endowed Progress Effect: How Artificial Advancement Increases Effort\"\n" +
	"  - resource: \"https://doi.org/10.1509/jmkr.43.1.39\"\n" +
	"    id: \"3\"\n" +
	"    title: \"The Goal-Gradient Hypothesis Resurrected: Purchase Acceleration, Illusionary Goal Progress, and Customer Retention\"\n"

// One `node new` call writes aliases as a list and sources entries with ids
// (§5.1), matching the hand-written node byte for byte, and the bundle
// validates.
func TestNodeNew_SetAliasesAndSourceMatchHandWritten(t *testing.T) {
	dir := initBundle(t)
	out, err := runOKFStdin(t, "# Goal gradient\n\nEffort rises near the goal.[^1]\n\n[^1]: The goal-gradient hypothesis\n",
		"node", "new", "design/goal-gradient", "--type", "Concept", "--title", "Goal gradient",
		"--set", "aliases=goal gradient effect,endowed progress effect,artificial advancement",
		"--set", "aliases=never start at zero,progress meter motivation,illusory progress",
		"--source", "resource=https://doi.org/10.1037/h0072640,id=1,title=The goal-gradient hypothesis and maze learning",
		"--source", "resource=https://doi.org/10.1086/500480,id=2,title=The Endowed Progress Effect: How Artificial Advancement Increases Effort",
		"--source", "resource=https://doi.org/10.1509/jmkr.43.1.39,id=3,title=The Goal-Gradient Hypothesis Resurrected: Purchase Acceleration, Illusionary Goal Progress, and Customer Retention",
		"--body-file", "-", "--bundle", dir)
	if err != nil {
		t.Fatalf("node new: %v\n%s", err, out)
	}
	got := readFile(t, filepath.Join(dir, "design", "goal-gradient.md"))
	if !strings.Contains(got, "modified: ") || !strings.Contains(got, "\n"+handWrittenFields+"---\n") {
		t.Fatalf("fields do not match the hand-written node:\n%s\nwant:\n%s", got, handWrittenFields)
	}
	assertBundleHealthy(t, dir)
}

// Round trip: what one call writes reads back as the same values, and an
// edit that sets the same values leaves the bytes as they were.
func TestNodeNew_AliasesAndSourcesRoundTrip(t *testing.T) {
	dir := initBundle(t)
	args := []string{"--set", "aliases=oak tannin,wood tannin", "--source", "id=E1,resource=all barrels in cellar B, 2026,title=Cellar survey"}
	if out, err := runOKF(t, append([]string{"node", "new", "oak", "--type", "Concept", "--bundle", dir}, args...)...); err != nil {
		t.Fatalf("node new: %v\n%s", err, out)
	}
	node := filepath.Join(dir, "oak.md")
	fm, _ := parsedNode(t, node)
	if a, _ := fm["aliases"].([]any); !reflect.DeepEqual(a, []any{"oak tannin", "wood tannin"}) {
		t.Fatalf("aliases = %#v", fm["aliases"])
	}
	src := (&okf.Node{Frontmatter: fm}).Sources()
	if len(src) != 1 || src[0].ID != "E1" || src[0].Resource != "all barrels in cellar B, 2026" || src[0].Title != "Cellar survey" {
		t.Fatalf("sources = %+v", src)
	}
	before := readFile(t, node)
	if out, err := runOKF(t, append([]string{"node", "edit", "oak", "--bundle", dir}, args...)...); err != nil {
		t.Fatalf("node edit: %v\n%s", err, out)
	}
	strip := func(s string) string {
		var keep []string
		for _, l := range strings.Split(s, "\n") {
			if !strings.HasPrefix(l, "modified: ") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	if strip(readFile(t, node)) != strip(before) {
		t.Fatalf("re-setting the same values changed the node:\n%s\nwas:\n%s", readFile(t, node), before)
	}
	assertBundleHealthy(t, dir)
}

// node edit --source replaces the sources list and keeps every other key.
func TestNodeEdit_SourceReplacesList(t *testing.T) {
	dir, node := editFixture(t)
	if out, err := runOKF(t, "node", "edit", "oak", "--set", "sources=https://old.example", "--bundle", dir); err != nil {
		t.Fatalf("seed: %v\n%s", err, out)
	}
	if out, err := runOKF(t, "node", "edit", "oak", "--source", "resource=https://new.example,id=n1", "--bundle", dir); err != nil {
		t.Fatalf("--source: %v\n%s", err, out)
	}
	got := readFile(t, node)
	if strings.Contains(got, "old.example") || !strings.Contains(got, "sources:\n  - resource: \"https://new.example\"\n    id: n1\n") {
		t.Fatalf("sources not replaced:\n%s", got)
	}
	if !strings.Contains(got, "x-acme-owner: cellar   # team\n") {
		t.Fatalf("unrelated key re-serialized:\n%s", got)
	}
	assertBundleHealthy(t, dir)
}

// Refusals exit 1 and leave the bundle as it was: node new writes no file.
func TestNodeNew_SourceRefusalsWriteNothing(t *testing.T) {
	for name, args := range map[string][]string{
		"no resource":          {"--source", "id=1,title=t"},
		"not key=value":        {"--source", "https://example.com"},
		"key twice":            {"--source", "resource=https://a,id=1,id=2"},
		"both source forms":    {"--source", "resource=https://a", "--set", "sources=https://b"},
		"usage_window mapping": {"--source", "resource=https://a,usage_window=x"},
		"created via --set":    {"--set", "created=2020-01-01"},
		"scalar given twice":   {"--set", "description=a", "--set", "description=b"},
		"unterminated quote":   {"--source", `resource=https://a,title="open`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := initBundle(t)
			log := readFile(t, filepath.Join(dir, "log.md"))
			if out, err := runOKF(t, append([]string{"node", "new", "oak", "--type", "Concept", "--bundle", dir}, args...)...); err == nil {
				t.Fatalf("expected refusal:\n%s", out)
			}
			mustNotExist(t, filepath.Join(dir, "oak.md"), "a refused node new writes nothing")
			if readFile(t, filepath.Join(dir, "log.md")) != log {
				t.Fatal("log.md changed")
			}
		})
	}
}

// --set type is refused on node new (--type names the type), so it can't
// empty the type into a non-concept (§3.2), and nothing is written.
func TestNodeNew_SetEmptyTypeWritesNothing(t *testing.T) {
	dir := initBundle(t)
	if out, err := runOKF(t, "node", "new", "oak", "--type", "Concept", "--set", "type=", "--bundle", dir); err == nil {
		t.Fatalf("expected refusal:\n%s", out)
	}
	mustNotExist(t, filepath.Join(dir, "oak.md"), "a node with no type is never written")
}

// Negative control: node new with neither flag writes the same skeleton as
// before, and --set of an open key works (§4.1 open type, unknown keys).
func TestNodeNew_SetUnknownKeyAndStatus(t *testing.T) {
	dir := initBundle(t)
	if out, err := runOKF(t, "node", "new", "oak", "--type", "Wood", "--set", "status=draft", "--set", "x-acme-shelf=b2", "--set", "tags=a,b", "--bundle", dir); err != nil {
		t.Fatalf("node new --set: %v\n%s", err, out)
	}
	fm, _ := parsedNode(t, filepath.Join(dir, "oak.md"))
	if fm["status"] != "draft" || fm["x-acme-shelf"] != "b2" || !reflect.DeepEqual(fm["tags"], []any{"a", "b"}) {
		t.Fatalf("frontmatter = %#v", fm)
	}
	assertBundleHealthy(t, dir)
}

func TestParseSource(t *testing.T) {
	cases := []struct {
		in   string
		want okf.SourceEntry
	}{
		{"resource=https://a.example/x?q=1,id=1", okf.SourceEntry{{Key: "resource", Value: "https://a.example/x?q=1"}, {Key: "id", Value: "1"}}},
		// A comma not followed by key= stays in the value.
		{"id=2,title=Oak, a guide,resource=https://a", okf.SourceEntry{{Key: "id", Value: "2"}, {Key: "title", Value: "Oak, a guide"}, {Key: "resource", Value: "https://a"}}},
		// A double-quoted value may hold ",word=".
		{`resource=https://a,title="Pick a, b=c",id=3`, okf.SourceEntry{{Key: "resource", Value: "https://a"}, {Key: "title", Value: "Pick a, b=c"}, {Key: "id", Value: "3"}}},
		{`resource=https://a,title="say ""hi"""`, okf.SourceEntry{{Key: "resource", Value: "https://a"}, {Key: "title", Value: `say "hi"`}}},
		{"resource=https://a, id=4", okf.SourceEntry{{Key: "resource", Value: "https://a"}, {Key: "id", Value: "4"}}},
	}
	for _, c := range cases {
		got, err := parseSource(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s:\n got %#v\nwant %#v", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", "https://a", "=x", `title="open`, `title="a"b`} {
		if _, err := parseSource(bad); err == nil {
			t.Fatalf("%q should be refused", bad)
		}
	}
}
