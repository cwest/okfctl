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

package okf

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// writeImportTree writes files (slash path -> content) under root.
func writeImportTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// fullTreeHash hashes every path (directories too), mode, and byte under root,
// so a test can prove a tree did not change, not even by an empty directory.
func fullTreeHash(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %v\n", filepath.ToSlash(rel), info.Mode())
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			h.Write(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func pinImportClock(t *testing.T) {
	t.Helper()
	prev := nowUTC
	nowUTC = func() time.Time { return time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC) }
	t.Cleanup(func() { nowUTC = prev })
}

func mustRules(t *testing.T, src string) []TypeRule {
	t.Helper()
	r, err := ParseTypeMap([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// sampleSource is a small plain-Markdown tree covering every import path.
func sampleSource() map[string]string {
	return map[string]string{
		"wine/tannin.md":       "# Tannin\n\nGrape skins. See [oak](oak.md).\n",
		"wine/oak.md":          "---\ntitle: Oak   # aligned on purpose\nx-acme-owner: cellar\n---\n\nOak adds [tannin](tannin.md).\n",
		"wine/kept.md":         "---\ntype: Concept\n---\nAlready typed.\n",
		"wine/index.md":        "# Wine\n\nA hand-written front page.\n",
		"notes/todo.md":        "no heading here\n",
		"broken.md":            "---\ntitle: [unclosed\n---\nbody\n",
		"img/logo.png":         "\x89PNG",
		".git/config":          "[core]\n",
		".hidden/secret.md":    "# Secret\n",
		"node_modules/x/a.md":  "# Vendored\n",
		"crlf.md":              "# CRLF\r\n\r\nline\r\n",
		"num.md":               "# 2024\n",
		"README.md":            "# Read me\n",
		"empty-block.md":       "---\n---\n# Empty block\n",
		"has-modified.md":      "---\nmodified: 2025-01-01T00:00:00Z\n---\n# Has modified\n",
		"type-null.md":         "---\ntype:\ntitle: Null type\n---\nbody\n",
		"type-list.md":         "---\ntype: [a, b]\n---\nbody\n",
		"code-fence.md":        "```\n# not a heading\n```\n\n# Real heading\n",
		"setext.md":            "Setext\n======\n",
		"closing-hashes.md":    "  # Closing hashes ##\n",
		"bom-front.md":         "\ufeff---\ntitle: BOM\n---\nbody\n",
		"bad-utf8.md":          "# Bad \xff\n",
		"thematic-break.md":    "---\n\nJust prose between rules.\n\n---\n",
		"unterminated-rule.md": "---\nLooks like a rule.\n",
		"null-block.md":        "---\n~\n---\n# Null block\n",
	}
}

const sampleTypeMap = "wine/**: Wine\n\"**/README.md\": Readme\n"

func TestParseTypeMap_OrderedFirstMatchWins(t *testing.T) {
	rules := mustRules(t, "wine/red/**: Red\nwine/**: Wine\n\"**/*.md\": Note\n")
	got := []string{}
	for _, r := range rules {
		got = append(got, r.Pattern+"="+r.Type)
	}
	if strings.Join(got, ",") != "wine/red/**=Red,wine/**=Wine,**/*.md=Note" {
		t.Fatalf("rules out of order: %v", got)
	}
	for path, want := range map[string]string{
		"wine/red/nebbiolo.md": "Red",
		"wine/oak.md":          "Wine",
		"top.md":               "Note", // **/ matches zero directories
		"a/b/c.md":             "Note",
	} {
		if r, i := matchRule(rules, path); i < 0 || r.Type != want {
			t.Errorf("%s matched %+v, want %s", path, r, want)
		}
	}
}

func TestTypeRuleGlob(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"*.md", "a.md", true},
		{"*.md", "d/a.md", false}, // * stays inside one segment
		{"d/*.md", "d/a.md", true},
		{"d/?.md", "d/a.md", true},
		{"d/?.md", "d/ab.md", false},
		{"d/**", "d/x/y.md", true},
		{"d/**", "e/x.md", false},
		{"**/x.md", "x.md", true},
		{"**/x.md", "a/b/x.md", true},
		{"a.b/[x].md", "a.b/[x].md", true}, // regexp metacharacters are literal
		{"a.b/*.md", "aXb/y.md", false},
	}
	for _, c := range cases {
		r, err := compileTypeRule(c.pattern, "T")
		if err != nil {
			t.Fatal(err)
		}
		if got := r.re.MatchString(c.path); got != c.want {
			t.Errorf("%q vs %q = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func TestParseTypeMap_Refusals(t *testing.T) {
	for name, src := range map[string]string{
		"empty":         "",
		"not a mapping": "- a\n- b\n",
		"empty type":    "wine/**: \"\"\n",
		"null type":     "wine/**:\n",
		"list type":     "wine/**: [A, B]\n",
		"bad yaml":      "wine/**: [\n",
		"duplicate":     "a: A\na: B\n",
	} {
		if _, err := ParseTypeMap([]byte(src)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// OKF v0.3 §3.2: dry run is the default and writes nothing, not even the
// destination directory, and never touches the source.
func TestImport_DryRunWritesNothing(t *testing.T) {
	pinImportClock(t)
	src := filepath.Join(t.TempDir(), "notes")
	writeImportTree(t, src, sampleSource())
	before := fullTreeHash(t, src)
	parent := t.TempDir()
	dest := filepath.Join(parent, "kb")

	plan, err := PlanImport(src, dest, ImportOptions{Rules: mustRules(t, sampleTypeMap)})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Report.Written {
		t.Error("a plan reports written")
	}
	if _, err := os.Stat(dest); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("dry run created dest: %v", err)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 0 {
		t.Fatalf("dry run wrote into dest's parent: %v", entries)
	}
	if after := fullTreeHash(t, src); after != before {
		t.Fatal("dry run changed the source tree")
	}
}

func importedByDest(r ImportReport) map[string]ImportFile {
	m := map[string]ImportFile{}
	for _, f := range r.Files {
		m[f.Dest] = f
	}
	return m
}

func skippedByPath(r ImportReport) map[string]string {
	m := map[string]string{}
	for _, s := range r.Skipped {
		m[s.Path] = s.Reason
	}
	return m
}

func TestImport_PlanReport(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, sampleSource())
	plan, err := PlanImport(src, filepath.Join(t.TempDir(), "kb"), ImportOptions{Rules: mustRules(t, sampleTypeMap)})
	if err != nil {
		t.Fatal(err)
	}
	r := plan.Report
	files := importedByDest(r)

	// Type comes from the first matching rule.
	if f := files["wine/tannin.md"]; f.Type != "Wine" || f.TypeFrom != TypeFromRule || f.Rule != "wine/**" {
		t.Errorf("tannin = %+v", f)
	}
	if f := files["README.md"]; f.Type != "Readme" || f.Rule != "**/README.md" {
		t.Errorf("README = %+v", f)
	}
	// An existing type wins over the map, and the report says so.
	if f := files["wine/kept.md"]; f.Type != "Concept" || f.TypeFrom != TypeFromFrontmatter || f.RuleType != "Wine" {
		t.Errorf("kept = %+v", f)
	}
	// A source index.md is renamed by the documented rule, typed by its
	// original path.
	if f := files["wine/index-imported.md"]; f.Source != "wine/index.md" || f.Type != "Wine" {
		t.Errorf("collision = %+v", f)
	}
	if len(r.Collisions) != 1 || r.Collisions[0] != (ImportCollision{Source: "wine/index.md", Dest: "wine/index-imported.md", Action: CollisionRenamed}) {
		t.Errorf("collisions = %+v", r.Collisions)
	}

	// No rule and no default: listed, never imported, never typed.
	wantUnmatched := []string{"closing-hashes.md", "code-fence.md", "crlf.md", "empty-block.md", "has-modified.md", "notes/todo.md", "num.md", "setext.md", "type-null.md"}
	if strings.Join(r.Unmatched, ",") != strings.Join(wantUnmatched, ",") {
		t.Errorf("unmatched = %v\nwant       %v", r.Unmatched, wantUnmatched)
	}
	for _, u := range r.Unmatched {
		if _, ok := files[u]; ok {
			t.Errorf("unmatched %s was imported", u)
		}
	}

	skipped := skippedByPath(r)
	for path, want := range map[string]string{
		"broken.md":            "frontmatter does not parse",
		"type-list.md":         "type is not a string",
		"bom-front.md":         "byte order mark",
		"bad-utf8.md":          "not valid UTF-8",
		"thematic-break.md":    "frontmatter does not parse",
		"unterminated-rule.md": "no closing --- line",
		"null-block.md":        "does not parse as a YAML mapping",
	} {
		got, ok := skipped[path]
		if !ok || !strings.Contains(got, want) {
			t.Errorf("skipped[%s] = %q, want it to mention %q", path, got, want)
		}
	}
	// Dot paths are not part of a bundle (§3.2 rule 4): never listed at all.
	for _, p := range append(append([]string{}, r.Unmatched...), r.Assets...) {
		if strings.HasPrefix(p, ".") {
			t.Errorf("dot path listed: %s", p)
		}
	}
	if strings.Join(r.SkippedDirs, ",") != "node_modules" {
		t.Errorf("skipped dirs = %v", r.SkippedDirs)
	}
	if strings.Join(r.Assets, ",") != "img/logo.png" || r.AssetsCopied {
		t.Errorf("assets = %v copied=%v", r.Assets, r.AssetsCopied)
	}

	// Counts per rule, in rule order.
	if len(r.Rules) != 2 || r.Rules[0].Files != 3 || r.Rules[1].Files != 1 {
		t.Errorf("rule counts = %+v", r.Rules)
	}
	if r.Counts.Imported != len(r.Files) || r.Counts.Unmatched != len(r.Unmatched) || r.Counts.Skipped != len(r.Skipped) {
		t.Errorf("counts disagree with lists: %+v", r.Counts)
	}
}

// Every listed .md under the source lands in exactly one bucket.
func TestImport_EveryMarkdownFileAccountedFor(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, sampleSource())
	plan, err := PlanImport(src, filepath.Join(t.TempDir(), "kb"), ImportOptions{Rules: mustRules(t, sampleTypeMap)})
	if err != nil {
		t.Fatal(err)
	}
	r := plan.Report
	seen := map[string]int{}
	for _, f := range r.Files {
		seen[f.Source]++
	}
	for _, u := range r.Unmatched {
		seen[u]++
	}
	for _, s := range r.Skipped {
		seen[s.Path]++
	}
	var want []string
	for p := range sampleSource() {
		if strings.HasSuffix(p, ".md") && !strings.HasPrefix(p, ".") && !strings.HasPrefix(p, "node_modules/") {
			want = append(want, p)
		}
	}
	sort.Strings(want)
	for _, p := range want {
		if seen[p] != 1 {
			t.Errorf("%s is in %d buckets, want 1", p, seen[p])
		}
	}
	if r.Counts.Markdown != len(want) {
		t.Errorf("markdown count = %d, want %d", r.Counts.Markdown, len(want))
	}
}

func applyImport(t *testing.T, src, dest string, opts ImportOptions) *ImportPlan {
	t.Helper()
	plan, err := PlanImport(src, dest, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	return plan
}

// The written bundle passes spec conformance (OKF v0.3 §11.1) with no
// not-a-concept warnings (§3.2 rule 2), and the source never changes.
func TestImport_WriteConformsAndSourceUntouched_Section11_1(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, sampleSource())
	before := fullTreeHash(t, src)
	dest := filepath.Join(t.TempDir(), "kb")
	opts := ImportOptions{Rules: mustRules(t, sampleTypeMap), DefaultType: "Note"}
	plan := applyImport(t, src, dest, opts)

	if after := fullTreeHash(t, src); after != before {
		t.Fatal("--write changed the source tree")
	}
	v := ValidateImported(dest, opts.NoIgnore)
	if !v.OK || len(v.Findings) != 0 || len(v.Warnings) != 0 {
		t.Fatalf("validate = %+v", v)
	}
	b, err := Load(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Nodes) != len(plan.Report.Files) {
		t.Errorf("loaded %d nodes, planned %d", len(b.Nodes), len(plan.Report.Files))
	}
	for _, f := range plan.Report.Files {
		n, ok := b.Nodes[f.Dest]
		if !ok || n.Type() != f.Type {
			t.Errorf("%s: loaded %+v, want type %s", f.Dest, n, f.Type)
		}
	}
	if len(b.Reserved) == 0 || b.Reserved["index.md"] == nil || b.Reserved["log.md"] == nil {
		t.Fatalf("reserved files missing: %v", b.Reserved)
	}
	if b.DeclaredOkfVersion != SpecVersion {
		t.Errorf("declared version = %q", b.DeclaredOkfVersion)
	}
	if ok, why := IndexInSync(b); !ok {
		t.Errorf("index not in sync: %s", why)
	}
	log, _ := os.ReadFile(filepath.Join(dest, "log.md"))
	if strings.Count(string(log), "\n* ") != 1 || !strings.Contains(string(log), "## 2026-03-04\n* imported ") {
		t.Errorf("log.md should carry exactly one import entry:\n%s", log)
	}
	// Assets are listed, not copied, without --copy-assets.
	if _, err := os.Stat(filepath.Join(dest, "img", "logo.png")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("asset copied without --copy-assets")
	}
}

// The body after the frontmatter is byte for byte the source body, for every
// imported file (golden check over the whole sample tree).
func TestImport_BodyBytesIdentical(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	files := sampleSource()
	writeImportTree(t, src, files)
	dest := filepath.Join(t.TempDir(), "kb")
	plan := applyImport(t, src, dest, ImportOptions{Rules: mustRules(t, sampleTypeMap), DefaultType: "Note"})
	if len(plan.Report.Files) < 10 {
		t.Fatalf("only %d files imported; the golden check would prove little", len(plan.Report.Files))
	}
	for _, f := range plan.Report.Files {
		orig := []byte(files[f.Source])
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(f.Dest)))
		if err != nil {
			t.Fatal(err)
		}
		_, _, origTail, hadBlock := splitFrontmatterVerbatim(orig)
		_, _, gotTail, ok := splitFrontmatterVerbatim(got)
		if !ok {
			t.Fatalf("%s: no frontmatter block written", f.Dest)
		}
		if hadBlock {
			// Closing fence and body unchanged.
			if !bytes.Equal(gotTail, origTail) {
				t.Errorf("%s: tail changed\n got %q\nwant %q", f.Dest, gotTail, origTail)
			}
			continue
		}
		// The fence line is ours; everything after it is the source file.
		nl := bytes.IndexByte(gotTail, '\n')
		if body := gotTail[nl+1:]; !bytes.Equal(body, orig) {
			t.Errorf("%s: body changed\n got %q\nwant %q", f.Dest, body, orig)
		}
	}
}

// OKF v0.3 §4 and §4.1: existing keys are kept verbatim (quoting, padding,
// comments, unknown x- keys); only missing keys are added.
func TestImport_ExistingFrontmatterPreserved_Section4_1(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, sampleSource())
	dest := filepath.Join(t.TempDir(), "kb")
	applyImport(t, src, dest, ImportOptions{Rules: mustRules(t, sampleTypeMap), DefaultType: "Note"})

	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(dest, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	want := "---\ntitle: Oak   # aligned on purpose\nx-acme-owner: cellar\ntype: Wine\ncreated: 2026-03-04T05:06:07Z\nmodified: 2026-03-04T05:06:07Z\n---\n\nOak adds [tannin](tannin.md).\n"
	if got := read("wine/oak.md"); got != want {
		t.Errorf("oak.md\n got %q\nwant %q", got, want)
	}
	// A kept type is never replaced; created and modified are still added.
	if got := read("wine/kept.md"); got != "---\ntype: Concept\ntitle: kept\ncreated: 2026-03-04T05:06:07Z\nmodified: 2026-03-04T05:06:07Z\n---\nAlready typed.\n" {
		t.Errorf("kept.md = %q", got)
	}
	// modified present, created absent: nothing stamped, so created can never
	// postdate modified.
	if got := read("has-modified.md"); got != "---\nmodified: 2025-01-01T00:00:00Z\ntype: Note\ntitle: Has modified\n---\n# Has modified\n" {
		t.Errorf("has-modified.md = %q", got)
	}
	// A null type is the same as absent (§11.2 rule 1): filled in place.
	if got := read("type-null.md"); !strings.HasPrefix(got, "---\ntype: Note\ntitle: Null type\n") {
		t.Errorf("type-null.md = %q", got)
	}
	// An empty block gets the keys.
	if got := read("empty-block.md"); got != "---\ntype: Note\ntitle: Empty block\ncreated: 2026-03-04T05:06:07Z\nmodified: 2026-03-04T05:06:07Z\n---\n# Empty block\n" {
		t.Errorf("empty-block.md = %q", got)
	}
}

func TestImport_TitleRules(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, sampleSource())
	dest := filepath.Join(t.TempDir(), "kb")
	applyImport(t, src, dest, ImportOptions{DefaultType: "Note"})
	b, err := Load(dest)
	if err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]any{
		"wine/tannin.md":         "Tannin",
		"notes/todo.md":          "todo",           // no H1: the file stem
		"code-fence.md":          "Real heading",   // a # line in a fence is not a heading
		"setext.md":              "setext",         // only ATX H1 counts
		"closing-hashes.md":      "Closing hashes", // optional closing sequence dropped
		"num.md":                 "2024",           // quoted, so it stays a string (§4)
		"crlf.md":                "CRLF",
		"wine/index-imported.md": "Wine",
	} {
		n := b.Nodes[rel]
		if n == nil {
			t.Errorf("%s not imported", rel)
			continue
		}
		if got := n.Frontmatter["title"]; got != want {
			t.Errorf("%s title = %#v, want %#v", rel, got, want)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dest, "crlf.md"))
	if !bytes.HasPrefix(raw, []byte("---\r\ntype: Note\r\n")) {
		t.Errorf("a CRLF file gets a CRLF block: %q", raw)
	}
}

func TestImport_CopyAssets(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, sampleSource())
	if err := os.Chmod(filepath.Join(src, "img", "logo.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "kb")
	plan := applyImport(t, src, dest, ImportOptions{DefaultType: "Note", CopyAssets: true})
	if !plan.Report.AssetsCopied {
		t.Error("report does not say assets were copied")
	}
	got, err := os.ReadFile(filepath.Join(dest, "img", "logo.png"))
	if err != nil || string(got) != "\x89PNG" {
		t.Fatalf("asset = %q, %v", got, err)
	}
	if fi, _ := os.Stat(filepath.Join(dest, "img", "logo.png")); fi.Mode().Perm() != 0o755 {
		t.Errorf("asset mode = %v, want the source's 0755", fi.Mode().Perm())
	}
	if v := ValidateImported(dest, false); !v.OK {
		t.Errorf("validate = %+v", v)
	}
}

func TestImport_NoIgnoreImportsVendoredDirs(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, map[string]string{"node_modules/x/a.md": "# A\n", "b.md": "# B\n"})
	dest := filepath.Join(t.TempDir(), "kb")
	plan := applyImport(t, src, dest, ImportOptions{DefaultType: "Note", NoIgnore: true})
	if len(plan.Report.SkippedDirs) != 0 || len(plan.Report.Files) != 2 {
		t.Fatalf("report = %+v", plan.Report)
	}
	if v := ValidateImported(dest, true); !v.OK {
		t.Errorf("validate = %+v", v)
	}
	b, _ := Load(dest, WithNoIgnore())
	if ok, why := IndexInSyncWithOptions(b, DefaultShapeOptions()); !ok {
		t.Error(why)
	}
}

// A source index.md whose rename target already exists in the source is
// skipped, never overwritten, and the report says so.
func TestImport_CollisionTargetTaken(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, map[string]string{
		"log.md":          "# Log\n",
		"log-imported.md": "# Already here\n",
		"d/index.md":      "# D\n",
	})
	plan, err := PlanImport(src, filepath.Join(t.TempDir(), "kb"), ImportOptions{DefaultType: "Note"})
	if err != nil {
		t.Fatal(err)
	}
	r := plan.Report
	want := []ImportCollision{
		{Source: "d/index.md", Dest: "d/index-imported.md", Action: CollisionRenamed},
		{Source: "log.md", Dest: "log-imported.md", Action: CollisionSkipped},
	}
	if fmt.Sprint(r.Collisions) != fmt.Sprint(want) {
		t.Errorf("collisions = %+v", r.Collisions)
	}
	if _, ok := skippedByPath(r)["log.md"]; !ok {
		t.Error("log.md not listed as skipped")
	}
	if f, ok := importedByDest(r)["log-imported.md"]; !ok || f.Source != "log-imported.md" {
		t.Errorf("the file already named log-imported.md keeps its name: %+v", f)
	}
}

// A reserved-name file that is not imported (no rule types it, or its
// frontmatter does not parse) gets no "renamed" collision: the report would
// otherwise name a renamed file that is never written. It is listed only as
// unmatched or skipped.
func TestImport_CollisionOnlyForImportedFiles(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, map[string]string{
		"index.md":     "# Root index\n",
		"bad/log.md":   "---\ntype: [unclosed\n---\n# Bad\n",
		"ok/index.md":  "# Ok\n",
		"ok/a.md":      "# A\n",
		"bad/other.md": "# Other\n",
	})
	dest := filepath.Join(t.TempDir(), "kb")
	opts := ImportOptions{Rules: mustRules(t, "\"ok/**\": Note\n\"bad/**\": Note\n")}
	plan := applyImport(t, src, dest, opts)
	r := plan.Report
	want := []ImportCollision{
		{Source: "ok/index.md", Dest: "ok/index-imported.md", Action: CollisionRenamed},
	}
	if fmt.Sprint(r.Collisions) != fmt.Sprint(want) {
		t.Errorf("collisions = %+v, want %+v", r.Collisions, want)
	}
	if r.Counts.Collisions != 1 {
		t.Errorf("collision count = %d, want 1", r.Counts.Collisions)
	}
	if fmt.Sprint(r.Unmatched) != "[index.md]" {
		t.Errorf("unmatched = %v, want [index.md]", r.Unmatched)
	}
	if _, ok := skippedByPath(r)["bad/log.md"]; !ok {
		t.Error("bad/log.md not listed as skipped")
	}
	for _, c := range r.Collisions {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(c.Dest))); err != nil {
			t.Errorf("collision %s -> %s reported but not written: %v", c.Source, c.Dest, err)
		}
	}
	for _, gone := range []string{"index-imported.md", "bad/log-imported.md"} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(gone))); err == nil {
			t.Errorf("%s written for a file that was not imported", gone)
		}
	}
}

func TestImport_PathRefusals(t *testing.T) {
	src := t.TempDir()
	writeImportTree(t, src, map[string]string{"a.md": "# A\n"})
	before := fullTreeHash(t, src)

	if _, err := PlanImport(src, filepath.Join(src, "kb"), ImportOptions{DefaultType: "N"}); !errors.Is(err, ErrDestInsideSource) {
		t.Errorf("dest inside source: %v", err)
	}
	if _, err := PlanImport(src, src, ImportOptions{DefaultType: "N"}); !errors.Is(err, ErrDestInsideSource) {
		t.Errorf("dest == source: %v", err)
	}
	// A symlinked dest that resolves inside the source is still inside it.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanImport(src, filepath.Join(link, "kb"), ImportOptions{DefaultType: "N"}); !errors.Is(err, ErrDestInsideSource) {
		t.Errorf("dest via symlink inside source: %v", err)
	}
	full := t.TempDir()
	writeImportTree(t, full, map[string]string{".keep": ""})
	if _, err := PlanImport(src, full, ImportOptions{DefaultType: "N"}); !errors.Is(err, ErrDestNotEmpty) {
		t.Errorf("non-empty dest: %v", err)
	}
	file := filepath.Join(t.TempDir(), "f")
	writeImportTree(t, filepath.Dir(file), map[string]string{"f": "x"})
	if _, err := PlanImport(src, file, ImportOptions{DefaultType: "N"}); !errors.Is(err, ErrDestNotEmpty) {
		t.Errorf("dest is a file: %v", err)
	}
	if _, err := PlanImport(filepath.Join(src, "missing"), filepath.Join(t.TempDir(), "kb"), ImportOptions{}); !errors.Is(err, ErrSourceNotFound) {
		t.Errorf("missing source: %v", err)
	}
	// Negative control: an empty existing dest is accepted.
	empty := t.TempDir()
	if _, err := PlanImport(src, empty, ImportOptions{DefaultType: "N"}); err != nil {
		t.Errorf("empty dest refused: %v", err)
	}
	if after := fullTreeHash(t, src); after != before {
		t.Fatal("a refused import changed the source")
	}
}

// symlinkedCwd makes a work directory reached only through a symlink and
// chdirs into it through the link, so os.Getwd (and filepath.Abs) report the
// unresolved path, as a shell does under macOS's /tmp -> /private/tmp.
func symlinkedCwd(t *testing.T) string {
	t.Helper()
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(link)
	return link
}

// A relative dest inside a relative source is refused when the working
// directory is reached through a symlink: both sides must compare in the same
// resolved form, whether dest is missing or an existing empty directory.
func TestImport_DestInsideSourceUnderSymlinkedCwd(t *testing.T) {
	symlinkedCwd(t)
	writeImportTree(t, "notes", map[string]string{"a.md": "---\ntitle: A\n---\nhi\n"})

	if _, err := PlanImport("notes", "notes/kb", ImportOptions{DefaultType: "Note"}); !errors.Is(err, ErrDestInsideSource) {
		t.Errorf("missing dest inside source: err = %v, want ErrDestInsideSource", err)
	}
	if _, err := PlanImport("notes", "notes", ImportOptions{DefaultType: "Note"}); !errors.Is(err, ErrDestInsideSource) {
		t.Errorf("dest == source: err = %v, want ErrDestInsideSource", err)
	}
	if err := os.Mkdir(filepath.Join("notes", "kb"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := fullTreeHash(t, "notes")
	if _, err := PlanImport("notes", "notes/kb", ImportOptions{DefaultType: "Note"}); !errors.Is(err, ErrDestInsideSource) {
		t.Errorf("existing empty dest inside source: err = %v, want ErrDestInsideSource", err)
	}
	if after := fullTreeHash(t, "notes"); after != before {
		t.Fatal("a refused import changed the source")
	}
}

// Negative control: a sibling dest under the same symlinked working directory
// still plans and imports normally.
func TestImport_SiblingDestUnderSymlinkedCwd(t *testing.T) {
	pinImportClock(t)
	symlinkedCwd(t)
	writeImportTree(t, "notes", map[string]string{"a.md": "---\ntitle: A\n---\nhi\n"})
	before := fullTreeHash(t, "notes")

	plan := applyImport(t, "notes", "kb", ImportOptions{DefaultType: "Note"})
	if !plan.Report.Written {
		t.Error("import did not report written")
	}
	for _, f := range []string{"a.md", "index.md", "log.md"} {
		if _, err := os.Stat(filepath.Join("kb", f)); err != nil {
			t.Errorf("kb/%s: %v", f, err)
		}
	}
	if after := fullTreeHash(t, "notes"); after != before {
		t.Fatal("import changed the source")
	}
}

// Two runs under one pinned clock write byte-identical trees.
func TestImport_Deterministic(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, sampleSource())
	opts := ImportOptions{Rules: mustRules(t, sampleTypeMap), DefaultType: "Note", CopyAssets: true}
	a := filepath.Join(t.TempDir(), "kb")
	b := filepath.Join(t.TempDir(), "kb")
	applyImport(t, src, a, opts)
	applyImport(t, src, b, opts)
	if ha, hb := fullTreeHash(t, a), fullTreeHash(t, b); ha != hb {
		t.Fatal("two runs under one clock differ")
	}
}

// A write that fails part-way removes everything it created, dest included.
func TestImport_RollbackOnFailure(t *testing.T) {
	pinImportClock(t)
	src := t.TempDir()
	writeImportTree(t, src, map[string]string{"a.md": "# A\n", "b/c.md": "# C\n", "d.md": "# D\n"})
	parent := t.TempDir()
	dest := filepath.Join(parent, "new", "kb")
	plan, err := PlanImport(src, dest, ImportOptions{DefaultType: "N"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	prev := fsWriteFile
	fsWriteFile = func(name string, data []byte, perm os.FileMode) error {
		calls++
		if calls == 3 {
			return errors.New("disk full")
		}
		return prev(name, data, perm)
	}
	t.Cleanup(func() { fsWriteFile = prev })
	if err := plan.Apply(); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("apply err = %v", err)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 0 {
		t.Fatalf("rollback left %v under dest's parent", entries)
	}
}

// PathWithin compares a relative root and p in the same resolved form when
// the working directory is reached through a symlink (graph site --out).
func TestPathWithin_SymlinkedCwd(t *testing.T) {
	symlinkedCwd(t)
	if err := os.MkdirAll(filepath.Join("bundle", "wine"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("_site", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		p    string
		want bool
	}{
		{"bundle", true},
		{"bundle/_site", true},
		{"bundle/wine", true},
		{"_site", false},
		{"_site/deeper", false},
		{"bundle-sibling", false},
	} {
		got, err := PathWithin("bundle", tc.p)
		if err != nil {
			t.Fatalf("%s: %v", tc.p, err)
		}
		if got != tc.want {
			t.Errorf("PathWithin(bundle, %s) = %v, want %v", tc.p, got, tc.want)
		}
	}
}

func TestPathWithin(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "wine"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	link := filepath.Join(outside, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		p    string
		want bool
	}{
		{root, true},
		{filepath.Join(root, "wine"), true},
		{filepath.Join(root, "missing", "deeper"), true},
		{filepath.Join(link, "_site"), true},
		{outside, false},
		{filepath.Join(outside, "_site"), false},
		{root + "-sibling", false},
	} {
		got, err := PathWithin(root, tc.p)
		if err != nil {
			t.Fatalf("%s: %v", tc.p, err)
		}
		if got != tc.want {
			t.Errorf("PathWithin(%s) = %v, want %v", tc.p, got, tc.want)
		}
	}
}
