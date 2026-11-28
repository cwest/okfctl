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

package lockstep

import (
	"fmt"
	"regexp"
	"strings"
)

// behaviourKinds are the Keep a Changelog sections that describe a change a
// reader can see. Fixed, Security, Deprecated and the rest restore or flag
// documented behaviour and do not, by themselves, need a docs change.
var behaviourKinds = map[string]bool{"Added": true, "Changed": true, "Removed": true}

// docsOptOut is the PR-body line that waives the docs requirement. It must sit
// on its own line and carry a reason.
var docsOptOut = regexp.MustCompile(`(?m)^\s*Docs: none needed, because \S.*$`)

// BehaviourEntries returns the Added/Changed/Removed bullets under
// "## [Unreleased]" in a changelog, each as "<Kind>: <text>" with
// continuation lines joined.
func BehaviourEntries(changelog []byte) []string {
	var out []string
	var kind string
	inUnreleased := false
	cur := -1
	for _, ln := range strings.Split(string(changelog), "\n") {
		switch {
		case strings.HasPrefix(ln, "## "):
			inUnreleased = strings.HasPrefix(ln, "## [Unreleased]")
			kind, cur = "", -1
			continue
		case !inUnreleased:
			continue
		case strings.HasPrefix(ln, "### "):
			kind, cur = strings.TrimSpace(strings.TrimPrefix(ln, "### ")), -1
			continue
		}
		if !behaviourKinds[kind] {
			continue
		}
		t := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
			out = append(out, kind+": "+strings.TrimSpace(t[2:]))
			cur = len(out) - 1
		case t == "":
			cur = -1
		case cur >= 0:
			out[cur] += " " + t
		}
	}
	return out
}

// isDocsPath reports whether a changed path updates what a reader sees: the
// README, the published docs (including the generated command references),
// or the site. Design records under docs/ are not reader docs.
func isDocsPath(p string) bool {
	switch {
	case p == "README.md":
		return true
	case p == "docs/PRD.md",
		strings.HasPrefix(p, "docs/plans/"),
		strings.HasPrefix(p, "docs/specs/"),
		strings.HasPrefix(p, "docs/adr/"):
		return false
	case strings.HasPrefix(p, "docs/"), strings.HasPrefix(p, "site/"):
		return true
	}
	return false
}

// DocsGate enforces "a behaviour change ships its docs": when the head
// changelog has an Added/Changed/Removed entry under Unreleased that the base
// does not, the change set must touch README.md, docs/ (outside the design
// records) or site/, or the PR body must carry a line
// "Docs: none needed, because <reason>". It returns nil when the PR passes.
func DocsGate(baseChangelog, headChangelog []byte, changed []string, prBody string) error {
	before := map[string]bool{}
	for _, e := range BehaviourEntries(baseChangelog) {
		before[e] = true
	}
	var added []string
	for _, e := range BehaviourEntries(headChangelog) {
		if !before[e] {
			added = append(added, e)
		}
	}
	if len(added) == 0 {
		return nil
	}
	for _, p := range changed {
		if isDocsPath(p) {
			return nil
		}
	}
	if docsOptOut.MatchString(prBody) {
		return nil
	}
	return fmt.Errorf("this PR adds a CHANGELOG entry that changes behaviour but no reader docs:\n  - %s\n"+
		"Update the guide or page that teaches this (README.md, docs/ or site/; regenerating docs/commands counts),\n"+
		"or add a line to the PR body: Docs: none needed, because <reason>",
		strings.Join(added, "\n  - "))
}
