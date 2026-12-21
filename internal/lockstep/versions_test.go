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
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

const changelog = `# Changelog

## [Unreleased]

### Added

- something new in 0.12.0 maybe

## [0.11.0] - 2026-11-28

## [0.10.1] - 2026-11-27
`

func TestLatestRelease_SkipsUnreleased(t *testing.T) {
	got, err := LatestRelease([]byte(changelog))
	if err != nil {
		t.Fatal(err)
	}
	if got != "0.11.0" {
		t.Errorf("LatestRelease = %q, want 0.11.0", got)
	}
}

func TestLatestRelease_NoReleaseIsAnError(t *testing.T) {
	if _, err := LatestRelease([]byte("# Changelog\n\n## [Unreleased]\n")); err == nil {
		t.Error("want an error when CHANGELOG has no released version")
	}
}

func TestVersionStrings(t *testing.T) {
	cases := map[string][]string{
		// Stale okfctl versions, in every shape the install page used.
		"==> installing okfctl v0.5.0 for linux/arm64":    {"0.5.0"},
		"okfctl 0.5.0 (commit d990129, built <DATE>)":     {"0.5.0"},
		"tar -xzf okfctl_0.5.0_darwin_arm64.tar.gz":       {"0.5.0"},
		"package okfctl-0.5.0-1.aarch64 does not verify":  {"0.5.0"},
		"a pseudo-version like `v0.5.1-0.20261127154954`": {"0.5.1"},
		"pin a tag such as `v0.11.0`":                     {"0.11.0"},
		// Negative controls: version-shaped text that is not an okfctl version.
		"listen on 127.0.0.1:8080":               nil,
		"an Agent Plugins 1.0.0 package":         nil,
		"agent-plugins.org/schemas/1.0.0/plugin": nil,
		"okf_version: 0.3 and the OKF v0.3 spec": nil,
		"You need Go 1.26 or later":              nil,
		"With Go 1.26.11 or later, install":      nil,
		"prints a SARIF 2.1.0 log":               nil,
		"[SARIF 2.1.0](https://docs.oasis-open.org/sarif/sarif/v2.1.0/errata01/os/sarif-v2.1.0-errata01-os-complete.html)": nil,
		// Positive control: the Go label skips only the Go version.
		"Go 1.26.11 builds okfctl v0.5.0": {"0.5.0"},
		"Lego 1.2.3 okfctl":               {"1.2.3"},
		// Positive control: the SARIF label skips only the SARIF version.
		"a SARIF 2.1.0 log from okfctl v0.5.0":      {"0.5.0"},
		"NOTSARIF 1.2.3 okfctl":                     {"1.2.3"},
		"pin a tag such as `vX.Y.Z` or `<version>`": nil,
		"lower clamp on 0.5^(age/half-life)":        nil,
		"okfctl v0.11.0-rc.1":                       {"0.11.0"},
	}
	for line, want := range cases {
		var got []string
		for _, m := range VersionStrings(line) {
			got = append(got, m.Version)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("VersionStrings(%q) = %v, want %v", line, got, want)
		}
	}
}

func readerFS() fstest.MapFS {
	return fstest.MapFS{
		"README.md":               {Data: []byte("Install okfctl v0.11.0.\n")},
		"docs/install.md":         {Data: []byte("okfctl 0.11.0 (commit none)\n")},
		"docs/guides/search.md":   {Data: []byte("Use vX.Y.Z.\n")},
		"site/src/pages/x.astro":  {Data: []byte("<p>okfctl {versionLabel}</p>\n")},
		"CHANGELOG.md":            {Data: []byte("## [0.4.0]\n- okfctl v0.4.0\n")},
		"docs/PRD.md":             {Data: []byte("okfctl v0.1.0 planned\n")},
		"docs/specs/old.md":       {Data: []byte("okfctl v0.2.0 shipped\n")},
		"docs/plans/old.md":       {Data: []byte("okfctl v0.2.0 shipped\n")},
		"docs/adr/0001.md":        {Data: []byte("okfctl v0.2.0 shipped\n")},
		"docs/guides/sub/deep.md": {Data: []byte("not in a scanned glob: okfctl v0.1.0\n")},
		"site/src/content/docs/_generated/install.md": {Data: []byte("build copy: okfctl v0.5.0\n")},
	}
}

// Negative control: current versions, placeholders, and the exempt historical
// records produce no findings.
func TestStaleVersions_CurrentAndExemptPass(t *testing.T) {
	got, err := StaleVersions(readerFS(), []string{"0.11.0"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("want no findings, got %v", got)
	}
}

// Positive control: an old version on a reader page is reported with its
// file and line.
func TestStaleVersions_OldVersionFails(t *testing.T) {
	fsys := readerFS()
	fsys["docs/guides/search.md"] = &fstest.MapFile{Data: []byte("intro\nrun okfctl v0.5.0 here\n")}
	fsys["site/src/pages/x.astro"] = &fstest.MapFile{Data: []byte("go install github.com/cwest/okfctl@v0.9.0\n")}
	got, err := StaleVersions(fsys, []string{"0.11.0"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"docs/guides/search.md:2: okfctl version 0.5.0 is not the current release (0.11.0)",
		"site/src/pages/x.astro:1: okfctl version 0.9.0 is not the current release (0.11.0)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestStaleVersions_AllowlistSilencesAFileAndMustStayNeeded(t *testing.T) {
	fsys := readerFS()
	fsys["docs/install.md"] = &fstest.MapFile{Data: []byte("okfctl v0.5.0\n")}
	got, err := StaleVersions(fsys, []string{"0.11.0"}, map[string]string{"docs/install.md": "owned elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("allowlisted file still reported: %v", got)
	}
	// An allowlist entry for a file that is already clean is itself a finding,
	// so the PR that fixes the page has to drop the entry too.
	got, err = StaleVersions(readerFS(), []string{"0.11.0"}, map[string]string{"docs/install.md": "owned elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"docs/install.md: allowlisted for stale okfctl versions but has none; remove it from staleVersionAllowlist"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
}

// CurrentVersions takes the newest CHANGELOG release, plus the newest v* tag
// when git has tags, so the window between a release-prep merge and its tag
// push passes too.
func TestCurrentVersions_RealRepo(t *testing.T) {
	cl, err := os.ReadFile(repoRoot + "/CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	got, err := CurrentVersions(cl, repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := LatestRelease(cl)
	if len(got) == 0 || got[0] != rel {
		t.Errorf("CurrentVersions = %v, want the CHANGELOG release %s first", got, rel)
	}
	if out, err := exec.Command("git", "-C", repoRoot, "tag", "--list", "v*", "--sort=-v:refname").Output(); err == nil {
		if tags := strings.Fields(string(out)); len(tags) > 0 {
			tag := strings.TrimPrefix(tags[0], "v")
			found := false
			for _, v := range got {
				found = found || v == tag
			}
			if !found {
				t.Errorf("CurrentVersions = %v, want the newest tag %s included", got, tag)
			}
		}
	}
}

// Negative control on the real tree: reader-facing docs carry no stale okfctl
// version outside the allowlist.
func TestStaleVersions_RealRepo(t *testing.T) {
	cl, err := os.ReadFile(repoRoot + "/CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	current, err := CurrentVersions(cl, repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	got, err := StaleVersions(os.DirFS(repoRoot), current, staleVersionAllowlist)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got {
		t.Error(f)
	}
}
