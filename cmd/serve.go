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
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/cwest/okfctl/internal/explorer"
	"github.com/cwest/okfctl/internal/httpcache"
	"github.com/cwest/okfctl/internal/livebundle"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

//go:embed assets/index.html
var indexHTML []byte

// newServeHandler builds the read-only HTTP handler for a loaded bundle. It
// builds the graph and serializes every query-independent response once, here,
// so no request rebuilds the graph or re-marshals it:
//
//	GET /            -> the embedded single-page explorer
//	GET /graph.json  -> BuildGraph(b) as JSON (same bytes as graph export)
//	GET /api/graph   -> the same graph in the explorer's compact columns
//	GET /api/node    -> one concept: facts, sanitized body HTML, links
//	GET /api/search  -> the lexical matches okfctl search finds
//
// Every route sends a strong ETag, answers If-None-Match with 304, and gzips
// when the client accepts it (internal/explorer, internal/httpcache).
func newServeHandler(b *okf.Bundle) http.Handler {
	h, err := buildServeHandler(b)
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		})
	}
	return h
}

// buildServeHandler is newServeHandler with the error the graph marshal can
// return, so serve can refuse to start instead of serving 500s.
func buildServeHandler(b *okf.Bundle) (*explorer.Handler, error) {
	g := okf.BuildGraph(b)
	data, err := graphJSON(g)
	if err != nil {
		return nil, err
	}
	// /graph.json carries the trailing newline graph export prints.
	return explorer.NewHandler(b, g, explorer.Pages{Index: indexHTML, GraphJSON: []byte(data + "\n")})
}

// serveConfig carries the live handler's injectable seams; the zero value is
// production (okf.Load on real time).
type serveConfig struct {
	load func(root string, opts ...okf.LoadOption) (*okf.Bundle, error)
	now  func() time.Time
}

// serveSnapshot is everything serve precomputes for one load of the bundle:
// the explorer handler with its bodies and ETags.
type serveSnapshot struct {
	h *explorer.Handler
}

// liveServeHandler serves the current snapshot of a bundle that may change on
// disk while serve runs.
type liveServeHandler struct {
	live *livebundle.Cache[serveSnapshot]

	mu         sync.Mutex
	versionGen uint64           // the snapshot generation version was built for
	version    *httpcache.Asset // the /api/version body for that generation
}

// newLiveServeHandler loads the bundle at dir and returns serve's handler. On
// every request it asks a livebundle.Cache for the current snapshot: the
// cache fingerprints the bundle at most once a second and, when it has
// changed, reloads it once for every waiting request and rebuilds every
// precomputed body, which rolls each ETag. An unchanged bundle is never
// reloaded. Besides the explorer routes it answers
//
//	GET /api/version -> {"version": "<fingerprint>"}, a few dozen bytes
//
// which the page polls; a 304 means nothing changed. A load that fails after
// startup is a 500 until the next check finds a bundle that loads, the same
// rule okfctl-api follows; one that fails at startup is returned, so serve
// refuses to start.
func newLiveServeHandler(dir string, cfg serveConfig) (http.Handler, error) {
	live := livebundle.New(livebundle.Config[serveSnapshot]{
		Root: dir,
		Load: cfg.load,
		Now:  cfg.now,
		Build: func(b *okf.Bundle) (serveSnapshot, error) {
			h, err := buildServeHandler(b)
			if err != nil {
				return serveSnapshot{}, err
			}
			return serveSnapshot{h: h}, nil
		},
	})
	if _, err := live.Get(); err != nil {
		return nil, fmt.Errorf("load bundle: %w", err)
	}
	return &liveServeHandler{live: live}, nil
}

func (l *liveServeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s, err := l.live.Get()
	if err != nil {
		http.Error(w, "load bundle: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if r.URL.Path == "/api/version" {
		l.versionAsset(s).ServeHTTP(w, r)
		return
	}
	s.Value.h.ServeHTTP(w, r)
}

// versionAsset returns the /api/version body for a snapshot: the fingerprint
// the snapshot was loaded at, which moves exactly when serve reloads. It is
// built once per snapshot, since every open page asks for it each second.
func (l *liveServeHandler) versionAsset(s *livebundle.Snapshot[serveSnapshot]) *httpcache.Asset {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.version == nil || l.versionGen != s.Generation {
		// Marshaling a struct of one string cannot fail.
		body, _ := json.Marshal(struct {
			Version string `json:"version"`
		}{s.Fingerprint})
		l.version, l.versionGen = httpcache.New("application/json; charset=utf-8", httpcache.NoCache, body), s.Generation
	}
	return l.version
}

func newServeCmd() *cobra.Command {
	var addr string
	c := &cobra.Command{
		Use:   "serve [bundle-dir]",
		Short: "Explore the bundle's notes and links in your browser",
		Long: "serve runs a web server on 127.0.0.1:8080 with an explorer for the bundle in your " +
			"browser. Open a note and it sits in the middle with the notes it links with around it, " +
			"its text beside them, and the links on each side listed; search, filter by type, " +
			"top-level directory, or orphan, and walk from note to note. Dashed nodes are orphans. " +
			"It works from a phone to a desktop, and the page is part of the binary.\n\n" +
			"serve never edits the bundle, and it keeps up with your edits: at most once a second it " +
			"checks the size and modification time of every file it reads, and when one has changed it " +
			"loads the bundle again. The open page notices within a second or two and redraws, keeping " +
			"the note you have open. An unchanged bundle is never loaded twice. It listens only on your " +
			"own machine unless you pass --addr.\n\n" +
			"Besides the page, serve answers these read-only routes, which a script can use too:\n\n" +
			"  /graph.json                 the graph, the same bytes graph export prints\n" +
			"  /api/graph                  the same graph in compact columns, for the page\n" +
			"  /api/node?path=<node-path>  one node: its facts, its body as safe HTML, and its links\n" +
			"  /api/search?q=<text>        the nodes okfctl search finds (field= and limit= work too)\n" +
			"  /api/version                which load of the bundle serve is answering from\n\n" +
			"Each time it loads the bundle, serve builds the page, /graph.json, and /api/graph. It " +
			"renders a node the first time someone asks for it after a load and keeps the result, and it " +
			"runs each search when it arrives. Every answer is gzipped for a browser that accepts it and " +
			"carries an ETag, so a reload that finds nothing new costs a 304 and no data.\n\n" +
			"The web view is okfctl's own feature, not part of the OKF spec. The guide at " +
			"https://okfctl.dev/guides/graph/ shows what it draws and how to read it.",
		Example: "  # Serve the bundle in the current directory on http://127.0.0.1:8080\n" +
			"  okfctl serve\n\n" +
			"  # Serve a bundle elsewhere on another port\n" +
			"  okfctl serve --addr 127.0.0.1:9000 ./mykb",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			h, err := newLiveServeHandler(dir, serveConfig{})
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "okfctl serve: http://%s (Ctrl-C to stop)\n", addr)
			// ReadHeaderTimeout bounds slow-header (Slowloris) clients; the
			// bare http.ListenAndServe has none (gosec G114).
			srv := &http.Server{
				Addr:              addr,
				Handler:           h,
				ReadHeaderTimeout: 10 * time.Second,
			}
			return srv.ListenAndServe()
		},
	}
	c.Flags().StringVar(&addr, "addr", "127.0.0.1:8080", "address to bind (loopback by default)")
	return c
}
