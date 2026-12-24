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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/envelope"
)

// writeLimitFixture lays down five concepts that all mention "wine", linked
// in a star around hub.md, so both a lexical query and a neighborhood have
// more results than a small --limit.
func writeLimitFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"index.md":     "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [Hub](grape/hub.md)\n",
		"grape/hub.md": "---\ntype: Concept\ntitle: Hub\n---\n\n# Hub\n\nWine. [A](a.md) [B](b.md) [C](c.md) [D](d.md)\n",
		"grape/a.md":   "---\ntype: Concept\ntitle: A\n---\n\n# A\n\nWine a.\n",
		"grape/b.md":   "---\ntype: Concept\ntitle: B\n---\n\n# B\n\nWine b.\n",
		"grape/c.md":   "---\ntype: Concept\ntitle: C\n---\n\n# C\n\nWine c.\n",
		"grape/d.md":   "---\ntype: Concept\ntitle: D\n---\n\n# D\n\nWine d.\n",
		"other/far.md": "---\ntype: Concept\ntitle: Far\n---\n\n# Far\n\nNo match here. [D](../grape/d.md)\n",
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type limitEnvelope struct {
	Status string            `json:"status"`
	Data   []json.RawMessage `json:"data"`
	Total  *int              `json:"total"`
	Error  *envelope.Error   `json:"error"`
}

func decodeLimitEnvelope(t *testing.T, out string) limitEnvelope {
	t.Helper()
	var env limitEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("not an envelope: %v\n%s", err, out)
	}
	return env
}

// Positive control: --limit keeps the first N results in the usual order and
// the envelope's total says how many matched before the cut.
func TestSearchLimit_CutsAndReportsTotal(t *testing.T) {
	dir := writeLimitFixture(t)
	fullOut, _, err := runMachine(t, "search", "--format", "json", "wine", dir)
	if err != nil {
		t.Fatal(err)
	}
	full := decodeLimitEnvelope(t, fullOut)
	if len(full.Data) != 5 {
		t.Fatalf("fixture gives %d matches, want 5", len(full.Data))
	}
	out, _, err := runMachine(t, "search", "--format", "json", "--limit", "2", "wine", dir)
	if err != nil {
		t.Fatal(err)
	}
	env := decodeLimitEnvelope(t, out)
	if len(env.Data) != 2 || env.Total == nil || *env.Total != 5 {
		t.Fatalf("--limit 2: %d results, total %v; want 2 and 5\n%s", len(env.Data), env.Total, out)
	}
	for i := range env.Data {
		if string(env.Data[i]) != string(full.Data[i]) {
			t.Errorf("result %d = %s, want the unlimited result %s", i, env.Data[i], full.Data[i])
		}
	}
}

// Negative control: without --limit (or with --limit 0) the envelope has no
// total member and is byte-identical to the output before the flag existed.
func TestSearchLimit_AbsentOrZeroLeavesOutputAlone(t *testing.T) {
	dir := writeLimitFixture(t)
	plain, _, err := runMachine(t, "search", "--format", "json", "wine", dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, `"total"`) {
		t.Fatalf("an unlimited search printed total:\n%s", plain)
	}
	zero, _, err := runMachine(t, "search", "--format", "json", "--limit", "0", "wine", dir)
	if err != nil {
		t.Fatal(err)
	}
	if zero != plain {
		t.Fatalf("--limit 0 differs from no --limit\n got: %s\nwant: %s", zero, plain)
	}
}

// A limit at or above the match count cuts nothing, and total still says how
// many there were, so a caller never has to guess whether it saw them all.
func TestSearchLimit_AboveCountKeepsAllWithTotal(t *testing.T) {
	dir := writeLimitFixture(t)
	out, _, err := runMachine(t, "search", "--format", "json", "--limit", "50", "wine", dir)
	if err != nil {
		t.Fatal(err)
	}
	env := decodeLimitEnvelope(t, out)
	if len(env.Data) != 5 || env.Total == nil || *env.Total != 5 {
		t.Fatalf("--limit 50: %d results, total %v; want 5 and 5", len(env.Data), env.Total)
	}
}

func TestSearchLimit_NegativeIsUsageError(t *testing.T) {
	dir := writeLimitFixture(t)
	out, _, err := runMachine(t, "search", "--format", "json", "--limit", "-1", "wine", dir)
	if err == nil {
		t.Fatalf("--limit -1 succeeded:\n%s", out)
	}
	env := decodeLimitEnvelope(t, out)
	if env.Error == nil || env.Error.Code != envelope.CodeUsage {
		t.Fatalf("error = %+v, want code usage", env.Error)
	}
}

// --limit applies to --neighbors too, which sorts by depth first, so the cut
// keeps the closest nodes.
func TestSearchLimit_Neighbors(t *testing.T) {
	dir := writeLimitFixture(t)
	fullOut, _, err := runMachine(t, "search", "--format", "json", "--neighbors", "grape/hub.md", "--depth", "2", dir)
	if err != nil {
		t.Fatal(err)
	}
	full := decodeLimitEnvelope(t, fullOut)
	if len(full.Data) != 5 || full.Total != nil {
		t.Fatalf("unlimited neighbors: %d results, total %v; want 5 and none", len(full.Data), full.Total)
	}
	out, _, err := runMachine(t, "search", "--format", "json", "--neighbors", "grape/hub.md", "--depth", "2", "--limit", "3", dir)
	if err != nil {
		t.Fatal(err)
	}
	env := decodeLimitEnvelope(t, out)
	if len(env.Data) != 3 || env.Total == nil || *env.Total != 5 {
		t.Fatalf("--limit 3: %d results, total %v; want 3 and 5", len(env.Data), env.Total)
	}
	for i := range env.Data {
		if string(env.Data[i]) != string(full.Data[i]) {
			t.Errorf("neighbor %d = %s, want %s", i, env.Data[i], full.Data[i])
		}
	}
}

// Several bundles: the cut runs over the merged, sorted list, and total
// counts every bundle's matches.
func TestSearchLimit_MultiBundle(t *testing.T) {
	a, b := writeLimitFixture(t), writeLimitFixture(t)
	out, _, err := runMachine(t, "search", "--format", "json", "--limit", "7", "wine", a, b)
	if err != nil {
		t.Fatal(err)
	}
	env := decodeLimitEnvelope(t, out)
	if len(env.Data) != 7 || env.Total == nil || *env.Total != 10 {
		t.Fatalf("multi-bundle --limit 7: %d results, total %v; want 7 and 10", len(env.Data), env.Total)
	}
}

// Text output: --limit prints N lines, and a note on stderr says how many
// matched when some were cut. No note when nothing was cut.
func TestSearchLimit_TextNotesTheCutOnStderr(t *testing.T) {
	dir := writeLimitFixture(t)
	out, errOut, err := runMachine(t, "search", "--limit", "2", "wine", dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "\n"); n != 2 {
		t.Fatalf("text --limit 2 printed %d lines:\n%s", n, out)
	}
	if !strings.Contains(errOut, "showing 2 of 5") {
		t.Fatalf("stderr = %q, want a note naming 2 of 5", errOut)
	}
	_, errOut, err = runMachine(t, "search", "--limit", "5", "wine", dir)
	if err != nil {
		t.Fatal(err)
	}
	if errOut != "" {
		t.Fatalf("nothing was cut, but stderr = %q", errOut)
	}
}

// The legacy --json array has no envelope to carry total; --limit still cuts
// it, and without --limit its bytes don't move (the goldens hold that).
func TestSearchLimit_LegacyJSONCutsWithoutTotal(t *testing.T) {
	dir := writeLimitFixture(t)
	out, _, err := runMachine(t, "search", "--json", "--limit", "2", "wine", dir)
	if err != nil {
		t.Fatal(err)
	}
	var arr []json.RawMessage
	if err := json.Unmarshal([]byte(out), &arr); err != nil || len(arr) != 2 {
		t.Fatalf("--json --limit 2 = %s (err %v), want a 2-element array", out, err)
	}
}
