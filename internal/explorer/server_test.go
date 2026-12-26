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

package explorer

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

func newTestHandler(t *testing.T, b *okf.Bundle) http.Handler {
	t.Helper()
	g := okf.BuildGraph(b)
	gj, _ := json.MarshalIndent(g, "", "  ")
	h, err := NewHandler(b, g, Pages{Index: []byte("<!DOCTYPE html><title>okfctl graph</title>" + strings.Repeat("<p>page</p>\n", 100)), GraphJSON: append(gj, '\n')})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func do(t *testing.T, h http.Handler, target string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	body := rec.Body.Bytes()
	if rec.Header().Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		body, _ = io.ReadAll(zr)
	}
	if err := json.Unmarshal(body, v); err != nil {
		t.Fatalf("body is not JSON: %v\n%s", err, body)
	}
}

var routes = []string{"/", "/graph.json", "/api/graph", "/api/node?path=wine%2Fa.md", "/api/search?q=b"}

// Every route: gzip when asked (positive control) and identity without it
// (negative control); a strong ETag; 304 on a matching tag and 200 on a stale
// one; Vary and no-cache so a reload revalidates.
func TestHandler_EveryRouteCompressesAndRevalidates(t *testing.T) {
	h := newTestHandler(t, renderFixture(t))
	for _, rt := range routes {
		gz := do(t, h, rt, map[string]string{"Accept-Encoding": "gzip"})
		if gz.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", rt, gz.Code, gz.Body.String())
		}
		plain := do(t, h, rt, nil)
		if plain.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: gzip without Accept-Encoding", rt)
		}
		if gz.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: no gzip with Accept-Encoding: gzip", rt)
		}
		for _, rec := range []*httptest.ResponseRecorder{gz, plain} {
			if rec.Header().Get("Vary") != "Accept-Encoding" || rec.Header().Get("Cache-Control") != "no-cache" {
				t.Errorf("%s: Vary=%q Cache-Control=%q", rt, rec.Header().Get("Vary"), rec.Header().Get("Cache-Control"))
			}
		}
		etag := plain.Header().Get("ETag")
		if etag == "" {
			t.Fatalf("%s: no ETag", rt)
		}
		if rec := do(t, h, rt, map[string]string{"If-None-Match": etag}); rec.Code != http.StatusNotModified {
			t.Errorf("%s: matching ETag = %d, want 304", rt, rec.Code)
		}
		if rec := do(t, h, rt, map[string]string{"If-None-Match": `"stale"`}); rec.Code != http.StatusOK {
			t.Errorf("%s: stale ETag = %d, want 200", rt, rec.Code)
		}
	}
}

// /graph.json is the bytes handed in, untouched.
func TestHandler_GraphJSONPassesThrough(t *testing.T) {
	b := renderFixture(t)
	g := okf.BuildGraph(b)
	gj, _ := json.MarshalIndent(g, "", "  ")
	want := append(gj, '\n')
	h, err := NewHandler(b, g, Pages{Index: []byte("x"), GraphJSON: want})
	if err != nil {
		t.Fatal(err)
	}
	rec := do(t, h, "/graph.json", nil)
	if !bytes.Equal(rec.Body.Bytes(), want) || rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("graph.json changed: %q", rec.Header().Get("Content-Type"))
	}
}

func TestHandler_APIGraphExpandsToGraph(t *testing.T) {
	b := renderFixture(t)
	h := newTestHandler(t, b)
	var c CompactGraph
	decodeBody(t, do(t, h, "/api/graph", map[string]string{"Accept-Encoding": "gzip"}), &c)
	if got, want := c.Expand(), okf.BuildGraph(b); !reflect.DeepEqual(got, want) {
		t.Fatalf("/api/graph expands to\n%+v\nwant\n%+v", got, want)
	}
}

func TestHandler_Node(t *testing.T) {
	b := writeBundle(t, map[string]string{
		"index.md":    "# KB\n\n- [A](wine/a.md)\n",
		"wine/b.md":   node("B", "# B\n\nBack to [a](a.md).\n"),
		"grapes/n.md": node("N", "# N\n"),
		"wine/a.md": "---\ntype: Concept\ntitle: Alpha\ndescription: First.\ntags: [x, y]\nstatus: draft\n" +
			"generated:\n  by: human:casey\n  at: 2026-01-02\nresource: ../grapes/n.md\n" +
			"sources:\n  - resource: https://example.com/s\n    title: S\n  - resource: b.md\n---\n\n" +
			"# Alpha\n\nSee [b](b.md) and <script>alert(1)</script>.\n\n```sh\necho '<script>'\n```\n",
	})
	h := newTestHandler(t, b)
	var p NodePayload
	decodeBody(t, do(t, h, "/api/node?path=wine/a.md", nil), &p)
	if p.Title != "Alpha" || p.Type != "Concept" || p.Neighborhood != "wine" || p.Status != "draft" || p.Description != "First." {
		t.Errorf("facts: %+v", p)
	}
	if !reflect.DeepEqual(p.Tags, []string{"x", "y"}) {
		t.Errorf("tags %v", p.Tags)
	}
	if p.Generated == nil || p.Generated.By != "human:casey" || p.Generated.At != "2026-01-02" {
		t.Errorf("generated %+v", p.Generated)
	}
	wantSrc := []NodeSource{{Resource: "https://example.com/s", Title: "S"}, {Resource: "b.md", Node: "wine/b.md"}}
	if !reflect.DeepEqual(p.Sources, wantSrc) {
		t.Errorf("sources %+v", p.Sources)
	}
	// Outbound: the link edge to b and the §6.2 path-field edge to n.
	wantOut := []NodeLink{{Path: "grapes/n.md", Title: "N"}, {Path: "wine/b.md", Title: "B"}}
	if !reflect.DeepEqual(p.Outbound, wantOut) {
		t.Errorf("outbound %+v", p.Outbound)
	}
	if !reflect.DeepEqual(p.Inbound, []NodeLink{{Path: "wine/b.md", Title: "B"}}) {
		t.Errorf("inbound %+v", p.Inbound)
	}
	if strings.Contains(p.HTML, "<script") || !strings.Contains(p.HTML, "echo &#39;&lt;script&gt;&#39;") && !strings.Contains(p.HTML, "echo '&lt;script&gt;'") {
		t.Errorf("html not sanitized as expected:\n%s", p.HTML)
	}
	if !strings.Contains(p.HTML, `data-node="wine/b.md"`) {
		t.Errorf("in-body link not rewritten:\n%s", p.HTML)
	}

	// §5.4: an absent status reads as stable.
	var nb NodePayload
	decodeBody(t, do(t, h, "/api/node?path="+url.QueryEscape("grapes/n.md"), nil), &nb)
	if nb.Status != "stable" || nb.Generated != nil || len(nb.Sources) != 0 || nb.Sources == nil {
		t.Errorf("defaults: %+v", nb)
	}
}

// §12.1: a v0.1 node's legacy timestamp and body # Citations stand in for
// generated.at and sources.
func TestHandler_NodeLegacyFallbacks(t *testing.T) {
	b := writeBundle(t, map[string]string{
		"index.md": "# KB\n\n- [O](old.md)\n",
		"old.md":   "---\ntype: Concept\ntitle: Old\ntimestamp: 2024-05-06\n---\n\n# Old\n\nBody.\n\n# Citations\n\n- [1] https://example.com/c\n",
	})
	var p NodePayload
	decodeBody(t, do(t, newTestHandler(t, b), "/api/node?path=old.md", nil), &p)
	if p.Generated == nil || p.Generated.At != "2024-05-06" || p.Generated.By != "" {
		t.Errorf("legacy timestamp: %+v", p.Generated)
	}
	if len(p.Sources) != 1 || p.Sources[0].Resource != "https://example.com/c" || !p.Sources[0].Legacy {
		t.Errorf("legacy citations: %+v", p.Sources)
	}
}

func TestHandler_NodeRefusals(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	files := map[string]string{
		"index.md":  "# KB\n\n- [A](a.md)\n",
		"a.md":      node("A", "# A\n"),
		"notes.txt": "asset",
	}
	for rel, c := range files {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte(node("Secret", "# S\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "linked.md")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "ext")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	b, err := okf.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	h := newTestHandler(t, b)
	for target, code := range map[string]int{
		"/api/node?path=../" + filepath.Base(outside) + "/secret.md":             http.StatusForbidden,
		"/api/node?path=a/../../x.md":                                            http.StatusForbidden,
		"/api/node?path=" + url.QueryEscape(filepath.Join(outside, "secret.md")): http.StatusForbidden,
		"/api/node?path=/a.md":                                                   http.StatusForbidden,
		"/api/node?path=linked.md":                                               http.StatusForbidden,
		"/api/node?path=ext/secret.md":                                           http.StatusForbidden,
		"/api/node?path=index.md":                                                http.StatusNotFound,
		"/api/node?path=notes.txt":                                               http.StatusNotFound,
		"/api/node?path=missing.md":                                              http.StatusNotFound,
		"/api/node":                                                              http.StatusBadRequest,
		"/api/node?path=a.md":                                                    http.StatusOK,
		"/api/node?path=.%2Fa.md":                                                http.StatusOK,
		"/api/search":                                                            http.StatusOK,
		"/api/search?q=a&limit=-1":                                               http.StatusBadRequest,
		"/api/search?q=a&limit=x":                                                http.StatusBadRequest,
		"/api/search?q=a&field=bogus":                                            http.StatusBadRequest,
		"/api/nope":                                                              http.StatusNotFound,
		"/graph.json/extra":                                                      http.StatusNotFound,
		"/index.html":                                                            http.StatusNotFound,
	} {
		rec := do(t, h, target, nil)
		if rec.Code != code {
			t.Errorf("GET %s = %d, want %d: %s", target, rec.Code, code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "Secret") {
			t.Errorf("GET %s surfaced out-of-root content", target)
		}
	}
}

func TestHandler_Search(t *testing.T) {
	b := writeBundle(t, map[string]string{
		"index.md":  "# KB\n",
		"wine/a.md": "---\ntype: Concept\ntitle: Tannin\ntags: [wine]\n---\n\n# T\n\nbitter\n",
		"wine/b.md": "---\ntype: Grape\ntitle: Nebbiolo\n---\n\n# N\n\nhigh in tannin\n",
		"c.md":      "---\ntype: Concept\ntitle: Cork\n---\n\n# C\n",
	})
	h := newTestHandler(t, b)
	var r SearchPayload
	decodeBody(t, do(t, h, "/api/search?q=TANNIN", nil), &r)
	if r.Query != "TANNIN" || r.Total != 2 || len(r.Results) != 2 || r.Results[0].Path != "wine/a.md" || r.Results[1].Path != "wine/b.md" {
		t.Fatalf("search: %+v", r)
	}
	if !reflect.DeepEqual(r.Results[0].MatchedOn, []string{"title"}) || r.Results[0].Bundle == "" {
		t.Errorf("hit: %+v", r.Results[0])
	}
	decodeBody(t, do(t, h, "/api/search?q=tannin&limit=1", nil), &r)
	if r.Total != 2 || len(r.Results) != 1 {
		t.Errorf("limit: %+v", r)
	}
	decodeBody(t, do(t, h, "/api/search?q=tannin&field=title", nil), &r)
	if r.Total != 1 {
		t.Errorf("field: %+v", r)
	}
	decodeBody(t, do(t, h, "/api/search?q=", nil), &r)
	if r.Total != 0 || r.Results == nil {
		t.Errorf("empty query: %+v", r)
	}
}

// /api/graph carries the okf_version the bundle declares (§8.1, §12), so the
// page can show it, and omits the key when the bundle declares none, so the
// page can say so instead of printing a placeholder.
func TestHandler_APIGraphCarriesDeclaredVersion(t *testing.T) {
	for name, c := range map[string]struct {
		index   string
		want    string
		present bool
	}{
		"declared in index.md": {index: "---\nokf_version: \"0.3\"\n---\n\n# KB\n", want: "0.3", present: true},
		"undeclared":           {index: "# KB\n", present: false},
	} {
		t.Run(name, func(t *testing.T) {
			b := writeBundle(t, map[string]string{"index.md": c.index, "wine/a.md": node("A", "# A\n")})
			rec := do(t, newTestHandler(t, b), "/api/graph", nil)
			var m map[string]any
			decodeBody(t, rec, &m)
			v, ok := m["okf"]
			if ok != c.present || (ok && v != c.want) {
				t.Fatalf("okf = %v (present %v), want %q (present %v)", v, ok, c.want, c.present)
			}
			var cg CompactGraph
			decodeBody(t, rec, &cg)
			if got, want := cg.Expand(), okf.BuildGraph(b); !reflect.DeepEqual(got, want) {
				t.Fatalf("the version key changed the graph: %+v", got)
			}
		})
	}
}
