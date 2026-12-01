// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package okf

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// failNthWrite swaps the fsWriteFile seam for one that fails the nth call
// (1-based) whose path ends in suffix (empty suffix matches every call). It
// restores the real seam when the test ends.
func failNthWrite(t *testing.T, n int, suffix string) {
	t.Helper()
	real := fsWriteFile
	calls := 0
	fsWriteFile = func(name string, data []byte, perm os.FileMode) error {
		if strings.HasSuffix(filepath.ToSlash(name), suffix) {
			calls++
			if calls == n {
				return errors.New("injected write failure")
			}
		}
		return real(name, data, perm)
	}
	t.Cleanup(func() { fsWriteFile = real })
}

// fiveInbound is a bundle where five notes link to oak.md, so a move rewrites
// five files in sorted order: a.md, b.md, c.md, d.md, e.md.
func fiveInbound() map[string]string {
	files := map[string]string{"oak.md": nodeSrc("Oak")}
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		files[n+".md"] = nodeSrc(strings.ToUpper(n)) + "See [oak](oak.md).\n"
	}
	return files
}

// AC1: the rename fails (destination directory read-only). Every rewritten
// note is restored and the node stays at its old path.
func TestApplyMove_RenameFailureRestoresRewrites(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("needs POSIX permissions enforced (non-root, non-Windows)")
	}
	root, b := mkMoveBundle(t, map[string]string{
		"wine.md":         nodeSrc("Wine") + "See [oak](oak.md).\n",
		"oak.md":          nodeSrc("Oak"),
		"archive/keep.md": nodeSrc("Keep"),
	})
	archive := filepath.Join(root, "archive")
	if err := os.Chmod(archive, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(archive, 0o755) })
	before := treeHash(t, root)
	wine := readBody(t, root, "wine.md")

	rw, err := PlanMove(b, "oak.md", "archive/oak.md")
	if err != nil {
		t.Fatalf("PlanMove: %v", err)
	}
	if err := ApplyMove(root, b, "oak.md", "archive/oak.md", rw); err == nil {
		t.Fatal("ApplyMove succeeded; want rename failure")
	}
	if got := readBody(t, root, "wine.md"); got != wine {
		t.Fatalf("wine.md changed after failed move:\n got %q\nwant %q", got, wine)
	}
	if _, err := os.Stat(filepath.Join(root, "oak.md")); err != nil {
		t.Fatalf("oak.md left its old path: %v", err)
	}
	if after := treeHash(t, root); after != before {
		t.Fatal("bundle not byte-identical after failed move")
	}
}

// AC1 (rename seam): a rename failure into a directory the move had to create
// also removes that directory again.
func TestApplyMove_RenameFailureRemovesCreatedDirs(t *testing.T) {
	root, b := mkMoveBundle(t, fiveInbound())
	real := fsRename
	fsRename = func(string, string) error { return errors.New("injected rename failure") }
	t.Cleanup(func() { fsRename = real })
	before := treeHash(t, root)

	rw, _ := PlanMove(b, "oak.md", "deep/nested/oak.md")
	err := ApplyMove(root, b, "oak.md", "deep/nested/oak.md", rw)
	if err == nil || !strings.Contains(err.Error(), "injected rename failure") {
		t.Fatalf("err = %v; want the rename failure", err)
	}
	if treeHash(t, root) != before {
		t.Fatal("bundle not byte-identical after failed move")
	}
	if _, err := os.Stat(filepath.Join(root, "deep")); !os.IsNotExist(err) {
		t.Fatalf("created directory deep/ left behind: %v", err)
	}
}

// AC2: a write fails on the Nth rewrite. Every note is byte-identical to its
// pre-run state, whichever N fails.
func TestApplyMove_MidRewriteFailureRestoresAll(t *testing.T) {
	for n := 1; n <= 5; n++ {
		root, b := mkMoveBundle(t, fiveInbound())
		before := treeHash(t, root)
		failNthWrite(t, n, "")
		rw, _ := PlanMove(b, "oak.md", "cellar/oak.md")
		err := ApplyMove(root, b, "oak.md", "cellar/oak.md", rw)
		if err == nil || !strings.Contains(err.Error(), "injected write failure") {
			t.Fatalf("n=%d: err = %v; want the write failure", n, err)
		}
		if treeHash(t, root) != before {
			t.Fatalf("n=%d: bundle not byte-identical after failed rewrite", n)
		}
	}
}

// AC2 (no seam): a read-only note makes a real write fail mid-run.
func TestApplyMove_ReadOnlyNoteRestoresAll(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("needs POSIX permissions enforced (non-root, non-Windows)")
	}
	root, b := mkMoveBundle(t, fiveInbound())
	ro := filepath.Join(root, "c.md")
	if err := os.Chmod(ro, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o644) })
	before := treeHash(t, root)
	rw, _ := PlanMove(b, "oak.md", "cellar/oak.md")
	if err := ApplyMove(root, b, "oak.md", "cellar/oak.md", rw); err == nil {
		t.Fatal("ApplyMove succeeded; want write failure on c.md")
	}
	if treeHash(t, root) != before {
		t.Fatal("bundle not byte-identical after failed rewrite")
	}
}

// The rewrites land in sorted path order, so a failure on the Nth write always
// leaves the same files touched (before rollback).
func TestApplyMove_WritesInSortedOrder(t *testing.T) {
	root, b := mkMoveBundle(t, fiveInbound())
	real := fsWriteFile
	var order []string
	fsWriteFile = func(name string, data []byte, perm os.FileMode) error {
		rel, _ := filepath.Rel(root, name)
		order = append(order, filepath.ToSlash(rel))
		return real(name, data, perm)
	}
	t.Cleanup(func() { fsWriteFile = real })
	rw, _ := PlanMove(b, "oak.md", "cellar/oak.md")
	if err := ApplyMove(root, b, "oak.md", "cellar/oak.md", rw); err != nil {
		t.Fatalf("ApplyMove: %v", err)
	}
	if got := strings.Join(order, ","); got != "a.md,b.md,c.md,d.md,e.md" {
		t.Fatalf("write order = %s", got)
	}
}

// AC4: when a restore also fails, the error names every file left changed.
func TestApplyMove_RestoreFailureNamesChangedFiles(t *testing.T) {
	root, b := mkMoveBundle(t, fiveInbound())
	real := fsWriteFile
	calls := 0
	fsWriteFile = func(name string, data []byte, perm os.FileMode) error {
		calls++
		switch {
		case calls <= 3: // a.md, b.md, c.md rewritten
			return real(name, data, perm)
		case calls == 4: // d.md fails: triggers rollback
			return errors.New("injected write failure")
		default: // every restore fails
			return errors.New("injected restore failure")
		}
	}
	t.Cleanup(func() { fsWriteFile = real })
	rw, _ := PlanMove(b, "oak.md", "cellar/oak.md")
	err := ApplyMove(root, b, "oak.md", "cellar/oak.md", rw)
	if err == nil {
		t.Fatal("ApplyMove succeeded; want failure")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "write d.md: injected write failure") {
		t.Fatalf("error %q does not lead with the original cause", msg)
	}
	_, left, ok := strings.Cut(msg, "left changed: ")
	if !ok {
		t.Fatalf("error %q has no left-changed list", msg)
	}
	want := "a.md (injected restore failure), b.md (injected restore failure), c.md (injected restore failure)"
	// d.md was never changed (its write failed before touching it) and e.md was
	// never attempted: neither may be reported as left changed.
	if left != want {
		t.Fatalf("left changed = %q\nwant          %q", left, want)
	}
}

// promoteFixture: two directory-concept indexes, each linked from notes.
func promoteFixture() map[string]string {
	return map[string]string{
		"index.md":     "# KB\n",
		"foo/index.md": dirConceptIndex("Foo", "2026-01-01", "\n# Foo\n"),
		"zed/index.md": dirConceptIndex("Zed", "2026-01-01", "\n# Zed\n"),
		"alpha.md":     nodeSrc("Alpha") + "See [foo](foo/index.md) and [zed](zed/).\n",
		"beta.md":      nodeSrc("Beta") + "See [foo](foo/).\n",
	}
}

// AC3: a failure after the link rewrites (the new concept write) and at the
// old-index remove step each leave the bundle byte-identical; a rerun after
// the cause is gone succeeds.
func TestPromoteApply_FailureRollsBackAndRerunSucceeds(t *testing.T) {
	cases := []struct {
		name   string
		inject func(t *testing.T)
	}{
		{"first concept write", func(t *testing.T) { failNthWrite(t, 1, "foo/foo.md") }},
		{"second concept write", func(t *testing.T) { failNthWrite(t, 1, "zed/zed.md") }},
		{"first index remove", func(t *testing.T) { failNthRemove(t, 1) }},
		{"second index remove", func(t *testing.T) { failNthRemove(t, 2) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, b := mkPromoteBundle(t, promoteFixture())
			before := treeHash(t, dir)
			plan, err := PromotePlan(b, "")
			if err != nil {
				t.Fatalf("PromotePlan: %v", err)
			}
			realW, realR := fsWriteFile, fsRemove
			tc.inject(t)
			if err := PromoteApply(dir, b, plan); err == nil {
				t.Fatal("PromoteApply succeeded; want injected failure")
			}
			if treeHash(t, dir) != before {
				t.Fatal("bundle not byte-identical after failed promote")
			}
			fsWriteFile, fsRemove = realW, realR // cause fixed

			b2, err := Load(dir)
			if err != nil {
				t.Fatalf("reload: %v", err)
			}
			plan2, err := PromotePlan(b2, "")
			if err != nil {
				t.Fatalf("rerun PromotePlan: %v", err)
			}
			if err := PromoteApply(dir, b2, plan2); err != nil {
				t.Fatalf("rerun PromoteApply: %v", err)
			}
			for _, p := range []string{"foo/foo.md", "zed/zed.md"} {
				if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
					t.Fatalf("rerun did not create %s: %v", p, err)
				}
			}
		})
	}
}

// AC4 (promote): a failed restore of a created concept file is reported.
func TestPromoteApply_RestoreFailureNamesChangedFiles(t *testing.T) {
	dir, b := mkPromoteBundle(t, promoteFixture())
	plan, _ := PromotePlan(b, "")
	realR := fsRemove
	fsRemove = func(name string) error {
		return errors.New("injected remove failure")
	}
	t.Cleanup(func() { fsRemove = realR })
	err := PromoteApply(dir, b, plan)
	if err == nil {
		t.Fatal("PromoteApply succeeded; want failure")
	}
	// The first old-index remove fails; rolling back must remove foo/foo.md,
	// which also fails, so foo/foo.md is left changed and must be named.
	if !strings.Contains(err.Error(), "foo/foo.md") {
		t.Fatalf("error %q does not name foo/foo.md", err)
	}
}

func failNthRemove(t *testing.T, n int) {
	t.Helper()
	real := fsRemove
	calls := 0
	fsRemove = func(name string) error {
		if strings.HasSuffix(filepath.ToSlash(name), "/index.md") {
			calls++
			if calls == n {
				return errors.New("injected remove failure")
			}
		}
		return real(name)
	}
	t.Cleanup(func() { fsRemove = real })
}
