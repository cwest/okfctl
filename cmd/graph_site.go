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
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cwest/okfctl/internal/explorer"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// siteMarker names the file graph site leaves in its output directory. A
// directory holding it is a previous export, which graph site may rewrite; any
// other non-empty directory is refused.
const siteMarker = ".okfctl-site"

const siteMarkerBody = "This directory was written by okfctl graph site, which may rewrite it.\n"

// siteFiles are the files graph site writes, in write order. The marker goes
// last, so an interrupted first export never marks a directory it didn't fill.
var siteFiles = []string{"index.html", "graph.json", "api-graph.json", siteMarker}

func newGraphSiteCmd() *cobra.Command {
	var out string
	var noIgnore *bool
	c := &cobra.Command{
		Use:   "site [bundle-dir] --out <dir>",
		Short: "Write the serve page and its graph data to a directory for a static host",
		Long: "graph site writes the view serve draws as plain files, so a static host or a CI " +
			"artifact shows the graph with no okfctl running. It writes four files to --out:\n\n" +
			"  index.html      the serve page with the graph inside it (the same bytes as graph export --format html)\n" +
			"  graph.json      the graph serve sends at /graph.json (the same bytes as graph export)\n" +
			"  api-graph.json  the compact graph serve sends at /api/graph, the data index.html carries\n" +
			"  .okfctl-site    a marker saying okfctl wrote this directory\n\n" +
			"index.html loads nothing over the network, so it opens from disk or from any path on a " +
			"host. An unchanged bundle writes the same bytes every time.\n\n" +
			"--out must not be inside the bundle; graph site never writes there. --out must be " +
			"missing, empty, or a directory an earlier graph site wrote (it holds .okfctl-site). In " +
			"that last case the four files are rewritten and anything else in the directory, like a " +
			"CNAME file, is left alone. Any other directory is refused, so an export can't overwrite " +
			"your files.\n\n" +
			"The site is okfctl's own feature, not part of the OKF spec. The guide at " +
			"https://okfctl.dev/guides/graph/ shows how to publish it.",
		Example: "  # Write the bundle in the current directory to ./_site\n" +
			"  okfctl graph site --out _site\n\n" +
			"  # Write a bundle elsewhere, then open the page from disk\n" +
			"  okfctl graph site ./mykb --out /tmp/mykb-site\n" +
			"  open /tmp/mykb-site/index.html",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if out == "" {
				return fmt.Errorf("--out is required: the directory to write the site to")
			}
			b, err := loadBundleForCmd(cmd, dir, *noIgnore)
			if err != nil {
				return err
			}
			if err := checkSiteOut(dir, out); err != nil {
				return err
			}
			g := okf.BuildGraph(b)
			page, err := graphHTML(b, g)
			if err != nil {
				return err
			}
			data, err := graphJSON(g)
			if err != nil {
				return err
			}
			compact, err := explorer.BundleCompactJSON(b, g)
			if err != nil {
				return err
			}
			// graph.json carries the trailing newline serve and graph export
			// print; api-graph.json is the /api/graph body, byte for byte.
			content := map[string]string{
				"index.html":     page,
				"graph.json":     data + "\n",
				"api-graph.json": string(compact),
				siteMarker:       siteMarkerBody,
			}
			if err := os.MkdirAll(out, 0o755); err != nil { //nolint:gosec // G301: a static site directory is meant to be published
				return err
			}
			for _, name := range siteFiles {
				if err := os.WriteFile(filepath.Join(out, name), []byte(content[name]), 0o644); err != nil { //nolint:gosec // G306: a static site file is meant to be published
					return err
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Wrote %d nodes and %d edges to %s (open %s)\n",
				len(g.Nodes), len(g.Edges), out, filepath.Join(out, "index.html"))
			return nil
		},
	}
	c.Flags().StringVar(&out, "out", "", "directory to write the site to (required)")
	noIgnore = addNoIgnoreFlag(c)
	return c
}

// checkSiteOut refuses an output directory inside the bundle (symlinks
// resolved), one that is a file, and a non-empty one an earlier graph site
// didn't write.
func checkSiteOut(bundleDir, out string) error {
	inside, err := okf.PathWithin(bundleDir, out)
	if err != nil {
		return err
	}
	if inside {
		return fmt.Errorf("--out %s is inside the bundle %s; graph site never writes into the bundle it reads", out, bundleDir)
	}
	info, err := os.Stat(out)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("--out %s is not a directory", out)
	}
	if _, err := os.Stat(filepath.Join(out, siteMarker)); err == nil {
		return nil
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("--out %s is not empty and has no %s marker from an earlier graph site; "+
			"pick an empty or missing directory so the export can't overwrite your files", out, siteMarker)
	}
	return nil
}
