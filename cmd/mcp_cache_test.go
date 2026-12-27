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
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// countingMCPAdapter is an adapter for dir that counts every bundle load:
// the server's own and any a command it runs makes for itself.
func countingMCPAdapter(t *testing.T, dir string) (*mcpAdapter, *atomic.Int64) {
	t.Helper()
	var loads atomic.Int64
	counted := func(root string, opts ...okf.LoadOption) (*okf.Bundle, error) {
		loads.Add(1)
		return okf.Load(root, opts...)
	}
	prev := loadBundle
	loadBundle = counted
	t.Cleanup(func() { loadBundle = prev })
	a := newMCPAdapter(mcpConfig{dir: dir, stderr: io.Discard, load: counted})
	return a, &loads
}

// callText runs one tool handler and returns its text block.
func callText(t *testing.T, call func() (*mcp.CallToolResult, any, error)) string {
	t.Helper()
	r, _, err := call()
	if err != nil {
		t.Fatal(err)
	}
	if r.IsError {
		t.Fatalf("tool error: %v", r.Content[0].(*mcp.TextContent).Text)
	}
	return r.Content[0].(*mcp.TextContent).Text
}

// everyBundleTool calls okf_stats, okf_search, okf_node, okf_graph, and
// okf_lint once each.
func everyBundleTool(t *testing.T, a *mcpAdapter) {
	t.Helper()
	ctx := context.Background()
	q, p := "oak", "wine/oak.md"
	callText(t, func() (*mcp.CallToolResult, any, error) { return a.stats(ctx, nil, mcpNoArgs{}) })
	callText(t, func() (*mcp.CallToolResult, any, error) { return a.search(ctx, nil, mcpSearchArgs{Query: &q}) })
	callText(t, func() (*mcp.CallToolResult, any, error) { return a.node(ctx, nil, mcpNodeArgs{Path: p}) })
	callText(t, func() (*mcp.CallToolResult, any, error) { return a.graph(ctx, nil, mcpGraphArgs{Node: &p}) })
	callText(t, func() (*mcp.CallToolResult, any, error) { return a.graph(ctx, nil, mcpGraphArgs{}) })
	callText(t, func() (*mcp.CallToolResult, any, error) { return a.lint(ctx, nil, mcpNoArgs{}) })
}

// Negative control: an unchanged bundle is loaded once for the life of the
// server, however many tool calls read it.
func TestMCPCache_UnchangedBundleLoadsOnce(t *testing.T) {
	a, loads := countingMCPAdapter(t, mcpBundle(t))
	for i := 0; i < 3; i++ {
		everyBundleTool(t, a)
	}
	if n := loads.Load(); n != 1 {
		t.Fatalf("bundle loaded %d times for 18 tool calls on an unchanged bundle, want 1", n)
	}
}

// Positive control: an edit is a reload on the very next call, with no
// interval to wait out, so every tool still answers for the bundle as it is
// at the moment of the call.
func TestMCPCache_EditReloadsOnNextCall(t *testing.T) {
	dir := mcpBundle(t)
	a, loads := countingMCPAdapter(t, dir)
	everyBundleTool(t, a)
	retitle(t, filepath.Join(dir, "wine", "oak.md"), "Oak", "Quercus")
	got := callText(t, func() (*mcp.CallToolResult, any, error) {
		return a.node(context.Background(), nil, mcpNodeArgs{Path: "wine/oak.md"})
	})
	if !strings.Contains(got, `"title": "Quercus"`) {
		t.Fatalf("okf_node after the edit does not show the new title:\n%s", got)
	}
	if n := loads.Load(); n != 2 {
		t.Fatalf("loads = %d after one edit, want 2", n)
	}
	everyBundleTool(t, a)
	if n := loads.Load(); n != 2 {
		t.Fatalf("loads = %d after more calls on the edited bundle, want still 2", n)
	}
}

// Concurrent tool calls on a changed bundle reload it once. Run under -race.
func TestMCPCache_ConcurrentCallsReloadOnce(t *testing.T) {
	a, loads := countingMCPAdapter(t, mcpBundle(t))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			everyBundleTool(t, a)
		}()
	}
	wg.Wait()
	if n := loads.Load(); n != 1 {
		t.Fatalf("loads = %d for concurrent calls on an unchanged bundle, want 1", n)
	}
}

// Over stdio: a node's retitle shows up in the next okf_node call, and every
// tool still matches the CLI run fresh against the edited bundle.
func TestMCP_EditShowsUpWithoutRestart(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	assertMatchesCLI(t, s.toolCall("okf_node", map[string]any{"path": "wine/oak.md"}),
		cliOut(t, "node", "show", "--format", "json", "--bundle", dir, "--", "wine/oak.md"))

	retitle(t, filepath.Join(dir, "wine", "oak.md"), "Oak", "Quercus")

	r := s.toolCall("okf_node", map[string]any{"path": "wine/oak.md"})
	fm := r["structuredContent"].(map[string]any)["data"].(map[string]any)["frontmatter"].(map[string]any)
	if fm["title"] != "Quercus" {
		t.Fatalf("okf_node title after the edit = %v, want Quercus", fm["title"])
	}
	assertMatchesCLI(t, r, cliOut(t, "node", "show", "--format", "json", "--bundle", dir, "--", "wine/oak.md"))
	assertMatchesCLI(t, s.toolCall("okf_graph", nil), cliOut(t, "graph", "export", "--format", "json", dir))
	assertMatchesCLI(t, s.toolCall("okf_search", map[string]any{"query": "Quercus"}),
		cliOut(t, "search", "--format", "json", "--field=any", "--", "Quercus", dir))
}

// A bundle removed after the first call is the CLI's bundle_not_found
// envelope on the next one, not the cached copy.
func TestMCPCache_RemovedBundleIsNotServedFromCache(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	s.toolCall("okf_graph", nil)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	r := s.toolCall("okf_graph", map[string]any{"node": "wine/oak.md"})
	if r["isError"] != true {
		t.Fatalf("okf_graph on a removed bundle = %v, want a tool error", r)
	}
	n := s.toolCall("okf_node", map[string]any{"path": "wine/oak.md"})
	assertMatchesCLI(t, n, cliOut(t, "node", "show", "--format", "json", "--bundle", dir, "--", "wine/oak.md"))
	if n["structuredContent"].(map[string]any)["error"].(map[string]any)["code"] != "bundle_not_found" {
		t.Fatalf("okf_node on a removed bundle = %v, want bundle_not_found", n["structuredContent"])
	}
}

// retitle rewrites a node's title and moves its mtime forward, so the change
// is visible however coarse the filesystem clock is.
func retitle(t *testing.T, path, from, to string) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := strings.Replace(string(src), "title: "+from+"\n", "title: "+to+"\n", 1)
	if out == string(src) {
		t.Fatalf("%s has no title %q", path, from)
	}
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
}
