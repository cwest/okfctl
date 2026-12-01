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
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestUnknownSubcommand_CobraBuiltinsFallThrough pins that the plugin-dispatch
// pre-check leaves Cobra's lazily registered built-ins (`help` and the hidden
// shell-completion request commands) to Cobra, which only adds them inside
// ExecuteC — after the pre-check has already run.
func TestUnknownSubcommand_CobraBuiltinsFallThrough(t *testing.T) {
	root := NewRootCmd()
	for _, name := range []string{"help", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd} {
		if got, _, ok := unknownSubcommand(root, []string{name, "x"}); ok {
			t.Errorf("unknownSubcommand(%q) = %q, ok=true; want ok=false (Cobra built-in)", name, got)
		}
	}
	// Negative control: a genuinely unknown name is still a dispatch candidate.
	if got, _, ok := unknownSubcommand(root, []string{"nosuch"}); !ok || got != "nosuch" {
		t.Errorf("unknownSubcommand(nosuch) = %q, ok=%v; want \"nosuch\", true", got, ok)
	}
}

// TestBinary_HelpAndCompletionReachCobra builds the real okfctl executable and
// runs it, because cmd.Execute (the plugin-dispatch path main() uses) is not
// exercised by in-process NewRootCmd().Execute() tests. Skipped under -short.
func TestBinary_HelpAndCompletionReachCobra(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build-based binary test in -short mode")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell-script plugin fixture is POSIX-only")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("go toolchain unavailable: %v", err)
	}

	bin := filepath.Join(t.TempDir(), "okfctl")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/cwest/okfctl").CombinedOutput(); err != nil {
		t.Fatalf("go build okfctl: %v\n%s", err, out)
	}

	// PATH holds only a fixture plugin, so dispatch and suggestions are hermetic.
	pluginDir := t.TempDir()
	script := "#!/bin/sh\necho \"okfctl-foo ran: $*\"\n"
	if err := os.WriteFile(filepath.Join(pluginDir, "okfctl-foo"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (stdout, stderr string, code int) {
		t.Helper()
		c := exec.Command(bin, args...)
		c.Env = append(os.Environ(), "PATH="+pluginDir)
		var o, e bytes.Buffer
		c.Stdout, c.Stderr = &o, &e
		err := c.Run()
		var ee *exec.ExitError
		switch {
		case err == nil:
		case errors.As(err, &ee):
			code = ee.ExitCode()
		default:
			t.Fatalf("run okfctl %v: %v", args, err)
		}
		return o.String(), e.String(), code
	}

	t.Run("help validate equals validate --help", func(t *testing.T) {
		want, _, wcode := run("validate", "--help")
		got, stderr, code := run("help", "validate")
		if code != 0 || wcode != 0 {
			t.Fatalf("exit codes: help validate=%d (stderr %q), validate --help=%d; want 0, 0", code, stderr, wcode)
		}
		if got != want {
			t.Errorf("`help validate` stdout differs from `validate --help`:\n--- got\n%s\n--- want\n%s", got, want)
		}
	})

	t.Run("__complete lists validate with description", func(t *testing.T) {
		out, stderr, code := run(cobra.ShellCompRequestCmd, "val")
		if code != 0 {
			t.Fatalf("exit %d, stderr %q", code, stderr)
		}
		line := firstCandidate(out, "validate")
		if line == "" {
			t.Fatalf("validate not offered:\n%s", out)
		}
		if !strings.Contains(line, "\t") {
			t.Errorf("expected a tab-separated description on %q", line)
		}
	})

	t.Run("__completeNoDesc lists validate without description", func(t *testing.T) {
		out, stderr, code := run(cobra.ShellCompNoDescRequestCmd, "val")
		if code != 0 {
			t.Fatalf("exit %d, stderr %q", code, stderr)
		}
		line := firstCandidate(out, "validate")
		if line != "validate" {
			t.Errorf("want bare candidate %q, got %q in:\n%s", "validate", line, out)
		}
	})

	t.Run("control: installed plugin still dispatches", func(t *testing.T) {
		out, stderr, code := run("foo", "a", "b")
		if code != 0 || out != "okfctl-foo ran: a b\n" {
			t.Errorf("okfctl foo a b: exit %d, stdout %q, stderr %q", code, out, stderr)
		}
	})

	t.Run("control: unknown command fails unchanged", func(t *testing.T) {
		out, stderr, code := run("nosuch")
		if code != 1 || out != "" || stderr != "okfctl: unknown command \"nosuch\" for \"okfctl\"\n" {
			t.Errorf("okfctl nosuch: exit %d, stdout %q, stderr %q", code, out, stderr)
		}
	})
}

// firstCandidate returns the first completion line whose candidate (text before
// any tab) equals name, or "" when absent.
func firstCandidate(out, name string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.SplitN(l, "\t", 2)[0] == name {
			return l
		}
	}
	return ""
}
