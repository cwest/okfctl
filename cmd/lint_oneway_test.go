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

const lintIndex = "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n- [B](b.md)\n"

// oneWayBundle: a.md links b.md, b.md has no link back. Both are reachable
// from index.md, so no other check fires.
func oneWayBundle(t *testing.T) string {
	return writeLintFixture(t, map[string]string{
		"index.md": lintIndex,
		"a.md":     doc("Concept", "A", "See [b](b.md)."),
		"b.md":     doc("Concept", "B", "Body."),
	})
}

func lintJSON(t *testing.T, args ...string) ([]okf.LintFinding, error) {
	t.Helper()
	stdout, _, err := runOKFSplit(t, append([]string{"lint", "--json"}, args...)...)
	var fs []okf.LintFinding
	if jerr := json.Unmarshal([]byte(stdout), &fs); jerr != nil {
		t.Fatalf("lint --json output is not JSON: %v\n%s", jerr, stdout)
	}
	return fs, err
}

// AC1: --check one-way-link reports exactly the A->B pair, with from/to in JSON.
func TestLintCmd_OneWayLink_Fires(t *testing.T) {
	fs, err := lintJSON(t, "--check", "one-way-link", oneWayBundle(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 1 || fs[0].Check != "one-way-link" || fs[0].From != "a.md" || fs[0].To != "b.md" {
		t.Fatalf("want one a.md->b.md finding, got %+v", fs)
	}
	out, _ := runOKF(t, "lint", "--check", "one-way-link", oneWayBundle(t))
	if !strings.Contains(out, "one-way-link: a.md links to b.md, but b.md does not link back\n1 lint finding(s)") {
		t.Fatalf("human report:\n%s", out)
	}
}

// AC1 negative control: add B->A and the finding goes away.
func TestLintCmd_OneWayLink_ReciprocatedIsClean(t *testing.T) {
	dir := writeLintFixture(t, map[string]string{
		"index.md": lintIndex,
		"a.md":     doc("Concept", "A", "See [b](b.md)."),
		"b.md":     doc("Concept", "B", "See [a](a.md)."),
	})
	fs, err := lintJSON(t, "--check", "one-way-link", dir)
	if err != nil || len(fs) != 0 {
		t.Fatalf("want clean, got %+v err=%v", fs, err)
	}
}

// AC2: without the flag or config the check stays silent and the output is
// exactly what lint printed before the check existed.
func TestLintCmd_OneWayLink_OptInSilent(t *testing.T) {
	out, err := runOKF(t, "lint", oneWayBundle(t))
	if err != nil || out != "OK: no lint findings\n" {
		t.Fatalf("default lint must not run one-way-link; got err=%v out=%q", err, out)
	}
	// Existing-check output is unchanged: the orphan fixture's report is
	// byte-identical with and without the opt-in check off.
	got, _ := runOKF(t, "lint", orphanBundle(t))
	want := "orphan: c.md has no inbound links (unreachable by traversal)\n1 lint finding(s)\n"
	if got != want {
		t.Fatalf("default output drifted:\n got %q\nwant %q", got, want)
	}
	// JSON for non-one-way findings carries no from/to keys.
	stdout, _, _ := runOKFSplit(t, "lint", "--json", orphanBundle(t))
	if strings.Contains(stdout, `"from"`) || strings.Contains(stdout, `"to"`) {
		t.Fatalf("from/to must be omitted for other checks:\n%s", stdout)
	}
}

// AC2 config path: the .okf lint_checks key turns the check on.
func TestLintCmd_OneWayLink_SidecarEnables(t *testing.T) {
	dir := oneWayBundle(t)
	if err := os.WriteFile(filepath.Join(dir, ".okf"), []byte("lint_checks: one-way-link\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, _ := lintJSON(t, dir)
	if len(fs) != 1 || fs[0].Check != "one-way-link" {
		t.Fatalf("sidecar lint_checks must enable one-way-link, got %+v", fs)
	}
}

func TestLintCmd_UnknownCheckIsAnError(t *testing.T) {
	_, err := runOKF(t, "lint", "--check", "no-such-check", oneWayBundle(t))
	if err == nil || !strings.Contains(err.Error(), "no-such-check") || !strings.Contains(err.Error(), "one-way-link") {
		t.Fatalf("want error naming the bad check and the valid ones, got %v", err)
	}
	dir := oneWayBundle(t)
	if werr := os.WriteFile(filepath.Join(dir, ".okf"), []byte("lint_checks: typo-check\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	if _, err := runOKF(t, "lint", dir); err == nil || !strings.Contains(err.Error(), "typo-check") {
		t.Fatalf("want error naming the bad sidecar check, got %v", err)
	}
}

// AC3 through the CLI: an alternate-form backlink and a path-field backlink
// both reciprocate; a link to a missing file makes no finding.
func TestLintCmd_OneWayLink_AlternateFormsAndUnresolved(t *testing.T) {
	dir := writeLintFixture(t, map[string]string{
		"index.md": lintIndex + "- [C](c.md)\n",
		"a.md":     doc("Concept", "A", "See [b](b.md), [c](c.md), [ghost](ghost.md)."),
		"b.md":     doc("Concept", "B", "Back to [A][r].\n\n[r]: /a.md#top"),
		"c.md":     "---\ntype: Concept\ntitle: C\nsources:\n  - resource: /a.md\n---\n\n# C\n",
	})
	fs, err := lintJSON(t, "--check", "one-way-link", dir)
	if err != nil || len(findingsOf(fs, "one-way-link")) != 0 {
		t.Fatalf("want no one-way findings, got %+v err=%v", fs, err)
	}
}

// AC6: --strict fails on a one-way finding and passes a clean bundle.
func TestLintCmd_OneWayLink_Strict(t *testing.T) {
	if _, err := runOKF(t, "lint", "--strict", "--check", "one-way-link", oneWayBundle(t)); err == nil {
		t.Fatal("--strict must exit 1 on a one-way finding")
	}
	clean := writeLintFixture(t, map[string]string{
		"index.md": lintIndex,
		"a.md":     doc("Concept", "A", "See [b](b.md)."),
		"b.md":     doc("Concept", "B", "See [a](a.md)."),
	})
	if _, err := runOKF(t, "lint", "--strict", "--check", "one-way-link", clean); err != nil {
		t.Fatalf("--strict on a clean bundle must exit 0, got %v", err)
	}
}

func findingsOf(fs []okf.LintFinding, check string) []okf.LintFinding {
	var out []okf.LintFinding
	for _, f := range fs {
		if f.Check == check {
			out = append(out, f)
		}
	}
	return out
}

// sinceRepo builds a git bundle. At the commit tagged "base": old.md links
// keep.md one way, and stale.md is an orphan. After base: new.md links keep.md
// one way (and is listed in index.md), and fresh.md is a new orphan.
func sinceRepo(t *testing.T) string {
	t.Helper()
	dir := writeLintFixture(t, map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [Old](old.md)\n- [Keep](keep.md)\n",
		"old.md":   doc("Concept", "Old", "See [keep](keep.md)."),
		"keep.md":  doc("Concept", "Keep", "Body."),
		"stale.md": doc("Concept", "Stale", "Nobody links here."),
	})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "config", "tag.gpgsign", "false")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	git(t, dir, "tag", "base")
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("new.md", doc("Concept", "New", "See [keep](keep.md)."))
	write("fresh.md", doc("Concept", "Fresh", "Nobody links here either."))
	write("index.md", "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [Old](old.md)\n- [Keep](keep.md)\n- [New](new.md)\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "add new")
	return dir
}

func pairs(fs []okf.LintFinding) []string {
	var out []string
	for _, f := range fs {
		if f.Check == "one-way-link" {
			out = append(out, f.From+"->"+f.To)
		}
	}
	return out
}

func paths(fs []okf.LintFinding, check string) []string {
	var out []string
	for _, f := range fs {
		if f.Check == check {
			out = append(out, f.Path)
		}
	}
	return out
}

// AC4: --since base reports only the pair from the node added after base; the
// old pair shows up only without --since. The orphan check is filtered the
// same way.
func TestLintCmd_Since_ScopesFindings(t *testing.T) {
	dir := sinceRepo(t)

	all, _ := lintJSON(t, "--check", "one-way-link", dir)
	if got := strings.Join(pairs(all), ","); got != "new.md->keep.md,old.md->keep.md" {
		t.Fatalf("without --since want both pairs, got %q", got)
	}
	if got := strings.Join(paths(all, "orphan"), ","); got != "fresh.md,stale.md" {
		t.Fatalf("without --since want both orphans, got %q", got)
	}

	scoped, err := lintJSON(t, "--check", "one-way-link", "--since", "base", dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(pairs(scoped), ","); got != "new.md->keep.md" {
		t.Fatalf("--since base want only the new pair, got %q", got)
	}
	if got := strings.Join(paths(scoped, "orphan"), ","); got != "fresh.md" {
		t.Fatalf("--since base want only the new orphan, got %q", got)
	}
}

// --since counts a node added in the working tree and not yet committed.
func TestLintCmd_Since_IncludesUncommittedAndUntracked(t *testing.T) {
	dir := sinceRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "draft.md"), []byte(doc("Concept", "Draft", "Unlinked.")), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err := lintJSON(t, "--since", "HEAD", dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(paths(fs, "orphan"), ","); got != "draft.md" {
		t.Fatalf("want the untracked draft.md orphan only, got %q", got)
	}
}

// AC5: a ref git can't resolve is exit 1 naming the ref; never a full run.
func TestLintCmd_Since_BadRef(t *testing.T) {
	out, err := runOKF(t, "lint", "--since", "no-such-ref", sinceRepo(t))
	if err == nil || !strings.Contains(err.Error(), "no-such-ref") {
		t.Fatalf("want error naming the ref, got err=%v", err)
	}
	if strings.Contains(out, "lint finding") || strings.Contains(out, "OK:") {
		t.Fatalf("a bad ref must not print a report, got %q", out)
	}
	if _, err := runOKF(t, "lint", "--since", "--output=x", sinceRepo(t)); err == nil {
		t.Fatal("a ref starting with - must be rejected")
	}
}

// AC5: --since on a bundle outside any git repository is exit 1.
func TestLintCmd_Since_NotAGitRepo(t *testing.T) {
	dir := oneWayBundle(t)
	// Keep git from finding a repository above the temp dir (a temp dir under
	// a checkout would otherwise make this a git bundle).
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	_, err := runOKF(t, "lint", "--since", "HEAD", dir)
	if err == nil || !strings.Contains(err.Error(), "git") {
		t.Fatalf("want a not-a-git-repo error, got %v", err)
	}
}

// --min-backlinks: a node added since the ref with fewer inbound concept links
// than N gets a finding; an old node with the same count does not.
func TestLintCmd_MinBacklinks(t *testing.T) {
	dir := sinceRepo(t)
	fs, err := lintJSON(t, "--since", "base", "--min-backlinks", "1", dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(paths(fs, "min-backlinks"), ","); got != "fresh.md,new.md" {
		t.Fatalf("want fresh.md and new.md under min 1, got %q", got)
	}
	if _, err := runOKF(t, "lint", "--min-backlinks", "1", dir); err == nil || !strings.Contains(err.Error(), "--since") {
		t.Fatalf("--min-backlinks without --since must be an error, got %v", err)
	}
}
