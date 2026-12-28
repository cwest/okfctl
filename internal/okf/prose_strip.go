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

import "strings"

// The scanners below are linear-time equivalents of four proseBody regexes.
// Each returns exactly what the named regex's ReplaceAllString returns; the
// regexes stay in lint.go as the specification, and the differential tests in
// analyze_perf_test.go hold each scanner to its regex on edge cases, a seeded
// random sweep, every fixture bundle, and (with the -diff-corpus test flag) a
// real corpus. Every byte a pattern names is ASCII, and Go's regexp reads an
// invalid UTF-8 byte as one rune, so matching on bytes finds the same spans
// as matching on runes.

// stripFencedCode is fencedCodeRe.ReplaceAllString(body, " ") for
// "(?s)```.*?```|~~~.*?~~~": the leftmost opening fence that has a closing one
// after it, through the nearest closing fence of the same kind.
func stripFencedCode(body string) string {
	var sb strings.Builder
	last := 0
	tick := fenceScanner{body: body, lit: "```"}
	tilde := fenceScanner{body: body, lit: "~~~"}
	for i := 0; i < len(body); {
		pt, pd := tick.next(i), tilde.next(i)
		p, f := pt, &tick
		if p < 0 || (pd >= 0 && pd < p) {
			p, f = pd, &tilde
		}
		if p < 0 {
			break
		}
		c := strings.Index(body[p+3:], f.lit)
		if c < 0 {
			// No closer after p means none after any later opener of this
			// kind either: a closer for a later opener would close p.
			f.dead = true
			i = p + 1
			continue
		}
		end := p + 3 + c + 3
		sb.WriteString(body[last:p])
		sb.WriteByte(' ')
		last, i = end, end
	}
	return finish(&sb, body, last)
}

// fenceScanner finds the next occurrence of a fence literal at or after a
// position, caching the last answer so a long body is scanned once per kind.
type fenceScanner struct {
	body  string
	lit   string
	pos   int // cached occurrence; valid when known
	known bool
	dead  bool // no further occurrence can open a match
}

func (f *fenceScanner) next(i int) int {
	if f.dead {
		return -1
	}
	if f.known && (f.pos < 0 || f.pos >= i) {
		return f.pos
	}
	f.known = true
	if j := strings.Index(f.body[i:], f.lit); j >= 0 {
		f.pos = i + j
	} else {
		f.pos = -1
	}
	return f.pos
}

// stripInlineCode is inlineCodeRe.ReplaceAllString(body, " ") for "`[^`\n]*`":
// a backtick through the next backtick on the same line.
func stripInlineCode(body string) string {
	var sb strings.Builder
	last, i := 0, 0
	for {
		j := strings.IndexByte(body[i:], '`')
		if j < 0 {
			break
		}
		s := i + j
		k := strings.IndexAny(body[s+1:], "`\n")
		if k < 0 {
			break // no closing backtick after s, so none after a later one
		}
		e := s + 1 + k
		if body[e] == '\n' {
			i = e + 1 // no backtick between s and the newline
			continue
		}
		sb.WriteString(body[last:s])
		sb.WriteByte(' ')
		last, i = e+1, e+1
	}
	return finish(&sb, body, last)
}

// stripFootnoteDefs is proseFootnoteDefRe.ReplaceAllString(body, " ") for
// `(?m)^ {0,3}\[\^[^\]\s]+\]:.*(?:\n(?: {4}|\t).*)*`: at a line start, up to
// three spaces, `[^label]:` with a label of no `]` or whitespace, the rest of
// the line, and every following line indented four spaces or a tab.
func stripFootnoteDefs(body string) string {
	var sb strings.Builder
	last := 0
	for ls := 0; ls < len(body); {
		if end := footnoteDefEnd(body, ls); end >= 0 {
			sb.WriteString(body[last:ls])
			sb.WriteByte(' ')
			last, ls = end, end
		}
		nl := strings.IndexByte(body[ls:], '\n')
		if nl < 0 {
			break
		}
		ls += nl + 1
	}
	return finish(&sb, body, last)
}

// footnoteDefEnd returns the end of a footnote definition starting at line
// start p, or -1 when none starts there.
func footnoteDefEnd(body string, p int) int {
	q := p
	for k := 0; k < 3 && q < len(body) && body[q] == ' '; k++ {
		q++
	}
	if !strings.HasPrefix(body[q:], "[^") {
		return -1
	}
	q += 2
	start := q
	for q < len(body) && body[q] != ']' && !isRegexpSpace(body[q]) {
		q++
	}
	if q == start || !strings.HasPrefix(body[q:], "]:") {
		return -1
	}
	q = lineEnd(body, q+2)
	for q < len(body) && (strings.HasPrefix(body[q+1:], "    ") || strings.HasPrefix(body[q+1:], "\t")) {
		q = lineEnd(body, q+1)
	}
	return q
}

// lineEnd returns the index of the first '\n' at or after i, or len(body).
func lineEnd(body string, i int) int {
	if j := strings.IndexByte(body[i:], '\n'); j >= 0 {
		return i + j
	}
	return len(body)
}

// isRegexpSpace reports whether c is in Go regexp's \s class, [\t\n\f\r ].
func isRegexpSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

// stripMarkdownLinks is mdLinkStripRe.ReplaceAllString(body, "$1") for
// `!?\[([^\]]*)\]\([^)]*\)`: a `[` whose first following `]` is directly
// followed by `(`, through the first `)` after that, with an optional `!`
// before the `[`. The match is replaced by the text between the brackets.
func stripMarkdownLinks(body string) string {
	var sb strings.Builder
	last, i := 0, 0
	for {
		j := strings.IndexByte(body[i:], '[')
		if j < 0 {
			break
		}
		s := i + j
		k := strings.IndexByte(body[s+1:], ']')
		if k < 0 {
			break // no `]` after s, so none after a later `[`
		}
		e := s + 1 + k
		if e+1 >= len(body) || body[e+1] != '(' {
			i = e + 1 // every `[` before e meets this same `]`
			continue
		}
		r := strings.IndexByte(body[e+2:], ')')
		if r < 0 {
			break // no `)` left, so no later link can close
		}
		end := e + 2 + r + 1
		start := s
		if s-1 >= last && body[s-1] == '!' {
			start = s - 1
		}
		sb.WriteString(body[last:start])
		sb.WriteString(body[s+1 : e])
		last, i = end, end
	}
	return finish(&sb, body, last)
}

// finish returns body unchanged when nothing was replaced, else the builder
// plus the tail after the last replacement.
func finish(sb *strings.Builder, body string, last int) string {
	if last == 0 && sb.Len() == 0 {
		return body
	}
	sb.WriteString(body[last:])
	return sb.String()
}

// inlineLinkSpans is mdLinkRe.FindAllStringSubmatchIndex(body, -1) for
// `\[[^\]]*\]\(([^)]+)\)`: a `[` whose first following `]` is directly
// followed by `(` and a non-empty run to the first `)`. Each element is
// {matchStart, matchEnd, targetStart, targetEnd}.
func inlineLinkSpans(body string) [][]int {
	var out [][]int
	for i := 0; ; {
		j := strings.IndexByte(body[i:], '[')
		if j < 0 {
			break
		}
		s := i + j
		k := strings.IndexByte(body[s+1:], ']')
		if k < 0 {
			break // no `]` after s, so none after a later `[`
		}
		e := s + 1 + k
		if e+1 >= len(body) || body[e+1] != '(' {
			i = e + 1 // every `[` before e meets this same `]`
			continue
		}
		r := strings.IndexByte(body[e+2:], ')')
		if r < 0 {
			break // no `)` left, so no later link can close
		}
		if r == 0 {
			i = e + 1 // empty target: `[^)]+` needs one byte
			continue
		}
		end := e + 2 + r + 1
		out = append(out, []int{s, end, e + 2, end - 1})
		i = end
	}
	return out
}

// refDefMatches is refDefRe.FindAllStringSubmatchIndex(body, -1). refDefRe is
// anchored to a line by (?m)^ and $ and no part of it matches '\n', so every
// match lies inside one line and at most one starts on each line; running it
// on just the lines that hold its literal `]:` finds the same matches.
func refDefMatches(body string) [][]int {
	var out [][]int
	for ls := 0; ls <= len(body); {
		le := lineEnd(body, ls)
		if strings.Contains(body[ls:le], "]:") {
			if m := refDefRe.FindStringSubmatchIndex(body[ls:le]); m != nil {
				for i := range m {
					if m[i] >= 0 {
						m[i] += ls
					}
				}
				out = append(out, m)
			}
		}
		if le == len(body) {
			break
		}
		ls = le + 1
	}
	return out
}
