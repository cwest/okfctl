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

package lockstep

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strings"
)

// staleVersionAllowlist names reader-facing files that may still carry an old
// okfctl version, each with the reason. Keep it short: every entry is a page
// whose version strings nobody checks. TestStaleVersions_RealRepo fails on an
// entry whose file no longer needs it, so the fix that cleans a page has to
// remove its entry.
var staleVersionAllowlist = map[string]string{}

// readerGlobs are the reader-facing surfaces whose version strings must be
// current: README, the published docs, the generated references, the site's
// hand-written pages, and llms.txt. CHANGELOG.md, docs/PRD.md, docs/specs,
// docs/plans and docs/adr are historical records and are not scanned.
var readerGlobs = []string{
	"README.md",
	"docs/*.md",
	"docs/guides/*.md",
	"docs/commands/*.md",
	"site/public/llms.txt",
}

// readerTrees are scanned recursively.
var readerTrees = []string{"site/src/pages"}

// historical files inside a reader glob that are records, not reader copy.
var historical = map[string]bool{"docs/PRD.md": true}

// semverRe matches a three-part version with an optional leading v and an
// optional pre-release, not embedded in a longer dotted run (an IP address).
var semverRe = regexp.MustCompile(`(?:^|[^0-9.])v?([0-9]+\.[0-9]+\.[0-9]+)(?:-[0-9A-Za-z.]+)?(?:[^0-9.]|\.(?:[^0-9]|$)|$)`)

// notOkfctl matches the text just before a version that names some other
// product's version. Add to it, with the product named, when a reader page has
// to cite a third-party version. "Go " is the Go toolchain minimum the Install
// page names. "SARIF " and the OASIS URL paths (/sarif/v2.1.0/,
// /sarif-v2.1.0-...) are the SARIF 2.1.0 format lint --format sarif writes.
var notOkfctl = regexp.MustCompile(`(?:Agent Plugins |agent-plugins\.org/schemas/|\bGo |\bSARIF |/sarif/|/sarif-)$`)

// VersionMatch is one version string found on a line.
type VersionMatch struct {
	Version string // the X.Y.Z core, without a leading v or pre-release
}

// VersionStrings returns every okfctl-shaped version on a line: a three-part
// version that is not part of an IP address and not labeled as another
// product's version. Placeholders such as vX.Y.Z or <version> never match.
func VersionStrings(line string) []VersionMatch {
	var out []VersionMatch
	for _, loc := range semverRe.FindAllStringSubmatchIndex(line, -1) {
		start := loc[2]
		prefix := line[:start]
		prefix = strings.TrimSuffix(prefix, "v")
		if notOkfctl.MatchString(prefix) {
			continue
		}
		out = append(out, VersionMatch{Version: line[loc[2]:loc[3]]})
	}
	return out
}

var releaseHeading = regexp.MustCompile(`(?m)^## \[([0-9]+\.[0-9]+\.[0-9]+)\]`)

// LatestRelease returns the newest released version in a Keep a Changelog
// file: the first "## [X.Y.Z]" heading, skipping "## [Unreleased]". Release
// prep moves Unreleased under a new version heading, so this is the version
// the docs should name from the moment that PR merges.
func LatestRelease(changelog []byte) (string, error) {
	m := releaseHeading.FindSubmatch(changelog)
	if m == nil {
		return "", fmt.Errorf("CHANGELOG.md has no released version heading")
	}
	return string(m[1]), nil
}

// CurrentVersions returns the versions a reader page may name: the newest
// CHANGELOG release, then the newest v* git tag in repoDir when it differs.
// The tag covers a release-prep change, which moves the CHANGELOG ahead while
// the Install page still shows runs from the published release; CI fetches
// tags for this. Without tags, only the CHANGELOG release counts.
func CurrentVersions(changelog []byte, repoDir string) ([]string, error) {
	rel, err := LatestRelease(changelog)
	if err != nil {
		return nil, err
	}
	out := []string{rel}
	tags, err := exec.Command("git", "-C", repoDir, "tag", "--list", "v*", "--sort=-v:refname").Output() //nolint:gosec // G204: fixed git arguments; repoDir is the repo under test
	if err == nil {
		if f := strings.Fields(string(tags)); len(f) > 0 {
			if tag := strings.TrimPrefix(f[0], "v"); tag != rel {
				out = append(out, tag)
			}
		}
	}
	return out, nil
}

// StaleVersions scans the reader-facing files in fsys (rooted at the repo) and
// returns one "path:line: ..." finding per okfctl version that is not in
// current. Files in allow are skipped; an allowlisted file with no stale
// version is itself a finding, so the allowlist cannot outlive its reason.
func StaleVersions(fsys fs.FS, current []string, allow map[string]string) ([]string, error) {
	files, err := readerFiles(fsys)
	if err != nil {
		return nil, err
	}
	ok := map[string]bool{}
	for _, v := range current {
		ok[v] = true
	}
	var out []string
	for _, f := range files {
		data, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		var hits []string
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for n := 1; sc.Scan(); n++ {
			for _, m := range VersionStrings(sc.Text()) {
				if !ok[m.Version] {
					hits = append(hits, fmt.Sprintf("%s:%d: okfctl version %s is not the current release (%s)",
						f, n, m.Version, current[0]))
				}
			}
		}
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if _, allowed := allow[f]; allowed {
			if len(hits) == 0 {
				out = append(out, f+": allowlisted for stale okfctl versions but has none; remove it from staleVersionAllowlist")
			}
			continue
		}
		out = append(out, hits...)
	}
	return out, nil
}

func readerFiles(fsys fs.FS) ([]string, error) {
	seen := map[string]bool{}
	for _, g := range readerGlobs {
		ms, err := fs.Glob(fsys, g)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			seen[m] = true
		}
	}
	for _, root := range readerTrees {
		err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if p == root {
					return fs.SkipDir
				}
				return err
			}
			if !d.IsDir() {
				seen[p] = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	var out []string
	for f := range seen {
		if !historical[f] && path.Ext(f) != "" {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out, nil
}
