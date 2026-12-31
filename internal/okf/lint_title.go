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
	"strconv"
	"strings"
	"unicode/utf8"
)

// Title checks. OKF v0.3 §4.1 makes title an optional display name and sets
// no bound on it, so a long or subtitled title keeps a bundle conformant.
// These are opt-in curation checks, never validate findings.
const (
	// CheckTitleLength reports a title longer than the bundle's limit.
	CheckTitleLength = "title-length"
	// CheckTitleSubtitle reports a title that carries a subtitle after a
	// separator such as " — " or ": ".
	CheckTitleSubtitle = "title-subtitle"
)

// DefaultTitleMaxChars is the limit title-length uses when the check is named
// without a title_max_chars key.
const DefaultTitleMaxChars = 60

// The .okf keys that turn the title checks on for a bundle.
const (
	sidecarTitleMaxCharsKey = "title_max_chars"
	sidecarTitleSubtitleKey = "title_subtitle"
)

// titleSeparators are the strings that open a subtitle. Each needs a space
// after it, so a time (10:30), a URL scheme (https://x), a hyphenated name
// (llm-d), and a closed-up dash (word—word) are not subtitles.
var titleSeparators = []string{" — ", " – ", ": ", "; "}

// TitleRules is the title policy a bundle's .okf sets. The zero value checks
// nothing.
type TitleRules struct {
	// MaxChars is the most runes a title may hold; zero sets no limit.
	MaxChars int
	// ForbidSubtitle flags a title that holds a subtitle separator.
	ForbidSubtitle bool
}

// TitleRulesFromSidecar reads title_max_chars and title_subtitle from the
// bundle's .okf sidecar. A missing sidecar or key leaves that rule off. A
// value okfctl can't read is an error, so a typo never turns a gate off
// without a word.
func TitleRulesFromSidecar(root string) (TitleRules, error) {
	kv := readOkfSidecar(root)
	var r TitleRules
	if raw, ok := kv[sidecarTitleMaxCharsKey]; ok {
		n, err := strconv.Atoi(unquoteSidecar(raw))
		if err != nil || n < 1 {
			return TitleRules{}, fmt.Errorf(".okf %s: want a whole number of 1 or more, got %q", sidecarTitleMaxCharsKey, raw)
		}
		r.MaxChars = n
	}
	if raw, ok := kv[sidecarTitleSubtitleKey]; ok {
		switch unquoteSidecar(raw) {
		case "forbid":
			r.ForbidSubtitle = true
		case "allow", "":
		default:
			return TitleRules{}, fmt.Errorf(".okf %s: want forbid or allow, got %q", sidecarTitleSubtitleKey, raw)
		}
	}
	return r, nil
}

// unquoteSidecar drops one pair of matching quotes around a .okf value, so
// title_max_chars: "60" reads as 60.
func unquoteSidecar(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// TitleProblem is one title rule a title breaks.
type TitleProblem struct {
	// Key is the .okf key that set the rule (title_max_chars or
	// title_subtitle).
	Key string
	// Text says what is wrong, starting with "title".
	Text string
}

// TitleProblems returns one entry per rule the title breaks, in the order
// length, then subtitle. The node commands print these as warnings.
func TitleProblems(title string, r TitleRules) []TitleProblem {
	var out []TitleProblem
	if r.MaxChars > 0 {
		if n := utf8.RuneCountInString(title); n > r.MaxChars {
			out = append(out, TitleProblem{sidecarTitleMaxCharsKey, fmt.Sprintf("title is %d characters, over the limit of %d", n, r.MaxChars)})
		}
	}
	if r.ForbidSubtitle {
		if sep := titleSubtitleSeparator(title); sep != "" {
			out = append(out, TitleProblem{sidecarTitleSubtitleKey, fmt.Sprintf("title has a subtitle after %q; the rest belongs in description", sep)})
		}
	}
	return out
}

// titleSubtitleSeparator returns the separator that comes first in title, or
// "" when it holds none.
func titleSubtitleSeparator(title string) string {
	best, at := "", -1
	for _, sep := range titleSeparators {
		if i := strings.Index(title, sep); i >= 0 && (at < 0 || i < at) {
			best, at = sep, i
		}
	}
	return best
}

// authoredTitle returns the title frontmatter a node sets, or "" when it sets
// none. Unlike nodeTitle it does not fall back to the file name: a consumer
// MAY make a title from the filename (§4.1), but that is not a title the
// author wrote.
func authoredTitle(n *Node) string {
	t, _ := n.Frontmatter["title"].(string)
	return strings.TrimSpace(t)
}

// lintTitles reports, per concept node with a title, one title-length finding
// when the title is over the limit and one title-subtitle finding when it
// holds a separator. Only the rules set in r run.
func lintTitles(b *Bundle, r TitleRules) []LintFinding {
	paths := make([]string, 0, len(b.Nodes))
	for p := range b.Nodes {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out []LintFinding
	for _, p := range paths {
		title := authoredTitle(b.Nodes[p])
		if title == "" {
			continue
		}
		if r.MaxChars > 0 {
			if n := utf8.RuneCountInString(title); n > r.MaxChars {
				out = append(out, LintFinding{
					Check:   CheckTitleLength,
					Path:    p,
					Message: fmt.Sprintf("title-length: %s title is %d characters, over the limit of %d", p, n, r.MaxChars),
				})
			}
		}
		if r.ForbidSubtitle {
			if sep := titleSubtitleSeparator(title); sep != "" {
				out = append(out, LintFinding{
					Check:   CheckTitleSubtitle,
					Path:    p,
					Message: fmt.Sprintf("title-subtitle: %s title has a subtitle after %q; the rest belongs in description", p, sep),
				})
			}
		}
	}
	return out
}
