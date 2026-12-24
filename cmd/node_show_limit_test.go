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
	"sort"
	"strconv"
	"strings"
	"testing"
)

// limitBody mixes one-, two-, three-, and four-byte UTF-8 characters with
// JSON-escaped ones, so a byte cut that ignored character boundaries would
// show up as U+FFFD in the JSON and the pages would not join back up.
const limitBody = "# Größe\n\nTannin \"grip\" <b> & 日本語 wine 🍷🍷 end.\n"

// limitFixture is a bundle with one node whose body is limitBody.
func limitFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "index.md"), "# Index\n")
	mustWrite(t, filepath.Join(root, "wine", "big.md"), "---\ntype: Reference\ntitle: Big\ntags: [a, b]\n---\n"+limitBody)
	return root
}

// nodeData runs node show --format json with extra flags and returns the
// data member, after checking the output validates closed against the
// committed schema.
func nodeData(t *testing.T, root string, flags ...string) map[string]any {
	t.Helper()
	args := append([]string{"node", "show", "--bundle", root, "--format", "json"}, flags...)
	args = append(args, "--", "wine/big")
	out, _, err := runMachine(t, args...)
	if err != nil {
		t.Fatalf("node show %v: %v\n%s", flags, err, out)
	}
	if errs := parseGenerated(t, "node show").ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
		t.Fatalf("output fails the node show schema:\n%s\n%s", strings.Join(errs, "\n"), out)
	}
	return decodeAny(t, out).(map[string]any)["data"].(map[string]any)
}

// Positive control: paging with --limit and --offset returns every slice
// within the limit, reports body_bytes, truncated, and next_offset, keeps
// the frontmatter whole on every page, and the slices join back into the
// body byte for byte, at every limit from 1 to past the end.
func TestNodeShow_LimitPagesReconstructBody(t *testing.T) {
	root := limitFixture(t)
	full := nodeData(t, root)
	for limit := 1; limit <= len(limitBody)+2; limit++ {
		var got strings.Builder
		offset, pages := 0, 0
		for {
			d := nodeData(t, root, "--limit", strconv.Itoa(limit), "--offset", strconv.Itoa(offset))
			pages++
			if pages > len(limitBody)+1 {
				t.Fatalf("limit %d: paging never finished", limit)
			}
			body := d["body"].(string)
			// A page holds at most limit bytes, except that it always holds
			// at least one whole character so paging moves forward.
			if len(body) > limit && len([]rune(body)) != 1 {
				t.Fatalf("limit %d offset %d: %d bytes returned", limit, offset, len(body))
			}
			if strings.ContainsRune(body, '\uFFFD') {
				t.Fatalf("limit %d offset %d: a character was split: %q", limit, offset, body)
			}
			if d["body_bytes"] != float64(len(limitBody)) {
				t.Fatalf("body_bytes = %v, want %d", d["body_bytes"], len(limitBody))
			}
			if !reflect.DeepEqual(d["frontmatter"], full["frontmatter"]) || d["path"] != full["path"] || d["type"] != full["type"] {
				t.Fatalf("limit %d: path, type, or frontmatter differs from the unlimited read", limit)
			}
			got.WriteString(body)
			if d["truncated"] == false {
				if _, ok := d["next_offset"]; ok {
					t.Fatalf("next_offset present on the last page: %v", d)
				}
				break
			}
			if d["truncated"] != true {
				t.Fatalf("truncated = %v", d["truncated"])
			}
			next := int(d["next_offset"].(float64))
			if next != offset+len(body) {
				t.Fatalf("next_offset = %d, want %d", next, offset+len(body))
			}
			offset = next
		}
		if got.String() != limitBody {
			t.Fatalf("limit %d: pages join to %q, want %q", limit, got.String(), limitBody)
		}
	}
}

// Negative control: with no --limit and no --offset (or both 0) the output
// is byte-identical to the read before the flags existed, and data holds
// exactly path, type, frontmatter, and body.
func TestNodeShow_NoLimitLeavesOutputAlone(t *testing.T) {
	root := limitFixture(t)
	base := cliOut(t, "node", "show", "--bundle", root, "--format", "json", "--", "wine/big")
	for _, flags := range [][]string{{"--limit", "0"}, {"--offset", "0"}, {"--limit=0", "--offset=0"}} {
		args := append([]string{"node", "show", "--bundle", root, "--format", "json"}, flags...)
		if got := cliOut(t, append(args, "--", "wine/big")...); got != base {
			t.Fatalf("%v moved the output:\n got %s\nwant %s", flags, got, base)
		}
	}
	data := decodeAny(t, base).(map[string]any)["data"].(map[string]any)
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if want := []string{"body", "frontmatter", "path", "type"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("data keys = %v, want %v", keys, want)
	}
	text, _ := runOKF(t, "node", "show", "wine/big", "--bundle", root)
	textLimit0, _ := runOKF(t, "node", "show", "wine/big", "--bundle", root, "--limit", "0")
	if text != textLimit0 {
		t.Fatalf("--limit 0 moved the text output")
	}
}

// A limit at or past the end cuts nothing but still reports body_bytes and
// truncated false, so a caller that asked never has to guess.
func TestNodeShow_LimitNoCut(t *testing.T) {
	root := limitFixture(t)
	d := nodeData(t, root, "--limit", strconv.Itoa(len(limitBody)))
	if d["body"] != limitBody || d["truncated"] != false || d["body_bytes"] != float64(len(limitBody)) {
		t.Fatalf("data = %v", d)
	}
	if _, ok := d["next_offset"]; ok {
		t.Fatalf("next_offset present with nothing cut: %v", d)
	}
	// --offset alone returns the rest of the body.
	d = nodeData(t, root, "--offset", "2")
	if d["body"] != limitBody[2:] || d["truncated"] != false {
		t.Fatalf("--offset 2: %v", d)
	}
	// An offset at the end is an empty page, not an error.
	d = nodeData(t, root, "--offset", strconv.Itoa(len(limitBody)))
	if d["body"] != "" || d["truncated"] != false {
		t.Fatalf("offset at end: %v", d)
	}
}

// A negative limit or offset, an offset past the end, and an offset inside a
// multi-byte character are usage errors, in the envelope and in text.
func TestNodeShow_LimitUsageErrors(t *testing.T) {
	root := limitFixture(t)
	mid := strconv.Itoa(strings.Index(limitBody, "ö") + 1)
	for _, flags := range [][]string{
		{"--limit", "-1"},
		{"--offset", "-1"},
		{"--offset", strconv.Itoa(len(limitBody) + 1)},
		{"--offset", mid},
	} {
		args := append([]string{"node", "show", "--bundle", root, "--format", "json"}, flags...)
		out, _, err := runMachine(t, append(args, "--", "wine/big")...)
		if err == nil {
			t.Fatalf("%v: no error\n%s", flags, out)
		}
		e := decodeAny(t, out).(map[string]any)["error"].(map[string]any)
		if e["code"] != "usage" {
			t.Fatalf("%v: code = %v, want usage", flags, e["code"])
		}
		targs := append([]string{"node", "show", "--bundle", root}, flags...)
		if _, err := runOKF(t, append(targs, "--", "wine/big")...); err == nil {
			t.Fatalf("%v: text mode accepted it", flags)
		}
	}
}

// Text mode prints the slice as the body and, when bytes remain, a note on
// stderr naming the offset to continue from.
func TestNodeShow_LimitTextNote(t *testing.T) {
	root := limitFixture(t)
	out, errOut, err := runMachine(t, "node", "show", "--bundle", root, "--limit", "8", "--", "wine/big")
	if err != nil {
		t.Fatal(err)
	}
	if want := "path: wine/big.md\ntype: Reference\n\n# Größ\n"; out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
	want := "note: showing 8 of " + strconv.Itoa(len(limitBody)) + " body bytes from offset 0; continue with --offset 8\n"
	if errOut != want {
		t.Fatalf("stderr = %q, want %q", errOut, want)
	}
	_, errOut, _ = runMachine(t, "node", "show", "--bundle", root, "--limit", "1000", "--", "wine/big")
	if errOut != "" {
		t.Fatalf("note printed with nothing cut: %q", errOut)
	}
}

// okf_node lists offset and limit as optional integers with no default or
// minimum, still requiring only path.
func TestMCP_NodeLimitInputSchema(t *testing.T) {
	s := startMCP(t, "mcp", "serve", mcpBundle(t))
	s.legacyInit()
	in := toolsByName(result(t, s.call("tools/list", nil)))["okf_node"]["inputSchema"].(map[string]any)
	props := in["properties"].(map[string]any)
	for _, k := range []string{"offset", "limit"} {
		p, ok := props[k].(map[string]any)
		if !ok || p["type"] != "integer" {
			t.Fatalf("%s = %v, want an integer property", k, props[k])
		}
		if _, ok := p["default"]; ok {
			t.Errorf("%s declares a default", k)
		}
		if _, ok := p["minimum"]; ok {
			t.Errorf("%s declares a minimum", k)
		}
	}
	if !reflect.DeepEqual(in["required"], []any{"path"}) || in["additionalProperties"] != false {
		t.Errorf("inputSchema = %v", in)
	}
}

// Parity: okf_node with offset and limit is node show --format json with the
// same flags, byte for byte, errors included; without them it is unchanged.
func TestMCP_NodeLimitEqualsCLI(t *testing.T) {
	root := limitFixture(t)
	s := startMCP(t, "mcp", "serve", root)
	s.legacyInit()
	for _, c := range []struct {
		args  map[string]any
		flags []string
	}{
		{map[string]any{"path": "wine/big", "limit": 10}, []string{"--limit=10"}},
		{map[string]any{"path": "wine/big", "limit": 10, "offset": 9}, []string{"--offset=9", "--limit=10"}},
		{map[string]any{"path": "wine/big", "offset": 3}, []string{"--offset=3"}},
		{map[string]any{"path": "wine/big", "limit": -1}, []string{"--limit=-1"}},
		{map[string]any{"path": "wine/big", "offset": 100000}, []string{"--offset=100000"}},
		{map[string]any{"path": "wine/big"}, nil},
	} {
		r := s.toolCall("okf_node", c.args)
		args := append([]string{"node", "show", "--format", "json", "--bundle", root}, c.flags...)
		assertMatchesCLI(t, r, cliOut(t, append(args, "--", "wine/big")...))
	}
}
