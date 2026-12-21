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
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
)

// verifyEpoch pins SOURCE_DATE_EPOCH for the verify tests:
// 1796126400 is 2026-12-01T12:00:00Z.
const (
	verifyEpoch   = "1796126400"
	verifyStamp   = "2026-12-01T12:00:00Z"
	verifyEventLn = `{by: "human:x", at: "2026-12-01T12:00:00Z"}`
)

// The golden node: every key a verify must leave alone, and a body.
const verifyGoldenNode = "---\n" +
	"type: Concept\n" +
	"title: \"Tannin\"   # display name\n" +
	"created: 2026-01-01T00:00:00Z\n" +
	"modified: 2026-02-02T00:00:00Z\n" +
	"generated: { by: reference_agent/gemini-2.5-pro, at: \"2026-11-01T09:00:00Z\" }\n" +
	"%s" +
	"x-team: cellar\n" +
	"---\n" +
	"\n" +
	"# Tannin\n" +
	"\n" +
	"Grape skins add [tannin](oak.md).\n"

func verifyBundle(t *testing.T, verified string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	writeRaw(t, dir, "tannin.md", fmt.Sprintf(verifyGoldenNode, verified))
	writeRaw(t, dir, "oak.md", "---\ntype: Concept\ntitle: Oak\n---\n\n# Oak\n")
	return dir
}

// §5.2 append, golden: only the verified entry changes, by exactly one event;
// created, modified, generated, an unknown key, comments, and the body keep
// their bytes (§4: SHOULD NOT re-serialize values it did not change).
func TestNodeVerify_S52_AppendGolden(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	cases := []struct {
		name, before, after string
	}{
		{"absent", "", ""},
		{
			"list",
			"verified:\n  - { by: \"process:nightly\", at: \"2026-11-02T02:00:00Z\" }\n",
			"verified:\n  - { by: \"process:nightly\", at: \"2026-11-02T02:00:00Z\" }\n  - " + verifyEventLn + "\n",
		},
		{
			"bare mapping",
			"verified: { by: \"process:nightly\", at: \"2026-11-02T02:00:00Z\" }\n",
			"verified:\n  - { by: \"process:nightly\", at: \"2026-11-02T02:00:00Z\" }\n  - " + verifyEventLn + "\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := verifyBundle(t, tc.before)
			if _, err := runOKF(t, "node", "verify", "tannin", "--by", "human:x", "--bundle", dir); err != nil {
				t.Fatal(err)
			}
			got := readFile(t, filepath.Join(dir, "tannin.md"))
			var want string
			if tc.name == "absent" {
				// Absent: a new list goes after the last key.
				want = strings.Replace(fmt.Sprintf(verifyGoldenNode, ""),
					"x-team: cellar\n", "x-team: cellar\nverified:\n  - "+verifyEventLn+"\n", 1)
			} else {
				want = fmt.Sprintf(verifyGoldenNode, tc.after)
			}
			if got != want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// SOURCE_DATE_EPOCH pins at, and two runs at different real times under one
// value write the same bytes.
func TestNodeVerify_SourceDateEpochPinsAt(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	var outs []string
	for _, wall := range []time.Time{
		time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2031, 6, 1, 0, 0, 0, 0, time.Local),
	} {
		restore := clock.SetWall(func() time.Time { return wall })
		dir := verifyBundle(t, "")
		if _, err := runOKF(t, "node", "verify", "tannin", "--by", "human:x", "--bundle", dir); err != nil {
			restore()
			t.Fatal(err)
		}
		restore()
		outs = append(outs, readFile(t, filepath.Join(dir, "tannin.md")))
	}
	if outs[0] != outs[1] {
		t.Fatalf("two runs under one SOURCE_DATE_EPOCH differ:\n%s\n%s", outs[0], outs[1])
	}
	if !strings.Contains(outs[0], `at: "`+verifyStamp+`"`) {
		t.Fatalf("at is not the pinned instant:\n%s", outs[0])
	}
}

// verify does not touch modified (§5.2, §5.3: a check is not a content change).
func TestNodeVerify_S53_DoesNotTouchModified(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	dir := verifyBundle(t, "")
	if _, err := runOKF(t, "node", "verify", "tannin", "--by", "human:x", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "tannin.md")); !strings.Contains(got, "modified: 2026-02-02T00:00:00Z\n") {
		t.Fatalf("modified changed:\n%s", got)
	}
}

// A refused call leaves the whole tree byte-identical.
func TestNodeVerify_RefusalsWriteNothing(t *testing.T) {
	cases := map[string][]string{
		"missing --by":        {"tannin"},
		"empty --by":          {"tannin", "--by", ""},
		"malformed actor":     {"tannin", "--by", "casey"},
		"empty id":            {"tannin", "--by", "human:"},
		"empty version":       {"tannin", "--by", "agent/"},
		"no paths":            {"--by", "human:x"},
		"paths and --all":     {"tannin", "--all", "--by", "human:x"},
		"reserved index.md":   {"index", "--by", "human:x"},
		"reserved log.md":     {"log.md", "--by", "human:x"},
		"missing node":        {"nope", "--by", "human:x"},
		"one of two missing":  {"tannin", "nope", "--by", "human:x", "--write"},
		"unknown --format":    {"tannin", "--by", "human:x", "--format", "yaml"},
		"--json and --format": {"tannin", "--by", "human:x", "--json", "--format", "json"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			dir := verifyBundle(t, "")
			writeRaw(t, dir, "log.md", "# Change Log\n")
			before := readTree(t, dir)
			out, err := runOKF(t, append([]string{"node", "verify", "--bundle", dir}, args...)...)
			if err == nil {
				t.Fatalf("want a non-zero exit; out=%q", out)
			}
			if after := readTree(t, dir); fmt.Sprint(after) != fmt.Sprint(before) {
				t.Fatalf("a refused call changed the tree")
			}
		})
	}
}

// Missing --by and a malformed actor are usage errors: --format json reports
// them with the usage code.
func TestNodeVerify_ByIsAUsageError(t *testing.T) {
	dir := verifyBundle(t, "")
	for _, args := range [][]string{
		{"tannin"},
		{"tannin", "--by", "human:"},
	} {
		stdout, _, err := runMachine(t, append([]string{"node", "verify", "--bundle", dir, "--format", "json"}, args...)...)
		if err == nil {
			t.Fatalf("%v: want an error", args)
		}
		env := decodeEnvelope(t, stdout)
		if env.Error == nil || env.Error.Code != envelope.CodeUsage {
			t.Fatalf("%v: want the usage code, got %s", args, stdout)
		}
	}
	_, err := runOKF(t, "node", "verify", "tannin", "--bundle", dir)
	if err == nil || !strings.Contains(err.Error(), "--by is required") {
		t.Fatalf("missing --by: %v", err)
	}
}

// §7: other schemes are accepted and written as given.
func TestNodeVerify_S7_OtherSchemesAccepted(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	for _, by := range []string{"bot:x", "reference_agent/gemini-2.5-pro", "team:docs"} {
		dir := verifyBundle(t, "")
		if _, err := runOKF(t, "node", "verify", "tannin", "--by", by, "--bundle", dir); err != nil {
			t.Fatalf("%s: %v", by, err)
		}
		if got := readFile(t, filepath.Join(dir, "tannin.md")); !strings.Contains(got, `by: "`+by+`"`) {
			t.Fatalf("%s not written:\n%s", by, got)
		}
	}
}

// Two or more paths, or --all, print a plan and write nothing without --write;
// the tree hash does not move.
func TestNodeVerify_PlanWithoutWriteChangesNothing(t *testing.T) {
	for _, args := range [][]string{
		{"tannin", "oak"},
		{"--all"},
	} {
		dir := verifyBundle(t, "")
		before := readTree(t, dir)
		out, err := runOKF(t, append([]string{"node", "verify", "--by", "human:x", "--bundle", dir}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out, "would verify oak.md") || !strings.Contains(out, "would verify tannin.md") ||
			!strings.Contains(out, "nothing written") {
			t.Fatalf("%v: plan not printed:\n%s", args, out)
		}
		if after := readTree(t, dir); fmt.Sprint(after) != fmt.Sprint(before) {
			t.Fatalf("%v: a plan changed the tree", args)
		}
	}
}

// --write writes a multi-node run and logs one line per node (OKF v0.3 §9).
func TestNodeVerify_WriteAndLog(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	dir := verifyBundle(t, "")
	out, err := runOKF(t, "node", "verify", "--all", "--write", "--by", "process:nightly", "--bundle", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "2 node(s) verified by process:nightly at "+verifyStamp) {
		t.Fatalf("summary:\n%s", out)
	}
	log := readFile(t, filepath.Join(dir, "log.md"))
	for _, want := range []string{"## 2026-12-01", "* verified oak.md by process:nightly", "* verified tannin.md by process:nightly"} {
		if !strings.Contains(log, want) {
			t.Fatalf("log.md lacks %q:\n%s", want, log)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "index.md")); err == nil {
		t.Fatal("verify built an index.md; verified is not on the index")
	}
}

// The rubber-stamp guard: --write stamping 10 or more nodes and at least half
// the bundle refuses with exit 1, writes nothing, and says why; --yes writes.
// Negative controls: 9 nodes, or 10 nodes under half the bundle, write.
func TestNodeVerify_GuardThreshold(t *testing.T) {
	mk := func(n int) string {
		dir := t.TempDir()
		for i := 0; i < n; i++ {
			writeRaw(t, dir, fmt.Sprintf("n%02d.md", i), fmt.Sprintf("---\ntype: Concept\ntitle: N%02d\n---\n", i))
		}
		return dir
	}
	names := func(n int) []string {
		var out []string
		for i := 0; i < n; i++ {
			out = append(out, fmt.Sprintf("n%02d", i))
		}
		return out
	}

	// Fires: 10 of 20 (exactly half).
	dir := mk(20)
	before := readTree(t, dir)
	args := append([]string{"node", "verify", "--by", "human:x", "--write", "--bundle", dir}, names(10)...)
	_, err := runOKF(t, args...)
	if err == nil || !strings.Contains(err.Error(), "refusing") || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("guard must refuse and name --yes; err=%v", err)
	}
	if code, _ := envelope.CodeOf(err); code != envelope.CodeConfirmationRequired {
		t.Fatalf("guard code = %s", code)
	}
	if fmt.Sprint(readTree(t, dir)) != fmt.Sprint(before) {
		t.Fatal("a refused guard wrote")
	}
	// --all over a small... no: --all over 12 of 12 fires too.
	dir12 := mk(12)
	if _, err := runOKF(t, "node", "verify", "--all", "--write", "--by", "human:x", "--bundle", dir12); err == nil {
		t.Fatal("--all --write over 12 nodes must trip the guard")
	}
	// --yes overrides.
	if _, err := runOKF(t, append(args, "--yes")...); err != nil {
		t.Fatalf("--yes must override: %v", err)
	}
	if got := readFile(t, filepath.Join(dir, "n09.md")); !strings.Contains(got, "verified:") {
		t.Fatal("--yes did not write")
	}

	// Negative controls.
	dir = mk(18)
	if _, err := runOKF(t, append([]string{"node", "verify", "--by", "human:x", "--write", "--bundle", dir}, names(9)...)...); err != nil {
		t.Fatalf("9 nodes must not trip the guard: %v", err)
	}
	dir = mk(21)
	if _, err := runOKF(t, append([]string{"node", "verify", "--by", "human:x", "--write", "--bundle", dir}, names(10)...)...); err != nil {
		t.Fatalf("10 of 21 must not trip the guard: %v", err)
	}
	// A plan (no --write) never trips it.
	dir = mk(12)
	if _, err := runOKF(t, "node", "verify", "--all", "--by", "human:x", "--bundle", dir); err != nil {
		t.Fatalf("a plan must not trip the guard: %v", err)
	}
}

// Skipped nodes don't count toward the guard.
func TestNodeVerify_GuardCountsPlannedNotSkipped(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	dir := t.TempDir()
	for i := 0; i < 12; i++ {
		v := ""
		if i < 3 {
			v = "verified: { by: \"human:x\", at: \"2026-12-01T06:00:00Z\" }\n"
		}
		writeRaw(t, dir, fmt.Sprintf("n%02d.md", i), fmt.Sprintf("---\ntype: Concept\n%s---\n", v))
	}
	// 9 planned (3 skipped) of 12: under 10, so it writes.
	if _, err := runOKF(t, "node", "verify", "--all", "--write", "--by", "human:x", "--bundle", dir); err != nil {
		t.Fatalf("9 planned must not trip the guard: %v", err)
	}
}

// Re-verifying by the same actor within 24h is skipped and reported; --force
// verifies again; another actor is not skipped.
func TestNodeVerify_Skip24h(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch) // 2026-12-01T12:00:00Z
	recent := "verified: { by: \"human:x\", at: \"2026-12-01T00:00:00Z\" }\n"
	dir := verifyBundle(t, recent)
	before := readFile(t, filepath.Join(dir, "tannin.md"))
	out, err := runOKF(t, "node", "verify", "tannin", "--by", "human:x", "--bundle", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "skip tannin.md: human:x verified it at 2026-12-01T00:00:00Z") ||
		!strings.Contains(out, "0 node(s) verified") {
		t.Fatalf("skip not reported:\n%s", out)
	}
	if readFile(t, filepath.Join(dir, "tannin.md")) != before {
		t.Fatal("a skipped node was written")
	}
	if _, err := os.Stat(filepath.Join(dir, "log.md")); err == nil {
		t.Fatal("a skipped node was logged")
	}
	if _, err := runOKF(t, "node", "verify", "tannin", "--by", "human:y", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "tannin.md")), `by: "human:y"`) {
		t.Fatal("another actor must not be skipped")
	}
	if _, err := runOKF(t, "node", "verify", "tannin", "--by", "human:x", "--force", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(readFile(t, filepath.Join(dir, "tannin.md")), `by: "human:x"`); n != 2 {
		t.Fatalf("--force must append again; human:x events = %d", n)
	}
}

// Writer agrees with reader (§5.2, §5.3): after verify, analyze uses the new at
// as the node's freshness basis, the trust tier follows the actor, and a later
// generated.at makes the event not current.
func TestNodeVerify_S53_AnalyzeAgrees(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	tierOf := func(dir string) okf.TrustTier {
		b, err := okf.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		return b.Nodes["tannin.md"].TrustTier()
	}
	basisOf := func(dir string) string {
		out, err := runOKF(t, "analyze", "--json", "--aging-days", "1", dir)
		if err != nil {
			t.Fatal(err)
		}
		var r okf.AnalyzeReport
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatal(err)
		}
		for _, a := range r.Freshness.Aging {
			if a.Path == "tannin.md" {
				return a.Basis
			}
		}
		return ""
	}

	dir := verifyBundle(t, "")
	if tier := tierOf(dir); tier != okf.TrustUnverified {
		t.Fatalf("before: %s", tier)
	}
	if _, err := runOKF(t, "node", "verify", "tannin", "--by", "human:x", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	if tier := tierOf(dir); tier != okf.TrustHumanReviewed {
		t.Fatalf("human:x: %s", tier)
	}
	// The clock is pinned at the event, so nothing ages past 1 day: move the
	// clock forward to see the basis.
	t.Setenv(clock.EnvVar, "1796990400") // 2026-12-11T12:00:00Z
	if got := basisOf(dir); got != "2026-12-01" {
		t.Fatalf("freshness basis = %q, want the verified at 2026-12-01", got)
	}

	t.Setenv(clock.EnvVar, verifyEpoch)
	dir = verifyBundle(t, "")
	if _, err := runOKF(t, "node", "verify", "tannin", "--by", "process:x", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	if tier := tierOf(dir); tier != okf.TrustMachineConfirmed {
		t.Fatalf("process:x: %s", tier)
	}

	// §5.3: generated.at later than the event -> not current.
	dir = t.TempDir()
	writeRaw(t, dir, "tannin.md", strings.Replace(fmt.Sprintf(verifyGoldenNode, ""),
		"2026-11-01T09:00:00Z", "2026-12-05T00:00:00Z", 1))
	if _, err := runOKF(t, "node", "verify", "tannin", "--by", "human:x", "--bundle", dir); err != nil {
		t.Fatal(err)
	}
	if tier := tierOf(dir); tier != okf.TrustUnverified {
		t.Fatalf("event before generated.at: %s, want unverified", tier)
	}
}

// Negative control: validate and lint --strict stay clean on every written
// fixture; no verified-event or timestamp-form finding.
func TestNodeVerify_WrittenFixturesStayClean(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	for _, before := range []string{
		"",
		"verified:\n  - { by: \"process:nightly\", at: \"2026-11-02T02:00:00Z\" }\n",
		"verified: { by: \"process:nightly\", at: \"2026-11-02T02:00:00Z\" }\n",
		"verified: [{ by: \"process:nightly\", at: \"2026-11-02\" }]\n",
	} {
		dir := verifyBundle(t, before)
		writeRaw(t, dir, "oak.md", "---\ntype: Concept\ntitle: Oak\n---\n\n# Oak\n\nSee [tannin](tannin.md).\n")
		if _, err := runOKF(t, "node", "verify", "--all", "--write", "--by", "human:x", "--bundle", dir); err != nil {
			t.Fatal(err)
		}
		if out, err := runOKF(t, "validate", dir); err != nil {
			t.Fatalf("validate: %v\n%s", err, out)
		}
		if out, err := runOKF(t, "lint", "--strict", dir); err != nil {
			t.Fatalf("lint --strict: %v\n%s", err, out)
		}
	}
}

// --format json prints the v1 envelope; --json prints the bare result, and the
// two carry the same data.
func TestNodeVerify_FormatJSON(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	dir := verifyBundle(t, "")
	env, _, err := runMachine(t, "node", "verify", "--all", "--by", "human:x", "--bundle", dir, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	e := decodeEnvelope(t, env)
	if e.Status != envelope.StatusOK || e.Okfctl.Command != "node verify" {
		t.Fatalf("envelope:\n%s", env)
	}
	var r okf.VerifyResult
	if err := json.Unmarshal(e.Data, &r); err != nil {
		t.Fatal(err)
	}
	if r.By != "human:x" || r.At != verifyStamp || r.Written || r.Verified != 2 || len(r.Nodes) != 2 {
		t.Fatalf("data: %+v", r)
	}
	legacy, _, err := runMachine(t, "node", "verify", "--all", "--by", "human:x", "--bundle", dir, "--json")
	if err != nil {
		t.Fatal(err)
	}
	var lr okf.VerifyResult
	if err := json.Unmarshal([]byte(legacy), &lr); err != nil {
		t.Fatalf("--json is not the bare result: %v\n%s", err, legacy)
	}
	if fmt.Sprint(lr) != fmt.Sprint(r) {
		t.Fatalf("--json and --format json data differ:\n%+v\n%+v", lr, r)
	}
	// A guard refusal under --format json is an error envelope with its code.
	big := t.TempDir()
	for i := 0; i < 10; i++ {
		writeRaw(t, big, fmt.Sprintf("n%d.md", i), "---\ntype: Concept\n---\n")
	}
	out, _, err := runMachine(t, "node", "verify", "--all", "--write", "--by", "human:x", "--bundle", big, "--format", "json")
	if err == nil {
		t.Fatal("guard must refuse")
	}
	if fe := decodeEnvelope(t, out); fe.Error == nil || fe.Error.Code != envelope.CodeConfirmationRequired {
		t.Fatalf("guard envelope:\n%s", out)
	}
}

// Every node verify document (a plan, a write with a skip, a guard refusal)
// validates closed against the published node verify schema.
func TestNodeVerify_OutputValidatesAgainstSchema(t *testing.T) {
	t.Setenv(clock.EnvVar, verifyEpoch)
	dir := verifyBundle(t, "verified: { by: \"human:x\", at: \"2026-12-01T06:00:00Z\" }\n")
	big := t.TempDir()
	for i := 0; i < 10; i++ {
		writeRaw(t, big, fmt.Sprintf("n%d.md", i), "---\ntype: Concept\n---\n")
	}
	s := parseGenerated(t, "node verify")
	for _, args := range [][]string{
		{"--all", "--by", "human:x", "--bundle", dir},
		{"--all", "--write", "--by", "human:x", "--bundle", dir},
		{"--all", "--write", "--by", "human:x", "--bundle", big},
		{"tannin", "--bundle", dir},
	} {
		out, _, _ := runMachine(t, append(append([]string{"node", "verify"}, args...), "--format", "json")...)
		if errs := s.ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
			t.Errorf("%v fails its schema:\n%s\n%s", args, strings.Join(errs, "\n"), out)
		}
	}
}
