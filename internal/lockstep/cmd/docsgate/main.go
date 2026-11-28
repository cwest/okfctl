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

// Command docsgate is the CI runner for lockstep.DocsGate: a pull request that
// adds an Added/Changed/Removed entry under "## [Unreleased]" in CHANGELOG.md
// must also change README.md, docs/ or site/, or say why not in its body.
// It is CI tooling, not a shipped binary.
//
// Usage (from the repo root, with the PR head checked out):
//
//	go run ./internal/lockstep/cmd/docsgate -base <base-sha> -body-file <file>
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cwest/okfctl/internal/lockstep"
)

func main() {
	baseRef := flag.String("base", "", "base commit of the pull request")
	bodyFile := flag.String("body-file", "", "file holding the pull request body (may be empty)")
	flag.Parse()
	if *baseRef == "" {
		fmt.Fprintln(os.Stderr, "docsgate: -base is required")
		os.Exit(2)
	}
	var body []byte
	if *bodyFile != "" {
		var err error
		if body, err = os.ReadFile(*bodyFile); err != nil {
			fmt.Fprintln(os.Stderr, "docsgate:", err)
			os.Exit(2)
		}
	}
	if err := run(".", *baseRef, string(body)); err != nil {
		fmt.Fprintln(os.Stderr, "docsgate:", err)
		os.Exit(1)
	}
	fmt.Println("docsgate: ok")
}

// run checks the change from base to HEAD in repoDir.
func run(repoDir, base, body string) error {
	baseCL, err := gitOut(repoDir, "show", base+":CHANGELOG.md")
	if err != nil {
		return err
	}
	headCL, err := os.ReadFile(filepath.Join(repoDir, "CHANGELOG.md")) //nolint:gosec // G304: the checked-out repo's own changelog
	if err != nil {
		return err
	}
	names, err := gitOut(repoDir, "diff", "-z", "--name-only", base+"...HEAD")
	if err != nil {
		return err
	}
	return lockstep.DocsGate([]byte(baseCL), headCL, splitNUL(names), body)
}

// splitNUL splits `git diff -z --name-only` output into paths. Each path is
// one NUL-terminated record, written raw: a space or newline stays inside its
// path, and git does not quote a non-ASCII name as it does without -z.
func splitNUL(out string) []string {
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

func gitOut(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output() //nolint:gosec // G204: fixed git subcommands; the base SHA comes from the workflow event
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}
