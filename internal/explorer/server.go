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

// Package explorer is the read-only data plane okfctl serve draws from: the
// routes, the compact graph payload, the reading-pane node view, and lexical
// search. Everything it returns is derived from internal/okf (BuildGraph, the
// §6 resolver, the one lexical matcher), so the browser can never disagree
// with the CLI about a node, a link, or a hit. Responses that do not depend on
// the query are built once per bundle load; every response carries a strong
// ETag and is gzipped when the client accepts it (internal/httpcache).
package explorer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/cwest/okfctl/internal/httpcache"
	"github.com/cwest/okfctl/internal/okf"
)

// Pages are the bytes serve hands the explorer for its two pre-existing
// routes: the embedded page at / and the graph export at /graph.json. The
// explorer serves them unchanged.
type Pages struct {
	Index     []byte
	GraphJSON []byte
}

// SearchHit is one /api/search result, the shape okfctl search --format json
// prints for each result.
type SearchHit struct {
	Bundle       string   `json:"bundle"`
	Path         string   `json:"path"`
	Title        string   `json:"title"`
	Type         string   `json:"type"`
	Neighborhood string   `json:"neighborhood"`
	MatchedOn    []string `json:"matched_on"`
}

// SearchPayload is the GET /api/search body. Total is the hit count before
// limit cut Results.
type SearchPayload struct {
	Query   string      `json:"query"`
	Total   int         `json:"total"`
	Results []SearchHit `json:"results"`
}

// DefaultSearchLimit is the /api/search limit when the request names none.
const DefaultSearchLimit = 50

// searchFields maps the field parameter to the matcher's surfaces, the names
// okfctl search --field takes.
var searchFields = map[string]okf.SearchField{
	"": okf.FieldAny, "any": okf.FieldAny, "title": okf.FieldTitle,
	"tag": okf.FieldTag, "type": okf.FieldType, "body": okf.FieldBody,
}

// Handler serves one loaded bundle. It is safe for concurrent use.
type Handler struct {
	b       *okf.Bundle
	mux     *http.ServeMux
	index   *httpcache.Asset
	graph   *httpcache.Asset
	compact *httpcache.Asset
	search  *okf.SearchIndex
	bundle  string
	nodes   map[string]okf.GraphNode
	out, in map[string][]NodeLink
	// nodeOnce is filled for every concept in NewHandler and only read
	// afterward, so lookups need no lock; each entry renders once.
	nodeOnce map[string]*nodeEntry
}

type nodeEntry struct {
	once  sync.Once
	asset *httpcache.Asset
	err   error
}

// NewHandler precomputes every query-independent response for b. g must be
// okf.BuildGraph(b); pages carry the / and /graph.json bytes.
func NewHandler(b *okf.Bundle, g okf.Graph, pages Pages) (*Handler, error) {
	compact, err := BundleCompactJSON(b, g)
	if err != nil {
		return nil, fmt.Errorf("marshal compact graph: %w", err)
	}
	h := &Handler{
		b:        b,
		mux:      http.NewServeMux(),
		index:    httpcache.New("text/html; charset=utf-8", httpcache.NoCache, pages.Index),
		graph:    httpcache.New("application/json; charset=utf-8", httpcache.NoCache, pages.GraphJSON),
		compact:  httpcache.New("application/json; charset=utf-8", httpcache.NoCache, compact),
		search:   okf.NewSearchIndex(b),
		bundle:   okf.BundleName(b),
		nodes:    make(map[string]okf.GraphNode, len(g.Nodes)),
		nodeOnce: make(map[string]*nodeEntry, len(g.Nodes)),
	}
	for _, n := range g.Nodes {
		h.nodes[n.Path] = n
		h.nodeOnce[n.Path] = &nodeEntry{}
	}
	h.out, h.in = neighbors(g)
	h.mux.Handle("/graph.json", h.graph)
	h.mux.Handle("/api/graph", h.compact)
	h.mux.HandleFunc("/api/node", h.serveNode)
	h.mux.HandleFunc("/api/search", h.serveSearch)
	h.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// ServeMux's "/" is a catch-all; only the exact root serves the page.
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		h.index.ServeHTTP(w, r)
	})
	return h, nil
}

// Sizes reports the identity and gzip byte counts of the precomputed graph
// routes, for the benchmarks and the PR's pinned numbers.
func (h *Handler) Sizes() (graphRaw, graphGz, compactRaw, compactGz int) {
	return h.graph.Size(), h.graph.GzipSize(), h.compact.Size(), h.compact.GzipSize()
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// serveNode answers GET /api/node?path=<bundle-relative path>. A path that is
// absolute, climbs out of the root, or reaches out through a symlink is
// refused with 403 before anything is read (§3.2 rule 5, §11.2). A path that
// names no concept (a reserved file, an asset, a missing file) is 404. Each
// node's body is rendered and marshaled once per load, on first request.
func (h *Handler) serveNode(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("path")
	if raw == "" {
		http.Error(w, "path is required: /api/node?path=<bundle-relative path>", http.StatusBadRequest)
		return
	}
	key, ok := h.bundleKey(raw)
	if !ok {
		http.Error(w, "path is outside the bundle root, so okfctl does not read it", http.StatusForbidden)
		return
	}
	e := h.nodeOnce[key]
	if e == nil {
		http.Error(w, "no concept at "+key, http.StatusNotFound)
		return
	}
	e.once.Do(func() {
		p := BuildNodePayload(h.b, h.nodes[key], h.out[key], h.in[key])
		body, err := json.Marshal(p)
		if err != nil {
			e.err = err
			return
		}
		e.asset = httpcache.New("application/json; charset=utf-8", httpcache.NoCache, body)
	})
	if e.err != nil {
		http.Error(w, e.err.Error(), http.StatusInternalServerError)
		return
	}
	e.asset.ServeHTTP(w, r)
}

// bundleKey turns a requested path into a bundle-relative key, or reports
// false for a path that is absolute, climbs out of the root, or lies on or
// under a symlink that leads out of it (okf.PathWithin resolves both).
func (h *Handler) bundleKey(raw string) (string, bool) {
	slashed := filepath.ToSlash(raw)
	if filepath.IsAbs(raw) || strings.HasPrefix(slashed, "/") || filepath.VolumeName(raw) != "" {
		return "", false
	}
	key := path.Clean(slashed)
	if key == ".." || strings.HasPrefix(key, "../") {
		return "", false
	}
	for _, s := range h.b.EscapedSymlinks {
		if key == s || strings.HasPrefix(key, s+"/") {
			return "", false
		}
	}
	inside, err := okf.PathWithin(h.b.Root, filepath.Join(h.b.Root, filepath.FromSlash(key)))
	if err != nil || !inside {
		return "", false
	}
	return key, true
}

// serveSearch answers GET /api/search?q=&field=&limit=. It runs the same
// matcher okfctl search does (okf.SearchIndex, the one okf.Search queries),
// so a hit here is a hit there. limit defaults to DefaultSearchLimit; 0 means
// every hit.
func (h *Handler) serveSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	field, ok := searchFields[strings.ToLower(q.Get("field"))]
	if !ok {
		http.Error(w, "unknown field (want any, title, tag, type, or body)", http.StatusBadRequest)
		return
	}
	limit := DefaultSearchLimit
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			http.Error(w, "limit must be 0 (no limit) or more", http.StatusBadRequest)
			return
		}
		limit = n
	}
	hits := h.search.Search(q.Get("q"), field)
	p := SearchPayload{Query: q.Get("q"), Total: len(hits), Results: []SearchHit{}}
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	for _, x := range hits {
		p.Results = append(p.Results, SearchHit{Bundle: h.bundle, Path: x.Path, Title: x.Title,
			Type: x.Type, Neighborhood: x.Neighborhood, MatchedOn: x.MatchedOn})
	}
	body, err := json.Marshal(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	httpcache.Write(w, r, "application/json; charset=utf-8", httpcache.NoCache, body)
}
