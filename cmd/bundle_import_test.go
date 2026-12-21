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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
)

// importSource writes a small plain-Markdown tree and a type map and returns
// their paths.
func importSource(t *testing.T) (src, typeMap string) {
	t.Helper()
	base := t.TempDir()
	src = filepath.Join(base, "notes")
	for rel, body := range map[string]string{
		"wine/tannin.md": "# Tannin\n\nGrape skins. See [oak](oak.md).\n",
		"wine/oak.md":    "---\ntitle: Oak\nx-acme-owner: cellar\n---\n\nOak adds [tannin](tannin.md).\n",
		"wine/index.md":  "# Wine\n\nA hand-written front page.\n",
		"scratch.md":     "# Scratch\n",
		"broken.md":      "---\ntitle: [unclosed\n---\nbody\n",
		"img/label.png":  "PNG",
	} {
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	typeMap = filepath.Join(base, "types.yaml")
	if err := os.WriteFile(typeMap, []byte("wine/**: Concept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return src, typeMap
}

// dirHash hashes every path (directories included), mode, and byte under root.
func dirHash(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	var lines []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		line := fmt.Sprintf("%s %v", filepath.ToSlash(rel), info.Mode())
		if info.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			line += fmt.Sprintf(" %x", sha256.Sum256(b))
		}
		lines = append(lines, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	for _, l := range lines {
		fmt.Fprintln(h, l)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestBundleImportCmd_DryRunWritesZeroBytes(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1767225600")
	src, tm := importSource(t)
	before := dirHash(t, src)
	parent := t.TempDir()
	dest := filepath.Join(parent, "kb")

	out, err := runOKF(t, "bundle", "import", src, dest, "--type-map", tm)
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if _, err := os.Stat(dest); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("dry run created %s", dest)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 0 {
		t.Fatalf("dry run wrote %v", entries)
	}
	if dirHash(t, src) != before {
		t.Fatal("dry run changed the source")
	}
	for _, want := range []string{
		"Dry run: nothing written.",
		"5 Markdown files: 3 to import, 1 with no type, 1 skipped.",
		"  3  wine/** -> Concept",
		"No type (no rule matched and no --default-type), not imported:\n  scratch.md",
		"broken.md: frontmatter does not parse",
		"wine/index.md -> wine/index-imported.md",
		"Other files, not copied (pass --copy-assets to copy them):\n  img/label.png",
		"Links are not rewritten",
		"To apply:\n  okfctl bundle import " + shellQuote(src) + " " + shellQuote(dest) + " --type-map " + shellQuote(tm) + " --write",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q:\n%s", want, out)
		}
	}
}

// The printed apply command, run as is, writes the bundle the dry run
// described, which then passes validate and lint shows only the classes an
// import can't settle on its own.
func TestBundleImportCmd_ApplyCommandWritesValidBundle(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1767225600")
	src, tm := importSource(t)
	dest := filepath.Join(t.TempDir(), "kb")
	before := dirHash(t, src)

	stdout, _, err := runMachine(t, "bundle", "import", src, dest, "--type-map", tm, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data okf.ImportReport `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatal(err)
	}
	args := strings.Fields(env.Data.ApplyCommand)
	if len(args) < 3 || args[0] != "okfctl" || args[len(args)-1] != "--write" {
		t.Fatalf("apply command = %q", env.Data.ApplyCommand)
	}
	out, err := runOKF(t, args[1:]...)
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Wrote 3 nodes from") || !strings.Contains(out, "validate: OK: bundle conforms to the OKF spec floor") {
		t.Errorf("write report:\n%s", out)
	}
	if dirHash(t, src) != before {
		t.Fatal("--write changed the source")
	}
	if out, err := runOKF(t, "validate", dest); err != nil || !strings.Contains(out, "OK: bundle conforms") {
		t.Fatalf("validate: %v\n%s", err, out)
	}
	if out, err := runOKF(t, "index", "check", dest); err != nil {
		t.Fatalf("index check: %v\n%s", err, out)
	}
	lintOut, _, err := runMachine(t, "lint", dest, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	var lint struct {
		Data []struct {
			Check string `json:"check"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(lintOut), &lint); err != nil {
		t.Fatal(err)
	}
	// An import writes nodes, not curation: orphans and coverage gaps are
	// what a fresh tree has. Any other class is a defect in what import wrote.
	for _, f := range lint.Data {
		if f.Check != okf.CheckOrphan && f.Check != okf.CheckCoverageGap {
			t.Errorf("lint finding class %q after import", f.Check)
		}
	}
}

func TestBundleImportCmd_RefusalsAndCodes(t *testing.T) {
	src, _ := importSource(t)
	before := dirHash(t, src)
	full := t.TempDir()
	if err := os.WriteFile(filepath.Join(full, "keep.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fullBefore := dirHash(t, full)
	cases := []struct {
		name string
		args []string
		code envelope.Code
	}{
		{"dest inside source", []string{src, filepath.Join(src, "kb")}, envelope.CodeDestInsideSource},
		{"dest is source", []string{src, src}, envelope.CodeDestInsideSource},
		{"non-empty dest", []string{src, full}, envelope.CodeDestNotEmpty},
		{"missing source", []string{filepath.Join(src, "nope"), filepath.Join(t.TempDir(), "kb")}, envelope.CodeSourceNotFound},
		{"one arg", []string{src}, envelope.CodeUsage},
		{"missing type map", []string{src, filepath.Join(t.TempDir(), "kb"), "--type-map", filepath.Join(src, "none.yaml")}, envelope.CodeUsage},
		{"empty default", []string{src, filepath.Join(t.TempDir(), "kb"), "--default-type", " "}, envelope.CodeUsage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, write := range []bool{false, true} {
				args := append([]string{"bundle", "import"}, tc.args...)
				if write {
					args = append(args, "--write")
				}
				stdout, _, err := runMachine(t, append(args, "--format", "json")...)
				if err == nil {
					t.Fatalf("%v: want a refusal", args)
				}
				env := decodeEnvelope(t, stdout)
				if env.Status != envelope.StatusError || env.Error == nil || env.Error.Code != tc.code {
					t.Errorf("%v: error = %+v, want code %s", args, env.Error, tc.code)
				}
			}
		})
	}
	if dirHash(t, src) != before {
		t.Fatal("a refused import changed the source")
	}
	if dirHash(t, full) != fullBefore {
		t.Fatal("a refused import changed the non-empty dest")
	}
}

// The JSON report validates, read closed, against the published schema, on a
// dry run and after --write.
func TestBundleImportCmd_JSONMatchesSchema(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1767225600")
	src, tm := importSource(t)
	dest := filepath.Join(t.TempDir(), "kb")
	s := parseGenerated(t, "bundle import")
	for _, extra := range [][]string{nil, {"--copy-assets", "--write"}} {
		args := append([]string{"bundle", "import", src, dest, "--type-map", tm, "--format", "json"}, extra...)
		stdout, _, err := runMachine(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if errs := s.ValidateClosed(decodeAny(t, stdout)); len(errs) != 0 {
			t.Errorf("%v output fails its schema:\n%s", extra, strings.Join(errs, "\n"))
		}
		env := decodeEnvelope(t, stdout)
		if env.Okfctl.Command != "bundle import" || env.Status != envelope.StatusOK {
			t.Errorf("envelope = %+v", env)
		}
		var data okf.ImportReport
		if err := json.Unmarshal(env.Data, &data); err != nil {
			t.Fatal(err)
		}
		if written := len(extra) > 0; data.Written != written || (data.Validation != nil) != written || (data.ApplyCommand != "") == written {
			t.Errorf("%v: written=%v validation=%v apply=%q", extra, data.Written, data.Validation, data.ApplyCommand)
		}
	}
}

// Two runs under one SOURCE_DATE_EPOCH write byte-identical bundles, and the
// stamped timestamp is that instant in UTC, the form node new writes.
func TestBundleImportCmd_SourceDateEpochDeterministic(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1767225600") // 2026-01-01T00:00:00Z
	src, tm := importSource(t)
	a := filepath.Join(t.TempDir(), "kb")
	b := filepath.Join(t.TempDir(), "kb")
	for _, d := range []string{a, b} {
		if out, err := runOKF(t, "bundle", "import", src, d, "--type-map", tm, "--default-type", "Note", "--copy-assets", "--write"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	if dirHash(t, a) != dirHash(t, b) {
		t.Fatal("two runs under one SOURCE_DATE_EPOCH differ")
	}
	got, _ := os.ReadFile(filepath.Join(a, "scratch.md"))
	want := "---\ntype: Note\ntitle: Scratch\ncreated: 2026-01-01T00:00:00Z\nmodified: 2026-01-01T00:00:00Z\n---\n# Scratch\n"
	if string(got) != want {
		t.Errorf("scratch.md\n got %q\nwant %q", got, want)
	}
	log, _ := os.ReadFile(filepath.Join(a, "log.md"))
	if string(log) != "# Change Log\n\n## 2026-01-01\n* imported 4 node(s) from notes with okfctl bundle import\n" {
		t.Errorf("log.md = %q", log)
	}
}

// Negative control: bundle init and bundle info print exactly what they did
// before import existed.
func TestBundleImportCmd_InitAndInfoUnchanged(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "kb")
	out, err := runOKF(t, "bundle", "init", dir)
	if err != nil || out != "Initialized OKF bundle in "+dir+"\n" {
		t.Fatalf("init = %q, %v", out, err)
	}
	idx, _ := os.ReadFile(filepath.Join(dir, "index.md"))
	if string(idx) != "---\nokf_version: \"0.3\"\n---\n\n# Knowledge Base\n\n_Progressive-disclosure entry point. Add \"start here\" links as nodes land._\n" {
		t.Errorf("init index.md = %q", idx)
	}
	lg, _ := os.ReadFile(filepath.Join(dir, "log.md"))
	if string(lg) != "# Change Log\n\n_No entries yet. Record changes with `okfctl log append`._\n" {
		t.Errorf("init log.md = %q", lg)
	}
	out, err = runOKF(t, "bundle", "info", dir)
	if err != nil || out != "nodes: 0\nreserved: 2\nokf_version: 0.3 (declared in index.md)\n" {
		t.Fatalf("info = %q, %v", out, err)
	}
}

// pflag reads a backquoted word in a flag's usage as the argument's name, so
// help would print "--type-map pattern: Type". The placeholder must name the
// file the flag takes.
func TestBundleImportCmd_TypeMapHelpPlaceholder(t *testing.T) {
	out, err := runOKF(t, "bundle", "import", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "--type-map file ") {
		t.Errorf("help does not show --type-map file:\n%s", out)
	}
	if strings.Contains(out, "--type-map pattern") {
		t.Errorf("help shows the rule shape as the placeholder:\n%s", out)
	}
	if !strings.Contains(out, "ordered pattern: Type rules") {
		t.Errorf("help lost the rule shape:\n%s", out)
	}
}
