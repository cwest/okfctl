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
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

// changedSinceRepo builds a git repo holding bundle kb/ with a.md committed in
// the base commit and b.md added in the next, so `--changed-since HEAD~1`
// should select exactly b.md. It returns the real repo dir and a symlink that
// points at it; the symlink is made here so the test runs on Linux CI too.
func changedSinceRepo(t *testing.T) (realDir, linkDir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	base := t.TempDir()
	realDir = filepath.Join(base, "real")
	kb := filepath.Join(realDir, "kb")
	if err := os.MkdirAll(kb, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(kb, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, realDir, "init", "-q")
	write("index.md", "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n")
	write("a.md", "---\ntype: Concept\ntitle: A\n---\n\n# A\n\nAlpha.\n")
	git(t, realDir, "add", "-A")
	git(t, realDir, "commit", "-qm", "base")
	write("b.md", "---\ntype: Concept\ntitle: B\n---\n\n# B\n\nBeta.\n")
	git(t, realDir, "add", "-A")
	git(t, realDir, "commit", "-qm", "two")

	linkDir = filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	return realDir, linkDir
}

// A bundle reached through a symlinked directory must select the same changed
// nodes as the same bundle reached by its real path. git reports the repo top
// level with symlinks resolved, so the bundle root has to be resolved the same
// way before the two are related.
func TestEvalSampleChangedSince_SymlinkedBundlePath(t *testing.T) {
	realDir, linkDir := changedSinceRepo(t)
	viaReal, err := runOKF(t, "eval", "sample", "--changed-since", "HEAD~1", "--format", "md", filepath.Join(realDir, "kb"))
	if err != nil {
		t.Fatalf("eval sample (real path) should exit 0: %v\n%s", err, viaReal)
	}
	viaLink, err := runOKF(t, "eval", "sample", "--changed-since", "HEAD~1", "--format", "md", filepath.Join(linkDir, "kb"))
	if err != nil {
		t.Fatalf("eval sample (symlinked path) should exit 0: %v\n%s", err, viaLink)
	}
	for name, out := range map[string]string{"real": viaReal, "symlinked": viaLink} {
		// Positive control: the changed node is sampled.
		if !strings.Contains(out, "## b.md") {
			t.Errorf("%s path: changed node b.md not sampled, got:\n%s", name, out)
		}
		// Negative control: the unchanged node stays out.
		if strings.Contains(out, "## a.md") {
			t.Errorf("%s path: unchanged node a.md sampled, got:\n%s", name, out)
		}
	}
	if viaReal != viaLink {
		t.Errorf("real and symlinked bundle paths must give identical output\nreal:\n%s\nsymlinked:\n%s", viaReal, viaLink)
	}
}

// changedNodePaths, called directly through the symlink, returns exactly the
// changed node.
func TestChangedNodePaths_SymlinkedBundleDir(t *testing.T) {
	realDir, linkDir := changedSinceRepo(t)
	for name, dir := range map[string]string{"real": filepath.Join(realDir, "kb"), "symlinked": filepath.Join(linkDir, "kb")} {
		b, err := okf.Load(dir)
		if err != nil {
			t.Fatalf("%s: load: %v", name, err)
		}
		got, err := changedNodePaths(dir, "HEAD~1", b)
		if err != nil {
			t.Fatalf("%s: changedNodePaths: %v", name, err)
		}
		if len(got) != 1 || got[0] != "b.md" {
			t.Errorf("%s: changedNodePaths = %v, want [b.md]", name, got)
		}
	}
}
