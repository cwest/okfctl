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
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

// treeDigest maps every file under root to its content hash, so a test can
// prove a tree was left exactly as it was.
func treeDigest(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			out[rel+"/"] = "dir"
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestGraphSite_WritesServePageAndGraph(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	out := filepath.Join(t.TempDir(), "_site")
	msg, err := runOKF(t, "graph", "site", dir, "--out", out)
	if err != nil {
		t.Fatalf("graph site: %v\n%s", err, msg)
	}
	if got, want := strings.Join(listDir(t, out), ","), ".okfctl-site,api-graph.json,graph.json,index.html"; got != want {
		t.Fatalf("graph site wrote %s, want %s", got, want)
	}

	// api-graph.json is the compact payload serve sends at /api/graph, and
	// it is the data index.html carries inline.
	b0, _ := okf.Load(dir)
	rec0 := httptest.NewRecorder()
	newServeHandler(b0).ServeHTTP(rec0, httptest.NewRequest(http.MethodGet, "/api/graph", nil))
	compact, _ := os.ReadFile(filepath.Join(out, "api-graph.json"))
	if string(compact) != rec0.Body.String() {
		t.Errorf("site api-graph.json differs from serve /api/graph")
	}
	if idx, _ := os.ReadFile(filepath.Join(out, "index.html")); !strings.Contains(string(idx), ">"+string(compact)+"</script>") {
		t.Errorf("site index.html does not inline the api-graph.json bytes")
	}

	// graph.json is byte-identical to graph export --format json and to
	// serve's /graph.json.
	gj, err := runOKF(t, "graph", "export", "--format", "json", dir)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := okf.Load(dir)
	rec := httptest.NewRecorder()
	newServeHandler(b).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/graph.json", nil))
	site, _ := os.ReadFile(filepath.Join(out, "graph.json"))
	if string(site) != gj || string(site) != rec.Body.String() {
		t.Errorf("site graph.json differs from graph export / serve /graph.json")
	}

	// index.html is the html export: the serve page with the graph inlined,
	// so it opens from file:// or any subpath of a static host.
	hx, err := runOKF(t, "graph", "export", "--format", "html", dir)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if string(page) != hx {
		t.Errorf("site index.html differs from graph export --format html")
	}
	if strings.Contains(string(page), "/graph.json") {
		t.Errorf("site index.html must not fetch /graph.json by absolute path")
	}
	if !strings.Contains(msg, out) {
		t.Errorf("graph site should name where it wrote, got %q", msg)
	}
}

func TestGraphSite_Deterministic(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	a := filepath.Join(t.TempDir(), "a")
	bdir := filepath.Join(t.TempDir(), "b")
	if _, err := runOKF(t, "graph", "site", dir, "--out", a); err != nil {
		t.Fatal(err)
	}
	if _, err := runOKF(t, "graph", "site", dir, "--out", bdir); err != nil {
		t.Fatal(err)
	}
	da, db := treeDigest(t, a), treeDigest(t, bdir)
	if len(da) != len(db) {
		t.Fatalf("trees differ: %v vs %v", da, db)
	}
	for k, v := range da {
		if db[k] != v {
			t.Errorf("%s differs between two exports of an unchanged bundle", k)
		}
	}
}

func TestGraphSite_RefusesNonEmptyUnmarkedOut(t *testing.T) {
	dir := writeGraphFixture(t)
	out := t.TempDir()
	keep := filepath.Join(out, "keep.txt")
	if err := os.WriteFile(keep, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, out)
	msg, err := runOKF(t, "graph", "site", dir, "--out", out)
	if err == nil {
		t.Fatalf("graph site must refuse a non-empty directory it didn't write:\n%s", msg)
	}
	if !strings.Contains(err.Error(), "not empty") {
		t.Errorf("refusal should say the directory is not empty, got %q", err)
	}
	after := treeDigest(t, out)
	if len(after) != len(before) || after["keep.txt"] != before["keep.txt"] {
		t.Errorf("refused export still touched --out: %v", after)
	}
}

func TestGraphSite_RefusesAFileAsOut(t *testing.T) {
	dir := writeGraphFixture(t)
	out := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(out, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runOKF(t, "graph", "site", dir, "--out", out); err == nil {
		t.Fatal("graph site must refuse a --out that is a file")
	}
}

// A previous export (marked) is rewritten in place; files someone added
// beside it are left alone.
func TestGraphSite_RewritesAPreviousExport(t *testing.T) {
	dir := writeGraphFixture(t)
	out := filepath.Join(t.TempDir(), "_site")
	if _, err := runOKF(t, "graph", "site", dir, "--out", out); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(out, "CNAME")
	if err := os.WriteFile(extra, []byte("kb.example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Change the bundle, re-export over the marked directory.
	if err := os.WriteFile(filepath.Join(dir, "wine", "c.md"), []byte("---\ntype: Concept\ntitle: Gamma\n---\n\n# Gamma\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := runOKF(t, "graph", "site", dir, "--out", out); err != nil {
		t.Fatalf("re-export over a previous export: %v\n%s", err, msg)
	}
	g, _ := os.ReadFile(filepath.Join(out, "graph.json"))
	if !strings.Contains(string(g), "Gamma") {
		t.Errorf("re-export did not refresh graph.json")
	}
	if b, _ := os.ReadFile(extra); string(b) != "kb.example\n" {
		t.Errorf("re-export touched a file it didn't write")
	}
}

func TestGraphSite_NeverWritesInsideTheBundle(t *testing.T) {
	dir := writeGraphFixture(t)
	before := treeDigest(t, dir)
	for _, out := range []string{dir, filepath.Join(dir, "_site"), filepath.Join(dir, "wine", "deep", "site")} {
		msg, err := runOKF(t, "graph", "site", dir, "--out", out)
		if err == nil {
			t.Errorf("--out %s is inside the bundle; graph site must refuse:\n%s", out, msg)
		} else if !strings.Contains(err.Error(), "inside the bundle") {
			t.Errorf("refusal should say --out is inside the bundle, got %q", err)
		}
	}
	// A symlink outside the bundle that resolves into it is still inside.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err := runOKF(t, "graph", "site", dir, "--out", filepath.Join(link, "_site")); err == nil {
		t.Error("--out through a symlink into the bundle must be refused")
	}
	after := treeDigest(t, dir)
	if len(after) != len(before) {
		t.Fatalf("graph site changed the bundle tree:\n%v\nvs\n%v", after, before)
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("graph site changed %s in the bundle", k)
		}
	}
}

// A successful export leaves the bundle byte-identical too.
func TestGraphSite_LeavesBundleUntouched(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	before := treeDigest(t, dir)
	if _, err := runOKF(t, "graph", "site", dir, "--out", filepath.Join(t.TempDir(), "s")); err != nil {
		t.Fatal(err)
	}
	after := treeDigest(t, dir)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("graph site changed %s in the bundle", k)
		}
	}
	if len(after) != len(before) {
		t.Errorf("graph site added files to the bundle")
	}
}

func TestGraphSite_RequiresOut(t *testing.T) {
	dir := writeGraphFixture(t)
	if _, err := runOKF(t, "graph", "site", dir); err == nil {
		t.Fatal("graph site without --out must fail")
	}
}

func TestGraphSite_MissingBundleFails(t *testing.T) {
	out := filepath.Join(t.TempDir(), "s")
	if _, err := runOKF(t, "graph", "site", filepath.Join(t.TempDir(), "missing"), "--out", out); err == nil {
		t.Fatal("graph site of a missing bundle must fail")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a failed export must not create --out")
	}
}
