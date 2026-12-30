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

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
)

// adoptEpoch pins SOURCE_DATE_EPOCH: 1796126400 is 2026-12-01T12:00:00Z.
const (
	adoptEpoch = "1796126400"
	adoptStamp = "2026-12-01T12:00:00Z"
)

const (
	// adoptCommentFirst is a file whose YAML follows an authoring-notes
	// comment: not a concept under OKF v0.3 §4.
	adoptCommentFirst = "<!--\nGoverned Growth, Part 1.\nPublish after the post is live.\n-->\n---\n" +
		"title: \"Governed Growth, Part 1\"   # display\ntype: post\nstatus: published\n---\n\n" +
		"\"We approved the model\" is a decision.\n\n---\n\nPart 1 of 5.\n"
	// adoptBare has no frontmatter at all.
	adoptBare = "<!-- repo:managed -->\n# KCD Texas\n\nOne day of talks.\n"
	// adoptFenced is already a concept.
	adoptFenced = "---\ntype: post\ntitle: Fenced\n---\n\n# Fenced\n"
)

// adoptBundle writes a bundle holding one file of each shape and returns it.
func adoptBundle(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeRaw(t, dir, "index.md", "# Index\n")
	writeRaw(t, dir, "log.md", "# Log\n")
	writeRaw(t, dir, "bluesky/part-1.md", adoptCommentFirst)
	writeRaw(t, dir, "venues/kcd.md", adoptBare)
	writeRaw(t, dir, "posts/fenced.md", adoptFenced)
	return dir
}

// adoptSnap reads every file under dir, so a test can prove nothing changed.
func adoptSnap(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertAdoptUnchanged(t *testing.T, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Errorf("file count changed: %d -> %d", len(before), len(after))
	}
	for p, b := range before {
		if after[p] != b {
			t.Errorf("%s changed:\n--- before\n%s\n--- after\n%s", p, b, after[p])
		}
	}
}

func adoptRead(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// §4 conformance negative control: before adopt, validate still reports a
// comment-first file as not a concept (no frontmatter). adopt is a write; the
// reader was not loosened.
func TestNodeAdopt_S4_ValidateStillRejectsCommentFirst(t *testing.T) {
	dir := adoptBundle(t)
	out, err := runOKF(t, "validate", dir)
	if err != nil {
		t.Fatalf("validate: %v\n%s", err, out)
	}
	for _, p := range []string{"bluesky/part-1.md", "venues/kcd.md"} {
		if !strings.Contains(out, p+": not a concept (no frontmatter)") {
			t.Errorf("validate does not report %s as a non-concept:\n%s", p, out)
		}
	}
	out, err = runOKF(t, "node", "list", "--bundle", dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "part-1") || strings.Contains(out, "kcd") {
		t.Errorf("node list counts a pre-adopt file as a concept:\n%s", out)
	}
}

// §4 positive control, end to end: one call adopts a comment-first file and a
// bare file. Each body stays byte-identical, the comment opens the
// comment-first body, both are concepts afterward, the bundle validates, and
// log.md and index.md record the change.
func TestNodeAdopt_S4_BothShapesEndToEnd(t *testing.T) {
	t.Setenv(clock.EnvVar, adoptEpoch)
	dir := adoptBundle(t)
	out, err := runOKF(t, "node", "adopt", "bluesky/part-1", "venues/kcd.md", "--set", "type=post", "--bundle", dir)
	if err != nil {
		t.Fatalf("adopt: %v\n%s", err, out)
	}
	for _, want := range []string{"adopted bluesky/part-1.md (comment-first)", "adopted venues/kcd.md (no-frontmatter)", "2 file(s) adopted"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	got := adoptRead(t, dir, "bluesky/part-1.md")
	want := "---\ntitle: \"Governed Growth, Part 1\"   # display\ntype: post\nstatus: published\nmodified: " + adoptStamp + "\n---\n\n" +
		"<!--\nGoverned Growth, Part 1.\nPublish after the post is live.\n-->\n\n" +
		"\"We approved the model\" is a decision.\n\n---\n\nPart 1 of 5.\n"
	if got != want {
		t.Errorf("comment-first file:\n got %q\nwant %q", got, want)
	}
	got = adoptRead(t, dir, "venues/kcd.md")
	if want := "---\ntype: post\nmodified: " + adoptStamp + "\n---\n\n" + adoptBare; got != want {
		t.Errorf("bare file:\n got %q\nwant %q", got, want)
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := b.Nodes["venues/kcd.md"]; n == nil || n.Body != adoptBare {
		t.Errorf("bare file's parsed body is not the original file byte for byte: %+v", n)
	}
	if out, err := runOKF(t, "validate", dir); err != nil || strings.Contains(out, "not a concept") {
		t.Errorf("validate after adopt: %v\n%s", err, out)
	}
	if out, err := runOKF(t, "index", "check", dir); err != nil {
		t.Errorf("index check after adopt: %v\n%s", err, out)
	}
	log := adoptRead(t, dir, "log.md")
	for _, p := range []string{"* adopted bluesky/part-1.md", "* adopted venues/kcd.md"} {
		if !strings.Contains(log, p) {
			t.Errorf("log.md lacks %q:\n%s", p, log)
		}
	}
}

// §4: --dry-run prints a unified diff per file and writes nothing.
func TestNodeAdopt_S4_DryRunWritesNothing(t *testing.T) {
	t.Setenv(clock.EnvVar, adoptEpoch)
	dir := adoptBundle(t)
	before := adoptSnap(t, dir)
	out, err := runOKF(t, "node", "adopt", "--all", "--set", "type=post", "--dry-run", "--bundle", dir)
	if err != nil {
		t.Fatalf("adopt --dry-run: %v\n%s", err, out)
	}
	assertAdoptUnchanged(t, before, adoptSnap(t, dir))
	for _, want := range []string{
		"--- a/bluesky/part-1.md\n+++ b/bluesky/part-1.md\n",
		"--- a/venues/kcd.md\n+++ b/venues/kcd.md\n",
		"+---\n+type: post\n+modified: " + adoptStamp + "\n+---\n+\n <!-- repo:managed -->\n",
		"-<!--\n", "2 file(s) would be adopted (dry run; nothing written)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "posts/fenced.md") {
		t.Errorf("--all named a file that is already a concept:\n%s", out)
	}
}

// §4: an already-fenced file adopts exactly as node edit --set writes it.
func TestNodeAdopt_S4_FencedMatchesNodeEdit(t *testing.T) {
	t.Setenv(clock.EnvVar, adoptEpoch)
	a, e := adoptBundle(t), adoptBundle(t)
	if out, err := runOKF(t, "node", "adopt", "posts/fenced", "--set", "status=draft", "--bundle", a); err != nil {
		t.Fatalf("adopt: %v\n%s", err, out)
	}
	if out, err := runOKF(t, "node", "edit", "posts/fenced", "--set", "status=draft", "--bundle", e); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	if ga, ge := adoptRead(t, a, "posts/fenced.md"), adoptRead(t, e, "posts/fenced.md"); ga != ge {
		t.Errorf("adopt and edit wrote different bytes:\nadopt %q\nedit  %q", ga, ge)
	}
	// With nothing to set, a concept is unchanged and not written.
	before := adoptSnap(t, a)
	out, err := runOKF(t, "node", "adopt", "posts/fenced", "--bundle", a)
	if err != nil {
		t.Fatalf("adopt no-op: %v\n%s", err, out)
	}
	if !strings.Contains(out, "unchanged posts/fenced.md") || !strings.Contains(out, "0 file(s) adopted") {
		t.Errorf("no-op output:\n%s", out)
	}
	assertAdoptUnchanged(t, before, adoptSnap(t, a))
}

// §4 negative control: malformed YAML after the comment refuses the whole run,
// and no file (including the good one named with it) is written.
func TestNodeAdopt_S4_MalformedYAMLRefusesRun(t *testing.T) {
	dir := adoptBundle(t)
	writeRaw(t, dir, "bluesky/broken.md", "<!-- notes -->\n---\ntitle: [unclosed\ntype: post\n---\nBody.\n")
	before := adoptSnap(t, dir)
	out, err := runOKF(t, "node", "adopt", "bluesky/broken", "venues/kcd", "--set", "type=post", "--bundle", dir)
	if err == nil {
		t.Fatalf("adopt accepted malformed YAML:\n%s", out)
	}
	if !strings.Contains(err.Error(), "bluesky/broken.md: the YAML block after the comment does not parse") || !strings.Contains(err.Error(), "nothing was written") {
		t.Errorf("error: %v", err)
	}
	assertAdoptUnchanged(t, before, adoptSnap(t, dir))
}

// §4 negative control: text between the comment and the YAML block refuses.
func TestNodeAdopt_S4_TextBetweenRefuses(t *testing.T) {
	dir := adoptBundle(t)
	writeRaw(t, dir, "bluesky/stray.md", "<!-- notes -->\nA stray line.\n---\ntitle: x\ntype: post\n---\nBody.\n")
	before := adoptSnap(t, dir)
	_, err := runOKF(t, "node", "adopt", "bluesky/stray", "--bundle", dir)
	if err == nil || !strings.Contains(err.Error(), "text sits between the comment and the ---") {
		t.Fatalf("want a text-between refusal, got %v", err)
	}
	assertAdoptUnchanged(t, before, adoptSnap(t, dir))
}

// §3.2: a file that would come out with no type is refused (it would stay a
// non-concept every consumer skips), and nothing is written.
func TestNodeAdopt_S32_NoTypeRefused(t *testing.T) {
	dir := adoptBundle(t)
	before := adoptSnap(t, dir)
	_, err := runOKF(t, "node", "adopt", "venues/kcd", "--set", "title=KCD", "--bundle", dir)
	if err == nil || !strings.Contains(err.Error(), "would not be a concept") {
		t.Fatalf("want a no-type refusal, got %v", err)
	}
	assertAdoptUnchanged(t, before, adoptSnap(t, dir))
}

// §3.1: index.md and log.md are never concepts, so adopt refuses them; a path
// out of the bundle, a missing file, and no path at all are refused too.
func TestNodeAdopt_S31_RefusesReservedOutsideAndMissing(t *testing.T) {
	dir := adoptBundle(t)
	before := adoptSnap(t, dir)
	for _, args := range [][]string{
		{"index", "--set", "type=x"},
		{"log.md", "--set", "type=x"},
		{"../escape", "--set", "type=x"},
		{"/etc/passwd", "--set", "type=x"},
		{"nope", "--set", "type=x"},
		{"--set", "type=x"},
		{"--all", "venues/kcd", "--set", "type=x"},
		{"venues/kcd", "--set", "created=2026-01-01"},
	} {
		if out, err := runOKF(t, append(append([]string{"node", "adopt"}, args...), "--bundle", dir)...); err == nil {
			t.Errorf("%v: accepted\n%s", args, out)
		}
	}
	assertAdoptUnchanged(t, before, adoptSnap(t, dir))
}

// --format json prints the v1 envelope; on --dry-run each adopted file carries
// its diff. The output validates against the published schema.
func TestNodeAdopt_FormatJSONAndSchema(t *testing.T) {
	t.Setenv(clock.EnvVar, adoptEpoch)
	dir := adoptBundle(t)
	s := parseGenerated(t, "node adopt")
	out, _, err := runMachine(t, "node", "adopt", "--all", "--set", "type=post", "--dry-run", "--format", "json", "--bundle", dir)
	if err != nil {
		t.Fatal(err)
	}
	e := decodeEnvelope(t, out)
	if e.Status != envelope.StatusOK || e.Okfctl.Command != "node adopt" {
		t.Fatalf("envelope:\n%s", out)
	}
	var r okf.AdoptResult
	if err := json.Unmarshal(e.Data, &r); err != nil {
		t.Fatal(err)
	}
	if r.Written || r.Adopted != 2 || len(r.Nodes) != 2 || r.Nodes[0].Path != "bluesky/part-1.md" || r.Nodes[0].Diff == "" || r.Nodes[1].Shape != string(okf.AdoptShapeBare) {
		t.Fatalf("data: %+v", r)
	}
	if errs := s.ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
		t.Errorf("dry-run output fails its schema:\n%s", strings.Join(errs, "\n"))
	}
	out, _, err = runMachine(t, "node", "adopt", "--all", "--set", "type=post", "--format", "json", "--bundle", dir)
	if err != nil {
		t.Fatal(err)
	}
	if errs := s.ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
		t.Errorf("write output fails its schema:\n%s", strings.Join(errs, "\n"))
	}
	if strings.Contains(out, `"diff"`) {
		t.Errorf("a write carries diffs:\n%s", out)
	}
	// A refusal is an error envelope.
	out, _, err = runMachine(t, "node", "adopt", "nope", "--format", "json", "--bundle", dir)
	if err == nil {
		t.Fatal("missing file accepted")
	}
	if fe := decodeEnvelope(t, out); fe.Error == nil || fe.Error.Code != envelope.CodeNodeNotFound {
		t.Fatalf("missing-file envelope:\n%s", out)
	}
}

// Output is deterministic: two dry runs over the same bundle print the same
// bytes, in path order whatever order the paths were given.
func TestNodeAdopt_Deterministic(t *testing.T) {
	t.Setenv(clock.EnvVar, adoptEpoch)
	dir := adoptBundle(t)
	a, err := runOKF(t, "node", "adopt", "venues/kcd", "bluesky/part-1", "--set", "type=post", "--dry-run", "--bundle", dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := runOKF(t, "node", "adopt", "bluesky/part-1", "venues/kcd", "venues/kcd.md", "--set", "type=post", "--dry-run", "--bundle", dir)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Errorf("dry runs differ:\n%s\n---\n%s", a, b)
	}
	if strings.Index(a, "bluesky/part-1.md") > strings.Index(a, "venues/kcd.md") {
		t.Errorf("not in path order:\n%s", a)
	}
}

// adopt never writes outside the files it names: other non-concepts in the
// bundle keep their bytes.
func TestNodeAdopt_WritesOnlyNamedFiles(t *testing.T) {
	t.Setenv(clock.EnvVar, adoptEpoch)
	dir := adoptBundle(t)
	writeRaw(t, dir, "README.md", "# Readme\n")
	before := adoptSnap(t, dir)
	if out, err := runOKF(t, "node", "adopt", "venues/kcd", "--set", "type=venue", "--bundle", dir); err != nil {
		t.Fatalf("adopt: %v\n%s", err, out)
	}
	after := adoptSnap(t, dir)
	for p := range before {
		switch p {
		case "venues/kcd.md", "log.md", "index.md", "venues/index.md":
			continue
		}
		if before[p] != after[p] {
			t.Errorf("%s changed though it was not named", p)
		}
	}
}
