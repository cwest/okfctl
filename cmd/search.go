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
		limit     int
		outFlags  *outputFlags
		noIgnore  bool
	)

	c := &cobra.Command{
		Use:   "search [query] [bundle-dir...]",
		Short: "Find nodes by text or by link distance, with no model or index",
		Long: "search finds the nodes that contain your query in one of four fields (title, " +
			"tags, type, body) and prints each with its path, type, and matching fields. Case " +
			"doesn't matter. It needs no model or index. --field narrows it to one of those " +
			"fields. No match prints nothing and exits 0.\n\n" +
			"Give more than one bundle directory to search them all at once. Each result names " +
			"the bundle it came from: the title the bundle-root index.md declares, or else the " +
			"directory name. Two bundles with the same name are told apart by the end of their " +
			"paths, as in \"kb (team-a/kb)\". Results are sorted by bundle name, then by path " +
			"inside each bundle, whatever order the directories were given in; word search has " +
			"no score to rank one bundle's hits against another's. In text output each line " +
			"starts with the bundle name when there is more than one bundle. With --format json " +
			"every result carries a bundle member, even for one bundle.\n\n" +
			"A directory that is missing, unreadable, or not a bundle (a file, or a directory " +
			"with no Markdown files) is skipped with a warning, on stderr in text and in the " +
			"envelope's warnings with --format json, and the other bundles are still searched. " +
			"search exits 0 when at least one bundle was searched, and 1 when none could be, or " +
			"on a usage error. The legacy --json output and --neighbors read one bundle only.\n\n" +
			"--neighbors <node-path> asks a different question: which nodes sit within --depth " +
			"links of that node, following links either way.\n\n" +
			"--limit N prints at most N results, the first N in the order above, for either " +
			"question. With --format json the envelope then carries total, how many results " +
			"there were before the cut; in text a note on stderr says so when some were left " +
			"out. With no --limit (or 0) every result prints, as it always has.\n\n" +
			"It never edits a file. To search by meaning, install the okfctl-search plugin and " +
			"run `okfctl-search --semantic \"query\"`.",
		Example: "  # Search every field in the bundle in the current directory\n" +
			"  okfctl search \"income statement\"\n\n" +
			"  # Match titles only, in a bundle elsewhere\n" +
			"  okfctl search --field title revenue ./mykb\n\n" +
			"  # Search two bundles at once; each hit names its bundle\n" +
			"  okfctl search revenue ./mykb ./team-kb\n\n" +
			"  # The first 10 matches, and how many there were in all\n" +
			"  okfctl search --format json --limit 10 revenue ./mykb\n\n" +
			"  # Nodes within 2 links of one node\n" +
			"  okfctl search --neighbors concepts/income-statement.md --depth 2 ./mykb\n\n" +
			"  # Results as JSON, in the versioned envelope\n" +
			"  okfctl search --format json revenue ./mykb",
		Args: usageArgs(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := outFlags.mode(cmd)
			if err != nil {
				return err
			}
			if limit < 0 {
				return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--limit must be 0 (no limit) or more, not %d", limit))
			}
			// Neighborhood mode: --neighbors names the start node; positionals
			// are the bundle dir only. A lexical query cannot ride along, so a
			// second positional (query + dir) is a usage conflict, and the
			// link graph belongs to one bundle, so two dirs are too.
			if neighbors != "" {
				if len(args) >= 2 {
					return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--neighbors cannot be combined with a lexical query, and follows links inside one bundle; give it one bundle directory"))
				}
				dir := "."
				if len(args) == 1 {
					dir = args[0]
				}
				return runNeighbors(cmd, dir, neighbors, depth, limit, mode, noIgnore)
			}

			// Lexical mode: first positional is the query, the rest are dirs.
			if len(args) == 0 {
				return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("provide a query (okfctl search \"term\") or use --neighbors <node-path>"))
			}
			query := args[0]
			sf, ok := validFields[strings.ToLower(field)]
			if !ok {
				return envelope.WithCode(envelope.CodeUnknownField, "", fmt.Errorf("unknown --field %q (want any, title, tag, type, or body)", field))
			}
			if len(args) > 2 {
				if mode == modeLegacyJSON {
					return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--json prints one bundle's results with no bundle names; use --format json to search several bundles"))
				}
				return runLexicalMulti(cmd, args[1:], query, sf, limit, mode, noIgnore)
			}
			dir := "."
			if len(args) == 2 {
				dir = args[1]
			}
			return runLexical(cmd, dir, query, sf, limit, mode, noIgnore)
		},
	}
	c.Flags().StringVar(&field, "field", "any", "lexical match fields: any|title|tag|type|body")
	c.Flags().StringVar(&neighbors, "neighbors", "", "graph mode: node path to traverse from")
	c.Flags().IntVar(&depth, "depth", 1, "neighborhood traversal depth (hops)")
	c.Flags().IntVar(&limit, "limit", 0, "print at most this many results (0: all); --format json adds total, the count before the cut")
	outFlags = addOutputFlags(c, "legacy: print the results as a bare JSON array; use --format json for the versioned envelope")
	c.Flags().BoolVar(&noIgnore, "no-ignore", false, noIgnoreFlagUsage)
	return c
}

// runLexical searches one bundle. Text and --json print exactly what v0.16.0
// printed; the envelope attributes each result to the bundle (OKF v0.3 §8.1
// title, or the directory name) so a caller reads one shape for one bundle or
// many.
func runLexical(cmd *cobra.Command, dir, query string, sf okf.SearchField, limit int, mode outputMode, noIgnore bool) error {
	b, err := loadBundleForCmd(cmd, dir, noIgnore)
	if err != nil {
		return err
	}
	results, total := limitResults(okf.Search(b, query, sf), limit)
	switch mode {
	case modeEnvelope:
		return emitResult(cmd, mode, "results", attribute(okf.BundleName(b), results), total, nil)
	case modeLegacyJSON:
		if results == nil {
			results = []okf.SearchResult{}
		}
		return emit(cmd, mode, "results", results)
	}
	noteLimit(cmd, len(results), total)
	out := cmd.OutOrStdout()
	for _, r := range results {
		fmt.Fprintf(out, "%-40s %-12s [%s]\n", r.Path, r.Type, strings.Join(r.MatchedOn, ","))
	}
	return nil
}

func runNeighbors(cmd *cobra.Command, dir, node string, depth, limit int, mode outputMode, noIgnore bool) error {
	b, err := loadBundleForCmd(cmd, dir, noIgnore)
	if err != nil {
		return err
	}
	all, ok := okf.Neighborhood(b, node, depth)
	if !ok {
		return envelope.WithCode(envelope.CodeNodeNotFound, node, fmt.Errorf("node not found: %s", node))
	}
	results, total := limitResults(all, limit)
	if mode != modeText {
		// A nil slice renders as [] rather than null so consumers get a
		// stable shape.
		if results == nil {
			results = []okf.NeighborResult{}
		}
		return emitResult(cmd, mode, "results", results, total, nil)
	}
	noteLimit(cmd, len(results), total)
	out := cmd.OutOrStdout()
	for _, r := range results {
		fmt.Fprintf(out, "%-40s %-12s depth=%d\n", r.Path, r.Type, r.Depth)
	}
	return nil
}

// limitResults keeps the first limit results. With limit 0 it returns the
// results untouched and a nil total, so output without --limit is what it
// was before the flag existed. With a limit it also returns how many results
// there were before the cut, which the envelope reports as total even when
// nothing was cut, so a caller never has to guess whether it saw them all.
func limitResults[T any](results []T, limit int) ([]T, *int) {
	if limit <= 0 {
		return results, nil
	}
	total := len(results)
	if total > limit {
		results = results[:limit]
	}
	return results, &total
}

// noteLimit tells a person reading text output, on stderr, that --limit left
// some results out. It says nothing when nothing was cut.
func noteLimit(cmd *cobra.Command, shown int, total *int) {
	if total != nil && *total > shown {
		fmt.Fprintf(cmd.ErrOrStderr(), "note: showing %d of %d results; raise --limit to see more\n", shown, *total)
	}
}
