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

// Package refdocs renders the command reference for every binary a release
// ships. The set of binaries is read from .goreleaser.yaml, never typed out
// here, so a new bundled plugin cannot ship without a reference: Generate
// refuses a binary with no registered command tree, and the drift test fails
// on a binary with no committed reference file.
package refdocs

import (
	"fmt"

	"github.com/cwest/okfctl/cmd"
	"github.com/cwest/okfctl/internal/searchcli"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// Core is the okfctl binary itself. Every other shipped binary is a bundled
// plugin and gets its own reference page and an entry on the plugins guide.
const Core = "okfctl"

// tree describes how to render one binary's reference.
type tree struct {
	root        func() *cobra.Command
	preamble    string
	includeRoot bool
}

// trees maps each binary to its command tree. Adding a build to
// .goreleaser.yaml without adding it here fails TestCommandReference_NoDrift.
var trees = map[string]tree{
	Core: {root: cmd.NewRootCmd, preamble: "", includeRoot: false},
	"okfctl-search": {
		root:        searchcli.NewCmd,
		includeRoot: true,
		preamble: "# okfctl-search command reference\n\n" +
			"`okfctl-search` is the semantic search plugin that ships with every okfctl\n" +
			"release. This page lists each of its commands and flags, with the same text\n" +
			"`okfctl-search <cmd> --help` prints. Flags set on `okfctl-search` itself\n" +
			"(`--embedder`, `--model-path`, `--k`) also apply to its subcommands.\n",
	},
}

// ShippedBinaries returns the binary names a goreleaser config builds, in file
// order with duplicates removed. A build with no `binary` key ships under its
// id, matching goreleaser's default.
func ShippedBinaries(goreleaserYAML []byte) ([]string, error) {
	var cfg struct {
		Builds []struct {
			ID     string `yaml:"id"`
			Binary string `yaml:"binary"`
		} `yaml:"builds"`
	}
	if err := yaml.Unmarshal(goreleaserYAML, &cfg); err != nil {
		return nil, fmt.Errorf("parse goreleaser config: %w", err)
	}
	if len(cfg.Builds) == 0 {
		return nil, fmt.Errorf("goreleaser config has no builds")
	}
	seen := map[string]bool{}
	var out []string
	for _, b := range cfg.Builds {
		name := b.Binary
		if name == "" {
			name = b.ID
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}

// Path returns the repo-relative path of a binary's committed reference. The
// core reference keeps its long-standing path, which README links into.
func Path(binary string) string {
	if binary == Core {
		return "docs/commands/README.md"
	}
	return "docs/commands/" + binary + ".md"
}

// Generate renders the reference for one shipped binary.
func Generate(binary string) (string, error) {
	t, ok := trees[binary]
	if !ok {
		return "", fmt.Errorf("no command tree registered for shipped binary %q: add it to internal/refdocs trees", binary)
	}
	if binary == Core {
		return cmd.GenerateCommandReference(t.root()), nil
	}
	return cmd.RenderReference(t.preamble, t.root(), t.includeRoot), nil
}

// SchemaDir is where the generated JSON Schemas are committed. It sits under
// the site's public/ directory, so each file is published at the URL its $id
// names (https://okfctl.dev/schemas/v1/<name>.schema.json).
const SchemaDir = "site/public/schemas/v1"

// SchemaFiles renders every JSON Schema okfctl publishes, keyed by
// repo-relative path: one per command that prints JSON, plus
// all.schema.json holding them all.
func SchemaFiles() (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, c := range cmd.SchemaCommands() {
		b, err := cmd.GenerateSchema(c)
		if err != nil {
			return nil, err
		}
		out[SchemaDir+"/"+cmd.SchemaSlug(c)+".schema.json"] = b
	}
	all, err := cmd.GenerateAllSchemas()
	if err != nil {
		return nil, err
	}
	out[SchemaDir+"/all.schema.json"] = all
	return out, nil
}
