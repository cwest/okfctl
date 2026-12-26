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
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/explorer"
	"github.com/cwest/okfctl/internal/okf"
)

func serveGet(t *testing.T, h http.Handler, target string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func serveBody(t *testing.T, rec *httptest.ResponseRecorder) []byte {
	t.Helper()
	b := rec.Body.Bytes()
	if rec.Header().Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		b, err = io.ReadAll(zr)
		if err != nil {
			t.Fatal(err)
		}
	}
	return b
}

// serve's routes, through the real handler: gzip when asked and identity
// without it, ETag revalidation, and / and /graph.json byte-identical in both
// encodings to what they were before compression existed.
func TestServeHandler_RoutesCompressAndRevalidate(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newServeHandler(b)
	gj, err := runOKF(t, "graph", "export", "--format", "json", dir)
	if err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string][]byte{"/": indexHTML, "/graph.json": []byte(gj)} {
		gz := serveGet(t, h, target, map[string]string{"Accept-Encoding": "gzip"})
		plain := serveGet(t, h, target, nil)
		if gz.Header().Get("Content-Encoding") != "gzip" {
			t.Errorf("%s: no gzip with Accept-Encoding: gzip", target)
		}
		if plain.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: gzip without Accept-Encoding", target)
		}
		if !bytes.Equal(serveBody(t, gz), want) || !bytes.Equal(plain.Body.Bytes(), want) {
			t.Errorf("%s: body changed", target)
		}
		etag := plain.Header().Get("ETag")
		if rec := serveGet(t, h, target, map[string]string{"If-None-Match": etag}); rec.Code != http.StatusNotModified {
			t.Errorf("%s: matching ETag = %d", target, rec.Code)
		}
		if rec := serveGet(t, h, target, map[string]string{"If-None-Match": `"stale"`}); rec.Code != http.StatusOK {
			t.Errorf("%s: stale ETag = %d", target, rec.Code)
		}
	}
}

// /api/search returns the hits okfctl search --format json prints for the
// same query, field, and limit: one matcher, two surfaces.
func TestServeHandler_SearchParityWithCLI(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	searchParity(t, dir, []string{"alpha", "a", "CONCEPT", "see", "zzz", "</script"})
}

func searchParity(t *testing.T, dir string, queries []string) {
	t.Helper()
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newServeHandler(b)
	for _, q := range queries {
		for _, field := range []string{"any", "title", "body"} {
			out, _, err := runMachine(t, "search", "--format", "json", "--field", field, "--limit", "1000000", q, dir)
			if err != nil {
				t.Fatalf("okfctl search %q: %v", q, err)
			}
			var env struct {
				Data  []explorer.SearchHit `json:"data"`
				Total int                  `json:"total"`
			}
			if err := json.Unmarshal([]byte(out), &env); err != nil {
				t.Fatal(err)
			}
			var api explorer.SearchPayload
			rec := serveGet(t, h, "/api/search?limit=0&field="+field+"&q="+url.QueryEscape(q), nil)
			if err := json.Unmarshal(serveBody(t, rec), &api); err != nil {
				t.Fatalf("q=%q: %v", q, err)
			}
			if env.Data == nil {
				env.Data = []explorer.SearchHit{}
			}
			if !reflect.DeepEqual(api.Results, env.Data) || api.Total != env.Total {
				t.Errorf("q=%q field=%s: /api/search %d hits (total %d), okfctl search %d (total %d)",
					q, field, len(api.Results), api.Total, len(env.Data), env.Total)
			}
		}
	}
}

// Real corpus: set OKFCTL_SCHEMA_CORPUS to a bundle directory.
func TestServeHandler_SearchParityRealCorpus(t *testing.T) {
	dir := os.Getenv("OKFCTL_SCHEMA_CORPUS")
	if dir == "" {
		t.Skip("set OKFCTL_SCHEMA_CORPUS to a bundle directory")
	}
	searchParity(t, dir, []string{"okf", "search", "concepts/", "tannin", "the", "zzzz-no-hit"})
}

// Real corpus: title and path-prefix queries answer well under 50 ms once the
// handler is built.
func TestServeHandler_SearchLatencyRealCorpus(t *testing.T) {
	dir := os.Getenv("OKFCTL_SCHEMA_CORPUS")
	if dir == "" {
		t.Skip("set OKFCTL_SCHEMA_CORPUS to a bundle directory")
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newServeHandler(b)
	for _, q := range []string{"field=title&q=okf", "field=title&q=search", "q=concepts/", "q=okf", "q=zzzz"} {
		serveGet(t, h, "/api/search?"+q, nil) // warm
		const runs = 20
		start := time.Now()
		for range runs {
			serveGet(t, h, "/api/search?"+q, map[string]string{"Accept-Encoding": "gzip"})
		}
		per := time.Since(start) / runs
		t.Logf("/api/search?%s: %v per request", q, per)
		if strings.Contains(q, "field=title") && per > 25*time.Millisecond {
			t.Errorf("title search %q took %v", q, per)
		}
	}
}

// Real corpus: render one node that has links, a sources list, and a code
// block, and check the reading pane shows all three.
func TestServeHandler_NodeRealCorpus(t *testing.T) {
	dir := os.Getenv("OKFCTL_SCHEMA_CORPUS")
	if dir == "" {
		t.Skip("set OKFCTL_SCHEMA_CORPUS to a bundle directory")
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newServeHandler(b)
	var pick string
	for _, n := range okf.BuildGraph(b).Nodes {
		node := b.Nodes[n.Path]
		if strings.Contains(node.Body, "\n```") && len(node.Sources()) > 0 && len(b.OutboundLinks(n.Path)) > 0 {
			pick = n.Path
			break
		}
	}
	if pick == "" {
		t.Fatal("no node with links, sources, and a code block")
	}
	var p explorer.NodePayload
	rec := serveGet(t, h, "/api/node?path="+url.QueryEscape(pick), map[string]string{"Accept-Encoding": "gzip"})
	if err := json.Unmarshal(serveBody(t, rec), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Sources) == 0 || len(p.Outbound) == 0 || !strings.Contains(p.HTML, "<pre><code") || !strings.Contains(p.HTML, "data-node=") {
		t.Fatalf("%s: sources=%d outbound=%d html has code=%v links=%v", pick, len(p.Sources), len(p.Outbound),
			strings.Contains(p.HTML, "<pre><code"), strings.Contains(p.HTML, "data-node="))
	}
	t.Logf("%s: %d sources, %d outbound, %d inbound, %d html bytes, %d gzip bytes on the wire",
		pick, len(p.Sources), len(p.Outbound), len(p.Inbound), len(p.HTML), rec.Body.Len())
}
