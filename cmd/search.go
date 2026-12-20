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
	"fmt"
	"strings"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// validFields are the lexical match surfaces accepted by --field.
var validFields = map[string]okf.SearchField{
	"any":   okf.FieldAny,
	"title": okf.FieldTitle,
	"tag":   okf.FieldTag,
	"type":  okf.FieldType,
	"body":  okf.FieldBody,
}

func newSearchCmd() *cobra.Command {
	var (
		field     string
		neighbors string
		depth     int
		outFlags  *outputFlags
		noIgnore  bool
	)

	c := &cobra.Command{
		Use:   "search [query] [bundle-dir]",
		Short: "Find nodes by text or by link distance, with no model or index",
		Long: "search finds the nodes that contain your query in one of four fields (title, " +
			"tags, type, body) and prints each with its path, type, and matching fields. Case " +
			"doesn't matter. It needs no model or index. --field narrows it to one of those " +
			"fields. No match prints nothing and exits 0.\n\n" +
			"--neighbors <node-path> asks a different question: which nodes sit within --depth " +
			"links of that node, following links either way.\n\n" +
			"It never edits a file. To search by meaning, install the okfctl-search plugin and " +
			"run `okfctl-search --semantic \"query\"`.",
		Example: "  # Search every field in the bundle in the current directory\n" +
			"  okfctl search \"income statement\"\n\n" +
			"  # Match titles only, in a bundle elsewhere\n" +
			"  okfctl search --field title revenue ./mykb\n\n" +
			"  # Nodes within 2 links of one node\n" +
			"  okfctl search --neighbors concepts/income-statement.md --depth 2 ./mykb\n\n" +
			"  # Results as JSON, in the versioned envelope\n" +
			"  okfctl search --format json revenue ./mykb",
		Args: usageArgs(cobra.MaximumNArgs(2)),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := outFlags.mode(cmd)
			if err != nil {
				return err
			}
			// Neighborhood mode: --neighbors names the start node; positionals
			// are the bundle dir only. A lexical query cannot ride along, so a
			// second positional (query + dir) is a usage conflict.
			if neighbors != "" {
				if len(args) == 2 {
					return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--neighbors cannot be combined with a lexical query"))
				}
				dir := "."
				if len(args) == 1 {
					dir = args[0]
				}
				return runNeighbors(cmd, dir, neighbors, depth, mode, noIgnore)
			}

			// Lexical mode: first positional is the query, optional second is dir.
			if len(args) == 0 {
				return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("provide a query (okfctl search \"term\") or use --neighbors <node-path>"))
			}
			query := args[0]
			dir := "."
			if len(args) == 2 {
				dir = args[1]
			}
			return runLexical(cmd, dir, query, field, mode, noIgnore)
		},
	}
	c.Flags().StringVar(&field, "field", "any", "lexical match fields: any|title|tag|type|body")
	c.Flags().StringVar(&neighbors, "neighbors", "", "graph mode: node path to traverse from")
	c.Flags().IntVar(&depth, "depth", 1, "neighborhood traversal depth (hops)")
	outFlags = addOutputFlags(c, "legacy: print the results as a bare JSON array; use --format json for the versioned envelope")
	c.Flags().BoolVar(&noIgnore, "no-ignore", false, noIgnoreFlagUsage)
	return c
}

func runLexical(cmd *cobra.Command, dir, query, field string, mode outputMode, noIgnore bool) error {
	sf, ok := validFields[strings.ToLower(field)]
	if !ok {
		return envelope.WithCode(envelope.CodeUnknownField, "", fmt.Errorf("unknown --field %q (want any, title, tag, type, or body)", field))
	}
	b, err := loadBundleForCmd(cmd, dir, noIgnore)
	if err != nil {
		return err
	}
	results := okf.Search(b, query, sf)
	if mode != modeText {
		if results == nil {
			results = []okf.SearchResult{}
		}
		return emit(cmd, mode, "results", results)
	}
	out := cmd.OutOrStdout()
	for _, r := range results {
		fmt.Fprintf(out, "%-40s %-12s [%s]\n", r.Path, r.Type, strings.Join(r.MatchedOn, ","))
	}
	return nil
}

func runNeighbors(cmd *cobra.Command, dir, node string, depth int, mode outputMode, noIgnore bool) error {
	b, err := loadBundleForCmd(cmd, dir, noIgnore)
	if err != nil {
		return err
	}
	results, ok := okf.Neighborhood(b, node, depth)
	if !ok {
		return envelope.WithCode(envelope.CodeNodeNotFound, node, fmt.Errorf("node not found: %s", node))
	}
	if mode != modeText {
		// A nil slice renders as [] rather than null so consumers get a
		// stable shape.
		if results == nil {
			results = []okf.NeighborResult{}
		}
		return emit(cmd, mode, "results", results)
	}
	out := cmd.OutOrStdout()
	for _, r := range results {
		fmt.Fprintf(out, "%-40s %-12s depth=%d\n", r.Path, r.Type, r.Depth)
	}
	return nil
}
