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

// Command gendocs regenerates the markdown command reference for every binary
// the release ships: docs/commands/README.md for okfctl and
// docs/commands/<plugin>.md for each bundled plugin. It also writes the lint
// rule reference, docs/commands/rules.md, from the registry in internal/okf.
// It also regenerates the JSON Schemas for okfctl's JSON output under
// site/public/schemas/v1/, from the Go types each command prints
// (refdocs.TestSchemas_NoDrift guards them), and pkg/okf/api.txt, the public
// Go API listing (pkg/okf TestAPISurface_NoDrift guards it, ADR 0010). The list of binaries is
// read from .goreleaser.yaml (builds[].binary), so a new bundled plugin gets a
// reference the first time gendocs runs after it is added to the release. Each
// committed file is validated against a fresh render by
// refdocs.TestCommandReference_NoDrift, so hand-editing one only gets reverted
// by the next run.
//
// Usage:
//
//	go generate ./cmd     # via the //go:generate directive in cmd/docs.go
//	go run ./cmd/gendocs  # direct
//
// Paths are resolved relative to the module root (the parent of this
// program's directory), so it works from any working directory.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"

	"github.com/cwest/okfctl/internal/apisurface"
	"github.com/cwest/okfctl/internal/refdocs"
)

func main() {
	root := moduleRoot()
	yml, err := os.ReadFile(filepath.Join(root, ".goreleaser.yaml")) //nolint:gosec // G304: the module's own release config, resolved from this source file
	if err != nil {
		fail(err)
	}
	bins, err := refdocs.ShippedBinaries(yml)
	if err != nil {
		fail(err)
	}
	for _, bin := range bins {
		content, err := refdocs.Generate(bin)
		if err != nil {
			fail(err)
		}
		out := filepath.Join(root, refdocs.Path(bin))
		// Generated docs are shareable reference files; 0o755/0o644 is intended.
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { //nolint:gosec // G301: shareable generated-docs dir
			fail(err)
		}
		if err := os.WriteFile(out, []byte(content), 0o644); err != nil { //nolint:gosec // G306: shareable generated-docs file
			fail(err)
		}
		fmt.Println("wrote", out)
	}
	rules := filepath.Join(root, refdocs.RulesPath)
	if err := os.WriteFile(rules, []byte(refdocs.RulesReference()), 0o644); err != nil { //nolint:gosec // G306: shareable generated-docs file
		fail(err)
	}
	fmt.Println("wrote", rules)
	api, leaks, err := apisurface.Package(apisurface.FacadePath, apisurface.InnerPath, root)
	if err != nil {
		fail(err)
	}
	if len(leaks) != 0 {
		fail(fmt.Errorf("pkg/okf reaches internal/okf types it gives no alias: %v (ADR 0010)", leaks))
	}
	apiOut := filepath.Join(root, apisurface.FacadeFile)
	if err := os.WriteFile(apiOut, []byte(api), 0o644); err != nil { //nolint:gosec // G306: shareable generated API listing
		fail(err)
	}
	fmt.Println("wrote", apiOut)
	schemas, err := refdocs.SchemaFiles()
	if err != nil {
		fail(err)
	}
	dir := filepath.Join(root, refdocs.SchemaDir)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: shareable published-schema dir
		fail(err)
	}
	// Remove schemas no command produces any more, so the drift gate's
	// stray-file check passes after a command loses its JSON output.
	entries, err := os.ReadDir(dir)
	if err != nil {
		fail(err)
	}
	for _, e := range entries {
		if _, keep := schemas[refdocs.SchemaDir+"/"+e.Name()]; !keep {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				fail(err)
			}
			fmt.Println("removed", filepath.Join(dir, e.Name()))
		}
	}
	for _, rel := range sortedPaths(schemas) {
		out := filepath.Join(root, rel)
		if err := os.WriteFile(out, schemas[rel], 0o644); err != nil { //nolint:gosec // G306: shareable published-schema file
			fail(err)
		}
		fmt.Println("wrote", out)
	}
}

func sortedPaths(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gendocs:", err)
	os.Exit(1)
}

// moduleRoot returns the absolute module root, resolved from this source
// file's location so it does not depend on the caller's cwd. This file lives
// at <module>/cmd/gendocs/main.go, so the module root is three directories up.
func moduleRoot() string {
	_, self, _, ok := runtime.Caller(0)
	if !ok {
		fail(fmt.Errorf("cannot resolve source path"))
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(self)))
}
