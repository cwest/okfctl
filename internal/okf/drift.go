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

package okf

import (
	"fmt"
	"time"
)

// frontmatterTime reads a frontmatter timestamp value. yaml.v3 parses an
// RFC3339 scalar into a time.Time, but a quoted or non-standard value stays a
// string; accept both. Returns ok=false when the value is absent or unparseable
// (a malformed timestamp is not this check's concern — the minimum validator owns
// format failures; here it simply means "no reliable modified to compare").
//
// It normalizes to UTC: its callers that do duration/day math (freshness,
// IsStale, Generated.At) treat the value as an INSTANT, for which the recorded
// offset is irrelevant. The drift check is the exception — it must judge the
// value in its OWN recorded calendar day — and uses frontmatterTimeLocal instead.
func frontmatterTime(v any) (time.Time, bool) {
	if t, ok := frontmatterTimeLocal(v); ok {
		return t.UTC(), true
	}
	return time.Time{}, false
}

// frontmatterTimeLocal reads a frontmatter timestamp value PRESERVING its own
// recorded location, rather than normalizing to UTC. The drift check compares
// calendar days each in its own frame (sameCalendarDay, §5: "an explicit UTC
// offset"), so an evening-local value like 2026-10-09T22:30:00-04:00 must keep
// its -04:00 offset — forcing UTC would roll it to 2026-10-10 and manufacture a
// disagreement with git's author-local commit day. A bare date (2006-01-02)
// parses at UTC midnight, which is its own recorded frame and correct as-is.
func frontmatterTimeLocal(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t, true
	case string:
		for _, layout := range []string{time.RFC3339, "2006-01-02"} {
			if ts, err := time.Parse(layout, t); err == nil {
				return ts, true
			}
		}
	}
	return time.Time{}, false
}

// sameCalendarDay reports whether two instants name the same calendar day, each
// evaluated in its OWN recorded location. The corpus stamps modified as a bare
// date (T00:00:00Z), and a git commit records the author's local offset; judging
// both in a shared UTC frame would flag a late-in-the-local-day commit (whose
// UTC instant rolls to the next date) as drift, a false positive that trains
// users to ignore the check. So each side keeps the day it was written as.
func sameCalendarDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// DriftFindings reports concept nodes whose frontmatter `modified` contradicts
// the file's git last-commit date — the tool noticing when the hand-maintained
// field has gone stale (or been bumped ahead of reality). It is READ-ONLY: it
// never rewrites a node (following the `index check` precedent — report, and let
// a write command fix it).
//
// It degrades cleanly: outside a git repo, when git is unavailable, or for an
// untracked file, there is no source of truth to compare against and no finding
// is produced. A node without a `modified` field cannot contradict anything and
// is skipped. Findings are returned sorted by path for deterministic output.
func DriftFindings(b *Bundle) []Finding {
	pairs := scanDrift(b)
	out := make([]Finding, 0, len(pairs))
	for _, dp := range pairs {
		out = append(out, Finding{
			Path: dp.path,
			Message: fmt.Sprintf(
				"modified %s disagrees with git last-commit %s; run `okfctl node refresh` to fix it (or `okfctl node edit` per node)",
				dp.oldModified.Format("2006-01-02"), dp.gitDay.Format("2006-01-02"),
			),
		})
	}
	return out
}
