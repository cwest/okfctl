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

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const base = "# Changelog\n\n## [Unreleased]\n\n## [0.1.0] - 2026-01-01\n"
const withEntry = "# Changelog\n\n## [Unreleased]\n\n### Added\n\n- `okfctl frob` frobs.\n\n## [0.1.0] - 2026-01-01\n"

// repo makes a git repo with a base commit and returns it with the base SHA.
func repo(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "CHANGELOG.md", base)
	write(t, dir, "docs/guides/frob.md", "# Frob\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	return dir, git(t, dir, "rev-parse", "HEAD")
}

// End to end against real git history: the runner reads the base changelog
// from the base commit, the head from the working tree, and the change set
// from base...HEAD.
func TestRun_EndToEnd(t *testing.T) {
	t.Run("entry without docs fails", func(t *testing.T) {
		dir, sha := repo(t)
		write(t, dir, "CHANGELOG.md", withEntry)
		write(t, dir, "cmd/frob.go", "package cmd\n")
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "feat")
		if err := run(dir, sha, "no docs line"); err == nil {
			t.Error("want failure, got nil")
		}
	})
	t.Run("entry with a guide change passes", func(t *testing.T) {
		dir, sha := repo(t)
		write(t, dir, "CHANGELOG.md", withEntry)
		write(t, dir, "docs/guides/frob.md", "# Frob\n\nNow it frobs.\n")
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "feat")
		if err := run(dir, sha, ""); err != nil {
			t.Errorf("want pass, got %v", err)
		}
	})
	// A path with a space is one path. Split on whitespace, the fragment
	// "docs/guides/frob.md" of "scratch docs/guides/frob.md" would look like
	// a docs change and pass a PR that touched no docs.
	t.Run("path with a space is not split into a docs path", func(t *testing.T) {
		dir, sha := repo(t)
		write(t, dir, "CHANGELOG.md", withEntry)
		write(t, dir, "scratch docs/guides/frob.md", "# not docs\n")
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "feat")
		if err := run(dir, sha, ""); err == nil {
			t.Error("want failure, got nil")
		}
	})
	// A docs path with a space or a non-ASCII byte still counts. git quotes
	// such names in its default output, which would hide them from the
	// docs/ prefix match.
	t.Run("docs path with a space or non-ASCII name passes", func(t *testing.T) {
		dir, sha := repo(t)
		write(t, dir, "CHANGELOG.md", withEntry)
		write(t, dir, "docs/guides/café frob.md", "# Frob\n")
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "feat")
		if err := run(dir, sha, ""); err != nil {
			t.Errorf("want pass, got %v", err)
		}
	})
	t.Run("entry with the opt-out passes", func(t *testing.T) {
		dir, sha := repo(t)
		write(t, dir, "CHANGELOG.md", withEntry)
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "feat")
		if err := run(dir, sha, "Docs: none needed, because frob is hidden.\n"); err != nil {
			t.Errorf("want pass, got %v", err)
		}
	})
}
