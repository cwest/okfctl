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
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
)

// sinceScope is the set of concept nodes lint --since keeps findings for.
type sinceScope struct {
	// changed holds nodes added or modified since the ref, including ones
	// still uncommitted or untracked in the working tree.
	changed map[string]bool
	// added holds the subset that did not exist at the ref.
	added []string
}

// lintSinceScope asks git which concept nodes of b were added or modified
// since ref. It compares the ref with the working tree, so a node edited or
// created and not yet committed counts as changed; an untracked node counts as
// added. Any git failure is an error: --since must never quietly turn into a
// full run.
func lintSinceScope(dir, ref string, b *okf.Bundle) (*sinceScope, error) {
	// ref sits in argv before "--", so a value starting with "-" would be
	// read as a git option. Reject it, as eval sample --changed-since does.
	if strings.HasPrefix(ref, "-") {
		return nil, envelope.WithCode(envelope.CodeInvalidGitRef, "",
			fmt.Errorf("invalid git ref %q: must not begin with %q", ref, "-"))
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve bundle dir: %w", err)
	}
	if real, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
		abs = real
	}
	top, err := gitOutput(abs, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, envelope.WithCode(envelope.CodeNotAGitRepo, dir,
			fmt.Errorf("lint --since needs a git repository, and %s is not in one", dir))
	}
	repoRoot := strings.TrimSpace(top)
	if real, evalErr := filepath.EvalSymlinks(repoRoot); evalErr == nil {
		repoRoot = real
	}
	if _, err := gitOutput(abs, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
		return nil, envelope.WithCode(envelope.CodeInvalidGitRef, "",
			fmt.Errorf("lint --since: git can't resolve %q to a commit", ref))
	}
	modified, err := gitOutput(abs, "diff", "--name-only", "--no-renames", "--diff-filter=AM", ref, "--", ".")
	if err != nil {
		return nil, envelope.WithCode(envelope.CodeGitFailed, "", fmt.Errorf("git diff --name-only %s: %w", ref, err))
	}
	newFiles, err := gitOutput(abs, "diff", "--name-only", "--no-renames", "--diff-filter=A", ref, "--", ".")
	if err != nil {
		return nil, envelope.WithCode(envelope.CodeGitFailed, "", fmt.Errorf("git diff --name-only %s: %w", ref, err))
	}
	// ls-files reports paths relative to the directory it runs in, not the
	// repo root, so it gets its own base.
	untracked, err := gitOutput(abs, "ls-files", "--others", "--exclude-standard", "--", ".")
	if err != nil {
		return nil, envelope.WithCode(envelope.CodeGitFailed, "", fmt.Errorf("git ls-files: %w", err))
	}

	s := &sinceScope{changed: map[string]bool{}}
	addedSet := map[string]bool{}
	for _, p := range bundleNodeKeys(b, abs, repoRoot, modified) {
		s.changed[p] = true
	}
	for _, p := range bundleNodeKeys(b, abs, repoRoot, newFiles) {
		addedSet[p] = true
	}
	for _, p := range bundleNodeKeys(b, abs, abs, untracked) {
		s.changed[p] = true
		addedSet[p] = true
	}
	for p := range addedSet {
		s.added = append(s.added, p)
	}
	sort.Strings(s.added)
	return s, nil
}

// gitOutput runs a fixed git subcommand in dir and returns its stdout.
func gitOutput(dir string, args ...string) (string, error) {
	// Fixed git subcommands over the user's own bundle, argv form (no shell);
	// the only user-supplied value is a ref, guarded against option injection
	// by the caller.
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output() //nolint:gosec // G204: fixed subcommand, argv form, ref guarded by caller
	return string(out), err
}

// bundleNodeKeys turns git's newline-separated paths (relative to base) into
// the bundle-relative keys of concept nodes in b. Paths outside the bundle and
// files that are not concept nodes are dropped.
func bundleNodeKeys(b *okf.Bundle, bundleAbs, base, out string) []string {
	var keys []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		rel, err := filepath.Rel(bundleAbs, filepath.Join(base, filepath.FromSlash(line)))
		if err != nil {
			continue
		}
		if key := filepath.ToSlash(rel); b.Nodes[key] != nil {
			keys = append(keys, key)
		}
	}
	return keys
}

// resolveTitleChecks adds the title checks the bundle's .okf turns on
// (title_max_chars, title_subtitle: forbid) to checks, and returns the limit
// title-length applies. A value okfctl can't read is a usage error, so a typo
// never switches a gate off.
func resolveTitleChecks(checks []string, root string) ([]string, int, error) {
	r, err := okf.TitleRulesFromSidecar(root)
	if err != nil {
		return nil, 0, envelope.WithCode(envelope.CodeUsage, "", err)
	}
	has := func(name string) bool {
		for _, c := range checks {
			if c == name {
				return true
			}
		}
		return false
	}
	if r.MaxChars > 0 && !has(okf.CheckTitleLength) {
		checks = append(checks, okf.CheckTitleLength)
	}
	if r.ForbidSubtitle && !has(okf.CheckTitleSubtitle) {
		checks = append(checks, okf.CheckTitleSubtitle)
	}
	return checks, r.MaxChars, nil
}

// resolveLintChecks merges the --check values with the bundle's .okf
// lint_checks key, de-duplicated, and rejects any name lint doesn't know.
func resolveLintChecks(flagChecks []string, root string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(name, from string) error {
		if !okf.IsOptionalLintCheck(name) {
			return envelope.WithCode(envelope.CodeUnknownCheck, "", fmt.Errorf("unknown lint check %q in %s (optional checks: %s)",
				name, from, strings.Join(okf.OptionalLintChecks(), ", ")))
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
		return nil
	}
	for _, c := range flagChecks {
		if err := add(strings.TrimSpace(c), "--check"); err != nil {
			return nil, err
		}
	}
	for _, c := range okf.LintChecksFromSidecar(root) {
		if err := add(c, ".okf lint_checks"); err != nil {
			return nil, err
		}
	}
	return out, nil
}
