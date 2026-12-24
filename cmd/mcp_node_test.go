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
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// okf_node is listed with the read-only annotations, the committed node show
// schema as its outputSchema, and a closed input object that requires path.
func TestMCP_NodeToolListed(t *testing.T) {
	s := startMCP(t, "mcp", "serve", mcpBundle(t))
	s.legacyInit()
	tools := toolsByName(result(t, s.call("tools/list", nil)))
	tool, ok := tools["okf_node"]
	if !ok {
		t.Fatalf("okf_node not listed: %v", tools)
	}
	want, err := GenerateSchema("node show")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tool["outputSchema"], decodeJSON(t, string(want))) {
		t.Error("okf_node outputSchema is not the committed node show schema")
	}
	in := tool["inputSchema"].(map[string]any)
	if !reflect.DeepEqual(in["required"], []any{"path"}) || in["additionalProperties"] != false {
		t.Errorf("okf_node inputSchema = %v, want a closed object requiring path", in)
	}
}

// Parity, okf_node: the text block is `okfctl node show --format json
// --bundle <dir> -- <path>` byte for byte, and structuredContent decodes to
// the same value. The node read is real: its frontmatter and body come back.
func TestMCP_NodeEqualsCLI(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	for _, p := range []string{"wine/oak.md", "wine/oak", "notes/body.md"} {
		t.Run(p, func(t *testing.T) {
			r := s.toolCall("okf_node", map[string]any{"path": p})
			if r["isError"] == true {
				t.Fatalf("okf_node isError: %v", r)
			}
			assertMatchesCLI(t, r, cliOut(t, "node", "show", "--format", "json", "--bundle", dir, "--", p))
		})
	}
	r := s.toolCall("okf_node", map[string]any{"path": "wine/oak.md"})
	data := r["structuredContent"].(map[string]any)["data"].(map[string]any)
	fm := data["frontmatter"].(map[string]any)
	if fm["title"] != "Oak" || fm["epistemic"] != "verified" || data["type"] != "Reference" {
		t.Errorf("frontmatter = %v", fm)
	}
	if !strings.Contains(data["body"].(string), "Oak barrels add tannin to red wine") {
		t.Errorf("body = %q", data["body"])
	}
}

// Negative control: a nested path and a path with spaces read normally over
// MCP, and match the CLI.
func TestMCP_NodeNestedAndSpacedPaths(t *testing.T) {
	root, _ := showFixture(t)
	s := startMCP(t, "mcp", "serve", root)
	s.legacyInit()
	for _, p := range []string{"deep/a/b/c/leaf.md", "my notes/first draft.md", "my notes/first draft"} {
		t.Run(p, func(t *testing.T) {
			r := s.toolCall("okf_node", map[string]any{"path": p})
			if r["isError"] == true {
				t.Fatalf("isError: %v", r)
			}
			assertMatchesCLI(t, r, cliOut(t, "node", "show", "--format", "json", "--bundle", root, "--", p))
		})
	}
}

// Positive control (OKF v0.3 section 3.2 rule 5, section 11.2): ../, an
// absolute path, and a symlink out are refused as a tool error carrying the
// CLI's path_outside_bundle envelope, and nothing outside the root surfaces.
func TestMCP_NodeSection11_2_RefusesPathsOutsideTheBundle(t *testing.T) {
	root, outside := showFixture(t)
	mustSymlink(t, filepath.Join(outside, "secret.md"), filepath.Join(root, "linked.md"))
	mustSymlink(t, filepath.Join(outside, "sub"), filepath.Join(root, "ext"))
	before := treeHash(t, filepath.Dir(root))
	s := startMCP(t, "mcp", "serve", root)
	s.legacyInit()
	for _, p := range []string{"../x.md", "/etc/passwd", "linked.md", "ext/more.md", "wine/../../x.md"} {
		t.Run(p, func(t *testing.T) {
			r := s.toolCall("okf_node", map[string]any{"path": p})
			if r["isError"] != true {
				t.Fatalf("isError = %v, want true: %v", r["isError"], r)
			}
			if strings.Contains(toolText(t, r), outsideSecret) {
				t.Fatalf("content from outside the bundle surfaced: %s", toolText(t, r))
			}
			assertMatchesCLI(t, r, cliOut(t, "node", "show", "--format", "json", "--bundle", root, "--", p))
			if c := r["structuredContent"].(map[string]any)["error"].(map[string]any)["code"]; c != "path_outside_bundle" {
				t.Fatalf("code = %v, want path_outside_bundle", c)
			}
		})
	}
	if treeHash(t, filepath.Dir(root)) != before {
		t.Fatal("okf_node changed the tree")
	}
}

// A path that isn't a concept node is the CLI's node_not_found envelope, and
// a path that looks like a flag stays a path.
func TestMCP_NodeNotFoundIsCLIErrorEnvelope(t *testing.T) {
	dir := mcpBundle(t)
	s := startMCP(t, "mcp", "serve", dir)
	s.legacyInit()
	for _, p := range []string{"index.md", "nope", "--strict"} {
		r := s.toolCall("okf_node", map[string]any{"path": p})
		if r["isError"] != true {
			t.Fatalf("%s: isError = %v", p, r["isError"])
		}
		assertMatchesCLI(t, r, cliOut(t, "node", "show", "--format", "json", "--bundle", dir, "--", p))
		if c := r["structuredContent"].(map[string]any)["error"].(map[string]any)["code"]; c != "node_not_found" {
			t.Fatalf("%s: code = %v, want node_not_found", p, c)
		}
	}
}

// A call without path, or with one that isn't a string, fails the input
// schema: a tool error, not a protocol error.
func TestMCP_NodeBadArguments(t *testing.T) {
	s := startMCP(t, "mcp", "serve", mcpBundle(t))
	s.legacyInit()
	for _, args := range []map[string]any{{}, {"path": 3}, {"path": "a", "extra": true}} {
		r := s.toolCall("okf_node", args)
		if r["isError"] != true {
			t.Errorf("%v: isError = %v, want true", args, r["isError"])
		}
	}
}

// --no-ignore given to mcp serve reaches okf_node, as it reaches the other
// tools.
func TestMCP_NodeNoIgnore(t *testing.T) {
	root, _ := showFixture(t)
	mustWrite(t, filepath.Join(root, "node_modules", "pkg.md"), "---\ntype: Vendored\n---\nv\n")
	s := startMCP(t, "mcp", "serve", root)
	s.legacyInit()
	if r := s.toolCall("okf_node", map[string]any{"path": "node_modules/pkg.md"}); r["isError"] != true {
		t.Fatalf("pruned node read without --no-ignore: %v", r)
	}
	s2 := startMCP(t, "mcp", "serve", "--no-ignore", root)
	s2.legacyInit()
	r := s2.toolCall("okf_node", map[string]any{"path": "node_modules/pkg.md"})
	if r["isError"] == true {
		t.Fatalf("--no-ignore did not reach okf_node: %v", r)
	}
	assertMatchesCLI(t, r, cliOut(t, "node", "show", "--format", "json", "--no-ignore", "--bundle", root, "--", "node_modules/pkg.md"))
}
