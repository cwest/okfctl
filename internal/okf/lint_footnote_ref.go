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

var (
	// footnoteRefRe matches one footnote reference `[^label]`.
	footnoteRefRe = regexp.MustCompile(`\[\^([^\]\s]+)\]`)
	// footnoteDefLabelRe matches the label that opens a footnote definition
	// line; it is not a reference.
	footnoteDefLabelRe = regexp.MustCompile(`(?m)^ {0,3}\[\^[^\]\s]+\]:`)
)

// lintFootnoteRefRepeats reports, per concept, a run of adjacent footnote
// references (`[^2][^3][^3]`) that names one label twice. §4.2 makes a
// footnote reference the per-claim attribution to a sources[].id; a repeat in
// one run attaches the same source to the claim twice, and renders as two
// superscripts for one source. Labels compare case-folded, as GFM matches
// them. References split by text are separate citations and are not compared.
// Fenced code, inline code, and definition labels are not references.
//
// Advisory only, like every lint check: the spec does not forbid it, so the
// bundle stays conformant (§11.1).
func lintFootnoteRefRepeats(b *Bundle) []LintFinding {
	paths := sortedNodePaths(b)
	perNode := make([][]LintFinding, len(paths))
	forEachIndex(len(paths), func(idx int) {
		p := paths[idx]
		n := b.Nodes[p]
		var out []LintFinding
		masked := maskFootnoteRefScan(n.Body)
		locs := footnoteRefRe.FindAllStringSubmatchIndex(masked, -1)
		for i := 0; i < len(locs); {
			if locs[i][0] > 0 && masked[locs[i][0]-1] == '\\' {
				i++
				continue
			}
			j := i + 1
			for j < len(locs) && locs[j][0] == locs[j-1][1] {
				j++
			}
			seen := map[string]bool{}
			var repeated []string
			for _, l := range locs[i:j] {
				label := masked[l[2]:l[3]]
				k := strings.ToLower(label)
				if seen[k] && !containsFold(repeated, label) {
					repeated = append(repeated, label)
				}
				seen[k] = true
			}
			if len(repeated) > 0 {
				run := masked[locs[i][0]:locs[j-1][1]]
				line := max(n.BodyLine, 1) + strings.Count(masked[:locs[i][0]], "\n")
				out = append(out, LintFinding{Check: CheckFootnoteRefRepeat, Path: p, Message: fmt.Sprintf(
					"footnote-ref-repeat: %s:%d cites %s twice in the run %s; a footnote attaches one source to the claim, so keep each label once (OKF spec, \"Body\")",
					p, line, "[^"+strings.Join(repeated, "], [^")+"]", run)})
			}
			i = j
		}
		perNode[idx] = out
	})
	var out []LintFinding
	for _, fs := range perNode {
		out = append(out, fs...)
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// maskFootnoteRefScan blanks the regions of body that hold no footnote
// reference: fenced code, inline code spans, and the label of each footnote
// definition. Offsets and line breaks are kept.
func maskFootnoteRefScan(body string) string {
	b := []byte(body)
	blank := func(s, e int) {
		for i := s; i < e; i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
	}
	pos, inFence := 0, false
	for _, line := range strings.SplitAfter(body, "\n") {
		end := pos + len(line)
		if fenceLineRe.MatchString(line) {
			blank(pos, end)
			inFence = !inFence
		} else if inFence {
			blank(pos, end)
		}
		pos = end
	}
	for _, loc := range inlineCodeSpanRe.FindAllIndex(b, -1) {
		blank(loc[0], loc[1])
	}
	for _, loc := range footnoteDefLabelRe.FindAllIndex(b, -1) {
		blank(loc[0], loc[1])
	}
	return string(b)
}
