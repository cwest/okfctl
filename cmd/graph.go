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
	"fmt"
	"strings"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

func newGraphCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "graph",
		Short: "Export the bundle's link graph, or write it as a static site",
	}
	c.AddCommand(newGraphExportCmd(), newGraphSiteCmd())
	return c
}

func newGraphExportCmd() *cobra.Command {
	var format string
	var noIgnore *bool
	c := &cobra.Command{
		Use:   "export [bundle-dir]",
		Short: "Print the link graph as JSON, Graphviz DOT, GraphML, or one HTML page",
		Long: "graph export prints the bundle's link graph for another tool to draw or check. " +
			"Each node is a concept with its path, title, type, and top-level directory. Orphans " +
			"are flagged. Each edge is a link or path field from one concept to another.\n\n" +
			"JSON is the default. --format dot writes Graphviz DOT. Pipe that to dot -Tsvg for a " +
			"picture. --format graphml writes GraphML for graph tools such as Gephi, yEd, and " +
			"Cytoscape, with every node field the JSON carries. --format html writes one page: the " +
			"view serve draws, with the graph inside it, so it opens straight from disk and works " +
			"offline. Every format comes out the same, byte for byte, for an unchanged bundle. " +
			"It never edits a file.\n\n" +
			"The export formats and the orphan flag are okfctl's own, not part of the OKF spec. " +
			"The guide at https://okfctl.dev/guides/graph/ shows a real use for each format.",
		Example: "  # Print the graph of the bundle in the current directory as JSON\n" +
			"  okfctl graph export\n\n" +
			"  # Print a bundle elsewhere as Graphviz DOT\n" +
			"  okfctl graph export --format dot ./mykb\n\n" +
			"  # Draw it as an SVG with Graphviz\n" +
			"  okfctl graph export --format dot ./mykb | dot -Tsvg > graph.svg\n\n" +
			"  # Write GraphML for Gephi or yEd\n" +
			"  okfctl graph export --format graphml ./mykb > graph.graphml\n\n" +
			"  # Write one HTML page to open from disk or attach to a build\n" +
			"  okfctl graph export --format html ./mykb > graph.html",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			b, err := loadBundleForCmd(cmd, dir, *noIgnore)
			if err != nil {
				return err
			}
			g := okf.BuildGraph(b)
			switch format {
			case "json":
				out, err := graphJSON(g)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), out)
			case "dot":
				fmt.Fprint(cmd.OutOrStdout(), graphDOT(g))
			case "graphml":
				fmt.Fprint(cmd.OutOrStdout(), graphML(g))
			case "html":
				page, err := graphHTML(g)
				if err != nil {
					return err
				}
				fmt.Fprint(cmd.OutOrStdout(), page)
			case "svg":
				return fmt.Errorf("no native svg format; pipe dot to Graphviz: " +
					"okfctl graph export --format dot | dot -Tsvg > graph.svg")
			default:
				return fmt.Errorf("unknown format %q (want json, dot, graphml, or html)", format)
			}
			return nil
		},
	}
	c.Flags().StringVar(&format, "format", "json", "output format: json, dot, graphml, or html")
	noIgnore = addNoIgnoreFlag(c)
	return c
}

// graphJSON marshals a Graph to indented, deterministic JSON.
func graphJSON(g okf.Graph) (string, error) {
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal graph: %w", err)
	}
	return string(b), nil
}

// graphDOT emits Graphviz DOT for a Graph. Orphan nodes are styled dashed.
func graphDOT(g okf.Graph) string {
	var sb strings.Builder
	sb.WriteString("digraph okf {\n")
	sb.WriteString("  rankdir=LR;\n")
	for _, n := range g.Nodes {
		style := ""
		if n.Orphan {
			style = ", style=dashed"
		}
		fmt.Fprintf(&sb, "  %q [label=%q%s];\n", n.Path, n.Title, style)
	}
	for _, e := range g.Edges {
		fmt.Fprintf(&sb, "  %q -> %q;\n", e.From, e.To)
	}
	sb.WriteString("}\n")
	return sb.String()
}
