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
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestBuiltBinary_Smoke builds the okfctl executable and runs `help`,
// `--help` and shell completion for every command in the tree. main() goes
// through cmd.Execute, which does plugin dispatch before Cobra runs, and Cobra
// only registers `help` and `__complete` inside ExecuteC. In-process tests
// call NewRootCmd().Execute() and skip that path, so a command that works
// in-process can still fail from the shell; this test runs the shell path.
//
// Set OKFCTL_SMOKE_BIN to test a binary you already built (CI does, with
// CGO_ENABLED=0). Skipped under -short when it would have to build one.
func TestBuiltBinary_Smoke(t *testing.T) {
	bin := os.Getenv("OKFCTL_SMOKE_BIN")
	if bin == "" {
		if testing.Short() {
			t.Skip("skipping build-based binary test in -short mode")
		}
		if _, err := exec.LookPath("go"); err != nil {
			t.Skipf("go toolchain unavailable: %v", err)
		}
		bin = filepath.Join(t.TempDir(), "okfctl")
		if out, err := exec.Command("go", "build", "-o", bin, "github.com/cwest/okfctl").CombinedOutput(); err != nil {
			t.Fatalf("go build okfctl: %v\n%s", err, out)
		}
	}

	// PATH holds an empty directory, so no okfctl-<name> plugin on the host
	// can answer in place of a built-in.
	emptyPath := t.TempDir()
	run := func(args ...string) (string, string, error) {
		c := exec.Command(bin, args...)
		c.Env = append(os.Environ(), "PATH="+emptyPath)
		var o, e bytes.Buffer
		c.Stdout, c.Stderr = &o, &e
		err := c.Run()
		return o.String(), e.String(), err
	}
	ok := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(args...)
		if err != nil {
			t.Errorf("okfctl %s: %v\nstdout: %s\nstderr: %s", strings.Join(args, " "), err, out, errOut)
		}
		return out
	}

	ok("--version")
	if out := ok("help"); !strings.Contains(out, "Usage:") {
		t.Errorf("okfctl help printed no usage:\n%s", out)
	}
	if out := ok(cobra.ShellCompRequestCmd, ""); !strings.Contains(out, "validate") {
		t.Errorf("okfctl __complete \"\" did not list validate:\n%s", out)
	}
	if out := ok(cobra.ShellCompNoDescRequestCmd, ""); !strings.Contains(out, "validate") {
		t.Errorf("okfctl __completeNoDesc \"\" did not list validate:\n%s", out)
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		if out := ok("completion", shell); out == "" {
			t.Errorf("okfctl completion %s printed nothing", shell)
		}
	}

	paths := commandPaths(NewRootCmd())
	if len(paths) < 10 {
		t.Fatalf("command tree has only %d commands; the walk is broken", len(paths))
	}
	for _, p := range paths {
		if out := ok(append([]string{"help"}, p...)...); !strings.Contains(out, "Usage:") {
			t.Errorf("okfctl help %s printed no usage:\n%s", strings.Join(p, " "), out)
		}
		ok(append(p, "--help")...)
		ok(append(append([]string{cobra.ShellCompRequestCmd}, p...), "")...)
	}

	// Negative control: an unknown command still fails, so the checks above
	// are not passing because every invocation exits 0.
	_, errOut, err := run("no-such-command")
	var ee *exec.ExitError
	if !errors.As(err, &ee) || !strings.Contains(errOut, "unknown command") {
		t.Errorf("okfctl no-such-command: err=%v stderr=%q; want a non-zero exit naming the unknown command", err, errOut)
	}
}

// commandPaths returns the argument path of every visible command under root,
// e.g. ["node", "new"]. Hidden commands and Cobra's lazily added help and
// completion commands are skipped.
func commandPaths(root *cobra.Command) [][]string {
	var out [][]string
	var walk func(c *cobra.Command, prefix []string)
	walk = func(c *cobra.Command, prefix []string) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" {
				continue
			}
			p := append(append([]string{}, prefix...), sub.Name())
			out = append(out, p)
			walk(sub, p)
		}
	}
	walk(root, nil)
	return out
}
