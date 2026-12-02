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
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

// runOKFStdin is runOKF with standard input set to stdin.
func runOKFStdin(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// failingEditor installs an OKFCTL_EDITOR that records it ran and exits 1, so
// a test proves the non-interactive paths never start an editor.
func failingEditor(t *testing.T, dir string) string {
	t.Helper()
	marker := filepath.Join(dir, "editor-ran.marker")
	ed := filepath.Join(dir, "no-editor.sh")
	if err := os.WriteFile(ed, []byte("#!/bin/sh\ntouch "+shQuote(marker)+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OKFCTL_EDITOR", ed)
	return marker
}

func mustNotExist(t *testing.T, p, why string) {
	t.Helper()
	if _, err := os.Stat(p); err == nil {
		t.Fatalf("%s exists: %s", p, why)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// initBundle makes a scaffolded bundle in a fresh temp dir and returns it.
func initBundle(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "kb")
	if _, err := runOKF(t, "bundle", "init", dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func parsedNode(t *testing.T, p string) (map[string]any, string) {
	t.Helper()
	fm, body, err := okf.ParseFrontmatter([]byte(readFile(t, p)))
	if err != nil {
		t.Fatal(err)
	}
	return fm, body
}

// assertBundleHealthy runs `index check` and `validate --strict`.
func assertBundleHealthy(t *testing.T, dir string) {
	t.Helper()
	if out, err := runOKF(t, "index", "check", dir); err != nil {
		t.Fatalf("index check: %v\n%s", err, out)
	}
	if out, err := runOKF(t, "validate", "--strict", dir); err != nil {
		t.Fatalf("validate --strict: %v\n%s", err, out)
	}
}

const bodyMD = "# Oak\n\nOak barrels add [tannin](tannin.md).\n"

// AC1: node new --body-file <file> uses the file as the body, logs the
// creation, and leaves index and validate clean.
func TestNodeNew_BodyFile(t *testing.T) {
	dir := initBundle(t)
	bf := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(bf, []byte(bodyMD), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := failingEditor(t, t.TempDir())
	out, err := runOKF(t, "node", "new", "oak", "--type", "Concept", "--title", "Oak", "--body-file", bf, "--bundle", dir)
	if err != nil {
		t.Fatalf("node new --body-file: %v\n%s", err, out)
	}
	fm, body := parsedNode(t, filepath.Join(dir, "oak.md"))
	if body != bodyMD {
		t.Fatalf("body = %q, want %q", body, bodyMD)
	}
	if fm["type"] != "Concept" || fm["title"] != "Oak" || fm["created"] == nil || fm["created"] != fm["modified"] {
		t.Fatalf("frontmatter = %#v", fm)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "log.md")), "* created oak.md") {
		t.Fatal("log.md has no created entry")
	}
	mustNotExist(t, marker, "no editor may run for node new")
	assertBundleHealthy(t, dir)
}

// AC2: --body-file - reads standard input and behaves the same as a file.
func TestNodeNew_BodyFileStdin(t *testing.T) {
	dir := initBundle(t)
	out, err := runOKFStdin(t, bodyMD, "node", "new", "oak", "--type", "Concept", "--title", "Oak", "--body-file", "-", "--bundle", dir)
	if err != nil {
		t.Fatalf("node new --body-file -: %v\n%s", err, out)
	}
	if _, body := parsedNode(t, filepath.Join(dir, "oak.md")); body != bodyMD {
		t.Fatalf("body = %q", body)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "log.md")), "* created oak.md") {
		t.Fatal("log.md has no created entry")
	}
	assertBundleHealthy(t, dir)
}

// AC3 control: without --body-file, node new writes the exact skeleton it
// always has.
func TestNodeNew_NoBodyFile_SkeletonUnchanged(t *testing.T) {
	dir := initBundle(t)
	if out, err := runOKF(t, "node", "new", "oak", "--type", "Concept", "--title", "Oak", "--bundle", dir); err != nil {
		t.Fatalf("node new: %v\n%s", err, out)
	}
	got := readFile(t, filepath.Join(dir, "oak.md"))
	want := regexp.MustCompile(`\A---\ntype: Concept\ntitle: Oak\ncreated: (\S+)\nmodified: (\S+)\n---\n\n# Oak\n\z`)
	m := want.FindStringSubmatch(got)
	if m == nil || m[1] != m[2] {
		t.Fatalf("skeleton changed:\n%q", got)
	}
	// No title: the heading is the file name.
	if _, err := runOKF(t, "node", "new", "wine/acid", "--type", "Concept", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "wine", "acid.md")); !strings.HasSuffix(got, "---\n\n# acid\n") {
		t.Fatalf("untitled skeleton changed:\n%q", got)
	}
}

// An empty body is allowed: the node is frontmatter only.
func TestNodeNew_BodyFileEmpty(t *testing.T) {
	dir := initBundle(t)
	if out, err := runOKFStdin(t, "", "node", "new", "oak", "--type", "Concept", "--body-file", "-", "--bundle", dir); err != nil {
		t.Fatalf("empty body: %v\n%s", err, out)
	}
	got := readFile(t, filepath.Join(dir, "oak.md"))
	if !strings.HasSuffix(got, "\n---\n") || strings.Contains(got, "# oak") {
		t.Fatalf("empty body should give frontmatter only:\n%q", got)
	}
	assertBundleHealthy(t, dir)
}

// A missing --body-file exits 1 before anything is touched: no node, no new
// bundle directory, log.md and index.md unchanged.
func TestNodeNew_BodyFileMissing(t *testing.T) {
	dir := initBundle(t)
	logBefore := readFile(t, filepath.Join(dir, "log.md"))
	idxBefore := readFile(t, filepath.Join(dir, "index.md"))
	if _, err := runOKF(t, "node", "new", "wine/oak", "--type", "Concept", "--body-file", filepath.Join(t.TempDir(), "nope.md"), "--bundle", dir); err == nil {
		t.Fatal("expected an error for a missing --body-file")
	}
	mustNotExist(t, filepath.Join(dir, "wine"), "a failed new must not create directories")
	if readFile(t, filepath.Join(dir, "log.md")) != logBefore || readFile(t, filepath.Join(dir, "index.md")) != idxBefore {
		t.Fatal("log.md or index.md changed")
	}
	// A missing bundle directory is not created either.
	fresh := filepath.Join(t.TempDir(), "fresh")
	if _, err := runOKF(t, "node", "new", "oak", "--type", "Concept", "--body-file", filepath.Join(t.TempDir(), "nope.md"), "--bundle", fresh); err == nil {
		t.Fatal("expected an error")
	}
	mustNotExist(t, fresh, "a failed new must not create the bundle")
}

// A body that would make the node fail validation (OKF v0.3 §4: a concept is a
// UTF-8 file) leaves no file behind and prints the finding.
func TestNodeNew_V03S4_InvalidBodyLeavesNoFile(t *testing.T) {
	dir := initBundle(t)
	logBefore := readFile(t, filepath.Join(dir, "log.md"))
	idxBefore := readFile(t, filepath.Join(dir, "index.md"))
	out, err := runOKFStdin(t, "bad \xff byte\n", "node", "new", "wine/oak", "--type", "Concept", "--body-file", "-", "--bundle", dir)
	if err == nil {
		t.Fatal("expected a validation failure")
	}
	if !strings.Contains(out, "wine/oak.md: file is not valid UTF-8") {
		t.Fatalf("finding not printed:\n%s", out)
	}
	mustNotExist(t, filepath.Join(dir, "wine", "oak.md"), "an invalid node must not be written")
	mustNotExist(t, filepath.Join(dir, "wine"), "an invalid node must not leave a directory")
	if readFile(t, filepath.Join(dir, "log.md")) != logBefore || readFile(t, filepath.Join(dir, "index.md")) != idxBefore {
		t.Fatal("log.md or index.md changed")
	}
}

// A type template's frontmatter fields still apply with --body-file; the body
// file replaces the template's heading and body_sections.
func TestNodeNew_BodyFileWithTemplate(t *testing.T) {
	dir := bundleWithPlaybookTemplate(t)
	body := "# Deploy\n\nRun the script.\n"
	out, err := runOKFStdin(t, body, "node", "new", "ops/deploy", "--type", "Playbook", "--title", "Deploy", "--body-file", "-", "--bundle", dir)
	if err != nil {
		t.Fatalf("node new: %v\n%s", err, out)
	}
	if !strings.Contains(out, "(from Playbook template)") {
		t.Fatalf("template not reported:\n%s", out)
	}
	fm, got := parsedNode(t, filepath.Join(dir, "ops", "deploy.md"))
	if got != body {
		t.Fatalf("body = %q", got)
	}
	if fm["owner"] != "TODO" {
		t.Fatalf("template field not stubbed: %#v", fm)
	}
	if _, ok := fm["tags"]; !ok {
		t.Fatalf("recommended field not stubbed: %#v", fm)
	}
}

// editFixture is a bundle with one okfctl-made node whose frontmatter carries
// extra keys in a known order.
func editFixture(t *testing.T) (dir, node string) {
	t.Helper()
	dir = initBundle(t)
	if _, err := runOKF(t, "node", "new", "oak", "--type", "Concept", "--title", "Oak", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	node = filepath.Join(dir, "oak.md")
	src := readFile(t, node)
	src = strings.Replace(src, "---\n\n# Oak", "x-acme-owner: cellar   # team\ntags: [old]\ndescription: Barrels\n---\n\n# Oak", 1)
	// Pin created and modified in the past so the bump is visible.
	src = regexp.MustCompile(`(created|modified): \S+`).ReplaceAllString(src, "$1: 2026-01-01T00:00:00Z")
	if err := os.WriteFile(node, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runOKF(t, "index", "build", dir); err != nil {
		t.Fatal(err)
	}
	return dir, node
}

type snapshot struct{ node, log, index string }

func snap(t *testing.T, dir, node string) snapshot {
	t.Helper()
	return snapshot{readFile(t, node), readFile(t, filepath.Join(dir, "log.md")), readFile(t, filepath.Join(dir, "index.md"))}
}

// AC4: node edit --body-file replaces the body, keeps the frontmatter apart
// from modified, logs the edit, keeps the index current, and runs no editor.
func TestNodeEdit_BodyFile(t *testing.T) {
	dir, node := editFixture(t)
	before := readFile(t, node)
	marker := failingEditor(t, t.TempDir())
	newBody := "# Oak\n\nFrench oak, medium toast.\n"
	bf := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(bf, []byte(newBody), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runOKF(t, "node", "edit", "oak", "--body-file", bf, "--bundle", dir)
	if err != nil {
		t.Fatalf("node edit --body-file: %v\n%s", err, out)
	}
	mustNotExist(t, marker, "no editor may run with --body-file")
	after := readFile(t, node)
	fm, body := parsedNode(t, node)
	if body != newBody {
		t.Fatalf("body = %q", body)
	}
	if !regexp.MustCompile(`created: 2026-01-01T00:00:00Z\n`).MatchString(after) {
		t.Fatal("created changed")
	}
	if fm["modified"] == "2026-01-01T00:00:00Z" {
		t.Fatal("modified not bumped")
	}
	// Apart from the modified line, the frontmatter block is byte-identical.
	strip := func(s string) string {
		s = s[:strings.Index(s, "\n---\n")]
		return regexp.MustCompile(`modified: \S+`).ReplaceAllString(s, "")
	}
	if strip(before) != strip(after) {
		t.Fatalf("frontmatter changed:\n%s\n---\n%s", before, after)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "log.md")), "* edited oak.md") {
		t.Fatal("log.md has no edited entry")
	}
	assertBundleHealthy(t, dir)
}

// The stdin form works for edit too, and an empty body is allowed.
func TestNodeEdit_BodyFileStdinEmpty(t *testing.T) {
	dir, node := editFixture(t)
	if out, err := runOKFStdin(t, "", "node", "edit", "oak", "--body-file", "-", "--bundle", dir); err != nil {
		t.Fatalf("empty body: %v\n%s", err, out)
	}
	if _, body := parsedNode(t, node); body != "" {
		t.Fatalf("body = %q", body)
	}
	if !strings.HasSuffix(readFile(t, node), "\n---\n") {
		t.Fatal("empty body should leave frontmatter only")
	}
}

// A missing --body-file exits 1 before anything is touched.
func TestNodeEdit_BodyFileMissing(t *testing.T) {
	dir, node := editFixture(t)
	marker := failingEditor(t, t.TempDir())
	before := snap(t, dir, node)
	if _, err := runOKF(t, "node", "edit", "oak", "--body-file", filepath.Join(t.TempDir(), "nope.md"), "--bundle", dir); err == nil {
		t.Fatal("expected an error")
	}
	if snap(t, dir, node) != before {
		t.Fatal("bundle changed")
	}
	mustNotExist(t, marker, "no editor may run")
}

// AC5: a non-interactive edit that would leave the bundle invalid exits
// non-zero with the findings, and the node, log.md and index.md are
// byte-identical to before. This is deliberately unlike the editor path,
// which leaves the change on disk for the user to fix.
func TestNodeEdit_NonInteractiveFailureIsAtomic(t *testing.T) {
	cases := []struct {
		name  string
		stdin string
		args  []string
		want  string
	}{
		// OKF v0.3 §3.2 rule 2: an emptied type drops the node out of the bundle.
		{"set type empty", "", []string{"--set", "type="}, "no longer a concept"},
		// OKF v0.3 §4: a concept is a UTF-8 file.
		{"invalid UTF-8 body", "bad \xff\n", []string{"--body-file", "-"}, "file is not valid UTF-8"},
		{"both, body fails", "bad \xff\n", []string{"--set", "status=draft", "--body-file", "-"}, "file is not valid UTF-8"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, node := editFixture(t)
			before := snap(t, dir, node)
			args := append([]string{"node", "edit", "oak", "--bundle", dir}, c.args...)
			out, err := runOKFStdin(t, c.stdin, args...)
			if err == nil {
				t.Fatalf("expected failure; out=%s", out)
			}
			if !strings.Contains(out, c.want) {
				t.Fatalf("finding %q not printed:\n%s", c.want, out)
			}
			if snap(t, dir, node) != before {
				t.Fatal("node, log.md or index.md changed after a failed non-interactive edit")
			}
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if strings.Contains(e.Name(), ".okfctl-") {
					t.Fatalf("temporary file left behind: %s", e.Name())
				}
			}
		})
	}
}

// AC5 control: the same command with valid content succeeds.
func TestNodeEdit_NonInteractiveValidSucceeds(t *testing.T) {
	dir, node := editFixture(t)
	before := snap(t, dir, node)
	if out, err := runOKFStdin(t, "# Oak\n\nfine\n", "node", "edit", "oak", "--set", "status=draft", "--body-file", "-", "--bundle", dir); err != nil {
		t.Fatalf("valid edit failed: %v\n%s", err, out)
	}
	after := snap(t, dir, node)
	if after.node == before.node || after.log == before.log {
		t.Fatal("valid edit did not write")
	}
	assertBundleHealthy(t, dir)
}

// AC6: --set updates only the named keys; every other key keeps its place
// and its bytes.
func TestNodeEdit_SetStatusAndTags(t *testing.T) {
	dir, node := editFixture(t)
	marker := failingEditor(t, t.TempDir())
	before := readFile(t, node)
	if out, err := runOKF(t, "node", "edit", "oak", "--set", "status=stable", "--set", "tags=a,b", "--bundle", dir); err != nil {
		t.Fatalf("--set: %v\n%s", err, out)
	}
	mustNotExist(t, marker, "no editor may run with --set")
	after := readFile(t, node)
	wantFM := regexp.MustCompile(`modified: \S+`).ReplaceAllString(before[:strings.Index(before, "\n---\n")], "modified: M")
	wantFM = strings.Replace(wantFM, "tags: [old]", "tags: [a, b]", 1) + "\nstatus: stable"
	gotFM := regexp.MustCompile(`modified: \S+`).ReplaceAllString(after[:strings.Index(after, "\n---\n")], "modified: M")
	if gotFM != wantFM {
		t.Fatalf("frontmatter:\n%s\nwant:\n%s", gotFM, wantFM)
	}
	if before[strings.Index(before, "\n---\n"):] != after[strings.Index(after, "\n---\n"):] {
		t.Fatal("body changed")
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "log.md")), "* edited oak.md") {
		t.Fatal("log.md has no edited entry")
	}
	assertBundleHealthy(t, dir)
}

// Repeated --set tags collects every value; sources takes one resource per
// value.
func TestNodeEdit_SetRepeatedTagsAndSources(t *testing.T) {
	dir, node := editFixture(t)
	if out, err := runOKF(t, "node", "edit", "oak", "--set", "tags=a", "--set", "tags=b", "--set", "sources=https://example.com/oak", "--bundle", dir); err != nil {
		t.Fatalf("--set: %v\n%s", err, out)
	}
	fm, _ := parsedNode(t, node)
	tags, _ := fm["tags"].([]any)
	if len(tags) != 2 || tags[0] != "a" || tags[1] != "b" {
		t.Fatalf("tags = %#v", fm["tags"])
	}
	n := &okf.Node{Frontmatter: fm}
	if s := n.Sources(); len(s) != 1 || s[0].Resource != "https://example.com/oak" {
		t.Fatalf("sources = %#v", fm["sources"])
	}
}

// AC6 refusals: created and modified are refused, so are mapping families
// and malformed pairs; each exits 1 with the bundle untouched. An unknown
// key is allowed (§4.1: producers MAY add keys) and an unknown status value
// passes too (§5.4, §11.2 rule 4).
func TestNodeEdit_SetRefusals(t *testing.T) {
	for _, set := range []string{"created=2020-01-01", "modified=2020-01-01", "generated=x", "verified=x", "nokey", "=v", "title=a"} {
		t.Run(set, func(t *testing.T) {
			dir, node := editFixture(t)
			before := snap(t, dir, node)
			args := []string{"node", "edit", "oak", "--set", set, "--bundle", dir}
			if set == "title=a" {
				args = append(args, "--set", "title=b") // a scalar given twice
			}
			if _, err := runOKF(t, args...); err == nil {
				t.Fatalf("--set %s should be refused", set)
			}
			if snap(t, dir, node) != before {
				t.Fatal("bundle changed")
			}
		})
	}
}

func TestNodeEdit_SetUnknownKeyAndStatusAllowed(t *testing.T) {
	dir, node := editFixture(t)
	if out, err := runOKF(t, "node", "edit", "oak", "--set", "x-acme-shelf=b2", "--set", "status=archived", "--bundle", dir); err != nil {
		t.Fatalf("unknown key / status must pass: %v\n%s", err, out)
	}
	fm, _ := parsedNode(t, node)
	if fm["x-acme-shelf"] != "b2" || fm["status"] != "archived" {
		t.Fatalf("frontmatter = %#v", fm)
	}
}

// --set type=<new> is fine: the spec leaves type open (§4.1).
func TestNodeEdit_SetTypeNonEmpty(t *testing.T) {
	dir, node := editFixture(t)
	if out, err := runOKF(t, "node", "edit", "oak", "--set", "type=Wood", "--bundle", dir); err != nil {
		t.Fatalf("--set type=Wood: %v\n%s", err, out)
	}
	if fm, _ := parsedNode(t, node); fm["type"] != "Wood" {
		t.Fatalf("type = %v", fm["type"])
	}
}
