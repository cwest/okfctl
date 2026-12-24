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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Parity, okf_search with limit, neighbors, and depth: each call's text block
// is what `okfctl search --format json` prints with the matching flags, byte
// for byte (ADR 0009 decision 4).
func TestMCP_SearchBoundedEqualsCLI(t *testing.T) {
	dir := writeLimitFixture(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	for _, tc := range []struct {
		args map[string]any
		cli  []string
	}{
		{map[string]any{"query": "wine", "limit": 2}, []string{"search", "--format", "json", "--limit", "2", "wine", dir}},
		{map[string]any{"query": "wine", "limit": 50}, []string{"search", "--format", "json", "--limit", "50", "wine", dir}},
		{map[string]any{"query": "wine", "limit": 0}, []string{"search", "--format", "json", "--limit", "0", "wine", dir}},
		{map[string]any{"neighbors": "grape/hub.md"}, []string{"search", "--format", "json", "--neighbors", "grape/hub.md", dir}},
		{map[string]any{"neighbors": "grape/hub.md", "depth": 2}, []string{"search", "--format", "json", "--neighbors", "grape/hub.md", "--depth", "2", dir}},
		{map[string]any{"neighbors": "grape/hub.md", "depth": 2, "limit": 3}, []string{"search", "--format", "json", "--neighbors", "grape/hub.md", "--depth", "2", "--limit", "3", dir}},
	} {
		t.Run(fmt.Sprint(tc.args), func(t *testing.T) {
			r := s.toolCall("okf_search", tc.args)
			if r["isError"] == true {
				t.Fatalf("isError: %v", r)
			}
			assertMatchesCLI(t, r, cliOut(t, tc.cli...))
		})
	}
}

// limit: 10 returns at most 10 results plus the total.
func TestMCP_SearchLimitReturnsTotal(t *testing.T) {
	dir := writeLimitFixture(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	r := s.toolCall("okf_search", map[string]any{"query": "wine", "limit": 2})
	sc := r["structuredContent"].(map[string]any)
	if n := len(sc["data"].([]any)); n != 2 || sc["total"] != float64(5) {
		t.Fatalf("limit 2: %d results, total %v; want 2 and 5", n, sc["total"])
	}
}

// Negative control: without limit the reply is byte-identical to the CLI
// without --limit, and carries no total.
func TestMCP_SearchWithoutLimitHasNoTotal(t *testing.T) {
	dir := writeLimitFixture(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	r := s.toolCall("okf_search", map[string]any{"query": "wine"})
	cli := cliOut(t, "search", "--format", "json", "wine", dir)
	assertMatchesCLI(t, r, cli)
	if strings.Contains(cli, `"total"`) {
		t.Fatalf("unlimited search carries total:\n%s", cli)
	}
}

// Arguments the CLI refuses come back as the CLI's own error envelope: a
// query and neighbors together, a negative limit, and an unknown start node.
func TestMCP_SearchBoundedErrorsAreCLIEnvelopes(t *testing.T) {
	dir := writeLimitFixture(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	for _, tc := range []struct {
		args map[string]any
		cli  []string
		code string
	}{
		{map[string]any{"query": "wine", "neighbors": "grape/hub.md"}, []string{"search", "--format", "json", "--neighbors", "grape/hub.md", "--", "wine", dir}, "usage"},
		{map[string]any{"query": "wine", "limit": -1}, []string{"search", "--format", "json", "--limit", "-1", "wine", dir}, "usage"},
		{map[string]any{"neighbors": "grape/nope.md"}, []string{"search", "--format", "json", "--neighbors", "grape/nope.md", dir}, "node_not_found"},
	} {
		t.Run(fmt.Sprint(tc.args), func(t *testing.T) {
			r := s.toolCall("okf_search", tc.args)
			if r["isError"] != true {
				t.Fatalf("isError = %v, want true: %v", r["isError"], r)
			}
			assertMatchesCLI(t, r, cliOut(t, tc.cli...))
			if got := r["structuredContent"].(map[string]any)["error"].(map[string]any)["code"]; got != tc.code {
				t.Fatalf("code = %v, want %s", got, tc.code)
			}
		})
	}
}

// Parity, okf_graph with node and depth: `okfctl graph export --format json
// --node N --depth D`, byte for byte; without node it is the whole graph
// (TestMCP_GraphEqualsCLI holds that).
func TestMCP_GraphScopedEqualsCLI(t *testing.T) {
	dir := writeLimitFixture(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	for _, tc := range []struct {
		args map[string]any
		cli  []string
	}{
		{map[string]any{"node": "grape/a.md"}, []string{"graph", "export", "--format", "json", "--node", "grape/a.md", dir}},
		{map[string]any{"node": "grape/a.md", "depth": 2}, []string{"graph", "export", "--format", "json", "--node", "grape/a.md", "--depth", "2", dir}},
		{map[string]any{"node": "grape/hub.md", "limit": 3}, []string{"graph", "export", "--format", "json", "--node", "grape/hub.md", "--limit", "3", dir}},
		{map[string]any{"node": "grape/hub.md", "depth": 2, "limit": 50}, []string{"graph", "export", "--format", "json", "--node", "grape/hub.md", "--depth", "2", "--limit", "50", dir}},
	} {
		t.Run(fmt.Sprint(tc.args), func(t *testing.T) {
			r := s.toolCall("okf_graph", tc.args)
			if r["isError"] == true {
				t.Fatalf("isError: %v", r)
			}
			assertMatchesCLI(t, r, cliOut(t, tc.cli...))
		})
	}
	full := toolText(t, s.toolCall("okf_graph", nil))
	scoped := toolText(t, s.toolCall("okf_graph", map[string]any{"node": "grape/a.md"}))
	if len(scoped) >= len(full) {
		t.Fatalf("scoped graph (%d bytes) is not smaller than the whole graph (%d)", len(scoped), len(full))
	}
}

// An unknown node, or depth without node, is a tool error carrying the
// message the CLI prints (graph export is a data export with no envelope).
func TestMCP_GraphScopedErrors(t *testing.T) {
	dir := writeLimitFixture(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	for args, want := range map[string]map[string]any{
		"node not found: grape/nope.md":       {"node": "grape/nope.md"},
		"give --node too":                     {"depth": 2},
		"caps the neighborhood around --node": {"limit": 3},
		"--limit must be 0":                   {"node": "grape/a.md", "limit": -1},
	} {
		r := s.toolCall("okf_graph", want)
		if r["isError"] != true || !strings.Contains(toolText(t, r), args) {
			t.Errorf("okf_graph %v = %v, want isError naming %q", want, r, args)
		}
	}
}

// The new arguments are declared: okf_search needs query or neighbors (a
// neighbors call has no query), and okf_graph takes node and depth, still a
// closed object.
func TestMCP_BoundedInputSchemas(t *testing.T) {
	s := startMCP(t, "mcp", "serve", mcpBundle(t))
	s.legacyInit()
	tools := toolsByName(result(t, s.call("tools/list", nil)))
	search := tools["okf_search"]["inputSchema"].(map[string]any)
	props := search["properties"].(map[string]any)
	for _, k := range []string{"query", "field", "limit", "neighbors", "depth"} {
		if _, ok := props[k]; !ok {
			t.Errorf("okf_search inputSchema lacks %s", k)
		}
	}
	if _, ok := search["required"]; ok {
		t.Errorf("okf_search required = %v, want none at the top level", search["required"])
	}
	// No combinator at the top level: the Anthropic Messages API refuses a
	// tool input_schema with a root anyOf, oneOf, or allOf and fails the
	// whole request, so the command, not the schema, enforces query or
	// neighbors (TestMCP_SearchNeedsQueryOrNeighbors).
	for _, k := range []string{"anyOf", "oneOf", "allOf"} {
		if _, ok := search[k]; ok {
			t.Errorf("okf_search inputSchema has a top-level %s: %v", k, search[k])
		}
	}
	graph := tools["okf_graph"]["inputSchema"].(map[string]any)
	gp := graph["properties"].(map[string]any)
	if !reflect.DeepEqual(sortedKeys(gp), []string{"depth", "limit", "node"}) || graph["additionalProperties"] != false {
		t.Errorf("okf_graph inputSchema = %v, want closed {node, depth, limit}", graph)
	}
}

func sortedKeys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// Neither query nor neighbors is the CLI's own usage error, the envelope
// `okfctl search --format json` prints with no query, never a search of
// something the caller didn't ask for. Before, the bundle directory filled
// the empty query slot and the server's working directory was searched for
// the bundle's path. The server runs from a directory holding its own bundle
// whose node matches that path, so the old behavior would answer ok.
func TestMCP_SearchNeedsQueryOrNeighbors(t *testing.T) {
	dir := writeLimitFixture(t)
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "decoy.md"),
		[]byte("---\ntype: Concept\ntitle: Decoy\n---\n\n# Decoy\n\n"+dir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	usage := cliOut(t, "search", "--format", "json")
	for _, args := range []map[string]any{{}, {"limit": 3}, {"depth": 2}, {"field": "title"}} {
		resp := s.call("tools/call", map[string]any{"name": "okf_search", "arguments": args})
		if _, isErr := resp["error"]; isErr {
			t.Errorf("%v: protocol error %v, want a tool error", args, resp["error"])
			continue
		}
		r := result(t, resp)
		if r["isError"] != true {
			t.Errorf("%v: isError = %v, want true: %s", args, r["isError"], toolText(t, r))
			continue
		}
		if code := r["structuredContent"].(map[string]any)["error"].(map[string]any)["code"]; code != "usage" {
			t.Errorf("%v: code = %v, want usage", args, code)
		}
		if len(args) == 0 {
			assertMatchesCLI(t, r, usage)
		}
	}
}

// okf_graph with limit holds at most that many nodes and says how big the
// neighborhood was; without limit it carries none of the counts.
func TestMCP_GraphLimitReportsTotals(t *testing.T) {
	dir := writeLimitFixture(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	sc := s.toolCall("okf_graph", map[string]any{"node": "grape/hub.md", "limit": 3})["structuredContent"].(map[string]any)
	if n := len(sc["nodes"].([]any)); n != 3 || sc["total_nodes"] != float64(5) || sc["total_edges"] != float64(4) || sc["truncated"] != true {
		t.Fatalf("limit 3: %d nodes, %v/%v/%v; want 3 of 5 nodes, 4 edges, truncated", n, sc["total_nodes"], sc["total_edges"], sc["truncated"])
	}
	plain := s.toolCall("okf_graph", map[string]any{"node": "grape/hub.md"})["structuredContent"].(map[string]any)
	for _, k := range []string{"total_nodes", "total_edges", "truncated"} {
		if _, ok := plain[k]; ok {
			t.Errorf("okf_graph without limit carries %s", k)
		}
	}
}
