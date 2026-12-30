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
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// routerSkill is the skill whose task table must name every okfctl command.
var routerSkill = filepath.Join("..", "skills", "using-okfctl", "SKILL.md")

// routerTable is the task table under routerHeading in the using-okfctl
// skill: the CLI cell and the MCP cell of each row.
type routerTable struct {
	cli []string
	mcp []string
}

const routerHeading = "## Task to command"

// parseRouterTable reads the rows of the table that follows routerHeading.
// Each row is "| task | cli | mcp |". The header and separator rows are
// skipped.
func parseRouterTable(t *testing.T, src string) routerTable {
	t.Helper()
	i := strings.Index(src, "\n"+routerHeading+"\n")
	if i < 0 {
		t.Fatalf("%s has no %q section", routerSkill, routerHeading)
	}
	var tbl routerTable
	started := false
	for _, line := range strings.Split(src[i+1:], "\n")[1:] {
		if !strings.HasPrefix(line, "|") {
			if started {
				break
			}
			continue
		}
		started = true
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != 3 {
			t.Fatalf("%s: task table row has %d cells, want 3: %s", routerSkill, len(cells), line)
		}
		cli, mcp := strings.TrimSpace(cells[1]), strings.TrimSpace(cells[2])
		if cli == "CLI" || strings.HasPrefix(cli, "---") {
			continue
		}
		tbl.cli = append(tbl.cli, cli)
		tbl.mcp = append(tbl.mcp, mcp)
	}
	if len(tbl.cli) == 0 {
		t.Fatalf("%s: the %q table has no rows", routerSkill, routerHeading)
	}
	return tbl
}

// routedCommands lists the command paths the task table must name: every
// visible top-level command, plus every visible subcommand of a group, as
// typed ("node list"). Cobra adds help only at Execute, so it is added here.
func routedCommands(root *cobra.Command) []string {
	out := []string{"help"}
	for _, c := range root.Commands() {
		if c.Hidden || c.Name() == "help" {
			continue
		}
		subs := 0
		for _, s := range c.Commands() {
			if s.Hidden || s.Name() == "help" {
				continue
			}
			subs++
			out = append(out, c.Name()+" "+s.Name())
		}
		if subs == 0 {
			out = append(out, c.Name())
		}
	}
	sort.Strings(out)
	return out
}

// missingRoutes returns the commands no CLI cell names as "`okfctl <path>".
func missingRoutes(tbl routerTable, commands []string) []string {
	var missing []string
	for _, cmd := range commands {
		want := "`okfctl " + cmd
		found := false
		for _, cell := range tbl.cli {
			for _, rest := range strings.Split(cell, want)[1:] {
				// the path must end there: `okfctl node list` is not `okfctl node l`
				if rest == "" || rest[0] == ' ' || rest[0] == '`' {
					found = true
				}
			}
		}
		if !found {
			missing = append(missing, cmd)
		}
	}
	return missing
}

// The using-okfctl skill tells an agent which command does each task. A
// command missing from its table is one an agent never learns to reach for,
// and does by hand instead. So every command the binary ships, top-level or
// subcommand, needs a row: adding a command without one fails here.
func TestUsingOkfctlSkill_TaskTableNamesEveryCommand(t *testing.T) {
	src, err := os.ReadFile(routerSkill)
	if err != nil {
		t.Fatal(err)
	}
	tbl := parseRouterTable(t, string(src))
	for _, cmd := range missingRoutes(tbl, routedCommands(NewRootCmd())) {
		t.Errorf("%s: no row in %q names `okfctl %s`; add a task row for it", routerSkill, routerHeading, cmd)
	}
}

// Negative control: the check reports a command no row names, so it can't
// pass by matching nothing, and a prefix of a command doesn't count.
func TestUsingOkfctlSkill_MissingRouteIsReported(t *testing.T) {
	tbl := routerTable{cli: []string{"`okfctl node list --bundle <dir>`", "`okfctl lint <dir>`"}}
	got := missingRoutes(tbl, []string{"lint", "node list", "node lis", "frobnicate"})
	want := []string{"node lis", "frobnicate"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("missingRoutes = %v, want %v", got, want)
	}
}

// Every MCP tool okfctl mcp serve offers (with --embedder, so
// okf_semantic_search is in the list) needs an MCP cell in the task table.
func TestUsingOkfctlSkill_TaskTableNamesEveryMCPTool(t *testing.T) {
	src, err := os.ReadFile(routerSkill)
	if err != nil {
		t.Fatal(err)
	}
	tbl := parseRouterTable(t, string(src))
	mcpCells := strings.Join(tbl.mcp, "\n")

	s := startMCP(t, "mcp", "serve", "--embedder", "hash", mcpBundle(t))
	s.legacyInit()
	names := toolNames(result(t, s.call("tools/list", nil)))
	if len(names) == 0 {
		t.Fatal("tools/list returned no tools")
	}
	for _, name := range names {
		if !strings.Contains(mcpCells, "`"+name+"`") {
			t.Errorf("%s: no MCP cell in %q names `%s`", routerSkill, routerHeading, name)
		}
	}
}
