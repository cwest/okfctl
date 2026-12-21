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
	"regexp"
	"strings"
)

// Lint detectors for the OKF v0.3 §10 Attested Computation contract. They run
// only on a concept whose type is exactly TypeAttestedComputation; every other
// node is untouched (§4.1 leaves type open, so a near-miss spelling is just
// another type).
//
// Each is a LINT finding, never a validate failure: §11.1 defines bundle
// conformance as parseable frontmatter plus reserved files that agree with
// §8/§9, and §11.2 says a family entry missing its REQUIRED key is ignored with
// a warning while "the bundle stays conformant". A missing optional family
// (executor, attester, parameters) is never a finding (§11.2, §5.3).
//
// Nothing here reads, runs, or opens what computation, executor, or attester
// name. OKF itself does not run anything (§10). The computation file check
// asks the walked bundle whether a file exists, through the shared §6
// resolver, and never touches the disk.

// TypeAttestedComputation is the §10.1 type value the checks key on.
const TypeAttestedComputation = "Attested Computation"

// computationHeading is the §10.3 section heading that holds an inline
// computation.
const computationHeading = "Computation"

var (
	// atxHeadingRe matches a CommonMark ATX heading: up to three spaces of
	// indent, 1 to 6 '#', then a space, a tab, or the end of the line. Group 1
	// is the '#' run, group 2 the raw heading text.
	atxHeadingRe = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$`)
	// atxClosingRe matches an optional closing sequence of '#' preceded by a
	// space or tab (or making up the whole text).
	atxClosingRe = regexp.MustCompile(`(?:^|[ \t]+)#+[ \t]*$`)
	// fenceOpenRe matches a CommonMark fenced code block opener: up to three
	// spaces of indent and at least three backticks or tildes. Group 1 is the
	// fence run.
	fenceOpenRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
)

// inlineComputation reports whether body holds a §10.3 inline computation:
// a fenced code block inside a section headed Computation, at any ATX level.
// The section ends at the next heading of the same or a higher level, so a
// fence under a later, unrelated heading does not count, and neither does an
// indented code block (it is not fenced). A heading inside a fenced block is
// code, not a heading. If the body has more than one Computation section, a
// fence in any of them counts.
func inlineComputation(body string) bool {
	sectionLevel := 0 // the open Computation section's level; 0 when none is open
	fenceRun := ""    // the open fence's opener; "" when not in a fence
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, "\r")
		if fenceRun != "" {
			if closesFence(line, fenceRun) {
				fenceRun = ""
			}
			continue
		}
		if m := fenceOpenRe.FindStringSubmatch(line); m != nil {
			// A backtick fence whose info string holds a backtick is not a
			// fence (CommonMark); everything else opens one.
			if m[1][0] == '`' && strings.Contains(line[len(m[0]):], "`") {
				continue
			}
			if sectionLevel > 0 {
				return true
			}
			fenceRun = m[1]
			continue
		}
		m := atxHeadingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		level := len(m[1])
		text := strings.TrimSpace(atxClosingRe.ReplaceAllString(m[2], ""))
		switch {
		case text == computationHeading:
			sectionLevel = level
		case sectionLevel > 0 && level <= sectionLevel:
			sectionLevel = 0
		}
	}
	return false
}

// closesFence reports whether line closes a fence opened by run: the same
// character, at least as many of it, up to three spaces of indent, and
// nothing after it but spaces.
func closesFence(line, run string) bool {
	t := strings.TrimLeft(line, " ")
	if len(line)-len(t) > 3 {
		return false
	}
	n := len(t) - len(strings.TrimLeft(t, run[:1]))
	return n >= len(run) && strings.TrimSpace(t[n:]) == ""
}

// lintComputations checks each Attested Computation concept against §10.2 and
// §10.3:
//
//   - computation-runtime: runtime is REQUIRED for the type (§10.2). A null,
//     empty-string, or empty-list value is absent (§11.2 rule 1).
//   - computation-path: a computation value that is not a path, or a path
//     (§6.2) that finds no file in the bundle. §10.3 rule 3 makes the concept
//     not attestable. A URL or a path outside the bundle root is external and
//     is not checked (§6). The §6.2/§12.1 bundle-root fallback follows the
//     bundle's declared okf_version, as it does for every path field.
//   - computation-missing: no computation and no fenced code block in the
//     Computation section, so the concept is not attestable (§10.3 rule 3).
//   - computation-file-and-fence: both a computation and a fenced block in the
//     Computation section. §10.3 says to give the computation one way; a
//     consumer uses the file (rule 1).
//   - computation-parameter: a parameters entry without name or type, both
//     REQUIRED in an entry (§10.2). Consumers ignore it and SHOULD warn
//     (§11.2 rule 3). One mapping or scalar is a one-item list (§11.2 rule 2).
//     A missing required is fine: it is optional and defaults to false.
//
// One defect, one finding: a dangling .md computation target whose basename
// names a node elsewhere is the stale-path defect broken-link already reports
// for this path field, so computation-path stays silent on it.
func lintComputations(b *Bundle) []LintFinding {
	byBase := nodesByBasename(b)
	var out []LintFinding
	for _, p := range sortedNodePaths(b) {
		n := b.Nodes[p]
		if n.Frontmatter == nil || n.Type() != TypeAttestedComputation {
			continue
		}
		fm := n.Frontmatter
		msg := func(check, text string) string { return check + ": " + p + " " + text }

		raw := fm["computation"]
		s, isString := raw.(string)
		// A null, empty, or blank value is absent (§11.2 rule 1).
		hasComputation := !isAbsentValue(raw) && (!isString || strings.TrimSpace(s) != "")
		inline := inlineComputation(n.Body)

		if hasComputation {
			if why := computationPathProblem(b, byBase, p, raw); why != "" {
				out = append(out, LintFinding{Check: CheckComputationPath, Path: p,
					Message: msg(CheckComputationPath, why)})
			}
			if inline {
				out = append(out, LintFinding{Check: CheckComputationFileAndFence, Path: p,
					Message: msg(CheckComputationFileAndFence, fmt.Sprintf(
						"sets computation = %s and also has a fenced code block in its Computation section; give the computation one way (consumers use the file and skip the block)",
						renderValue(raw)))})
			}
		} else if !inline {
			out = append(out, LintFinding{Check: CheckComputationMissing, Path: p,
				Message: msg(CheckComputationMissing,
					"is an Attested Computation that gives a consumer nothing to run: it sets no computation path, and no section headed Computation holds a fenced code block, so consumers treat it as not attestable")})
		}

		if isAbsentValue(fm["runtime"]) {
			out = append(out, LintFinding{Check: CheckComputationRuntime, Path: p,
				Message: msg(CheckComputationRuntime,
					"is an Attested Computation with no runtime; runtime is required for this type, and consumers never show its value as attested without one")})
		}

		for i, entry := range listItems(fm["parameters"]) {
			var missing []string
			m, ok := asStringMap(entry)
			for _, k := range []string{"name", "type"} {
				if !ok || isAbsentValue(m[k]) {
					missing = append(missing, k)
				}
			}
			if len(missing) == 0 {
				continue
			}
			out = append(out, LintFinding{Check: CheckComputationParameter, Path: p,
				Message: msg(CheckComputationParameter, fmt.Sprintf(
					"parameters[%d] = %s has no %s; a parameters entry needs both name and type, so consumers ignore it",
					i, renderValue(entry), strings.Join(missing, " or ")))})
		}
	}
	return out
}

// computationPathProblem returns why the computation value raw, in the file
// from, gives a consumer no computation file, or "" when it does (or when it
// is external, or broken-link already reports it).
func computationPathProblem(b *Bundle, byBase map[string][]string, from string, raw any) string {
	const notAttestable = ", so consumers treat the concept as not attestable"
	val, ok := raw.(string)
	if !ok {
		return fmt.Sprintf("computation = %s is not a path; it must be one path to the file that holds the computation%s",
			renderValue(raw), notAttestable)
	}
	r := b.ResolvePathField(from, val)
	switch r.Kind {
	case RefURL, RefExternal, RefEmpty:
		return ""
	case RefDescriptor, RefAnchor:
		return fmt.Sprintf("computation = %q is not a path; it must be one path to the file that holds the computation%s",
			val, notAttestable)
	}
	if !r.Exists {
		if danglingRef(r) && brokenLinkHint(b, byBase, from, val) != "" {
			return "" // reported by broken-link
		}
		return fmt.Sprintf("computation = %q resolves to %s, which is not a file in the bundle%s", val, r.Path, notAttestable)
	}
	if r.Path == "" || b.dirs[r.Path] {
		shown := r.Path
		if shown == "" {
			shown = "the bundle root"
		}
		return fmt.Sprintf("computation = %q resolves to %s, which is a directory, not a file%s", val, shown, notAttestable)
	}
	return ""
}
