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
	"fmt"
	"net/http"
	"time"

	"github.com/cwest/okfctl/internal/explorer"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

//go:embed assets/index.html
var indexHTML []byte

// newServeHandler builds the read-only HTTP handler for a loaded bundle. It
// builds the graph and serializes every query-independent response once, here,
// so no request rebuilds the graph or re-marshals it:
//
//	GET /            -> the embedded single-page visualizer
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

func newServeCmd() *cobra.Command {
	var addr string
	c := &cobra.Command{
		Use:   "serve [bundle-dir]",
		Short: "Draw the bundle's link graph in your browser",
		Long: "serve runs a web server on 127.0.0.1:8080 that draws the bundle's link graph in " +
			"your browser, where you can click a node to see its type and links and filter the " +
			"graph by type or by top-level directory. Dashed nodes are orphans. The page is part " +
			"of the binary.\n\n" +
			"serve loads the bundle at startup and never edits it. Restart it to pick up a " +
			"change. It listens only on your own machine unless you pass --addr.\n\n" +
			"Besides the page, serve answers these read-only routes, which a script can use too:\n\n" +
			"  /graph.json                 the graph, the same bytes graph export prints\n" +
			"  /api/graph                  the same graph in compact columns, for the page\n" +
			"  /api/node?path=<node-path>  one node: its facts, its body as safe HTML, and its links\n" +
			"  /api/search?q=<text>        the nodes okfctl search finds (field= and limit= work too)\n\n" +
			"serve builds the page, /graph.json, and /api/graph once, at startup. It renders a node " +
			"the first time someone asks for it and keeps the result, and it runs each search when " +
			"it arrives. Every answer is gzipped for a browser that accepts it and carries an ETag, " +
			"so a reload that finds nothing new costs a 304 and no data.\n\n" +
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
			b, err := okf.Load(dir)
			if err != nil {
				return fmt.Errorf("load bundle: %w", err)
			}
			h, err := buildServeHandler(b)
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
