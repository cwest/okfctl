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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cwest/okfctl/internal/apiserver"
	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/livebundle"
	"github.com/cwest/okfctl/internal/mcpstdio"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/internal/search"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func newMCPCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "mcp",
		Short: "Serve a bundle to MCP clients over stdio",
		Long: "mcp holds okfctl's Model Context Protocol commands. serve runs a read-only " +
			"MCP server over stdio for one bundle, so a client whose only extension point is " +
			"MCP can search the bundle, read its nodes and link graph, see lint findings, and get " +
			"corpus stats.",
	}
	c.AddCommand(newMCPServeCmd())
	return c
}

func newMCPServeCmd() *cobra.Command {
	var (
		noIgnore     *bool
		embedderName string
		modelPath    string
	)
	c := &cobra.Command{
		Use:   "serve [bundle-dir]",
		Short: "Run a read-only MCP server over stdio for one bundle",
		Long: "serve runs a Model Context Protocol server for the bundle in bundle-dir (the " +
			"current directory when omitted). An MCP client starts it as a command and talks " +
			"to it over stdin and stdout; stdout carries protocol messages only, and notes " +
			"and logs go to stderr. Closing stdin stops it, with exit status 0.\n\n" +
			"It offers these tools, each answering exactly what the matching command prints " +
			"for the bundle as it is at the moment of the call:\n\n" +
			"    okf_graph            okfctl graph export --format json, with node, depth,\n" +
			"                         and limit\n" +
			"    okf_lint             okfctl lint --format json\n" +
			"    okf_node             okfctl node show --format json, with path, offset,\n" +
			"                         and limit\n" +
			"    okf_search           okfctl search --format json, with query, field, limit,\n" +
			"                         neighbors, and depth\n" +
			"    okf_stats            GET /api/v1/stats from okfctl-api\n" +
			"    okf_semantic_search  GET /api/v1/search from okfctl-api; only with --embedder\n\n" +
			"okf_graph, okf_lint, okf_node, and okf_search declare the JSON Schema okfctl " +
			"schema show prints for their command. A failure the command would print as an " +
			"error envelope comes back as a tool error carrying that envelope. okf_node " +
			"refuses a path outside the bundle root, as node show does.\n\n" +
			"On a large bundle the whole graph, or every match for a common word, runs to " +
			"hundreds of kilobytes or more. okf_search's limit and okf_graph's node and limit " +
			"keep a reply small enough for an agent to read; with limit, each reply says how " +
			"big the answer was before the cut.\n\n" +
			"okf_semantic_search reads the index okfctl-search index build writes, so " +
			"--embedder must name the embedder that built it. Without --embedder the tool " +
			"isn't offered.\n\n" +
			"It never edits a file. It speaks MCP revision 2026-07-28 and the earlier " +
			"revisions a client negotiates with initialize. The guide at " +
			"https://okfctl.dev/guides/mcp/ shows how to connect a client.",
		Example: "  # Serve the bundle in the current directory\n" +
			"  okfctl mcp serve\n\n" +
			"  # Serve a bundle elsewhere, with semantic search over its index\n" +
			"  okfctl mcp serve --embedder hash ./mykb\n\n" +
			"  # A client config entry: the command and its arguments\n" +
			"  {\"command\": \"okfctl\", \"args\": [\"mcp\", \"serve\", \"/path/to/mykb\"]}",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if modelPath != "" && embedderName == "" {
				return envelope.WithCode(envelope.CodeUsage, "", errors.New("--model-path selects the model for --embedder model2vec; give --embedder too"))
			}
			// The embedder resolves at startup, through the resolver okfctl-api
			// and okfctl-search use, so a misconfigured one fails before the
			// server answers anything.
			var embedder search.Embedder
			if embedderName != "" {
				e, err := search.ResolveEmbedder(embedderName, modelPath)
				if err != nil {
					return envelope.WithCode(envelope.CodeUsage, "", err)
				}
				embedder = e
			}
			srv := newMCPServer(mcpConfig{
				dir:      dir,
				noIgnore: *noIgnore,
				embedder: embedder,
				stderr:   cmd.ErrOrStderr(),
			})
			return srv.Run(cmd.Context(), &mcpstdio.Transport{In: cmd.InOrStdin(), Out: cmd.OutOrStdout()})
		},
	}
	noIgnore = addNoIgnoreFlag(c)
	c.Flags().StringVar(&embedderName, "embedder", "", "offer okf_semantic_search, encoding queries with this embedder: hash or model2vec; it must be the one the index was built with")
	c.Flags().StringVar(&modelPath, "model-path", "", "model2vec model directory (overrides the model_path config key)")
	return c
}

// mcpConfig is what one server serves.
type mcpConfig struct {
	dir      string
	noIgnore bool
	embedder search.Embedder // nil: no okf_semantic_search
	stderr   io.Writer
	// load loads the bundle; nil is okf.Load. Tests count calls through it.
	load func(root string, opts ...okf.LoadOption) (*okf.Bundle, error)
}

// mcpCheckEvery is how long a fingerprint check of the served bundle stays
// good. Every tool answers for the bundle as it is at the moment of the
// call, so each call checks: a stat-only fingerprint costs a few
// milliseconds where a load costs hundreds. The cache measures it on
// mcpCallClock, which moves a full interval per call, so the check runs on
// every call however coarse the system clock is.
const mcpCheckEvery = time.Nanosecond

// mcpCallClock returns a clock that advances mcpCheckEvery each time it is
// read.
func mcpCallClock() func() time.Time {
	var n atomic.Int64
	return func() time.Time { return time.Unix(0, n.Add(int64(mcpCheckEvery))) }
}

// mcpReadOnly is the annotation set every tool carries (ADR 0009 decision 4).
// Clients must treat annotations as untrusted hints; the guarantee is that no
// tool writes, which the tests check.
func mcpReadOnly() *mcp.ToolAnnotations {
	f := false
	return &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: &f, IdempotentHint: true, OpenWorldHint: &f}
}

// noArgs is the input schema of a tool that takes no arguments.
func noArgs() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
}

// newMCPServer builds the server ADR 0009 records: explicit capabilities
// {"tools": {}}, one tool per row of its table, tool calls served one at a
// time so at most one bundle load runs at once.
func newMCPServer(cfg mcpConfig) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "okfctl", Version: buildVersion()}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		Logger:       slog.New(slog.NewTextHandler(cfg.stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
	})
	a := newMCPAdapter(cfg)

	mcp.AddTool(s, &mcp.Tool{
		Name:  "okf_graph",
		Title: "Bundle link graph",
		Description: "The bundle's link graph: every concept node with its path, title, type, " +
			"top-level directory, and an orphan flag (nothing links to it), and every link " +
			"between two concepts. On a large bundle that is megabytes, so pass node to get " +
			"only the concepts within depth links of one node and the links among them. A " +
			"hub's neighborhood can still be hundreds of nodes, so pass limit too: the reply " +
			"then holds at most that many nodes, nearest first, and total_nodes, total_edges, " +
			"and truncated say how big the neighborhood was and whether it was cut. " +
			"Exactly what okfctl graph export --format json [--node N --depth D --limit L] prints.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"node": map[string]any{"type": "string",
					"description": "A node path, such as wine/tannin.md: return only its neighborhood. Leave it out for the whole graph."},
				"depth": map[string]any{"type": "integer",
					"description": "With node: how many links out the neighborhood reaches, following links either way. Default 1."},
				"limit": map[string]any{"type": "integer",
					"description": "With node: the most nodes to return, the node itself first, then the nearest; total_nodes, total_edges, and truncated say what was left out. Leave it out, or 0, for the whole neighborhood."},
			},
			"additionalProperties": false,
		},
		OutputSchema: committedSchema("graph export"),
		Annotations:  mcpReadOnly(),
	}, a.graph)

	mcp.AddTool(s, &mcp.Tool{
		Name:  "okf_lint",
		Title: "Lint findings",
		Description: "What a curator should look at in the bundle: orphans, unlinked " +
			"mentions, broken links, hygiene, and the rest of okfctl lint's checks, each " +
			"finding with its stable rule ID. Optional checks the bundle's .okf file turns " +
			"on are included. Findings are advice, never a conformance failure. Exactly " +
			"what okfctl lint --format json prints, in the okfctl.dev/v1 envelope.",
		InputSchema:  noArgs(),
		OutputSchema: committedSchema("lint"),
		Annotations:  mcpReadOnly(),
	}, a.lint)

	mcp.AddTool(s, &mcp.Tool{
		Name:  "okf_node",
		Title: "Read a node",
		Description: "Read one concept node: its path, type, every frontmatter key, and its " +
			"Markdown body. path is bundle-relative, such as wine/oak.md; the .md suffix is " +
			"optional. A body can run to hundreds of kilobytes, so pass limit to get at most " +
			"that many bytes of it: the frontmatter still comes back whole, body_bytes gives " +
			"the body's full size, truncated says whether more remains, and next_offset is " +
			"the offset to pass to read the next part. A path outside the bundle (absolute, " +
			"climbing out with .., or through a symlink that leads out) is refused with code " +
			"path_outside_bundle, and a path that isn't a concept node with node_not_found. " +
			"Exactly what okfctl node show --format json [--offset O --limit L] prints, in " +
			"the okfctl.dev/v1 envelope.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string",
					"description": "The node's path relative to the bundle root, such as wine/oak.md."},
				"offset": map[string]any{"type": "integer",
					"description": "Start the body this many bytes in: the next_offset of the previous reply. Leave it out, or 0, to start at the beginning."},
				"limit": map[string]any{"type": "integer",
					"description": "The most body bytes to return; body_bytes, truncated, and next_offset say what remains. Leave it out, or 0, for the rest of the body."},
			},
			"required":             []string{"path"},
			"additionalProperties": false,
		},
		OutputSchema: committedSchema("node show"),
		Annotations:  mcpReadOnly(),
	}, a.node)

	mcp.AddTool(s, &mcp.Tool{
		Name:  "okf_search",
		Title: "Word search",
		Description: "Find the nodes that contain a word or phrase, case-insensitively, in " +
			"their title, tags, type, or body; or, with neighbors instead of query, the nodes " +
			"within depth links of one node. Needs no model or index. A common word can match " +
			"hundreds of nodes, so pass limit: the reply then holds at most that many results " +
			"and its total says how many there were. Exactly what okfctl search --format json " +
			"prints with the same flags, in the okfctl.dev/v1 envelope.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "The text to find. Give this or neighbors."},
				"field": map[string]any{"type": "string", "default": "any",
					"description": "Where to look for query: any, title, tag, type, or body."},
				"limit": map[string]any{"type": "integer",
					"description": "The most results to return; the reply's total says how many there were. Leave it out, or 0, for every result."},
				"neighbors": map[string]any{"type": "string",
					"description": "A node path, such as wine/tannin.md: find the nodes near it instead of searching text. Give this or query."},
				"depth": map[string]any{"type": "integer",
					"description": "With neighbors: how many links out to look, following links either way. Default 1."},
			},
			"additionalProperties": false,
		},
		OutputSchema: committedSchema("search"),
		Annotations:  mcpReadOnly(),
	}, a.search)

	if cfg.embedder != nil {
		// Listed only with an embedder, the condition under which
		// apiserver.NewHandler registers /api/v1/search. The list is fixed for
		// the life of the process.
		a.searcher = apiserver.NewSearcher(cfg.dir, cfg.embedder)
		strArray := func(d string) map[string]any {
			return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": d}
		}
		mcp.AddTool(s, &mcp.Tool{
			Name:  "okf_semantic_search",
			Title: "Semantic search",
			Description: "Find the nodes closest in meaning to a query, using the index " +
				"okfctl-search index build wrote. Each result has a score, a path, and a " +
				"snippet. Exactly what okfctl-api returns for GET /api/v1/search with the " +
				"same parameters, and the same defaults and range checks.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":                         map[string]any{"type": "string", "description": "What to search for."},
					"k":                             map[string]any{"type": "integer", "description": "The most results to return. Default 5."},
					"half_life":                     map[string]any{"type": "number", "description": "Recency half-life in days; older nodes score lower. Default 0, no decay."},
					"min_recency_weight":            map[string]any{"type": "number", "description": "The least a node's recency can scale its score, from 0 to 1. Default 0.25."},
					apiserver.DeprecatedSearchParam: map[string]any{"type": "number", "description": "Deprecated: the old name of min_recency_weight, still accepted."},
					"min_relevance":                 map[string]any{"type": "number", "description": "Drop nodes whose similarity is below this before recency applies. Default 0."},
					"lexical_gate":                  map[string]any{"type": "boolean", "description": "Keep only nodes that also contain the query's words. Default false."},
					"path":                          strArray("Keep nodes under any of these path prefixes."),
					"type":                          strArray("Keep nodes of any of these types."),
					"tag":                           strArray("Keep nodes with any of these tags."),
					"not_path":                      strArray("Drop nodes under any of these path prefixes."),
					"not_type":                      strArray("Drop nodes of any of these types."),
					"not_tag":                       strArray("Drop nodes with any of these tags."),
				},
				"required":             []string{"query"},
				"additionalProperties": false,
			},
			Annotations: mcpReadOnly(),
		}, a.semanticSearch)
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:  "okf_stats",
		Title: "Corpus stats",
		Description: "A summary of the bundle: node, link, and orphan counts, the types, " +
			"top-level directories, status values, and epistemic grades in use, the " +
			"bundle's declared okf_version, whether every index.md is current (as " +
			"okfctl index check reports), and whether a semantic index exists. " +
			"Exactly what okfctl-api returns for GET /api/v1/stats.",
		InputSchema: noArgs(),
		Annotations: mcpReadOnly(),
	}, a.stats)

	return s
}

// committedSchema is the JSON Schema `okfctl schema show <command>` prints,
// the bytes committed under site/public/schemas/v1/. MCP adds no output
// contract of its own (ADR 0009 decision 5).
func committedSchema(command string) json.RawMessage {
	b, err := GenerateSchema(command)
	if err != nil {
		panic(fmt.Sprintf("no committed schema for %s: %v", command, err))
	}
	return json.RawMessage(b)
}

// mcpAdapter answers tool calls. It holds no query logic: each tool runs the
// command or calls the /api/v1 function its ADR 0009 row names.
//
// The tools share one loaded bundle, kept by a livebundle.Cache keyed on
// okf.Fingerprint: each call fingerprints the bundle and reloads it only
// when that has changed, once however many calls are waiting. A command
// run in-process reads that bundle through loadBundleForCmd's bundleSource
// seam, so it runs exactly as the CLI does, minus the load.
type mcpAdapter struct {
	cfg      mcpConfig
	mu       sync.Mutex // one tool call at a time
	live     *livebundle.Cache[*mcpSnapshot]
	searcher *apiserver.Searcher
}

// mcpSnapshot is what the adapter keeps per load besides the bundle itself:
// the load-dependent part of the okf_stats body, built on first use.
type mcpSnapshot struct {
	b         *okf.Bundle
	statsOnce sync.Once
	stats     apiserver.Stats
}

func (s *mcpSnapshot) statsPart() apiserver.Stats {
	s.statsOnce.Do(func() { s.stats = apiserver.NewStats(s.b) })
	return s.stats
}

func newMCPAdapter(cfg mcpConfig) *mcpAdapter {
	if cfg.load == nil {
		cfg.load = okf.Load
	}
	return &mcpAdapter{
		cfg: cfg,
		live: livebundle.New(livebundle.Config[*mcpSnapshot]{
			Root:     cfg.dir,
			Options:  loadOptions(cfg.noIgnore),
			Interval: mcpCheckEvery,
			Now:      mcpCallClock(),
			Load:     cfg.load,
			Build:    func(b *okf.Bundle) (*mcpSnapshot, error) { return &mcpSnapshot{b: b}, nil },
		}),
	}
}

// snapshot returns the served bundle as it is on disk now, or the error that
// kept it from loading.
func (a *mcpAdapter) snapshot() (*mcpSnapshot, error) {
	s, err := a.live.Get()
	if err != nil {
		return nil, err
	}
	return s.Value, nil
}

// bundleSource hands the served bundle to a command that asks for the
// served directory with the server's --no-ignore setting, and nothing
// otherwise. When the bundle can't be loaded it hands over nothing, so the
// command loads it itself and reports the failure exactly as the CLI does.
func (a *mcpAdapter) bundleSource(dir string, noIgnore bool) *okf.Bundle {
	if dir != a.cfg.dir || noIgnore != a.cfg.noIgnore {
		return nil
	}
	s, err := a.snapshot()
	if err != nil {
		return nil
	}
	return s.b
}

type mcpNoArgs struct{}

type mcpSearchArgs struct {
	Query     *string `json:"query"`
	Field     string  `json:"field"`
	Limit     *int    `json:"limit"`
	Neighbors *string `json:"neighbors"`
	Depth     *int    `json:"depth"`
}

type mcpGraphArgs struct {
	Node  *string `json:"node"`
	Depth *int    `json:"depth"`
	Limit *int    `json:"limit"`
}

type mcpNodeArgs struct {
	Path   string `json:"path"`
	Offset *int   `json:"offset"`
	Limit  *int   `json:"limit"`
}

type mcpSemanticArgs struct {
	Query            string   `json:"query"`
	K                *int     `json:"k"`
	HalfLife         *float64 `json:"half_life"`
	MinRecencyWeight *float64 `json:"min_recency_weight"`
	DeprecatedWeight *float64 `json:"decay_floor"`
	MinRelevance     *float64 `json:"min_relevance"`
	LexicalGate      bool     `json:"lexical_gate"`
	Path             []string `json:"path"`
	Type             []string `json:"type"`
	Tag              []string `json:"tag"`
	NotPath          []string `json:"not_path"`
	NotType          []string `json:"not_type"`
	NotTag           []string `json:"not_tag"`
}

func (a *mcpAdapter) graph(_ context.Context, _ *mcp.CallToolRequest, in mcpGraphArgs) (*mcp.CallToolResult, any, error) {
	args := []string{"graph", "export", "--format", "json"}
	if in.Node != nil {
		args = append(args, "--node="+*in.Node)
	}
	if in.Depth != nil {
		args = append(args, "--depth="+strconv.Itoa(*in.Depth))
	}
	if in.Limit != nil {
		args = append(args, "--limit="+strconv.Itoa(*in.Limit))
	}
	return a.runCommand(args...)
}

func (a *mcpAdapter) lint(_ context.Context, _ *mcp.CallToolRequest, _ mcpNoArgs) (*mcp.CallToolResult, any, error) {
	return a.runCommand("lint", "--format", "json")
}

func (a *mcpAdapter) node(_ context.Context, _ *mcp.CallToolRequest, in mcpNodeArgs) (*mcp.CallToolResult, any, error) {
	// offset and limit are the flags of the same name, so the command, not
	// the adapter, decides what a value means; a negative one is its usage
	// error. The bundle is --bundle, the node path the one positional after
	// --, so a path that looks like a flag stays a path.
	args := []string{"node", "show", "--format", "json"}
	if in.Offset != nil {
		args = append(args, "--offset="+strconv.Itoa(*in.Offset))
	}
	if in.Limit != nil {
		args = append(args, "--limit="+strconv.Itoa(*in.Limit))
	}
	return a.runCommandIn("--bundle", append(args, "--", in.Path)...)
}

// search maps each argument onto the search flag of the same name, so the
// command, not the adapter, decides what a combination means: neighbors with
// a query is the CLI's own usage error, a negative limit too. The new
// integer arguments declare no default or minimum in the input schema for
// the same reason: the SDK would fill in a default the caller never sent, and
// a minimum would answer with a schema message instead of the CLI's envelope.
func (a *mcpAdapter) search(_ context.Context, _ *mcp.CallToolRequest, in mcpSearchArgs) (*mcp.CallToolResult, any, error) {
	args := []string{"search", "--format", "json"}
	if in.Neighbors != nil {
		args = append(args, "--neighbors="+*in.Neighbors)
	}
	if in.Depth != nil {
		args = append(args, "--depth="+strconv.Itoa(*in.Depth))
	}
	if in.Limit != nil {
		args = append(args, "--limit="+strconv.Itoa(*in.Limit))
	}
	if in.Query != nil || in.Field != "" {
		field := in.Field
		if field == "" {
			field = "any"
		}
		args = append(args, "--field="+field)
	}
	// The query is a positional after --, so a query that looks like a flag
	// stays a query.
	args = append(args, "--")
	if in.Query == nil && in.Neighbors == nil {
		// Neither question was asked. Appending the bundle directory would
		// make it the query, searching the server's working directory for
		// the bundle's path; with no positional at all the command answers
		// with its own usage error, as okfctl search does with no query.
		return a.run(false, "", args...)
	}
	if in.Query != nil {
		args = append(args, *in.Query)
	}
	return a.runCommand(args...)
}

func (a *mcpAdapter) stats(_ context.Context, _ *mcp.CallToolRequest, _ mcpNoArgs) (*mcp.CallToolResult, any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.snapshot()
	if err != nil {
		return mcpToolError(fmt.Sprintf("load bundle: %v", err), nil), nil, nil
	}
	printLoadNotes(a.cfg.stderr, s.b)
	// apiserver.StatsJSON's bytes, with the load-dependent part computed
	// once per load as the route does.
	body, err := s.statsPart().JSON()
	if err != nil {
		return mcpToolError(err.Error(), nil), nil, nil
	}
	return mcpResult(body), json.RawMessage(body), nil
}

func (a *mcpAdapter) semanticSearch(_ context.Context, _ *mcp.CallToolRequest, in mcpSemanticArgs) (*mcp.CallToolResult, any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := apiserver.NewSearchRequest(in.Query)
	if in.K != nil {
		r.K = *in.K
	}
	if in.HalfLife != nil {
		r.HalfLife = *in.HalfLife
	}
	// The old argument name still works; the new one wins when both are sent,
	// as on the route.
	if in.DeprecatedWeight != nil {
		fmt.Fprintf(a.cfg.stderr, "note: okf_semantic_search argument %q is deprecated; use \"min_recency_weight\"\n", apiserver.DeprecatedSearchParam)
		r.MinRecencyWeight = *in.DeprecatedWeight
	}
	if in.MinRecencyWeight != nil {
		r.MinRecencyWeight = *in.MinRecencyWeight
	}
	if in.MinRelevance != nil {
		r.MinRelevance = *in.MinRelevance
	}
	r.LexicalGate = in.LexicalGate
	r.PathPrefixes, r.Types, r.Tags = in.Path, in.Type, in.Tag
	r.NotPathPrefixes, r.NotTypes, r.NotTags = in.NotPath, in.NotType, in.NotTag
	body, err := a.searcher.Search(r)
	if err != nil {
		return mcpToolError(err.Error(), nil), nil, nil
	}
	return mcpResult(body), json.RawMessage(body), nil
}

// runCommand runs an okfctl command against the served bundle in-process,
// through runRoot, the seam main uses, and returns what it prints. Running
// the command itself, rather than a copy of its pipeline, is what keeps a
// tool from disagreeing with the CLI: the tool reaches the same functions
// with the same defaults, and a failure becomes the same error envelope. The
// bundle directory goes after --, so no path can read as a flag.
func (a *mcpAdapter) runCommand(args ...string) (*mcp.CallToolResult, any, error) {
	return a.run(true, "", args...)
}

// runCommandIn is runCommand for a command that names its bundle with a flag
// (bundleFlag, such as --bundle) rather than as its last positional. The
// flag goes before the --, as --bundle=<dir>, so it is one argument whatever
// the directory is called.
func (a *mcpAdapter) runCommandIn(bundleFlag string, args ...string) (*mcp.CallToolResult, any, error) {
	return a.run(true, bundleFlag, args...)
}

// run is runCommand with choices: withDir false leaves the bundle directory
// off, for a call that must reach the command's own usage error rather than
// have the directory fill an empty positional; a non-empty bundleFlag names
// the bundle with that flag instead of as the last positional.
func (a *mcpAdapter) run(withDir bool, bundleFlag string, args ...string) (*mcp.CallToolResult, any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// Flags go before the --; the positionals (a search query or a node
	// path, then the bundle directory) after it, so none can read as a flag.
	flags, positionals := args, []string(nil)
	for i, arg := range args {
		if arg == "--" {
			flags, positionals = args[:i:i], args[i+1:]
			break
		}
	}
	if a.cfg.noIgnore {
		flags = append(flags, "--no-ignore")
	}
	switch {
	case !withDir:
		args = append(append(flags, "--"), positionals...)
	case bundleFlag != "":
		flags = append(flags, bundleFlag+"="+a.cfg.dir)
		args = append(append(flags, "--"), positionals...)
	default:
		args = append(append(append(flags, "--"), positionals...), a.cfg.dir)
	}

	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(a.cfg.stderr)
	root.SetIn(strings.NewReader(""))
	root.SetContext(withBundleSource(context.Background(), a.bundleSource))
	err := runRoot(root, args)
	body := out.Bytes()
	switch {
	case err == nil:
		return mcpResult(body), json.RawMessage(body), nil
	case ErrorReported(err):
		// The command printed an error envelope: hand it over as is.
		return mcpToolError(string(body), json.RawMessage(body)), nil, nil
	default:
		// A data export prints no envelope; its failure is the message the
		// CLI prints.
		return mcpToolError(err.Error(), nil), nil, nil
	}
}

// mcpResult is a successful tool result: the command's exact output as the
// text block. The SDK sets structuredContent from the same bytes.
func mcpResult(body []byte) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}}
}

// mcpToolError is a tool execution error (isError), with the error envelope
// as structuredContent when the command printed one.
func mcpToolError(text string, structured json.RawMessage) *mcp.CallToolResult {
	r := &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
	if structured != nil {
		r.StructuredContent = structured
	}
	return r
}
