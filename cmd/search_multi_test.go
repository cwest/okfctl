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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
)

// writeBundleAt lays down files under parent/name and returns the bundle dir.
func writeBundleAt(t *testing.T, parent, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// twoBundles makes a "cellar" bundle that declares a title (OKF v0.3 §8.1)
// and an "orchard" bundle that declares none, each with one tannin hit.
func twoBundles(t *testing.T) (cellar, orchard string) {
	t.Helper()
	root := t.TempDir()
	cellar = writeBundleAt(t, root, "cellar", map[string]string{
		"index.md":       "---\nokf_version: \"0.3\"\ntitle: Wine cellar\n---\n\n# Wine cellar\n",
		"wine/tannin.md": "---\ntype: Concept\ntitle: Tannin\n---\n\n# Tannin\n\nDrying grip.\n",
		"wine/oak.md":    "---\ntype: Concept\ntitle: Oak\n---\n\n# Oak\n\nAdds tannin.\n",
	})
	orchard = writeBundleAt(t, root, "orchard", map[string]string{
		"fruit/apple.md": "---\ntype: Concept\ntitle: Apple\n---\n\n# Apple\n\nSome apples carry tannin.\n",
	})
	return cellar, orchard
}

// searchData decodes a search envelope's data.
func searchData(t *testing.T, raw []byte) []searchResultData {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	var out []searchResultData
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("data is not search results: %v\n%s", err, raw)
	}
	return out
}

// warnedEnvelope is decodedEnvelope plus the warnings member search emits.
type warnedEnvelope struct {
	Okfctl   envelope.Meta      `json:"okfctl"`
	Status   string             `json:"status"`
	Data     json.RawMessage    `json:"data"`
	Error    *envelope.Error    `json:"error"`
	Warnings []envelope.Warning `json:"warnings"`
}

func decodeWarned(t *testing.T, out string) warnedEnvelope {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	var env warnedEnvelope
	if err := dec.Decode(&env); err != nil {
		t.Fatalf("stdout is not one envelope: %v\n%s", err, out)
	}
	return env
}

// Negative control: one bundle in text mode prints exactly what v0.16.0
// printed. The goldens were captured from the v0.16.0 binary (main @ 5a203bb).
func TestSearchMulti_SingleBundleTextByteIdenticalToV0160(t *testing.T) {
	for golden, args := range map[string][]string{
		"search-text":      {"search", "tannin", goodBundle},
		"search-mykb-text": {"search", "acidity", mykb},
	} {
		t.Run(golden, func(t *testing.T) {
			out, stderr, err := runMachine(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			if want := readGolden(t, golden); out != want {
				t.Errorf("text output moved from v0.16.0:\n got %q\nwant %q", out, want)
			}
			if stderr != "" {
				t.Errorf("stderr gained output: %q", stderr)
			}
		})
	}
}

// Positive control: --format json gives every result a bundle, with one
// bundle too, so a caller reads the same shape either way. The bundle is the
// directory name when the root index.md declares no title (§8.1).
func TestSearchMulti_SingleBundleEnvelopeCarriesBundle(t *testing.T) {
	out, _, err := runMachine(t, "search", "tannin", goodBundle, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	rs := searchData(t, decodeEnvelope(t, out).Data)
	if len(rs) == 0 {
		t.Fatal("no results")
	}
	for _, r := range rs {
		if r.Bundle != "good-bundle" {
			t.Errorf("%s: bundle = %q, want good-bundle", r.Path, r.Bundle)
		}
	}
}

// Positive control: results from two bundles merge, each attributed, ordered
// by bundle name and then by path within a bundle (§8.1 title or dir name).
func TestSearchMulti_MergesAndAttributes(t *testing.T) {
	cellar, orchard := twoBundles(t)
	out, _, err := runMachine(t, "search", "tannin", cellar, orchard, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	env := decodeWarned(t, out)
	if env.Status != envelope.StatusOK || len(env.Warnings) != 0 {
		t.Fatalf("status %q warnings %+v", env.Status, env.Warnings)
	}
	var got []string
	for _, r := range searchData(t, env.Data) {
		got = append(got, r.Bundle+"|"+r.Path)
	}
	want := []string{"Wine cellar|wine/oak.md", "Wine cellar|wine/tannin.md", "orchard|fruit/apple.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("results = %v, want %v", got, want)
	}
}

// Shuffled argument order gives byte-identical output, in text and JSON.
func TestSearchMulti_ArgumentOrderDoesNotMatter(t *testing.T) {
	cellar, orchard := twoBundles(t)
	third := writeBundleAt(t, t.TempDir(), "attic", map[string]string{
		"a.md": "---\ntype: Concept\ntitle: Tannin stain\n---\n\n# Stain\n",
	})
	orders := [][]string{
		{cellar, orchard, third},
		{third, orchard, cellar},
		{orchard, third, cellar},
	}
	for _, format := range []string{"text", "json"} {
		var first string
		for i, dirs := range orders {
			args := append([]string{"search", "tannin"}, dirs...)
			out, _, err := runMachine(t, append(args, "--format", format)...)
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				first = out
				continue
			}
			if out != first {
				t.Errorf("--format %s: order %d differs:\n got %s\nwant %s", format, i, out, first)
			}
		}
	}
}

// Text mode with 2+ bundles prefixes each hit with its bundle, in a column
// as wide as the widest name, then the v0.16.0 line unchanged.
func TestSearchMulti_TextPrefixesBundle(t *testing.T) {
	cellar, orchard := twoBundles(t)
	out, _, err := runMachine(t, "search", "tannin", orchard, cellar)
	if err != nil {
		t.Fatal(err)
	}
	want := "Wine cellar  wine/oak.md                              Concept      [body]\n" +
		"Wine cellar  wine/tannin.md                           Concept      [body,title]\n" +
		"orchard      fruit/apple.md                           Concept      [body]\n"
	if out != want {
		t.Errorf("text:\n got %q\nwant %q", out, want)
	}
}

// Two bundles with the same name get the shortest trailing part of their
// path that tells them apart, whatever order they were given in.
func TestSearchMulti_NameCollisionDisambiguated(t *testing.T) {
	root := t.TempDir()
	hit := map[string]string{"n.md": "---\ntype: Concept\ntitle: Tannin\n---\n"}
	a := writeBundleAt(t, filepath.Join(root, "team-a"), "kb", hit)
	b := writeBundleAt(t, filepath.Join(root, "team-b"), "kb", hit)
	titled := map[string]string{
		"index.md": "---\ntitle: Notes\n---\n",
		"n.md":     "---\ntype: Concept\ntitle: Tannin\n---\n",
	}
	c := writeBundleAt(t, root, "one", titled)
	d := writeBundleAt(t, root, "two", titled)
	for _, dirs := range [][]string{{a, b, c, d}, {d, c, b, a}} {
		out, _, err := runMachine(t, append(append([]string{"search", "tannin"}, dirs...), "--format", "json")...)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range searchData(t, decodeWarned(t, out).Data) {
			got = append(got, r.Bundle)
		}
		want := []string{"Notes (one)", "Notes (two)", "kb (team-a/kb)", "kb (team-b/kb)"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("bundles = %v, want %v", got, want)
		}
	}
}

// The same directory given twice is searched once.
func TestSearchMulti_DuplicateDirectorySearchedOnce(t *testing.T) {
	cellar, orchard := twoBundles(t)
	out, _, err := runMachine(t, "search", "tannin", cellar, orchard, cellar+string(filepath.Separator), "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(searchData(t, decodeWarned(t, out).Data)); n != 3 {
		t.Errorf("got %d results, want 3 (cellar searched once)", n)
	}
}

// One bad input doesn't sink the query: the good bundle's results print, the
// bad one is a warning (stderr in text, warnings in the envelope), exit 0.
func TestSearchMulti_OneBadInputWarnsAndContinues(t *testing.T) {
	cellar, _ := twoBundles(t)
	missing := filepath.Join(t.TempDir(), "missing")

	out, stderr, err := runMachine(t, "search", "tannin", missing, cellar)
	if err != nil {
		t.Fatalf("one good bundle should exit 0: %v", err)
	}
	if !strings.Contains(out, "wine/tannin.md") {
		t.Errorf("good bundle's results missing:\n%s", out)
	}
	if !strings.Contains(stderr, "warning: skipped "+missing+":") {
		t.Errorf("stderr lacks the warning:\n%s", stderr)
	}

	out, stderr, err = runMachine(t, "search", "tannin", missing, cellar, "--format", "json")
	if err != nil {
		t.Fatalf("--format json: %v", err)
	}
	if stderr != "" {
		t.Errorf("--format json wrote to stderr: %q", stderr)
	}
	env := decodeWarned(t, out)
	if env.Status != envelope.StatusOK {
		t.Fatalf("status = %q", env.Status)
	}
	if len(env.Warnings) != 1 || env.Warnings[0].Code != envelope.CodeBundleNotFound || env.Warnings[0].Path != missing {
		t.Errorf("warnings = %+v, want one bundle_not_found for %s", env.Warnings, missing)
	}
	if len(searchData(t, env.Data)) != 2 {
		t.Errorf("want the 2 cellar results")
	}
	if errs := parseGenerated(t, "search").ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
		t.Errorf("warned envelope fails the search schema:\n%s", strings.Join(errs, "\n"))
	}
}

// A file, or a directory holding no Markdown at all, is not a bundle (OKF
// v0.3 §3: a bundle is a directory tree of Markdown files).
func TestSearchMulti_Section3_NonBundleInputsWarn(t *testing.T) {
	cellar, _ := twoBundles(t)
	scratch := t.TempDir()
	file := filepath.Join(scratch, "notes.txt")
	if err := os.WriteFile(file, []byte("tannin"), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := writeBundleAt(t, scratch, "assets", map[string]string{"logo.png": "x"})
	out, _, err := runMachine(t, "search", "tannin", cellar, file, empty, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	env := decodeWarned(t, out)
	var codes []string
	for _, w := range env.Warnings {
		codes = append(codes, string(w.Code)+" "+w.Path)
	}
	want := []string{"not_a_bundle " + empty, "not_a_bundle " + file}
	if !reflect.DeepEqual(codes, want) {
		t.Errorf("warnings = %v, want %v", codes, want)
	}
}

// Every input failing exits non-zero: prose on stderr in text, an error
// envelope on stdout under --format json.
func TestSearchMulti_AllInputsFailExitsNonZero(t *testing.T) {
	scratch := t.TempDir()
	m1, m2 := filepath.Join(scratch, "m1"), filepath.Join(scratch, "m2")
	if _, _, err := runMachine(t, "search", "tannin", m1, m2); err == nil {
		t.Fatal("all inputs failing should exit non-zero")
	}
	out, _, err := runMachine(t, "search", "tannin", m2, m1, "--format", "json")
	if err == nil {
		t.Fatal("--format json: all inputs failing should exit non-zero")
	}
	env := decodeEnvelope(t, out)
	if env.Status != envelope.StatusError || env.Error.Code != envelope.CodeBundleNotFound {
		t.Fatalf("envelope = %+v", env)
	}
	if !strings.Contains(env.Error.Message, m1) || !strings.Contains(env.Error.Message, m2) {
		t.Errorf("message should name every failed input: %q", env.Error.Message)
	}
	if errs := parseGenerated(t, "search").ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
		t.Errorf("error envelope fails the search schema:\n%s", strings.Join(errs, "\n"))
	}
}

// Usage errors: --neighbors walks one bundle's link graph, and the legacy
// --json payload has no place for a bundle, so both refuse 2+ bundles.
func TestSearchMulti_UsageErrors(t *testing.T) {
	cellar, orchard := twoBundles(t)
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"json":      {[]string{"search", "tannin", cellar, orchard, "--json"}, "--format json"},
		"neighbors": {[]string{"search", "--neighbors", "wine/tannin.md", cellar, orchard}, "one bundle"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := runMachine(t, tc.args...)
			if err == nil {
				t.Fatal("want a usage error")
			}
			if code, _ := envelope.CodeOf(err); code != envelope.CodeUsage {
				t.Errorf("code = %s, want usage", code)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q should mention %q", err, tc.want)
			}
		})
	}
}

// Negative control: --json with one bundle still works (its bytes are pinned
// by TestOutput_LegacyJSONByteIdenticalToMain) and never carries bundle.
func TestSearchMulti_LegacyJSONHasNoBundle(t *testing.T) {
	out, _, err := runMachine(t, "search", "tannin", goodBundle, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `"bundle"`) {
		t.Errorf("--json gained a bundle member:\n%s", out)
	}
	var rs []okf.SearchResult
	if err := json.Unmarshal([]byte(out), &rs); err != nil || len(rs) == 0 {
		t.Fatalf("--json: %v\n%s", err, out)
	}
}

func TestBundleLabels_PureRule(t *testing.T) {
	got := bundleLabels([]labelInput{
		{name: "kb", abs: "/x/team-b/kb"},
		{name: "kb", abs: "/x/team-a/kb"},
		{name: "Solo", abs: "/y/solo"},
		{name: "kb", abs: "/z/kb"},
	})
	want := []string{"kb (team-b/kb)", "kb (team-a/kb)", "Solo", "kb (z/kb)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}
