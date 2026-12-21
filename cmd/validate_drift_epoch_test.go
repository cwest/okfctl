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
	"os/exec"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/clock"
)

// pinnedBundleCommittedAt authors a node under SOURCE_DATE_EPOCH=reproEpoch
// (so created/modified are 2026-10-10T02:30:00Z) and commits it with git's
// author and committer date set to the same epoch at the given UTC offset.
func pinnedBundleCommittedAt(t *testing.T, offset string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	t.Setenv(clock.EnvVar, reproEpoch)
	dir := t.TempDir()
	t.Chdir(dir)
	for _, args := range [][]string{
		{"bundle", "init", "kb"},
		{"node", "new", "concepts/tannin.md", "--type", "Reference", "--title", "Tannin", "--bundle", "kb"},
	} {
		if out, err := runOKF(t, args...); err != nil {
			t.Fatalf("okfctl %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	date := "@" + reproEpoch + " " + offset
	run := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = "kb"
		c.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@example.com")
	run("config", "user.name", "T")
	run("config", "commit.gpgsign", "false")
	run("add", "-A")
	run("commit", "-q", "-m", "add tannin")
	return "kb"
}

// OKF v0.3 section 5 (Timestamps): a pinned stamp is an RFC 3339 date-time with
// a Z offset. The drift check judges `modified` in its own recorded frame and
// git's commit day in the commit's own frame. A reproducible pipeline that
// dates its commit from the same SOURCE_DATE_EPOCH in UTC gets the same day on
// both sides, so validate --strict passes: no false positive, even at the
// instant (22:30 US Eastern) where the local day and the UTC day differ.
func TestValidateStrict_Section5_PinnedEpochStampMatchesUTCCommit(t *testing.T) {
	kb := pinnedBundleCommittedAt(t, "+0000")
	if out, err := runOKF(t, "validate", "--strict", kb); err != nil {
		t.Fatalf("a node stamped from SOURCE_DATE_EPOCH and committed at the same epoch in UTC must not drift; err=%v\n%s", err, out)
	}
}

// The same instant committed in a US Eastern frame records 2026-10-09 as git's
// day, while the pinned stamp records 2026-10-10. The drift check compares each
// day in its own frame (by design, see internal/okf/drift.go), so it reports
// drift here. This pins the documented requirement rather than hiding it: date
// the commit from the epoch in UTC (`@$SOURCE_DATE_EPOCH +0000`, or TZ=UTC).
func TestValidateStrict_Section5_PinnedEpochStampVersusLocalEveningCommitDrifts(t *testing.T) {
	kb := pinnedBundleCommittedAt(t, "-0400")
	out, err := runOKF(t, "validate", "--strict", kb)
	if err == nil {
		t.Fatalf("the evening-local commit day (2026-10-09) differs from the pinned UTC stamp (2026-10-10); want a drift finding, got a pass:\n%s", out)
	}
	if !strings.Contains(out, "modified 2026-10-10 disagrees with git last-commit 2026-10-09") {
		t.Fatalf("want the drift finding naming both days; got:\n%s", out)
	}
}
