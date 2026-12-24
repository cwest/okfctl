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
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// showFixture is a bundle with a nested node, a node whose path has spaces,
// and, outside the bundle root, a directory of secrets that no read may
// reach. It returns the bundle root and the outside directory.
func showFixture(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "bundle")
	outside = filepath.Join(base, "outside")
	for p, body := range map[string]string{
		filepath.Join(root, "index.md"):                       "# Index\n",
		filepath.Join(root, "wine", "oak.md"):                 "---\ntype: Reference\ntitle: Oak\nstale_after: 2027-02-28\ngenerated:\n  at: 2026-12-17T23:18:19-05:00\ntags: [wood, barrel]\nx-acme-owner: cellar\n---\n\n# Oak\n\nOak barrels add tannin.\n",
		filepath.Join(root, "my notes", "first draft.md"):     "---\ntype: Note\n---\nA draft with spaces in its path.\n",
		filepath.Join(outside, "secret.md"):                   "---\ntype: Secret\n---\n" + outsideSecret + "\n",
		filepath.Join(outside, "sub", "more.md"):              "---\ntype: Secret\n---\n" + outsideSecret + "\n",
		filepath.Join(filepath.Dir(root), "x.md"):             "---\ntype: Secret\n---\n" + outsideSecret + "\n",
		filepath.Join(filepath.Dir(root), "bundle-peer.md"):   "---\ntype: Secret\n---\n" + outsideSecret + "\n",
		filepath.Join(root, "wine", "README.md"):              "No frontmatter: not a concept.\n",
		filepath.Join(root, "wine", "acidity.md"):             "---\ntype: Reference\ntitle: Acidity\n---\nSee [oak](oak.md).\n",
		filepath.Join(root, "deep", "a", "b", "c", "leaf.md"): "---\ntype: Leaf\n---\nDeep.\n",
	} {
		mustWrite(t, p, body)
	}
	return root, outside
}

// The text report is unchanged by --format json existing: path, type, a
// blank line, then the body.
func TestNodeShow_TextUnchanged(t *testing.T) {
	root, _ := showFixture(t)
	out, err := runOKF(t, "node", "show", "wine/oak", "--bundle", root)
	if err != nil {
		t.Fatalf("node show: %v\n%s", err, out)
	}
	want := "path: wine/oak.md\ntype: Reference\n\n# Oak\n\nOak barrels add tannin.\n\n"
	if out != want {
		t.Fatalf("text output moved:\n got %q\nwant %q", out, want)
	}
}

// --format json prints the okfctl.dev/v1 envelope: the node's path, type,
// frontmatter, and body, and the document validates closed against the
// committed node show schema.
func TestNodeShow_FormatJSONEnvelope(t *testing.T) {
	root, _ := showFixture(t)
	out, _, err := runMachine(t, "node", "show", "wine/oak", "--bundle", root, "--format", "json")
	if err != nil {
		t.Fatalf("node show --format json: %v\n%s", err, out)
	}
	if errs := parseGenerated(t, "node show").ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
		t.Fatalf("output fails the node show schema:\n%s\n%s", strings.Join(errs, "\n"), out)
	}
	doc := decodeAny(t, out).(map[string]any)
	if doc["status"] != "ok" || doc["okfctl"].(map[string]any)["command"] != "node show" {
		t.Fatalf("envelope = %v", doc)
	}
	data := doc["data"].(map[string]any)
	if data["path"] != "wine/oak.md" || data["type"] != "Reference" {
		t.Errorf("path/type = %v/%v", data["path"], data["type"])
	}
	if data["body"] != "# Oak\n\nOak barrels add tannin.\n" {
		t.Errorf("body = %q", data["body"])
	}
	want := map[string]any{
		"type":         "Reference",
		"title":        "Oak",
		"stale_after":  "2027-02-28",
		"generated":    map[string]any{"at": "2026-12-17T23:18:19-05:00"},
		"tags":         []any{"wood", "barrel"},
		"x-acme-owner": "cellar",
	}
	if !reflect.DeepEqual(data["frontmatter"], want) {
		t.Errorf("frontmatter = %v\nwant %v", data["frontmatter"], want)
	}
}

// Negative control: a nested path, a path with spaces, a deep path, the .md
// suffix given or not, and an in-root symlink all read normally.
func TestNodeShow_InBundlePathsRead(t *testing.T) {
	root, _ := showFixture(t)
	mustSymlink(t, filepath.Join("wine", "oak.md"), filepath.Join(root, "alias.md"))
	for arg, want := range map[string]string{
		"wine/oak":                "wine/oak.md",
		"wine/oak.md":             "wine/oak.md",
		"./wine/oak.md":           "wine/oak.md",
		"wine/../wine/oak.md":     "wine/oak.md",
		"my notes/first draft.md": "my notes/first draft.md",
		"my notes/first draft":    "my notes/first draft.md",
		"deep/a/b/c/leaf":         "deep/a/b/c/leaf.md",
		"alias":                   "alias.md",
	} {
		t.Run(arg, func(t *testing.T) {
			out, _, err := runMachine(t, "node", "show", "--bundle", root, "--format", "json", "--", arg)
			if err != nil {
				t.Fatalf("node show %q: %v\n%s", arg, err, out)
			}
			data := decodeAny(t, out).(map[string]any)["data"].(map[string]any)
			if data["path"] != want {
				t.Fatalf("path = %v, want %s", data["path"], want)
			}
		})
	}
}

// Positive control (OKF v0.3 section 3.2 rule 5, section 11.2): a path that
// resolves outside the bundle root is refused with path_outside_bundle, in
// the envelope and in text, and nothing outside the root is read.
func TestNodeShow_Section11_2_RefusesPathsOutsideTheBundle(t *testing.T) {
	root, outside := showFixture(t)
	mustSymlink(t, filepath.Join(outside, "secret.md"), filepath.Join(root, "linked.md"))
	mustSymlink(t, filepath.Join(outside, "sub"), filepath.Join(root, "ext"))
	for _, arg := range []string{
		"../x.md",
		"../x",
		"..",
		"wine/../../x.md",
		"../bundle-peer.md",
		"/etc/passwd",
		filepath.Join(filepath.Dir(root), "x.md"),
		"linked.md",
		"linked",
		"ext/more.md",
	} {
		t.Run(arg, func(t *testing.T) {
			out, stderr, err := runMachine(t, "node", "show", "--bundle", root, "--format", "json", "--", arg)
			if err == nil {
				t.Fatalf("node show %q succeeded:\n%s", arg, out)
			}
			if strings.Contains(out+stderr, outsideSecret) {
				t.Fatalf("content from outside the bundle surfaced:\n%s%s", out, stderr)
			}
			doc := decodeAny(t, out).(map[string]any)
			e := doc["error"].(map[string]any)
			if e["code"] != "path_outside_bundle" {
				t.Fatalf("code = %v, want path_outside_bundle: %v", e["code"], doc)
			}
			if errs := parseGenerated(t, "node show").ValidateClosed(doc); len(errs) != 0 {
				t.Fatalf("error envelope fails its schema: %v", errs)
			}
			text, terr := runOKF(t, "node", "show", "--bundle", root, "--", arg)
			if terr == nil || !strings.Contains(terr.Error(), "outside the bundle root") {
				t.Fatalf("text mode: err = %v, out = %s", terr, text)
			}
		})
	}
}

// A path that is in the bundle but not a concept node is node_not_found, as
// before: the reserved files, a non-concept, a missing file, and an
// argument that looks like a flag.
func TestNodeShow_NotAConceptIsNodeNotFound(t *testing.T) {
	root, _ := showFixture(t)
	for _, arg := range []string{"index", "log.md", "wine/README", "wine/nope", "--format"} {
		t.Run(arg, func(t *testing.T) {
			out, _, err := runMachine(t, "node", "show", "--bundle", root, "--format", "json", "--", arg)
			if err == nil {
				t.Fatalf("node show %q succeeded:\n%s", arg, out)
			}
			e := decodeAny(t, out).(map[string]any)["error"].(map[string]any)
			if e["code"] != "node_not_found" {
				t.Fatalf("code = %v, want node_not_found", e["code"])
			}
		})
	}
}

// An argument that cleans to the bundle root names no node. The not-found
// message keys on the argument as written, the way show always has, rather
// than on the cleaned "." (which made "" read "..md").
func TestNodeShow_RootArgumentNotFoundMessage(t *testing.T) {
	root, _ := showFixture(t)
	for arg, want := range map[string]string{
		"":   "node not found: .md",
		"./": "node not found: ./.md",
		".":  "node not found: ..md",
	} {
		t.Run(arg, func(t *testing.T) {
			out, _, err := runMachine(t, "node", "show", "--bundle", root, "--format", "json", "--", arg)
			if err == nil {
				t.Fatalf("node show %q succeeded:\n%s", arg, out)
			}
			e := decodeAny(t, out).(map[string]any)["error"].(map[string]any)
			if e["code"] != "node_not_found" || e["message"] != want {
				t.Fatalf("got code %v message %q, want node_not_found %q", e["code"], e["message"], want)
			}
		})
	}
}

// Like every command that loads a bundle, show notes on stderr the
// directories it skipped and the symlinks out of the root it did not read.
// stdout is unchanged by the notes.
func TestNodeShow_LoadNotesOnStderr(t *testing.T) {
	root, outside := showFixture(t)
	mustWrite(t, filepath.Join(root, "node_modules", "pkg.md"), "---\ntype: Vendored\n---\nv\n")
	mustSymlink(t, filepath.Join(outside, "secret.md"), filepath.Join(root, "linked.md"))
	stdout, stderr, err := runOKFSplit(t, "node", "show", "wine/oak", "--bundle", root)
	if err != nil {
		t.Fatalf("node show: %v\n%s", err, stderr)
	}
	if want := "path: wine/oak.md\ntype: Reference\n\n# Oak\n\nOak barrels add tannin.\n\n"; stdout != want {
		t.Fatalf("stdout moved:\n got %q\nwant %q", stdout, want)
	}
	for _, note := range []string{
		"note: skipped 1 vendored/derived directory (node_modules)",
		"note: did not read 1 symlink that resolves outside the bundle root (linked.md)",
	} {
		if !strings.Contains(stderr, note) {
			t.Errorf("stderr lacks %q:\n%s", note, stderr)
		}
	}
}

// A missing bundle is bundle_not_found, and an unknown --format is
// unknown_format, before anything is read.
func TestNodeShow_ErrorCodes(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")
	out, _, _ := runMachine(t, "node", "show", "x", "--bundle", missing, "--format", "json")
	if c := decodeAny(t, out).(map[string]any)["error"].(map[string]any)["code"]; c != "bundle_not_found" {
		t.Errorf("missing bundle: code %v", c)
	}
	out, _, _ = runMachine(t, "node", "show", "x", "--bundle", goodBundle, "--format", "yaml")
	if c := decodeAny(t, out).(map[string]any)["error"].(map[string]any)["code"]; c != "unknown_format" {
		t.Errorf("unknown format: code %v", c)
	}
}

// --no-ignore reaches a node under a directory the default skip list prunes.
func TestNodeShow_NoIgnore(t *testing.T) {
	root, _ := showFixture(t)
	mustWrite(t, filepath.Join(root, "node_modules", "pkg.md"), "---\ntype: Vendored\n---\nv\n")
	if _, _, err := runMachine(t, "node", "show", "node_modules/pkg", "--bundle", root, "--format", "json"); err == nil {
		t.Fatal("a pruned directory's node was read without --no-ignore")
	}
	out, _, err := runMachine(t, "node", "show", "node_modules/pkg", "--bundle", root, "--format", "json", "--no-ignore")
	if err != nil {
		t.Fatalf("--no-ignore: %v\n%s", err, out)
	}
}

// show never writes: every success and refusal leaves the tree unchanged.
func TestNodeShow_NeverWrites(t *testing.T) {
	root, outside := showFixture(t)
	mustSymlink(t, filepath.Join(outside, "secret.md"), filepath.Join(root, "linked.md"))
	before := treeHash(t, filepath.Dir(root))
	for _, arg := range []string{"wine/oak", "../x.md", "/etc/passwd", "linked.md", "index"} {
		_, _, _ = runMachine(t, "node", "show", "--bundle", root, "--format", "json", "--", arg)
		_, _ = runOKF(t, "node", "show", "--bundle", root, "--", arg)
	}
	if treeHash(t, filepath.Dir(root)) != before {
		t.Fatal("node show changed the tree")
	}
}

// Frontmatter is printed as JSON every reader can decode: a YAML timestamp
// stays the string it was written as (a date stays a date), a key that YAML
// read as a number becomes its text, and the floats JSON has no spelling for
// keep their YAML spelling.
func TestNodeShowFrontmatterJSON(t *testing.T) {
	est := time.FixedZone("", -5*3600)
	in := map[string]any{
		"date":    time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC),
		"instant": time.Date(2026, 12, 17, 23, 18, 19, 0, est),
		"utc":     time.Date(2026, 12, 17, 23, 18, 19, 500, time.UTC),
		"nan":     math.NaN(),
		"inf":     math.Inf(1),
		"ninf":    math.Inf(-1),
		"nested":  map[string]any{"list": []any{map[any]any{2: "two", true: "yes"}}},
		"plain":   []any{1, 2.5, "s", nil, false},
	}
	want := map[string]any{
		"date":    "2027-02-28",
		"instant": "2026-12-17T23:18:19-05:00",
		"utc":     "2026-12-17T23:18:19.0000005Z",
		"nan":     ".nan",
		"inf":     ".inf",
		"ninf":    "-.inf",
		"nested":  map[string]any{"list": []any{map[string]any{"2": "two", "true": "yes"}}},
		"plain":   []any{1, 2.5, "s", nil, false},
	}
	if got := frontmatterJSON(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("frontmatterJSON =\n%#v\nwant\n%#v", got, want)
	}
	if got := frontmatterJSON(nil); !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("nil frontmatter = %#v, want an empty object", got)
	}
}

// A real-corpus run: set OKFCTL_SCHEMA_CORPUS to a bundle and every concept
// node's --format json output validates closed against the schema.
func TestNodeShow_RealCorpusEveryNodeValidates(t *testing.T) {
	dir := os.Getenv("OKFCTL_SCHEMA_CORPUS")
	if dir == "" {
		t.Skip("set OKFCTL_SCHEMA_CORPUS to a bundle directory")
	}
	g, _, err := runMachine(t, "graph", "export", "--format", "json", dir)
	if err != nil {
		t.Fatal(err)
	}
	s := parseGenerated(t, "node show")
	nodes := decodeAny(t, g).(map[string]any)["nodes"].([]any)
	for _, n := range nodes {
		p := n.(map[string]any)["path"].(string)
		out, _, err := runMachine(t, "node", "show", "--bundle", dir, "--format", "json", "--", p)
		if err != nil {
			t.Fatalf("%s: %v\n%s", p, err, out)
		}
		if errs := s.ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
			t.Fatalf("%s fails the schema: %v", p, errs)
		}
	}
	t.Logf("%d nodes validated", len(nodes))
}
