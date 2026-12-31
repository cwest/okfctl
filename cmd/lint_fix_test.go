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
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const fixIndex = "# Index\n\n- [A](a.md)\n- [B](b.md)\n- [Tannin](wine/tannin.md)\n"

// fixBundle: a.md mentions Tannin twice (one finding), b.md mentions it only
// in a code span (no finding), wine/tannin.md is the target.
func fixBundle(t *testing.T) string {
	t.Helper()
	return writeLintFixture(t, map[string]string{
		"index.md":       fixIndex,
		"a.md":           doc("Concept", "A", "Tannin dries the palate. Tannin again."),
		"b.md":           doc("Concept", "B", "Run `tannin` here."),
		"wine/tannin.md": doc("Concept", "Tannin", "Astringency."),
	})
}

// bundleSum hashes every file under dir (path and bytes), for a
// byte-identical check.
func bundleSum(t *testing.T, dir string) string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(dir, p)
		h.Write([]byte(rel + "\x00"))
		h.Write(b)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// --dry-run prints every planned edit and leaves the bundle byte-identical.
func TestLintFix_DryRunWritesNothing(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1798675200")
	dir := fixBundle(t)
	before := bundleSum(t, dir)
	out, err := runOKF(t, "lint", "--fix", "missing-xref", "--dry-run", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if after := bundleSum(t, dir); after != before {
		t.Fatalf("--dry-run changed the bundle:\n%s", out)
	}
	for _, want := range []string{
		`would link a.md:8 "Tannin" -> wine/tannin.md`,
		"  - Tannin dries the palate. Tannin again.",
		"  + [Tannin](/wine/tannin.md) dries the palate. Tannin again.",
		"1 link(s) in 1 node(s) would be added (dry run; nothing written)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("dry run output missing %q:\n%s", want, out)
		}
	}
}

// The applied run writes the link, stamps modified, logs one "edited" line per
// node, rebuilds the index, and leaves lint with no missing-xref. A second run
// changes nothing.
func TestLintFix_AppliesThroughEditPath(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1798675200") // 2026-12-31T00:00:00Z
	dir := fixBundle(t)
	bBefore := readFile(t, filepath.Join(dir, "b.md"))
	out, err := runOKF(t, "lint", "--fix", "missing-xref", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, `linked a.md:8 "Tannin" -> wine/tannin.md`) ||
		!strings.Contains(out, "1 link(s) added in 1 node(s); bundle valid") {
		t.Fatalf("output:\n%s", out)
	}
	a := readFile(t, filepath.Join(dir, "a.md"))
	if !strings.Contains(a, "\n[Tannin](/wine/tannin.md) dries the palate. Tannin again.\n") {
		t.Fatalf("a.md:\n%s", a)
	}
	if !strings.Contains(a, "modified: \"2026-12-31T00:00:00Z\"") && !strings.Contains(a, "modified: 2026-12-31T00:00:00Z") {
		t.Fatalf("a.md not stamped:\n%s", a)
	}
	if got := readFile(t, filepath.Join(dir, "b.md")); got != bBefore {
		t.Fatalf("b.md (code-span mention only) changed:\n%s", got)
	}
	log := readFile(t, filepath.Join(dir, "log.md"))
	if strings.Count(log, "edited a.md") != 1 || strings.Contains(log, "edited b.md") {
		t.Fatalf("log.md:\n%s", log)
	}
	lint, _ := runOKF(t, "lint", dir)
	if strings.Contains(lint, "missing-xref") {
		t.Fatalf("missing-xref after fix:\n%s", lint)
	}
	sum := bundleSum(t, dir)
	out2, err := runOKF(t, "lint", "--fix", "missing-xref", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out2)
	}
	if !strings.Contains(out2, "No missing-xref findings to fix.") {
		t.Fatalf("second run output:\n%s", out2)
	}
	if bundleSum(t, dir) != sum {
		t.Fatal("second run changed the bundle")
	}
}

// .okf xref_ignore keeps a common-word title out of lint and out of the fix.
func TestLintFix_XrefIgnoreSidecar(t *testing.T) {
	dir := writeLintFixture(t, map[string]string{
		".okf":     "xref_ignore: grain\n",
		"index.md": "# Index\n\n- [A](a.md)\n- [Grain](grain.md)\n",
		"a.md":     doc("Concept", "A", "Cut along the grain."),
		"grain.md": doc("Concept", "Grain", "Loads data."),
	})
	out, err := runOKF(t, "lint", dir)
	if err != nil || strings.Contains(out, "missing-xref") {
		t.Fatalf("ignored title reported (err %v):\n%s", err, out)
	}
	out, err = runOKF(t, "lint", "--fix", "missing-xref", "--dry-run", dir)
	if err != nil || !strings.Contains(out, "No missing-xref findings to fix.") {
		t.Fatalf("ignored title planned (err %v):\n%s", err, out)
	}
}

// A fix that would leave the bundle failing validate writes nothing: the
// node, log.md and index.md stay byte for byte as they were (the node edit
// --body-file contract).
func TestLintFix_ValidateFailureWritesNothing(t *testing.T) {
	dir := writeLintFixture(t, map[string]string{
		// A bundle-root index carrying a concept key fails validate (§8.1)
		// whether or not the fix runs, so the fix must refuse to write.
		"index.md":       "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n- [Tannin](wine/tannin.md)\n",
		"a.md":           doc("Concept", "A", "Tannin here."),
		"wine/tannin.md": doc("Concept", "Tannin", "Astringency."),
	})
	before := bundleSum(t, dir)
	out, err := runOKF(t, "lint", "--fix", "missing-xref", dir)
	if err == nil || !strings.Contains(err.Error(), "nothing written") {
		t.Fatalf("want a validation refusal, got err %v:\n%s", err, out)
	}
	if bundleSum(t, dir) != before {
		t.Fatal("a refused fix changed the bundle")
	}
}

// Flag combinations lint can't honor are usage errors that write nothing.
func TestLintFix_UnknownCheckAndBadCombos(t *testing.T) {
	dir := fixBundle(t)
	cases := [][]string{
		{"lint", "--fix", "orphan", dir},
		{"lint", "--dry-run", dir},
		{"lint", "--fix", "missing-xref", "--strict", dir},
		{"lint", "--fix", "missing-xref", "--format", "json", dir},
		{"lint", "--fix", "missing-xref", "--semantic", dir},
	}
	before := bundleSum(t, dir)
	for _, args := range cases {
		if out, err := runOKF(t, args...); err == nil {
			t.Fatalf("%v: want a usage error, got:\n%s", args, out)
		}
	}
	if bundleSum(t, dir) != before {
		t.Fatal("a refused run changed the bundle")
	}
}

// Pairs with no linkable mention are listed, not silently dropped.
func TestLintFix_ReportsSkipped(t *testing.T) {
	dir := writeLintFixture(t, map[string]string{
		"index.md":       fixIndex,
		"a.md":           doc("Concept", "A", "See https://example.com/tannin today."),
		"b.md":           doc("Concept", "B", "Nothing."),
		"wine/tannin.md": doc("Concept", "Tannin", "Astringency."),
	})
	out, err := runOKF(t, "lint", "--fix", "missing-xref", "--dry-run", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, `skip a.md: no linkable mention of "Tannin" (wine/tannin.md)`) {
		t.Fatalf("output:\n%s", out)
	}
}

// #419: --fix --dry-run lists a pair whose only mention is a citation entry
// as skipped, and the real run leaves the entry alone while lint keeps
// reporting the finding.
func TestLintFix_SkipsCitationEntry(t *testing.T) {
	entry := "[8] Tannin Project. https://example.com/tannin-project"
	dir := writeLintFixture(t, map[string]string{
		"index.md":       fixIndex,
		"a.md":           doc("Concept", "A", "A claim.[8]\n\n## Citations\n\n"+entry),
		"b.md":           doc("Concept", "B", "Nothing."),
		"wine/tannin.md": doc("Concept", "Tannin", "Astringency."),
	})
	out, err := runOKF(t, "lint", "--fix", "missing-xref", "--dry-run", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, `skip a.md: no linkable mention of "Tannin" (wine/tannin.md)`) ||
		!strings.Contains(out, "0 link(s) in 0 node(s) would be added") || strings.Contains(out, "would link") {
		t.Fatalf("dry-run output:\n%s", out)
	}
	before := readFile(t, filepath.Join(dir, "a.md"))
	if out, err = runOKF(t, "lint", "--fix", "missing-xref", dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(dir, "a.md")); got != before {
		t.Fatalf("citation entry edited:\n%s", got)
	}
	if lint, _ := runOKF(t, "lint", dir); !strings.Contains(lint, "missing-xref") {
		t.Fatalf("finding no longer reported:\n%s", lint)
	}
}

// --since narrows the fix to nodes changed since the ref, as it narrows the
// report.
func TestLintFix_SinceScopesSources(t *testing.T) {
	dir := writeLintFixture(t, map[string]string{
		"index.md":       fixIndex,
		"a.md":           doc("Concept", "A", "Tannin in a."),
		"b.md":           doc("Concept", "B", "Tannin in b."),
		"wine/tannin.md": doc("Concept", "Tannin", "Astringency."),
	})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "commit.gpgsign", "false")
	git(t, dir, "config", "tag.gpgsign", "false")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	git(t, dir, "tag", "base")
	writeNode(t, dir, "b.md", doc("Concept", "B", "Tannin in b, edited."))
	out, err := runOKF(t, "lint", "--fix", "missing-xref", "--dry-run", "--since", "base", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "would link b.md:8") || strings.Contains(out, "a.md") {
		t.Fatalf("--since should plan b.md only:\n%s", out)
	}
}
