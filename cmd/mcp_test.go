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
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/apiserver"
	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/internal/search"
)

// mcpSession is a running `okfctl mcp serve` driven over in-memory pipes, as a
// client on the other end of stdio would drive it.
type mcpSession struct {
	t      *testing.T
	in     *io.PipeWriter
	out    *bufio.Scanner
	stderr *syncBuf
	done   chan error
	nextID int
}

type syncBuf struct {
	mu chan struct{}
	b  bytes.Buffer
}

func newSyncBuf() *syncBuf { return &syncBuf{mu: make(chan struct{}, 1)} }

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu <- struct{}{}
	defer func() { <-s.mu }()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu <- struct{}{}
	defer func() { <-s.mu }()
	return s.b.String()
}

// startMCP runs `okfctl <args...>` with stdin and stdout on pipes.
func startMCP(t *testing.T, args ...string) *mcpSession {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	stderr := newSyncBuf()
	root := NewRootCmd()
	root.SetIn(inR)
	root.SetOut(outW)
	root.SetErr(stderr)
	done := make(chan error, 1)
	go func() {
		err := runRoot(root, args)
		_ = outW.Close()
		// A server that has exited reads no more stdin: fail later writes
		// rather than block them.
		_ = inR.CloseWithError(fmt.Errorf("okfctl exited: %w", err))
		done <- err
	}()
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	s := &mcpSession{t: t, in: inW, out: sc, stderr: stderr, done: done}
	t.Cleanup(func() {
		_ = inW.Close()
		_ = outR.Close()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("mcp serve did not exit after stdin closed")
		}
	})
	return s
}

// send writes one raw line to the server's stdin.
func (s *mcpSession) send(line string) {
	s.t.Helper()
	if _, err := io.WriteString(s.in, line+"\n"); err != nil {
		s.t.Fatalf("write stdin: %v", err)
	}
}

// recv reads the next stdout line and decodes it, failing if it is not a
// JSON-RPC 2.0 message: stdout carries protocol messages only.
func (s *mcpSession) recv() map[string]any {
	s.t.Helper()
	type res struct {
		line string
		ok   bool
	}
	ch := make(chan res, 1)
	go func() {
		ok := s.out.Scan()
		ch <- res{s.out.Text(), ok}
	}()
	select {
	case r := <-ch:
		if !r.ok {
			s.t.Fatalf("stdout closed before a response (err %v); stderr:\n%s", s.out.Err(), s.stderr.String())
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(r.line), &m); err != nil {
			s.t.Fatalf("stdout line is not JSON (stdout must carry protocol messages only): %q", r.line)
		}
		if m["jsonrpc"] != "2.0" {
			s.t.Fatalf("stdout line is not JSON-RPC 2.0: %q", r.line)
		}
		return m
	case <-time.After(30 * time.Second):
		s.t.Fatalf("no response within 30s; stderr:\n%s", s.stderr.String())
		return nil
	}
}

// call sends a request with a fresh id and returns its response.
func (s *mcpSession) call(method string, params any) map[string]any {
	s.t.Helper()
	s.nextID++
	req := map[string]any{"jsonrpc": "2.0", "id": s.nextID, "method": method}
	if params != nil {
		req["params"] = params
	}
	b, err := json.Marshal(req)
	if err != nil {
		s.t.Fatal(err)
	}
	s.send(string(b))
	resp := s.recv()
	if id, _ := resp["id"].(float64); int(id) != s.nextID {
		s.t.Fatalf("response id = %v, want %d: %v", resp["id"], s.nextID, resp)
	}
	return resp
}

// legacyInit completes the 2025-11-25 initialize handshake.
func (s *mcpSession) legacyInit() map[string]any {
	s.t.Helper()
	resp := s.call("initialize", map[string]any{
		"protocolVersion": "2025-11-25",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "test", "version": "0"},
	})
	s.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return resp
}

// meta2026 is the per-request _meta a 2026-07-28 client sends.
func meta2026() map[string]any {
	return map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "test", "version": "0"},
	}
}

func result(t *testing.T, resp map[string]any) map[string]any {
	t.Helper()
	r, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("response has no result: %v", resp)
	}
	return r
}

func errorCode(t *testing.T, resp map[string]any) int {
	t.Helper()
	e, ok := resp["error"].(map[string]any)
	if !ok {
		t.Fatalf("response has no error: %v", resp)
	}
	return int(e["code"].(float64))
}

// toolCall calls a tool in the legacy session and returns the result.
func (s *mcpSession) toolCall(name string, args map[string]any) map[string]any {
	s.t.Helper()
	p := map[string]any{"name": name}
	if args != nil {
		p["arguments"] = args
	}
	return result(s.t, s.call("tools/call", p))
}

// toolText is the single text block of a tool result.
func toolText(t *testing.T, r map[string]any) string {
	t.Helper()
	content, _ := r["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("result content = %v, want one text block", r["content"])
	}
	block := content[0].(map[string]any)
	if block["type"] != "text" {
		t.Fatalf("content block type = %v, want text", block["type"])
	}
	return block["text"].(string)
}

func decodeJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, s)
	}
	return v
}

// cliOut runs an okfctl command the way main does and returns its stdout.
func cliOut(t *testing.T, args ...string) string {
	t.Helper()
	out, _, err := runMachine(t, args...)
	if err != nil && !ErrorReported(err) {
		t.Fatalf("okfctl %v: %v", args, err)
	}
	return out
}

// assertMatchesCLI is the parity check the ADR asks for: the tool's text
// block is the CLI's stdout byte for byte, and its structuredContent decodes
// to the same value.
func assertMatchesCLI(t *testing.T, r map[string]any, cli string) {
	t.Helper()
	if got := toolText(t, r); got != cli {
		t.Fatalf("text block differs from the CLI output\n got: %s\nwant: %s", got, cli)
	}
	if !reflect.DeepEqual(r["structuredContent"], decodeJSON(t, cli)) {
		t.Fatalf("structuredContent differs from the CLI output\n got: %v\nwant: %s", r["structuredContent"], cli)
	}
}

// mcpBundle copies the curation-health fixture (it has lint findings, an
// orphan, and several types) to a temp dir, so tree-hash checks never depend
// on files another test might touch.
func mcpBundle(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	if err := os.CopyFS(dst, os.DirFS(mykb)); err != nil {
		t.Fatal(err)
	}
	return dst
}

// The legacy lifecycle (2025-11-25 and earlier): initialize returns the
// negotiated version, okfctl as the server, and only the tools capability,
// set explicitly so the SDK's deprecated logging default and listChanged are
// not advertised (ADR 0009 decision 3).
func TestMCP_LegacyInitializeHandshake(t *testing.T) {
	s := startMCP(t, "mcp", "serve", mcpBundle(t))
	r := result(t, s.legacyInit())
	if r["protocolVersion"] != "2025-11-25" {
		t.Errorf("protocolVersion = %v, want 2025-11-25", r["protocolVersion"])
	}
	info := r["serverInfo"].(map[string]any)
	if info["name"] != "okfctl" || info["version"] != buildVersion() {
		t.Errorf("serverInfo = %v, want okfctl at %s", info, buildVersion())
	}
	if !reflect.DeepEqual(r["capabilities"], map[string]any{"tools": map[string]any{}}) {
		t.Errorf("capabilities = %v, want exactly {\"tools\":{}}", r["capabilities"])
	}
}

// Revision 2026-07-28: no handshake; server/discover lists the supported
// versions, newest first, and the same explicit capabilities, and tools/list
// works with per-request _meta alone.
func TestMCP_Discover2026(t *testing.T) {
	s := startMCP(t, "mcp", "serve", mcpBundle(t))
	r := result(t, s.call("server/discover", map[string]any{"_meta": meta2026()}))
	versions, _ := r["supportedVersions"].([]any)
	if len(versions) == 0 || versions[0] != "2026-07-28" {
		t.Fatalf("supportedVersions = %v, want 2026-07-28 first", r["supportedVersions"])
	}
	if !containsAny(versions, "2025-11-25") {
		t.Errorf("supportedVersions = %v, want the legacy 2025-11-25 too", versions)
	}
	if !reflect.DeepEqual(r["capabilities"], map[string]any{"tools": map[string]any{}}) {
		t.Errorf("capabilities = %v, want exactly {\"tools\":{}}", r["capabilities"])
	}
	list := result(t, s.call("tools/list", map[string]any{"_meta": meta2026()}))
	if got := toolNames(list); !reflect.DeepEqual(got, []string{"okf_graph", "okf_lint", "okf_node", "okf_search", "okf_stats"}) {
		t.Errorf("tools/list under 2026-07-28 = %v", got)
	}
}

func containsAny(vs []any, want string) bool {
	for _, v := range vs {
		if v == want {
			return true
		}
	}
	return false
}

func toolNames(list map[string]any) []string {
	var names []string
	for _, x := range list["tools"].([]any) {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	return names
}

func toolsByName(list map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, x := range list["tools"].([]any) {
		tool := x.(map[string]any)
		out[tool["name"].(string)] = tool
	}
	return out
}

// tools/list is exactly the ADR's set, sorted by name: five tools with no
// embedder (okf_semantic_search is absent, as /api/v1/search is without one).
// Every tool carries the read-only annotations, and okf_graph, okf_lint,
// okf_node, and okf_search declare the committed schema `okfctl schema show` prints as
// their outputSchema; okf_stats declares none.
func TestMCP_ToolsListMatchesADR(t *testing.T) {
	s := startMCP(t, "mcp", "serve", mcpBundle(t))
	s.legacyInit()
	list := result(t, s.call("tools/list", nil))
	if got := toolNames(list); !reflect.DeepEqual(got, []string{"okf_graph", "okf_lint", "okf_node", "okf_search", "okf_stats"}) {
		t.Fatalf("tools = %v, want okf_graph, okf_lint, okf_node, okf_search, okf_stats", got)
	}
	tools := toolsByName(list)
	wantAnn := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	for name, tool := range tools {
		if !reflect.DeepEqual(tool["annotations"], wantAnn) {
			t.Errorf("%s annotations = %v, want %v", name, tool["annotations"], wantAnn)
		}
		if strings.TrimSpace(fmt.Sprint(tool["description"])) == "" {
			t.Errorf("%s has no description", name)
		}
		if strings.Contains(fmt.Sprint(tool["description"]), "§") {
			t.Errorf("%s description carries a section sign", name)
		}
	}
	for name, command := range map[string]string{"okf_graph": "graph export", "okf_lint": "lint", "okf_node": "node show", "okf_search": "search"} {
		want, err := GenerateSchema(command)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(tools[name]["outputSchema"], decodeJSON(t, string(want))) {
			t.Errorf("%s outputSchema is not the committed %s schema", name, command)
		}
	}
	if _, ok := tools["okf_stats"]["outputSchema"]; ok {
		t.Errorf("okf_stats declares an outputSchema; /api/v1/stats has no published schema")
	}
	// Input schemas: the argumentless tools take an empty object and nothing
	// else; okf_search requires query.
	for _, name := range []string{"okf_graph", "okf_lint", "okf_stats"} {
		in := tools[name]["inputSchema"].(map[string]any)
		if in["type"] != "object" || in["additionalProperties"] != false {
			t.Errorf("%s inputSchema = %v, want a closed empty object", name, in)
		}
	}
	in := tools["okf_search"]["inputSchema"].(map[string]any)
	if !reflect.DeepEqual(in["required"], []any{"query"}) {
		t.Errorf("okf_search required = %v, want [query]", in["required"])
	}
}

// With --embedder, okf_semantic_search joins the list, in name order, with
// no outputSchema (the /api/v1/search body has no published schema).
func TestMCP_ToolsListWithEmbedderAddsSemanticSearch(t *testing.T) {
	s := startMCP(t, "mcp", "serve", "--embedder", "hash", mcpBundle(t))
	s.legacyInit()
	list := result(t, s.call("tools/list", nil))
	want := []string{"okf_graph", "okf_lint", "okf_node", "okf_search", "okf_semantic_search", "okf_stats"}
	if got := toolNames(list); !reflect.DeepEqual(got, want) {
		t.Fatalf("tools = %v, want %v", got, want)
	}
	sem := toolsByName(list)["okf_semantic_search"]
	if _, ok := sem["outputSchema"]; ok {
		t.Error("okf_semantic_search declares an outputSchema")
	}
	if !reflect.DeepEqual(sem["inputSchema"].(map[string]any)["required"], []any{"query"}) {
		t.Errorf("okf_semantic_search required = %v, want [query]", sem["inputSchema"])
	}
}

// Parity, okf_graph: the text block is `okfctl graph export --format json
// <dir>` byte for byte.
func TestMCP_GraphEqualsCLI(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	r := s.toolCall("okf_graph", nil)
	if r["isError"] == true {
		t.Fatalf("okf_graph isError: %v", r)
	}
	assertMatchesCLI(t, r, cliOut(t, "graph", "export", "--format", "json", dir))
}

// Parity, okf_lint: `okfctl lint --format json <dir>`, findings with rule IDs
// (OKF v0.3 section 11.2: lint findings are advice, so the call succeeds even
// with findings).
func TestMCP_LintEqualsCLI(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	r := s.toolCall("okf_lint", nil)
	if r["isError"] == true {
		t.Fatalf("okf_lint isError: %v", r)
	}
	cli := cliOut(t, "lint", "--format", "json", dir)
	assertMatchesCLI(t, r, cli)
	if !strings.Contains(cli, `"rule_id"`) {
		t.Fatal("fixture produced no lint findings; the parity check proves nothing")
	}
}

// The okf_lint tool honours the bundle's .okf lint_checks key, as the CLI
// does (resolveLintChecks), so an opted-in optional check reaches MCP too.
func TestMCP_LintHonoursSidecarChecks(t *testing.T) {
	dir := mcpBundle(t)
	// x links y; y doesn't link back: one one-way-link finding once the
	// optional check is on.
	for rel, body := range map[string]string{
		".okf":             "lint_checks: one-way-link\n",
		"wine/oneway-x.md": "---\ntype: Concept\ntitle: Oneway X\n---\n# X\n\nSee [Y](oneway-y.md).\n",
		"wine/oneway-y.md": "---\ntype: Concept\ntitle: Oneway Y\n---\n# Y\n\nNo links.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	cli := cliOut(t, "lint", "--format", "json", dir)
	if !strings.Contains(cli, "one-way-link") {
		t.Fatal("fixture has no one-way-link finding; the control proves nothing")
	}
	assertMatchesCLI(t, s.toolCall("okf_lint", nil), cli)
}

// Parity, okf_search: `okfctl search --format json [--field F] <query> <dir>`
// for the default field, a named field, a query that looks like a flag, and
// a query with no match.
func TestMCP_SearchEqualsCLI(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	for _, tc := range []struct {
		args map[string]any
		cli  []string
	}{
		{map[string]any{"query": "wine"}, []string{"search", "--format", "json", "wine", dir}},
		{map[string]any{"query": "acid", "field": "title"}, []string{"search", "--format", "json", "--field", "title", "acid", dir}},
		{map[string]any{"query": "Concept", "field": "type"}, []string{"search", "--format", "json", "--field", "type", "Concept", dir}},
		{map[string]any{"query": "--strict"}, []string{"search", "--format", "json", "--", "--strict", dir}},
		{map[string]any{"query": "zzz-no-such-term"}, []string{"search", "--format", "json", "zzz-no-such-term", dir}},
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

// A field the CLI refuses is the CLI's own error envelope (unknown_field),
// returned with isError, and it is what the CLI prints.
func TestMCP_SearchUnknownFieldIsCLIErrorEnvelope(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	r := s.toolCall("okf_search", map[string]any{"query": "wine", "field": "nope"})
	if r["isError"] != true {
		t.Fatalf("isError = %v, want true", r["isError"])
	}
	cli := cliOut(t, "search", "--format", "json", "--field", "nope", "wine", dir)
	assertMatchesCLI(t, r, cli)
	if r["structuredContent"].(map[string]any)["error"].(map[string]any)["code"] != "unknown_field" {
		t.Fatalf("error envelope = %v, want code unknown_field", r["structuredContent"])
	}
}

// Parity, okf_stats: the GET /api/v1/stats body for the same bundle, with the
// clock pinned so generated_at matches.
func TestMCP_StatsEqualsAPI(t *testing.T) {
	t.Setenv(clock.EnvVar, "1797000000")
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	r := s.toolCall("okf_stats", nil)
	if r["isError"] == true {
		t.Fatalf("okf_stats isError: %v", r)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	apiserver.NewHandler(b, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil))
	assertMatchesCLI(t, r, rec.Body.String())
}

// buildHashIndex writes .okfctl/index.db for dir with the offline hash
// embedder, as `okfctl-search index build` does.
func buildHashIndex(t *testing.T, dir string) search.Embedder {
	t.Helper()
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := search.NewHashEmbedder()
	st := search.BuildIndex(b, e, nil)
	if err := os.MkdirAll(filepath.Join(dir, ".okfctl"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.Save(filepath.Join(dir, ".okfctl", "index.db")); err != nil {
		t.Fatal(err)
	}
	return e
}

// Parity, okf_semantic_search: the GET /api/v1/search body for the same
// bundle, embedder, and parameters, including filters (OKF v0.3 section 4.1
// type and tags), decay, and the lexical gate.
func TestMCP_SemanticSearchEqualsAPI(t *testing.T) {
	t.Setenv(clock.EnvVar, "1797000000")
	dir := mcpBundle(t)
	e := buildHashIndex(t, dir)
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := apiserver.NewHandler(b, e)
	s := startMCP(t, "mcp", "serve", "--embedder", "hash", dir)
	s.legacyInit()
	for _, tc := range []struct {
		args  map[string]any
		query url.Values
	}{
		{map[string]any{"query": "wine acidity"}, url.Values{"q": {"wine acidity"}}},
		{map[string]any{"query": "wine", "k": 2}, url.Values{"q": {"wine"}, "k": {"2"}}},
		{map[string]any{"query": "wine", "type": []any{"Concept"}, "not_path": []any{"notes/"}},
			url.Values{"q": {"wine"}, "type": {"Concept"}, "not-path": {"notes/"}}},
		{map[string]any{"query": "wine", "half_life": 30, "min_recency_weight": 0.5, "min_relevance": 0.01},
			url.Values{"q": {"wine"}, "half_life": {"30"}, "min_recency_weight": {"0.5"}, "min_relevance": {"0.01"}}},
		// The deprecated argument name answers what the route answers for
		// the new parameter name.
		{map[string]any{"query": "wine", "half_life": 30, "decay_floor": 0.5},
			url.Values{"q": {"wine"}, "half_life": {"30"}, "min_recency_weight": {"0.5"}}},
		// Both names: the new one wins, as on the route.
		{map[string]any{"query": "wine", "half_life": 30, "decay_floor": 0.9, "min_recency_weight": 0},
			url.Values{"q": {"wine"}, "half_life": {"30"}, "decay_floor": {"0.9"}, "min_recency_weight": {"0"}}},
		{map[string]any{"query": "tannin wine", "lexical_gate": true}, url.Values{"q": {"tannin wine"}, "lexical_gate": {"true"}}},
	} {
		t.Run(tc.query.Encode(), func(t *testing.T) {
			r := s.toolCall("okf_semantic_search", tc.args)
			if r["isError"] == true {
				t.Fatalf("isError: %v", r)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/search?"+tc.query.Encode(), nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("route = %d: %s", rec.Code, rec.Body.String())
			}
			assertMatchesCLI(t, r, rec.Body.String())
		})
	}
}

// A value the route refuses with 400 is a tool execution error carrying the
// route's own message; so is a missing index (the route's 503 message).
func TestMCP_SemanticSearchRouteErrors(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", "--embedder", "hash", dir)
	s.legacyInit()
	r := s.toolCall("okf_semantic_search", map[string]any{"query": "wine"})
	if r["isError"] != true || !strings.HasPrefix(toolText(t, r), "no index at ") {
		t.Fatalf("no index: %v, want isError with the route's build hint", r)
	}
	buildHashIndex(t, dir)
	for args, want := range map[string]string{
		`{"query":"wine","min_recency_weight":2}`: `"min_recency_weight" must be in [0, 1]`,
		`{"query":"wine","decay_floor":2}`:        `"min_recency_weight" must be in [0, 1]`,
		`{"query":"wine","k":-1}`:                 `"k" must be a non-negative integer`,
		`{"query":"wine","half_life":-1}`:         `"half_life" must be a non-negative number of days`,
		`{"query":"wine","min_relevance":-1}`:     `"min_relevance" must be a non-negative number`,
		`{"query":""}`:                            `missing required query parameter "q"`,
	} {
		var a map[string]any
		_ = json.Unmarshal([]byte(args), &a)
		r := s.toolCall("okf_semantic_search", a)
		if r["isError"] != true || toolText(t, r) != want {
			t.Errorf("%s: got %v, want isError %q", args, r, want)
		}
	}
}

// Arguments that fail a tool's input schema are a tool execution error
// (isError), not a protocol error, as the 2026-07-28 tools section asks.
func TestMCP_BadArgumentsAreToolErrors(t *testing.T) {
	s := startMCP(t, "mcp", "serve", "--embedder", "hash", mcpBundle(t))
	s.legacyInit()
	for name, args := range map[string]map[string]any{
		"okf_search":          {},
		"okf_lint":            {"strict": true},
		"okf_graph":           {"format": "dot"},
		"okf_semantic_search": {"query": "wine", "k": "five"},
	} {
		resp := s.call("tools/call", map[string]any{"name": name, "arguments": args})
		if _, isErr := resp["error"]; isErr {
			t.Errorf("%s %v: protocol error %v, want a tool result with isError", name, args, resp["error"])
			continue
		}
		if r := result(t, resp); r["isError"] != true {
			t.Errorf("%s %v: isError = %v, want true", name, args, r["isError"])
		}
	}
}

// A failure the CLI prints as an error envelope (here bundle_not_found) is a
// tool result with isError whose structuredContent is that envelope. The
// server starts without a bundle, as the CLI loads per invocation.
func TestMCP_MissingBundleIsCLIErrorEnvelope(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	r := s.toolCall("okf_lint", nil)
	if r["isError"] != true {
		t.Fatalf("isError = %v, want true", r["isError"])
	}
	assertMatchesCLI(t, r, cliOut(t, "lint", "--format", "json", dir))
	if r["structuredContent"].(map[string]any)["error"].(map[string]any)["code"] != "bundle_not_found" {
		t.Fatalf("got %v, want code bundle_not_found", r["structuredContent"])
	}
	st := s.toolCall("okf_stats", nil)
	if st["isError"] != true || !strings.Contains(toolText(t, st), "load bundle") {
		t.Fatalf("okf_stats on a missing bundle = %v, want isError naming the load failure", st)
	}
}

// Protocol errors carry the JSON-RPC and MCP codes ADR 0009 decision 6
// names: -32700 for a line that isn't JSON, -32600 for JSON that isn't a
// request, -32601 for an unknown method, -32602 for an unknown tool, and
// -32022 for a protocol version the server doesn't speak. None of them ends
// the server: a good request after each is still answered.
func TestMCP_ProtocolErrorCodes(t *testing.T) {
	s := startMCP(t, "mcp", "serve", mcpBundle(t))
	s.legacyInit()

	s.send("{not json")
	if c := errorCode(t, s.recv()); c != -32700 {
		t.Errorf("bad JSON: code %d, want -32700", c)
	}
	s.send(`{"jsonrpc":"2.0","id":99}`)
	if c := errorCode(t, s.recv()); c != -32600 {
		t.Errorf("not a request: code %d, want -32600", c)
	}
	if c := errorCode(t, s.call("no/such/method", map[string]any{})); c != -32601 {
		t.Errorf("unknown method: code %d, want -32601", c)
	}
	if c := errorCode(t, s.call("tools/call", map[string]any{"name": "okf_validate"})); c != -32602 {
		t.Errorf("unknown tool: code %d, want -32602", c)
	}
	m := meta2026()
	m["io.modelcontextprotocol/protocolVersion"] = "1999-01-01"
	if c := errorCode(t, s.call("tools/list", map[string]any{"_meta": m})); c != -32022 {
		t.Errorf("unsupported version: code %d, want -32022", c)
	}
	// Still serving.
	if got := toolNames(result(t, s.call("tools/list", nil))); len(got) != 5 {
		t.Errorf("after the errors, tools/list = %v", got)
	}
}

// treeHash hashes every file under dir (path, mode, and bytes), so any write,
// create, or delete changes it.
func treeHash(t *testing.T, dir string) string {
	t.Helper()
	h := sha256.New()
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	for _, p := range paths {
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(dir, p)
		fmt.Fprintf(h, "%s %v %d\n", rel, fi.Mode(), fi.ModTime().UnixNano())
		if fi.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Read-only: calling every tool, successes and failures, leaves the bundle
// tree (paths, modes, mtimes, bytes) unchanged.
func TestMCP_EveryToolLeavesBundleUnchanged(t *testing.T) {
	dir := mcpBundle(t)
	buildHashIndex(t, dir)
	before := treeHash(t, dir)
	s := startMCP(t, "mcp", "serve", "--embedder", "hash", dir)
	s.legacyInit()
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"okf_graph", nil},
		{"okf_lint", nil},
		{"okf_search", map[string]any{"query": "wine"}},
		{"okf_search", map[string]any{"query": "wine", "field": "nope"}},
		{"okf_semantic_search", map[string]any{"query": "wine", "lexical_gate": true, "half_life": 10}},
		{"okf_semantic_search", map[string]any{"query": "wine", "min_recency_weight": 9}},
		{"okf_stats", nil},
		{"okf_node", map[string]any{"path": "wine/oak.md"}},
		{"okf_node", map[string]any{"path": "../escape.md"}},
		{"okf_node", map[string]any{"path": "index.md"}},
	} {
		s.toolCall(c.name, c.args)
	}
	if after := treeHash(t, dir); after != before {
		t.Fatal("the bundle tree changed after calling every tool")
	}
}

// Closing stdin ends the server with exit status 0, and a response owed when
// stdin closed is still written: piping one request in prints its answer.
func TestMCP_EOFExitsZeroAfterAnswering(t *testing.T) {
	dir := mcpBundle(t)
	root := NewRootCmd()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"okf_lint"}}` + "\n")
	var out, errb bytes.Buffer
	root.SetIn(in)
	root.SetOut(&out)
	root.SetErr(&errb)
	done := make(chan error, 1)
	go func() { done <- runRoot(root, []string{"mcp", "serve", dir}) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("mcp serve at EOF returned %v, want nil (exit 0); stderr:\n%s", err, errb.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("mcp serve did not exit at EOF")
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout has %d lines, want the two responses:\n%s", len(lines), out.String())
	}
	var last map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &last); err != nil || last["id"] != float64(2) {
		t.Fatalf("last stdout line = %s, want the okf_lint response", lines[1])
	}
}

// stdout carries protocol messages only: the note a bundle load prints about
// a skipped vendored directory goes to stderr, never into the JSON-RPC stream.
func TestMCP_LoadNotesGoToStderr(t *testing.T) {
	dir := mcpBundle(t)
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "node_modules", "pkg", "x.md"), []byte("# x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	s.toolCall("okf_graph", nil) // recv fails on any non-JSON-RPC stdout line
	s.toolCall("okf_stats", nil)
	if !strings.Contains(s.stderr.String(), "note: skipped 1 vendored/derived directory") {
		t.Fatalf("stderr = %q, want the skipped-directory note", s.stderr.String())
	}
}

// --no-ignore reaches every tool, as on every read command.
func TestMCP_NoIgnoreReachesTools(t *testing.T) {
	dir := mcpBundle(t)
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "node_modules", "v.md"), []byte("---\ntype: Concept\ntitle: Vendored\n---\n# V\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := startMCP(t, "mcp", "serve", "--no-ignore", dir)
	s.legacyInit()
	assertMatchesCLI(t, s.toolCall("okf_graph", nil), cliOut(t, "graph", "export", "--no-ignore", dir))
	assertMatchesCLI(t, s.toolCall("okf_search", map[string]any{"query": "Vendored"}),
		cliOut(t, "search", "--format", "json", "--no-ignore", "Vendored", dir))
	if !strings.Contains(toolText(t, s.toolCall("okf_graph", nil)), "node_modules/v.md") {
		t.Fatal("--no-ignore did not reach okf_graph")
	}
}

// A misconfigured embedder fails at startup with the shared resolver's
// message, before serving anything.
func TestMCP_BadEmbedderFailsAtStartup(t *testing.T) {
	_, _, err := runMachine(t, "mcp", "serve", "--embedder", "nope", mcpBundle(t))
	if err == nil || !strings.Contains(err.Error(), `unknown embedder "nope"`) {
		t.Fatalf("err = %v, want the unknown-embedder error", err)
	}
	t.Setenv("OKFCTL_CONFIG_HOME", t.TempDir())
	_, _, err = runMachine(t, "mcp", "serve", "--embedder", "model2vec", mcpBundle(t))
	if err == nil || !strings.Contains(err.Error(), "--model-path") {
		t.Fatalf("err = %v, want the model-path hint", err)
	}
}

// --model-path without --embedder would silently do nothing, so it's a usage
// error.
func TestMCP_ModelPathNeedsEmbedder(t *testing.T) {
	_, _, err := runMachine(t, "mcp", "serve", "--model-path", "/x", mcpBundle(t))
	if err == nil || !strings.Contains(err.Error(), "--embedder") {
		t.Fatalf("err = %v, want a usage error naming --embedder", err)
	}
}

// The mcp group is a front door people are meant to find: visible in --help.
func TestMCP_VisibleInHelp(t *testing.T) {
	out, _, err := runMachine(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "\n  mcp ") {
		t.Fatalf("okfctl --help does not list mcp:\n%s", out)
	}
	sub, _, err := runMachine(t, "mcp", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sub, "\n  serve ") {
		t.Fatalf("okfctl mcp --help does not list serve:\n%s", sub)
	}
}
