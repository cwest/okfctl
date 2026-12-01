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

package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// skipIfRoot skips a test that relies on directory permissions to make a
// filesystem call fail; root bypasses them.
func skipIfRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("needs POSIX permissions enforced (non-root, non-Windows)")
	}
}

// readOnlyDir makes dir read-only for the rest of the test and restores it on
// cleanup so t.TempDir can delete it.
func readOnlyDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// A `node mv` whose rename fails (read-only destination directory) exits
// non-zero and leaves every inbound note byte-identical, with the node still
// at its old path (issue #296 repro).
func TestNodeMv_RenameFailureLeavesBundleUnchanged(t *testing.T) {
	skipIfRoot(t)
	dir := t.TempDir()
	writeRaw(t, dir, "oak.md", nodeDoc("Oak")+"\nOak barrels.\n")
	writeRaw(t, dir, "wine.md", nodeDoc("Wine")+"\nSee [oak](oak.md).\n")
	writeRaw(t, dir, "archive/old.md", nodeDoc("Old")+"\nKept.\n")
	readOnlyDir(t, filepath.Join(dir, "archive"))
	before := cliTreeHash(t, dir)
	wine, _ := os.ReadFile(filepath.Join(dir, "wine.md"))

	if _, err := runOKF(t, "node", "mv", "oak.md", "archive/oak.md", "--bundle", dir); err == nil {
		t.Fatal("node mv succeeded; want the rename to fail")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "wine.md")); string(got) != string(wine) {
		t.Fatalf("wine.md changed after failed mv:\n got %q\nwant %q", got, wine)
	}
	if _, err := os.Stat(filepath.Join(dir, "oak.md")); err != nil {
		t.Fatalf("oak.md left its old path: %v", err)
	}
	if cliTreeHash(t, dir) != before {
		t.Fatal("bundle not byte-identical after failed mv")
	}
}

// A `node promote` that fails part-way (bar/ read-only, so bar/bar.md cannot be
// written after foo is fully promoted and every link rewritten) leaves the
// bundle byte-identical, and a rerun once the cause is fixed succeeds.
func TestNodePromote_FailureLeavesBundleUnchangedAndRerunSucceeds(t *testing.T) {
	skipIfRoot(t)
	dir := mkPromoteCLIBundle(t, promoteFixtureFiles())
	bar := filepath.Join(dir, "bar")
	readOnlyDir(t, bar)
	before := cliTreeHash(t, dir)

	if _, err := runOKF(t, "node", "promote", dir); err == nil {
		t.Fatal("node promote succeeded; want the bar/bar.md write to fail")
	}
	if cliTreeHash(t, dir) != before {
		t.Fatal("bundle not byte-identical after failed promote")
	}

	if err := os.Chmod(bar, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := runOKF(t, "node", "promote", dir); err != nil {
		t.Fatalf("rerun after fixing the cause: err=%v out=%q", err, out)
	}
	for _, p := range []string{"foo/foo.md", "bar/bar.md"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Fatalf("rerun did not create %s: %v", p, err)
		}
	}
	if out, err := runOKF(t, "validate", dir); err != nil {
		t.Fatalf("validate after rerun: err=%v out=%q", err, out)
	}
}
