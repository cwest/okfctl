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

package apiserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/search"
)

// get runs one GET against h and returns the status and body.
func get(t *testing.T, h http.Handler, target string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec.Code, rec.Body.String()
}

// StatsJSON is the body GET /api/v1/stats writes, byte for byte, so a second
// caller (the MCP okf_stats tool) can't disagree with the route.
func TestStatsJSON_EqualsRouteBody(t *testing.T) {
	t.Setenv(clock.EnvVar, "1797000000")
	dir := writeBundle(t)
	b := loadBundle(t, dir)
	code, body := get(t, NewHandler(b, nil), "/api/v1/stats")
	if code != http.StatusOK {
		t.Fatalf("GET /api/v1/stats = %d", code)
	}
	got, err := StatsJSON(b)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Fatalf("StatsJSON differs from the route body\n got: %s\nwant: %s", got, body)
	}
}

// The route and the request checks speak the same words: each value the route
// refuses with 400, SearchRequest.Check refuses with the same message, in the
// same order (q first, then k, half_life, min_recency_weight, min_relevance).
func TestSearchRequestCheck_SameWordingAsRoute(t *testing.T) {
	dir := searchBundleDir(t)
	e := buildIndex(t, dir)
	h := NewHandler(loadBundle(t, dir), e)
	for _, tc := range []struct {
		query string
		req   SearchRequest
	}{
		{"q=", func() SearchRequest { r := NewSearchRequest(""); return r }()},
		{"q=wine&k=-1", func() SearchRequest { r := NewSearchRequest("wine"); r.K = -1; return r }()},
		{"q=wine&half_life=-2", func() SearchRequest { r := NewSearchRequest("wine"); r.HalfLife = -2; return r }()},
		{"q=wine&min_recency_weight=1.5", func() SearchRequest { r := NewSearchRequest("wine"); r.MinRecencyWeight = 1.5; return r }()},
		{"q=wine&min_recency_weight=-0.1", func() SearchRequest { r := NewSearchRequest("wine"); r.MinRecencyWeight = -0.1; return r }()},
		{"q=wine&min_relevance=-1", func() SearchRequest { r := NewSearchRequest("wine"); r.MinRelevance = -1; return r }()},
		{"q=wine&k=-1&half_life=-2", func() SearchRequest { r := NewSearchRequest("wine"); r.K = -1; r.HalfLife = -2; return r }()},
	} {
		t.Run(tc.query, func(t *testing.T) {
			code, body := get(t, h, "/api/v1/search?"+tc.query)
			if code != http.StatusBadRequest {
				t.Fatalf("route = %d, want 400 (%s)", code, body)
			}
			err := tc.req.Check()
			if err == nil {
				t.Fatal("Check() = nil, want the route's 400 message")
			}
			if want := strings.TrimSuffix(body, "\n"); err.Error() != want {
				t.Fatalf("Check() = %q, route says %q", err.Error(), want)
			}
		})
	}
}

// Negative control: the defaults pass, and are the route's defaults (k 5,
// recency-weight minimum search.DefaultMinRecencyWeight).
func TestSearchRequest_DefaultsPassAndMatchRoute(t *testing.T) {
	r := NewSearchRequest("wine")
	if err := r.Check(); err != nil {
		t.Fatalf("defaults fail Check: %v", err)
	}
	if r.K != 5 || r.MinRecencyWeight != 0.25 || r.HalfLife != 0 || r.MinRelevance != 0 || r.LexicalGate {
		t.Fatalf("defaults = %+v, want the route's k=5, min_recency_weight=0.25, the rest zero", r)
	}
}

// Searcher.Search returns the route's 200 body byte for byte, for a plain
// query, every filter dimension, decay, and the lexical gate.
func TestSearcher_EqualsRouteBody(t *testing.T) {
	fixedNow(t)
	dir := searchBundleDir(t)
	e := buildIndex(t, dir)
	h := NewHandler(loadBundle(t, dir), e)
	s := NewSearcher(dir, e)
	for _, tc := range []struct {
		query string
		req   func() SearchRequest
	}{
		{"q=wine", func() SearchRequest { return NewSearchRequest("wine") }},
		{"q=wine&k=1", func() SearchRequest { r := NewSearchRequest("wine"); r.K = 1; return r }},
		{"q=wine&type=Concept&tag=mouthfeel", func() SearchRequest {
			r := NewSearchRequest("wine")
			r.Types, r.Tags = []string{"Concept"}, []string{"mouthfeel"}
			return r
		}},
		{"q=wine&path=wine/&not-path=wine/acidity", func() SearchRequest {
			r := NewSearchRequest("wine")
			r.PathPrefixes, r.NotPathPrefixes = []string{"wine/"}, []string{"wine/acidity"}
			return r
		}},
		{"q=procedure&not-type=Concept&not-tag=wine", func() SearchRequest {
			r := NewSearchRequest("procedure")
			r.NotTypes, r.NotTags = []string{"Concept"}, []string{"wine"}
			return r
		}},
		{"q=wine&type=", func() SearchRequest { r := NewSearchRequest("wine"); r.Types = []string{""}; return r }},
		{"q=wine&half_life=30&min_recency_weight=0.5&min_relevance=0.01", func() SearchRequest {
			r := NewSearchRequest("wine")
			r.HalfLife, r.MinRecencyWeight, r.MinRelevance = 30, 0.5, 0.01
			return r
		}},
		{"q=tannin+wine&lexical_gate=true", func() SearchRequest {
			r := NewSearchRequest("tannin wine")
			r.LexicalGate = true
			return r
		}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			code, body := get(t, h, "/api/v1/search?"+tc.query)
			if code != http.StatusOK {
				t.Fatalf("route = %d: %s", code, body)
			}
			got, err := s.Search(tc.req())
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if string(got) != body {
				t.Fatalf("Search differs from the route\n got: %s\nwant: %s", got, body)
			}
		})
	}
}

// With no index on disk, Search fails with the message the route sends with
// its 503, so the tool and the route give the same guidance.
func TestSearcher_NoIndexSameMessageAsRoute(t *testing.T) {
	dir := searchBundleDir(t)
	if err := os.RemoveAll(filepath.Join(dir, ".okfctl")); err != nil {
		t.Fatal(err)
	}
	e := search.NewHashEmbedder()
	code, body := get(t, NewHandler(loadBundle(t, dir), e), "/api/v1/search?q=wine")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("route = %d, want 503", code)
	}
	_, err := NewSearcher(dir, e).Search(NewSearchRequest("wine"))
	if err == nil {
		t.Fatal("Search with no index returned no error")
	}
	if want := strings.TrimSuffix(body, "\n"); err.Error() != want {
		t.Fatalf("Search error = %q, route says %q", err.Error(), want)
	}
}

// Search refuses a request Check refuses, before touching the index.
func TestSearcher_ChecksTheRequest(t *testing.T) {
	dir := searchBundleDir(t)
	e := buildIndex(t, dir)
	r := NewSearchRequest("wine")
	r.MinRecencyWeight = 2
	if _, err := NewSearcher(dir, e).Search(r); err == nil || err.Error() != `"min_recency_weight" must be in [0, 1]` {
		t.Fatalf("Search(min_recency_weight=2) = %v, want the range message", err)
	}
}
