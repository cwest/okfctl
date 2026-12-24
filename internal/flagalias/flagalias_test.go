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

package flagalias

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// newTestCmd builds a root with one subcommand that owns --min-x and its
// deprecated alias --old-x, and records the value the subcommand saw.
func newTestCmd(got *float64) (*cobra.Command, *bytes.Buffer, *bytes.Buffer) {
	root := &cobra.Command{
		Use:               "tool",
		SilenceUsage:      true,
		SilenceErrors:     true,
		PersistentPreRunE: func(c *cobra.Command, _ []string) error { Warn(c); return nil },
	}
	var v float64
	sub := &cobra.Command{
		Use:  "sub",
		RunE: func(*cobra.Command, []string) error { *got = v; return nil },
	}
	sub.Flags().Float64Var(&v, "min-x", 0.25, "lower limit on x")
	Add(sub.Flags(), "old-x", "min-x")
	root.AddCommand(sub)
	var out, errb bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errb)
	return root, &out, &errb
}

func run(t *testing.T, args ...string) (float64, string, string) {
	t.Helper()
	var got float64
	root, out, errb := newTestCmd(&got)
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return got, out.String(), errb.String()
}

func TestAlias_SetsTheSameValueAndWarnsOnStderr(t *testing.T) {
	got, out, errb := run(t, "sub", "--old-x", "0.5")
	if got != 0.5 {
		t.Fatalf("--old-x 0.5 set %v, want 0.5", got)
	}
	want := "tool: --old-x is deprecated; use --min-x instead\n"
	if errb != want {
		t.Fatalf("stderr = %q, want %q", errb, want)
	}
	if out != "" {
		t.Fatalf("the notice leaked to stdout: %q", out)
	}
}

func TestAlias_NewNameIsSilent(t *testing.T) {
	got, out, errb := run(t, "sub", "--min-x", "0.5")
	if got != 0.5 || out != "" || errb != "" {
		t.Fatalf("--min-x 0.5: got %v, stdout %q, stderr %q; want 0.5 and silence", got, out, errb)
	}
}

func TestAlias_DefaultIsShared(t *testing.T) {
	got, _, errb := run(t, "sub")
	if got != 0.25 || errb != "" {
		t.Fatalf("no flag: got %v, stderr %q; want the 0.25 default and silence", got, errb)
	}
}

func TestAlias_HiddenFromHelp(t *testing.T) {
	var got float64
	root, out, _ := newTestCmd(&got)
	root.SetArgs([]string{"sub", "--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "old-x") {
		t.Fatalf("help lists the deprecated alias:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "--min-x") {
		t.Fatalf("help lost the new flag:\n%s", out.String())
	}
}

func TestAdd_PanicsOnUnknownTarget(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Add with an unregistered target must panic: a typo would ship a dead alias")
		}
	}()
	c := &cobra.Command{Use: "x"}
	Add(c.Flags(), "old", "missing")
}
