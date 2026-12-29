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

	"github.com/cwest/okfctl/internal/okf"
)

// staleSinceRepo builds a git bundle with a semantic index. a.md and b.md are
// indexed. old.md is committed at the "base" tag but was never indexed, so it
// is missing from the index and unchanged since base.
func staleSinceRepo(t *testing.T) string {
	t.Helper()
	dir := writeLintFixture(t, map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n- [B](b.md)\n",
		"a.md":     doc("Concept", "A", "See [b](b.md). grape tannin structure"),
		"b.md":     doc("Concept", "B", "See [a](a.md). oak barrel vanilla"),
	})
	buildTestIndex(t, dir)
	writeNode(t, dir, "old.md", doc("Concept", "Old", "See [a](a.md). never indexed"))
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".okfctl/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "config", "tag.gpgsign", "false")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	git(t, dir, "tag", "base")
	return dir
}

func writeNode(t *testing.T, dir, rel, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// staleMessages returns the messages of every stale-index finding.
func staleMessages(fs []okf.LintFinding) []string {
	var out []string
	for _, f := range findingsOf(fs, okf.CheckStaleIndex) {
		out = append(out, f.Message)
	}
	return out
}

// Positive control: a node added since the ref and absent from the index
// yields one stale-index finding naming only that node. The unchanged missing
// node stays out of scope.
func TestLintCmd_Since_KeepsStaleIndexForChangedNode(t *testing.T) {
	dir := staleSinceRepo(t)
	writeNode(t, dir, "new.md", doc("Concept", "New", "See [a](a.md). freshly added"))

	fs, err := lintJSON(t, "--semantic", "--since", "base", dir)
	if err != nil {
		t.Fatal(err)
	}
	msgs := staleMessages(fs)
	if len(msgs) != 1 {
		t.Fatalf("want one stale-index finding under --since, got %d: %+v", len(msgs), fs)
	}
	if !strings.Contains(msgs[0], "1 node(s)") || !strings.Contains(msgs[0], "new.md") {
		t.Errorf("want the finding to name new.md only, got %q", msgs[0])
	}
	if strings.Contains(msgs[0], "old.md") {
		t.Errorf("old.md did not change since base, got %q", msgs[0])
	}

	// Without --since the same finding names both missing nodes.
	all, _ := lintJSON(t, "--semantic", dir)
	full := staleMessages(all)
	if len(full) != 1 || !strings.Contains(full[0], "2 node(s)") ||
		!strings.Contains(full[0], "new.md") || !strings.Contains(full[0], "old.md") {
		t.Errorf("without --since want both missing nodes named, got %+v", full)
	}
}

// Negative controls: a missing node that did not change yields nothing, and a
// changed node that is indexed yields nothing.
func TestLintCmd_Since_StaleIndexSilentWhenChangedNodesIndexed(t *testing.T) {
	dir := staleSinceRepo(t)
	// a.md changed since base but is in the index; old.md is missing but
	// unchanged.
	writeNode(t, dir, "a.md", doc("Concept", "A", "See [b](b.md). grape tannin structure, edited"))

	fs, err := lintJSON(t, "--semantic", "--since", "base", dir)
	if err != nil {
		t.Fatal(err)
	}
	if msgs := staleMessages(fs); len(msgs) != 0 {
		t.Errorf("no changed node is missing from the index: want no stale-index, got %+v", msgs)
	}
}

// The kept finding reaches text, --format json (with its rule ID), and SARIF.
func TestLintCmd_Since_StaleIndexInEveryFormat(t *testing.T) {
	dir := staleSinceRepo(t)
	writeNode(t, dir, "new.md", doc("Concept", "New", "See [a](a.md). freshly added"))

	text, _ := runOKF(t, "lint", "--semantic", "--since", "base", dir)
	if !strings.Contains(text, "absent from the semantic index") || !strings.Contains(text, "new.md") {
		t.Errorf("text output lacks the stale-index finding:\n%s", text)
	}

	env, _ := runOKF(t, "lint", "--semantic", "--since", "base", "--format", "json", dir)
	var doc struct {
		Data []struct {
			Check   string `json:"check"`
			RuleID  string `json:"rule_id"`
			Message string `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(env), &doc); err != nil {
		t.Fatalf("decode envelope: %v\n%s", err, env)
	}
	found := false
	for _, f := range doc.Data {
		if f.Check == okf.CheckStaleIndex {
			found = true
			if f.RuleID != "okf/semantic/stale-index" {
				t.Errorf("want rule_id okf/semantic/stale-index, got %q", f.RuleID)
			}
		}
	}
	if !found {
		t.Errorf("--format json lacks the stale-index finding:\n%s", env)
	}

	log, _ := runSARIF(t, "--semantic", "--since", "base", dir)
	hits := 0
	for _, run := range log.Runs {
		for _, r := range run.Results {
			if r.RuleID == "okf/semantic/stale-index" {
				hits++
			}
		}
	}
	if hits != 1 {
		t.Errorf("want one SARIF stale-index result, got %d", hits)
	}
}
