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
	"time"
)

// describedBuildLine is the root index bullet for a content-bearing build/
// topic directory after a curator added a description (OKF v0.3 §8: the
// description is curator-owned; the shape suffix is tool-owned).
const describedBuildLine = "* [Build](build/) - Build tools and how to run them. (1 concept · Concept)"

// describedBuildBundle writes the issue #330 fixture: a topic directory named
// build/ (a DefaultSkipDirs name) holding real authored content, a guides/
// directory, and a root index built with --no-ignore whose build/ line carries
// a curator description. With git=true the bundle is also a git repo whose
// guides/start.md modified date drifts from its commit day, so `node refresh`
// has work to do.
func describedBuildBundle(t *testing.T, git bool) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := runOKF(t, "bundle", "init", dir); err != nil {
		t.Fatalf("bundle init: %v", err)
	}
	write := func(rel, content string) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("build/make.md", "---\ntype: Concept\ntitle: Make\n---\n\nBody.\n")
	write("guides/start.md", "---\ntype: Concept\ntitle: Start\ncreated: 2026-01-01T00:00:00Z\nmodified: 2026-01-01T00:00:00Z\n---\n\nBody.\n")
	if _, err := runOKF(t, "index", "build", "--no-ignore", dir); err != nil {
		t.Fatalf("index build --no-ignore: %v", err)
	}
	idx := filepath.Join(dir, "index.md")
	src := readFileStr(t, idx)
	bare := "* [Build](build/) (1 concept · Concept)"
	if !strings.Contains(src, bare) {
		t.Fatalf("fixture: expected bare build/ line in index:\n%s", src)
	}
	if err := os.WriteFile(idx, []byte(strings.Replace(src, bare, describedBuildLine, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runOKF(t, "index", "build", "--no-ignore", dir); err != nil {
		t.Fatalf("index build --no-ignore: %v", err)
	}
	if got := readFileStr(t, idx); !strings.Contains(got, describedBuildLine+"\n") {
		t.Fatalf("fixture: described build/ line not kept by index build --no-ignore:\n%s", got)
	}
	if git {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git not available")
		}
		run := func(env []string, args ...string) {
			c := exec.Command("git", args...)
			c.Dir = dir
			c.Env = append(os.Environ(), env...)
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		run(nil, "init", "-q")
		run(nil, "config", "user.email", "t@example.com")
		run(nil, "config", "user.name", "T")
		run(nil, "config", "commit.gpgsign", "false")
		run(nil, "add", "-A")
		iso := time.Date(2026, 7, 20, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
		run([]string{"GIT_AUTHOR_DATE=" + iso, "GIT_COMMITTER_DATE=" + iso}, "commit", "-q", "-m", "import")
	}
	return dir
}

// nodeVerbCase is one mutating node verb run against describedBuildBundle,
// touching only guides/.
type nodeVerbCase struct {
	name  string
	git   bool
	setup func(t *testing.T, dir string)
	args  func(dir string) []string
}

func nodeVerbCases() []nodeVerbCase {
	return []nodeVerbCase{
		{name: "new", args: func(dir string) []string {
			return []string{"node", "new", "guides/next", "--type", "Concept", "--bundle", dir}
		}},
		{name: "mv", args: func(dir string) []string {
			return []string{"node", "mv", "guides/start.md", "guides/begin.md", "--bundle", dir}
		}},
		{name: "rm", args: func(dir string) []string {
			// rm needs guides/ to stay content-bearing so only build/ is at issue.
			return []string{"node", "rm", "guides/start", "--bundle", dir}
		}, setup: func(t *testing.T, dir string) {
			if _, err := runOKF(t, "node", "new", "guides/other", "--type", "Concept", "--bundle", dir, "--no-ignore"); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "edit", args: func(dir string) []string {
			return []string{"node", "edit", "guides/start", "--set", "title=Begin", "--bundle", dir}
		}},
		{name: "refresh", git: true, args: func(dir string) []string {
			return []string{"node", "refresh", dir}
		}},
		{name: "promote", args: func(dir string) []string {
			return []string{"node", "promote", dir}
		}, setup: func(t *testing.T, dir string) {
			// A directory-as-concept index under guides/ for promote to move.
			p := filepath.Join(dir, "guides", "topic", "index.md")
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("---\ntype: Concept\ntitle: Topic\n---\n\n# Topic\n\nA folder note.\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	}
}

// Issue #330 regression, --no-ignore path: every mutating node verb accepts
// --no-ignore and, with it, its automatic index rebuild walks build/ like
// `index build --no-ignore` does, so the described build/ line survives byte
// for byte (OKF v0.3 §8: the subdirectory description is curator-owned).
func TestNodeVerbs_NoIgnoreKeepsDescribedSkippedDirLine(t *testing.T) {
	for _, tc := range nodeVerbCases() {
		t.Run(tc.name, func(t *testing.T) {
			dir := describedBuildBundle(t, tc.git)
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			args := append(tc.args(dir), "--no-ignore")
			stdout, stderr, err := runOKFSplit(t, args...)
			if err != nil {
				t.Fatalf("%v: %v\nstdout:%s\nstderr:%s", args, err, stdout, stderr)
			}
			if strings.Contains(stderr, "skipped") {
				t.Errorf("--no-ignore must not announce a skip; stderr:\n%s", stderr)
			}
			got := readFileStr(t, filepath.Join(dir, "index.md"))
			if !strings.Contains(got, "\n"+describedBuildLine+"\n") {
				t.Fatalf("described build/ line lost after %s --no-ignore:\n%s", tc.name, got)
			}
			if out, err := runOKF(t, "index", "check", "--no-ignore", dir); err != nil {
				t.Fatalf("index check --no-ignore after %s: %v\n%s", tc.name, err, out)
			}
		})
	}
}

// Issue #330, no-flag path (the design call): a default walk skips build/, so
// it cannot render that subtree, but it must not remove an entry the existing
// index already carries for a directory it skipped. The line is kept as it is,
// build/ itself is never read or written, and the skip is announced.
func TestNodeVerbs_DefaultWalkKeepsExistingSkippedDirLine(t *testing.T) {
	for _, tc := range nodeVerbCases() {
		t.Run(tc.name, func(t *testing.T) {
			dir := describedBuildBundle(t, tc.git)
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			buildBefore := cliTreeHash(t, filepath.Join(dir, "build"))
			args := tc.args(dir)
			stdout, stderr, err := runOKFSplit(t, args...)
			if err != nil {
				t.Fatalf("%v: %v\nstdout:%s\nstderr:%s", args, err, stdout, stderr)
			}
			if !strings.Contains(stderr, "skipped 1 vendored/derived directory (build); pass --no-ignore") {
				t.Errorf("the default walk must announce the build/ skip; stderr:\n%s", stderr)
			}
			if strings.Count(stderr, "note: skipped") != 1 {
				t.Errorf("one invocation is one walk scope: announce the skip once; stderr:\n%s", stderr)
			}
			got := readFileStr(t, filepath.Join(dir, "index.md"))
			if !strings.Contains(got, "\n"+describedBuildLine+"\n") {
				t.Fatalf("described build/ line dropped by default-walk %s:\n%s", tc.name, got)
			}
			if buildAfter := cliTreeHash(t, filepath.Join(dir, "build")); buildAfter != buildBefore {
				t.Errorf("default-walk %s touched build/", tc.name)
			}
			// The default index check agrees with what the auto-rebuild wrote,
			// and so does the full walk: the kept line is still current.
			if out, err := runOKF(t, "index", "check", dir); err != nil {
				t.Fatalf("index check after %s: %v\n%s", tc.name, err, out)
			}
			if out, err := runOKF(t, "index", "check", "--no-ignore", dir); err != nil {
				t.Fatalf("index check --no-ignore after %s: %v\n%s", tc.name, err, out)
			}
		})
	}
}

// The explicit default `index build` uses the same writer as the automatic
// rebuild, so it keeps the line too (the two paths never diverge).
func TestIndexBuild_DefaultWalkKeepsExistingSkippedDirLine(t *testing.T) {
	dir := describedBuildBundle(t, false)
	before := readFileStr(t, filepath.Join(dir, "index.md"))
	if out, err := runOKF(t, "index", "build", dir); err != nil {
		t.Fatalf("index build: %v\n%s", err, out)
	}
	if after := readFileStr(t, filepath.Join(dir, "index.md")); after != before {
		t.Fatalf("default index build changed the root index:\nBEFORE:\n%s\nAFTER:\n%s", before, after)
	}
}

// Negative control: a real vendored directory with no prior index entry gains
// none from a default-walk node command. Keeping an existing entry is not
// license to invent one for content nobody authored as knowledge.
func TestNodeNew_DefaultWalkAddsNoEntryForUnlistedSkippedDir(t *testing.T) {
	dir := t.TempDir()
	if _, err := runOKF(t, "bundle", "init", dir); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "web", "node_modules", "pkg", "README.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("---\ntype: Readme\ntitle: Pkg\n---\n\nvendored\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := runOKFSplit(t, "node", "new", "guides/next", "--type", "Concept", "--bundle", dir)
	if err != nil {
		t.Fatalf("node new: %v\n%s%s", err, stdout, stderr)
	}
	if !strings.Contains(stderr, "web/node_modules") {
		t.Errorf("expected the skip note to name web/node_modules; stderr:\n%s", stderr)
	}
	got := readFileStr(t, filepath.Join(dir, "index.md"))
	if strings.Contains(got, "node_modules") || strings.Contains(got, "[Web](web/)") {
		t.Fatalf("default walk invented an entry for a skipped dir:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "web", "index.md")); !os.IsNotExist(err) {
		t.Fatalf("default walk wrote an index for a dir holding only a skipped subtree (err=%v)", err)
	}
	if out, err := runOKF(t, "index", "check", dir); err != nil {
		t.Fatalf("index check: %v\n%s", err, out)
	}
}

// A skipped dir nested under a directory that holds nothing else: the default
// walk sees no content in a/, but a/'s index lists build/, so a/ stays
// content-bearing. Its root entry and description survive, and a/index.md
// keeps the build/ line as it was.
func TestNodeNew_DefaultWalkKeepsAncestorOfListedSkippedDir(t *testing.T) {
	dir := t.TempDir()
	if _, err := runOKF(t, "bundle", "init", dir); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "a", "build", "make.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("---\ntype: Concept\ntitle: Make\n---\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runOKF(t, "index", "build", "--no-ignore", dir); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "index.md")
	src := readFileStr(t, root)
	if err := os.WriteFile(root, []byte(strings.Replace(src, "* [A](a/)", "* [A](a/) - Area A.", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	aIdx := filepath.Join(dir, "a", "index.md")
	aBefore := readFileStr(t, aIdx)
	if !strings.Contains(aBefore, "[Build](build/)") {
		t.Fatalf("fixture: a/index.md should list build/:\n%s", aBefore)
	}
	if out, err := runOKF(t, "node", "new", "guides/next", "--type", "Concept", "--bundle", dir); err != nil {
		t.Fatalf("node new: %v\n%s", err, out)
	}
	if got := readFileStr(t, aIdx); got != aBefore {
		t.Fatalf("a/index.md changed:\nBEFORE:\n%s\nAFTER:\n%s", aBefore, got)
	}
	got := readFileStr(t, root)
	if !strings.Contains(got, "* [A](a/) - Area A.") {
		t.Fatalf("root entry for a/ or its description lost:\n%s", got)
	}
	// The tool-owned subtree total on a/ still counts build/'s concept, taken
	// from the entry the index keeps, so the default render matches the full
	// walk and both checks pass.
	if !strings.Contains(got, "* [A](a/) - Area A. (0 concepts) · 1 in subtree\n") {
		t.Fatalf("a/ subtree total should still count the kept build/ entry:\n%s", got)
	}
	for _, args := range [][]string{{"index", "check", dir}, {"index", "check", "--no-ignore", dir}} {
		if out, err := runOKF(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
}

// mv --no-ignore walks build/, so an inbound link from a node inside build/ is
// rewritten. Without the flag build/ is never read, so its link stays as
// written (the skip is announced), and the build/ index line is kept.
func TestNodeMv_NoIgnoreRewritesLinkFromSkippedDir(t *testing.T) {
	setup := func(t *testing.T) string {
		dir := describedBuildBundle(t, false)
		p := filepath.Join(dir, "build", "make.md")
		if err := os.WriteFile(p, []byte("---\ntype: Concept\ntitle: Make\n---\n\nSee [start](../guides/start.md).\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	t.Run("no-ignore", func(t *testing.T) {
		dir := setup(t)
		out, err := runOKF(t, "node", "mv", "guides/start", "guides/begin", "--bundle", dir, "--no-ignore")
		if err != nil {
			t.Fatalf("mv: %v\n%s", err, out)
		}
		if !strings.Contains(out, "1 inbound link(s) rewritten") {
			t.Errorf("expected the build/ link counted; out:\n%s", out)
		}
		if got := readFileStr(t, filepath.Join(dir, "build", "make.md")); !strings.Contains(got, "[start](../guides/begin.md)") {
			t.Fatalf("link from build/make.md not rewritten:\n%s", got)
		}
		if got := readFileStr(t, filepath.Join(dir, "index.md")); !strings.Contains(got, describedBuildLine) {
			t.Fatalf("described build/ line lost:\n%s", got)
		}
	})

	t.Run("dry-run no-ignore", func(t *testing.T) {
		dir := setup(t)
		out, err := runOKF(t, "node", "mv", "guides/start", "guides/begin", "--bundle", dir, "--no-ignore", "--dry-run")
		if err != nil {
			t.Fatalf("mv: %v\n%s", err, out)
		}
		if !strings.Contains(out, "rewrite build/make.md: ../guides/start.md -> ../guides/begin.md") {
			t.Errorf("dry run should plan the build/ rewrite; out:\n%s", out)
		}
	})

	t.Run("default", func(t *testing.T) {
		dir := setup(t)
		before := readFileStr(t, filepath.Join(dir, "build", "make.md"))
		stdout, stderr, err := runOKFSplit(t, "node", "mv", "guides/start", "guides/begin", "--bundle", dir)
		if err != nil {
			t.Fatalf("mv: %v\n%s%s", err, stdout, stderr)
		}
		if !strings.Contains(stdout, "0 inbound link(s) rewritten") {
			t.Errorf("default walk does not read build/; stdout:\n%s", stdout)
		}
		if !strings.Contains(stderr, "pass --no-ignore") {
			t.Errorf("the skip must be announced; stderr:\n%s", stderr)
		}
		if got := readFileStr(t, filepath.Join(dir, "build", "make.md")); got != before {
			t.Fatalf("default mv wrote into build/:\n%s", got)
		}
		if got := readFileStr(t, filepath.Join(dir, "index.md")); !strings.Contains(got, describedBuildLine) {
			t.Fatalf("described build/ line dropped:\n%s", got)
		}
	})
}

// node edit --no-ignore validates the same walk it rebuilds: a non-conformant
// node inside build/ blocks the edit only when build/ is in scope.
func TestNodeEdit_NoIgnoreValidatesSkippedDir(t *testing.T) {
	dir := describedBuildBundle(t, false)
	bad := filepath.Join(dir, "build", "broken.md")
	if err := os.WriteFile(bad, []byte("---\ntype: Concept\ntitle: [unclosed\n---\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runOKF(t, "node", "edit", "guides/start", "--set", "title=Begin", "--bundle", dir, "--no-ignore"); err == nil {
		t.Fatalf("edit --no-ignore should see build/broken.md and refuse; out:\n%s", out)
	} else if !strings.Contains(out, "build/broken.md") {
		t.Fatalf("finding should name build/broken.md; out:\n%s", out)
	}
	if out, err := runOKF(t, "node", "edit", "guides/start", "--set", "title=Begin", "--bundle", dir); err != nil {
		t.Fatalf("default edit does not read build/; err=%v out:\n%s", err, out)
	}
}

// Every mutating node verb registers the shared --no-ignore flag with the
// shared help text.
func TestNodeVerbs_RegisterNoIgnore(t *testing.T) {
	for _, verb := range []string{"new", "mv", "rm", "edit", "refresh", "promote"} {
		out, err := runOKF(t, "node", verb, "--help")
		if err != nil {
			t.Fatalf("node %s --help: %v", verb, err)
		}
		if !strings.Contains(out, "--no-ignore") || !strings.Contains(out, "walk EVERY directory") {
			t.Errorf("node %s --help lacks --no-ignore:\n%s", verb, out)
		}
	}
}
