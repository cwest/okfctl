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
	"sort"
	"strings"
)

// Opt-in lint check names. These run only when named in LintOptions.Checks;
// the default Lint pass never emits them.
const (
	// CheckOneWayLink reports a concept edge A->B with no edge B->A.
	CheckOneWayLink = "one-way-link"
	// CheckMinBacklinks reports an added node with too few inbound links. It
	// is driven by LintMinBacklinks, not by LintOptions.Checks.
	CheckMinBacklinks = "min-backlinks"
)

// OptionalLintChecks lists the check names LintOptions.Checks accepts.
func OptionalLintChecks() []string {
	return []string{CheckOneWayLink, CheckTitleLength, CheckTitleSubtitle}
}

// IsOptionalLintCheck reports whether name is an opt-in check Lint can run.
func IsOptionalLintCheck(name string) bool {
	for _, c := range OptionalLintChecks() {
		if c == name {
			return true
		}
	}
	return false
}

// sidecarLintChecksKey is the .okf key naming opt-in checks to run by default
// for this bundle: a comma-separated list, e.g. "lint_checks: one-way-link".
const sidecarLintChecksKey = "lint_checks"

// LintChecksFromSidecar returns the opt-in check names the bundle's .okf
// sidecar lists under lint_checks, trimmed, in order, empties dropped. A
// missing sidecar or key yields nil. Names are returned unvalidated so the
// caller can report an unknown one.
func LintChecksFromSidecar(root string) []string {
	raw := readOkfSidecar(root)[sidecarLintChecksKey]
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// conceptEdgeSets returns, for every concept node, the set of OTHER concept
// nodes it has a §6.4 graph edge to. It reads the bundle's own resolved edges
// (OutboundLinks, the edges BuildGraph exports), so link forms, path fields
// and footnote sources resolve exactly as graph export resolves them. Reserved
// files (index.md, log.md) are not concept nodes and never appear.
func conceptEdgeSets(b *Bundle) map[string]map[string]bool {
	out := make(map[string]map[string]bool, len(b.Nodes))
	for src := range b.Nodes {
		set := map[string]bool{}
		for _, tgt := range b.OutboundLinks(src) {
			if tgt == src {
				continue
			}
			if _, ok := b.Nodes[tgt]; !ok {
				continue
			}
			set[tgt] = true
		}
		out[src] = set
	}
	return out
}

// lintOneWayLinks reports each concept edge A->B where B has no edge back to
// A: one finding per unreciprocated (A, B) pair, keyed on A, sorted by A then
// B. A link that resolves to no concept node makes no edge (§6.4), so it never
// produces a finding here.
func lintOneWayLinks(b *Bundle) []LintFinding {
	edges := conceptEdgeSets(b)
	froms := make([]string, 0, len(edges))
	for p := range edges {
		froms = append(froms, p)
	}
	sort.Strings(froms)
	var out []LintFinding
	for _, from := range froms {
		tos := make([]string, 0, len(edges[from]))
		for to := range edges[from] {
			tos = append(tos, to)
		}
		sort.Strings(tos)
		for _, to := range tos {
			if edges[to][from] {
				continue
			}
			out = append(out, LintFinding{
				Check:   CheckOneWayLink,
				Path:    from,
				Message: fmt.Sprintf("one-way-link: %s links to %s, but %s does not link back", from, to, to),
				From:    from,
				To:      to,
			})
		}
	}
	return out
}

// LintMinBacklinks reports each node in paths that has fewer than min inbound
// edges from other concept nodes. Links from index.md and log.md do not count:
// the question is whether the rest of the bundle points at the node. Paths
// that are not concept nodes are skipped. A min of zero or less reports
// nothing.
func LintMinBacklinks(b *Bundle, paths []string, min int) []LintFinding {
	if min <= 0 {
		return nil
	}
	inbound := map[string]int{}
	for _, tos := range conceptEdgeSets(b) {
		for to := range tos {
			inbound[to]++
		}
	}
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	var out []LintFinding
	for _, p := range sorted {
		if _, ok := b.Nodes[p]; !ok {
			continue
		}
		if n := inbound[p]; n < min {
			word := "links"
			if n == 1 {
				word = "link"
			}
			out = append(out, LintFinding{
				Check:   CheckMinBacklinks,
				Path:    p,
				Message: fmt.Sprintf("min-backlinks: %s has %d inbound %s from other nodes, fewer than %d", p, n, word, min),
			})
		}
	}
	assignLintRuleIDs(out)
	return out
}

// FilterLintFindings keeps only findings whose Path is in paths. A
// bundle-level finding (empty Path) names no node, so it is dropped.
func FilterLintFindings(findings []LintFinding, paths map[string]bool) []LintFinding {
	out := []LintFinding{}
	for _, f := range findings {
		if f.Path != "" && paths[f.Path] {
			out = append(out, f)
		}
	}
	return out
}

// SortLintFindings orders findings by path, then check, then the from/to pair,
// keeping the existing order among otherwise equal findings.
func SortLintFindings(findings []LintFinding) {
	sort.SliceStable(findings, func(i, j int) bool {
		a, c := findings[i], findings[j]
		if a.Path != c.Path {
			return a.Path < c.Path
		}
		if a.Check != c.Check {
			return a.Check < c.Check
		}
		if a.From != c.From {
			return a.From < c.From
		}
		return a.To < c.To
	})
}
