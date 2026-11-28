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
	"strings"
	"testing"
	"testing/fstest"
)

// repoRoot is the module root, two levels above this package.
const repoRoot = "../.."

// documentedPluginFS is a minimal repo that documents okfctl-search properly.
func documentedPluginFS() fstest.MapFS {
	return fstest.MapFS{
		"docs/commands/okfctl-search.md": {Data: []byte("# okfctl-search command reference\n")},
		"site/scripts/prepare-content.mjs": {Data: []byte(
			`export const pages = [{ src: "commands/okfctl-search.md", out: "reference/okfctl-search.md" }];`)},
		"docs/guides/plugins.md": {Data: []byte("# Plugins\n\n## Bundled plugins\n\n" +
			"- [`okfctl-search`](../commands/okfctl-search.md): semantic search.\n\n## Rules\n")},
	}
}

const twoBuilds = "builds:\n  - id: okfctl\n    binary: okfctl\n  - id: okfctl-search\n    binary: okfctl-search\n"

func TestMissingPluginDocs_DocumentedPluginPasses(t *testing.T) {
	got, err := MissingPluginDocs([]byte(twoBuilds), documentedPluginFS())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("want no findings, got %v", got)
	}
}

// Positive control: a build added to the release with no docs at all fails on
// every surface it is missing from, naming the binary each time.
func TestMissingPluginDocs_UndocumentedBuildFails(t *testing.T) {
	yml := twoBuilds + "  - id: okfctl-fake\n    main: ./cmd/okfctl-fake\n    binary: okfctl-fake\n"
	got, err := MissingPluginDocs([]byte(yml), documentedPluginFS())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"okfctl-fake: no reference page at docs/commands/okfctl-fake.md (run: go run ./cmd/gendocs)",
		"okfctl-fake: reference page docs/commands/okfctl-fake.md is not published by site/scripts/prepare-content.mjs",
		"okfctl-fake: no entry under \"## Bundled plugins\" in docs/guides/plugins.md linking ../commands/okfctl-fake.md",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The core binary is not a plugin; it needs no plugins-page entry.
func TestMissingPluginDocs_CoreIsNotAPlugin(t *testing.T) {
	got, err := MissingPluginDocs([]byte("builds:\n  - id: okfctl\n    binary: okfctl\n"), fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("core binary must not need plugin docs, got %v", got)
	}
}

// A plugin named elsewhere on the plugins page, outside the Bundled plugins
// section, is not an entry: the guide mentions okfctl-search in its Rules
// section today, and that passing mention is what this check replaces.
func TestMissingPluginDocs_MentionOutsideSectionIsNotAnEntry(t *testing.T) {
	fsys := documentedPluginFS()
	fsys["docs/guides/plugins.md"] = &fstest.MapFile{Data: []byte("# Plugins\n\n## Rules\n\n" +
		"Run [`okfctl-search`](../commands/okfctl-search.md) by its full name.\n")}
	got, err := MissingPluginDocs([]byte(twoBuilds), fsys)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "Bundled plugins") {
		t.Errorf("want one missing-entry finding, got %v", got)
	}
}

// Negative control on the real tree: every plugin the real .goreleaser.yaml
// ships is documented on the site.
func TestMissingPluginDocs_RealRepo(t *testing.T) {
	yml, err := os.ReadFile(repoRoot + "/.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got, err := MissingPluginDocs(yml, os.DirFS(repoRoot))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got {
		t.Error(f)
	}
}
