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
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/envelope"
)

// The SOURCE_DATE_EPOCH tests (issue #143). Each one drives the real command
// tree through the full authoring session below, with the wall clock injected
// through clock.SetWall so "two runs at different real times" is literal.

// reproSession is one authoring session touching every command that writes a
// timestamp: bundle init, several node new (created/modified), node edit
// (modified), index build, and log append (the log.md date heading, OKF v0.3
// section 9).
var reproSession = [][]string{
	{"bundle", "init", "kb"},
	{"node", "new", "concepts/tannin.md", "--type", "Reference", "--title", "Tannin", "--bundle", "kb"},
	{"node", "new", "concepts/oak.md", "--type", "Reference", "--title", "Oak", "--bundle", "kb"},
	{"node", "new", "wine/acidity.md", "--type", "Concept", "--title", "Acidity", "--bundle", "kb"},
	{"node", "edit", "concepts/oak", "--set", "status=draft", "--bundle", "kb"},
	{"index", "build", "kb"},
	{"log", "append", "kb", "--message", "reworded the oak node by hand"},
}

// runSession runs reproSession in a fresh directory with the wall clock fixed
// at wall, and returns every file the session wrote, keyed by slash path.
func runSession(t *testing.T, wall time.Time) map[string]string {
	t.Helper()
	t.Cleanup(clock.SetWall(func() time.Time { return wall }))
	dir := t.TempDir()
	t.Chdir(dir)
	for _, args := range reproSession {
		if out, err := runOKF(t, args...); err != nil {
			t.Fatalf("okfctl %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	return readTree(t, dir)
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		tree[filepath.ToSlash(rel)] = string(raw)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func diffTrees(t *testing.T, label string, a, b map[string]string) {
	t.Helper()
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	var paths []string
	for k := range keys {
		paths = append(paths, k)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if a[p] != b[p] {
			t.Errorf("%s: %s differs\n--- run 1 ---\n%s\n--- run 2 ---\n%s", label, p, a[p], b[p])
		}
	}
}

var (
	est = time.FixedZone("EST", -5*60*60)
	jst = time.FixedZone("JST", 9*60*60)
	// Two wall clocks a year and fourteen time zones apart, both on a
	// different calendar day from the pinned epoch below.
	wallA = time.Date(2027, 3, 14, 23, 59, 58, 0, est)
	wallB = time.Date(2028, 7, 1, 8, 15, 0, 0, jst)
)

// reproEpoch is 2026-10-10T02:30:00Z: 22:30 the evening before in US Eastern,
// the instant where a local clock and UTC name different days.
const reproEpoch = "1791599400"

// Positive control: under one SOURCE_DATE_EPOCH, two sessions run at different
// real times write byte-identical trees, and every timestamp is the pinned
// instant in UTC.
func TestSourceDateEpoch_TwoRunsAtDifferentWallClocksAreByteIdentical(t *testing.T) {
	t.Setenv(clock.EnvVar, reproEpoch)
	run1 := runSession(t, wallA)
	run2 := runSession(t, wallB)
	if len(run1) != 7 {
		t.Fatalf("session wrote %d files, want 7 (3 nodes, 3 index.md, log.md); it is not exercising the commands: %v", len(run1), run1)
	}
	diffTrees(t, "pinned", run1, run2)

	for _, p := range []string{"kb/concepts/tannin.md", "kb/concepts/oak.md", "kb/wine/acidity.md"} {
		node := run1[p]
		for _, key := range []string{"created", "modified"} {
			if !strings.Contains(node, "\n"+key+": 2026-10-10T02:30:00Z\n") {
				t.Errorf("%s: %s is not the pinned instant in UTC:\n%s", p, key, node)
			}
		}
	}
	// The log groups every entry under the pinned day, in UTC (2026-10-10, not
	// the Eastern 2026-10-09 or either wall clock's day).
	if log := run1["kb/log.md"]; !strings.Contains(log, "## 2026-10-10\n") || strings.Count(log, "## ") != 1 {
		t.Errorf("log.md must hold exactly one date heading, the pinned UTC day:\n%s", log)
	}
}

// Negative control: with SOURCE_DATE_EPOCH unset the output is today's
// output. Every timestamp is the wall clock in its own local offset, so two
// different wall clocks give different trees, and each matches the golden
// rendering of its own wall clock.
func TestSourceDateEpoch_UnsetKeepsWallClockOutput(t *testing.T) {
	t.Setenv(clock.EnvVar, "")
	run1 := runSession(t, wallA)
	run2 := runSession(t, wallB)

	golden := func(wall time.Time) map[string]string {
		stamp := wall.Format(time.RFC3339)
		day := wall.Format("2006-01-02")
		return map[string]string{
			"kb/concepts/tannin.md": "---\ntype: Reference\ntitle: Tannin\ncreated: " + stamp + "\nmodified: " + stamp + "\n---\n\n# Tannin\n",
			"kb/concepts/oak.md":    "---\ntype: Reference\ntitle: Oak\ncreated: " + stamp + "\nmodified: " + stamp + "\nstatus: draft\n---\n\n# Oak\n",
			"kb/wine/acidity.md":    "---\ntype: Concept\ntitle: Acidity\ncreated: " + stamp + "\nmodified: " + stamp + "\n---\n\n# Acidity\n",
			"kb/log.md": "# Change Log\n\n## " + day + "\n" +
				"* reworded the oak node by hand\n" +
				"* edited concepts/oak.md\n" +
				"* created wine/acidity.md\n" +
				"* created concepts/oak.md\n" +
				"* created concepts/tannin.md\n",
		}
	}
	for label, got := range map[string]map[string]string{"wallA": run1, "wallB": run2} {
		wall := wallA
		if label == "wallB" {
			wall = wallB
		}
		for p, want := range golden(wall) {
			if got[p] != want {
				t.Errorf("%s: %s is not today's output\n--- got ---\n%s\n--- want ---\n%s", label, p, got[p], want)
			}
		}
	}
	if run1["kb/concepts/tannin.md"] == run2["kb/concepts/tannin.md"] {
		t.Fatal("unset: two wall clocks wrote the same node; the wall clock is not reaching the stamp")
	}
}

// A malformed value is a hard error naming the variable, before any
// subcommand runs: exit non-zero, and the tree is byte-for-byte untouched.
func TestSourceDateEpoch_MalformedFailsAndWritesNothing(t *testing.T) {
	t.Setenv(clock.EnvVar, "")
	before := runSession(t, wallA)
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"tomorrow", "-1", "1.5", "253402300800"} {
		t.Setenv(clock.EnvVar, bad)
		for _, args := range append(reproSession[1:],
			[]string{"node", "new", "concepts/new.md", "--type", "Reference", "--bundle", "kb"},
			[]string{"bundle", "init", "kb"},
		) {
			out, err := runOKF(t, args...)
			if err == nil {
				t.Fatalf("%s=%q okfctl %s: want an error, got success:\n%s", clock.EnvVar, bad, strings.Join(args, " "), out)
			}
			if !strings.Contains(err.Error(), clock.EnvVar) {
				t.Fatalf("%s=%q okfctl %s: the error must name %s; got %v", clock.EnvVar, bad, strings.Join(args, " "), clock.EnvVar, err)
			}
		}
		diffTrees(t, "malformed "+bad, before, readTree(t, dir))
	}
}

// --help still works with a malformed value: cobra prints help without
// running the PersistentPreRunE hook, so a user can read about the variable
// while the bad value is still exported.
func TestSourceDateEpoch_MalformedStillAllowsHelp(t *testing.T) {
	t.Setenv(clock.EnvVar, "tomorrow")
	if out, err := runOKF(t, "--help"); err != nil {
		t.Fatalf("--help must work with a malformed %s: %v\n%s", clock.EnvVar, err, out)
	}
	if out, err := runOKF(t, "validate", "--help"); err != nil {
		t.Fatalf("validate --help must work with a malformed %s: %v\n%s", clock.EnvVar, err, out)
	}
}

// Under --format json a malformed value is an error envelope with the usage
// code (an invalid input from the caller, not an unclassified internal error),
// and the message is the same text human mode prints.
func TestSourceDateEpoch_MalformedIsAUsageErrorEnvelope(t *testing.T) {
	t.Setenv(clock.EnvVar, "tomorrow")
	stdout, stderr, err := runMachine(t, "lint", goodBundle, "--format", "json")
	env := assertErrorEnvelope(t, stdout, stderr, err, "lint", envelope.CodeUsage)
	if !strings.Contains(env.Error.Message, clock.EnvVar) {
		t.Fatalf("envelope message must name %s; got %q", clock.EnvVar, env.Error.Message)
	}
	// Negative control: human mode still prints the prose error for main.
	if _, _, err := runMachine(t, "lint", goodBundle); err == nil || ErrorReported(err) {
		t.Fatalf("human mode: want an unreported prose error, got %v", err)
	}
}
