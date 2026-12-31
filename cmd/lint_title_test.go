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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const titleIndex = "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n- [B](b.md)\n"

// qdoc is a concept with a quoted title, so ": " stays inside the string.
func qdoc(title string) string {
	return "---\ntype: Concept\ntitle: \"" + title + "\"\n---\n\n# T\n\nBody.\n"
}

func writeOkf(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".okf"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// titleBundle: a.md has a 61-rune title, b.md a subtitled one. Both are
// listed in index.md and link each other, so no default check fires.
func titleBundle(t *testing.T) string {
	return writeLintFixture(t, map[string]string{
		"index.md": titleIndex,
		"a.md":     strings.Replace(qdoc(strings.Repeat("a", 61)), "Body.", "See [b](b.md).", 1),
		"b.md":     strings.Replace(qdoc("k7 — project page"), "Body.", "See [a](a.md).", 1),
	})
}

// The .okf keys turn the checks on, with the limit the key gives.
func TestLintCmd_TitleChecks_SidecarEnables(t *testing.T) {
	dir := titleBundle(t)
	writeOkf(t, dir, "title_max_chars: 60\ntitle_subtitle: forbid\n")
	out, err := runOKF(t, "lint", dir)
	if err != nil {
		t.Fatal(err)
	}
	want := "title-length: a.md title is 61 characters, over the limit of 60\n" +
		"title-subtitle: b.md title has a subtitle after \" — \"; the rest belongs in description\n" +
		"2 lint finding(s)\n"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
	stdout, _, err := runOKFSplit(t, "lint", "--format", "json", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{`"rule_id": "okf/hygiene/title-length"`, `"rule_id": "okf/hygiene/title-subtitle"`} {
		if !strings.Contains(stdout, id) {
			t.Fatalf("JSON missing %s:\n%s", id, stdout)
		}
	}
	// The limit comes from the key: at 61 the same title is clean.
	writeOkf(t, dir, "title_max_chars: 61\n")
	if out, _ := runOKF(t, "lint", dir); out != "OK: no lint findings\n" {
		t.Fatalf("limit 61: got %q", out)
	}
}

// --check turns each on for one run; title-length with no key uses 60.
func TestLintCmd_TitleChecks_FlagEnables(t *testing.T) {
	dir := titleBundle(t)
	fs, err := lintJSON(t, "--check", "title-length", dir)
	if err != nil || len(fs) != 1 || fs[0].Check != "title-length" || fs[0].Path != "a.md" {
		t.Fatalf("--check title-length: got %+v err=%v", fs, err)
	}
	fs, err = lintJSON(t, "--check", "title-subtitle", dir)
	if err != nil || len(fs) != 1 || fs[0].Check != "title-subtitle" || fs[0].Path != "b.md" {
		t.Fatalf("--check title-subtitle: got %+v err=%v", fs, err)
	}
}

// Negative control: with no key and no flag, lint prints exactly what it
// printed before the checks existed, in text and in JSON.
func TestLintCmd_TitleChecks_OffWithoutKey(t *testing.T) {
	dir := titleBundle(t)
	if out, err := runOKF(t, "lint", dir); err != nil || out != "OK: no lint findings\n" {
		t.Fatalf("got err=%v out=%q", err, out)
	}
	if stdout, _, err := runOKFSplit(t, "lint", "--json", dir); err != nil || stdout != "[]\n" {
		t.Fatalf("got err=%v out=%q", err, stdout)
	}
	// title_subtitle: allow is the same as no key.
	writeOkf(t, dir, "title_subtitle: allow\n")
	if out, err := runOKF(t, "lint", dir); err != nil || out != "OK: no lint findings\n" {
		t.Fatalf("allow: got err=%v out=%q", err, out)
	}
}

// --strict-rules 'okf/hygiene/title*' makes them a gate; plain lint exits 0.
func TestLintCmd_TitleChecks_StrictRules(t *testing.T) {
	dir := titleBundle(t)
	writeOkf(t, dir, "title_max_chars: 60\ntitle_subtitle: forbid\n")
	if _, err := runOKF(t, "lint", dir); err != nil {
		t.Fatalf("advisory run must exit 0: %v", err)
	}
	if _, err := runOKF(t, "lint", "--strict-rules", "okf/hygiene/title*", dir); err == nil {
		t.Fatal("--strict-rules okf/hygiene/title* must exit 1")
	}
}

// A value okfctl can't read is an error, never a gate quietly turned off.
func TestLintCmd_TitleChecks_BadSidecarValue(t *testing.T) {
	dir := titleBundle(t)
	writeOkf(t, dir, "title_max_chars: sixty\n")
	if _, err := runOKF(t, "lint", dir); err == nil || !strings.Contains(err.Error(), "title_max_chars") {
		t.Fatalf("want an error naming the key, got %v", err)
	}
}

// --since keeps only title findings on changed nodes.
func TestLintCmd_TitleChecks_Since(t *testing.T) {
	dir := writeLintFixture(t, map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [Old](old.md)\n- [New](new.md)\n",
		"old.md":   strings.Replace(qdoc("Old: a subtitle"), "Body.", "See [new](new.md).", 1),
		"new.md":   strings.Replace(qdoc("New"), "Body.", "See [old](old.md).", 1),
		".okf":     "title_subtitle: forbid\n",
	})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "config", "tag.gpgsign", "false")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	git(t, dir, "tag", "base")
	if err := os.WriteFile(filepath.Join(dir, "new.md"), []byte(strings.Replace(qdoc("New; changed"), "Body.", "See [old](old.md).", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err := lintJSON(t, "--since", "base", dir)
	if err != nil || len(fs) != 1 || fs[0].Path != "new.md" || fs[0].Check != "title-subtitle" {
		t.Fatalf("want only new.md, got %+v err=%v", fs, err)
	}
	full, _ := lintJSON(t, dir)
	if len(full) != 2 {
		t.Fatalf("full run: want 2 findings, got %+v", full)
	}
}

// node new warns, and still creates the node, when the title breaks a rule.
func TestNodeNew_TitleRuleWarns(t *testing.T) {
	dir := initBundle(t)
	writeOkf(t, dir, "title_max_chars: 10\ntitle_subtitle: forbid\n")
	stdout, stderr, err := runOKFSplit(t, "node", "new", "oak", "--type", "Concept", "--title", "Oak barrels: a guide", "--bundle", dir)
	if err != nil {
		t.Fatalf("node new must not refuse: %v\n%s", err, stderr)
	}
	if _, serr := os.Stat(filepath.Join(dir, "oak.md")); serr != nil {
		t.Fatal("node was not created")
	}
	want := "warning: oak.md title is 20 characters, over the limit of 10 (.okf title_max_chars)\n" +
		"warning: oak.md title has a subtitle after \": \"; the rest belongs in description (.okf title_subtitle)\n"
	if !strings.Contains(stderr, want) {
		t.Fatalf("stderr:\n%s\nwant it to hold:\n%s", stderr, want)
	}
	if strings.Contains(stdout, "warning:") {
		t.Fatalf("warnings belong on stderr, stdout:\n%s", stdout)
	}
}

// Negative controls: a title within the rules, or a bundle without the keys,
// gets no warning.
func TestNodeNew_TitleRuleSilent(t *testing.T) {
	dir := initBundle(t)
	_, stderr, err := runOKFSplit(t, "node", "new", "oak", "--type", "Concept", "--title", "Oak barrels: a long guide to them", "--bundle", dir)
	if err != nil || strings.Contains(stderr, "warning: oak.md title") {
		t.Fatalf("no keys: err=%v stderr=%s", err, stderr)
	}
	writeOkf(t, dir, "title_max_chars: 10\ntitle_subtitle: forbid\n")
	_, stderr, err = runOKFSplit(t, "node", "new", "elm", "--type", "Concept", "--title", "Elm", "--bundle", dir)
	if err != nil || strings.Contains(stderr, "warning:") {
		t.Fatalf("good title: err=%v stderr=%s", err, stderr)
	}
}

// node edit --set title= warns and still writes the edit.
func TestNodeEdit_SetTitleWarns(t *testing.T) {
	dir := initBundle(t)
	if _, err := runOKF(t, "node", "new", "oak", "--type", "Concept", "--title", "Oak", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	writeOkf(t, dir, "title_subtitle: forbid\n")
	stdout, stderr, err := runOKFSplit(t, "node", "edit", "oak", "--set", "title=Oak; barrels", "--bundle", dir)
	if err != nil {
		t.Fatalf("node edit must not refuse: %v\n%s%s", err, stdout, stderr)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "oak.md")), "title: Oak; barrels") {
		t.Fatal("edit was not written")
	}
	want := "warning: oak.md title has a subtitle after \"; \"; the rest belongs in description (.okf title_subtitle)\n"
	if !strings.Contains(stderr, want) {
		t.Fatalf("stderr:\n%s", stderr)
	}
	// Setting another key leaves the title alone and warns about nothing.
	_, stderr, err = runOKFSplit(t, "node", "edit", "oak", "--set", "status=draft", "--bundle", dir)
	if err != nil || strings.Contains(stderr, "warning:") {
		t.Fatalf("--set status: err=%v stderr=%s", err, stderr)
	}
}

// A bad .okf value never blocks a write: the node command warns about the
// key and carries on.
func TestNodeNew_BadTitleKeyWarnsOnly(t *testing.T) {
	dir := initBundle(t)
	writeOkf(t, dir, "title_max_chars: sixty\n")
	_, stderr, err := runOKFSplit(t, "node", "new", "oak", "--type", "Concept", "--title", "Oak", "--bundle", dir)
	if err != nil {
		t.Fatalf("node new must not refuse: %v", err)
	}
	if !strings.Contains(stderr, "warning: .okf title_max_chars") {
		t.Fatalf("stderr:\n%s", stderr)
	}
}
