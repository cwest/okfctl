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
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Adopt is the writer behind `okfctl node adopt`: it rewrites an existing
// Markdown file into the shape OKF v0.3 §4 requires of a concept, a file that
// starts with a line that is exactly `---`. It is an explicit authoring step.
// The reader is not loosened: a file that does not start with `---` stays a
// non-concept to validate, lint, analyze, the graph, and MCP until it is
// adopted.

// AdoptShape names the shape Adopt found a file in.
type AdoptShape string

// The shapes Adopt rewrites.
const (
	// AdoptShapeFenced is a file that already starts with a frontmatter
	// block. Its structure is left alone; only --set and --source apply,
	// exactly as `node edit` writes them.
	AdoptShapeFenced AdoptShape = "fenced"
	// AdoptShapeCommentFirst is a file that opens with an HTML comment and
	// then a `---` YAML block. The block moves to line 1 and the comment
	// becomes the start of the body.
	AdoptShapeCommentFirst AdoptShape = "comment-first"
	// AdoptShapeBare is a file with no frontmatter block. A new block is
	// written above it and the file's bytes become the body.
	AdoptShapeBare AdoptShape = "no-frontmatter"
)

// Adopt returns raw rewritten into the §4 shape, then edited by sets and
// sources the way `node edit --set/--source` edits a node. The body is kept
// byte for byte: after the rewrite, the body the frontmatter parser reads is
// raw with the YAML block (comment-first) or nothing (bare) taken out.
//
// The comment-first rewrite keeps the YAML block's bytes, comments and quoting
// included, and moves them to the top of the file (§4: a producer SHOULD NOT
// re-serialize values it did not change). It refuses, returning no bytes, when
// the YAML does not parse, when it is not a mapping, when its block has no
// closing `---`, or when text other than whitespace sits between the comment
// and a `---` block that holds a YAML mapping (that block is not where §4 puts
// frontmatter, and something else sits above it, so it is not guessed at).
//
// When only whitespace sits between a leading comment and the first `---`
// line, that line is ambiguous unless it opens a closed, non-empty YAML
// mapping: it may be a horizontal rule, an unclosed block, or an empty one.
// Adopt rewrites a person's file in place, so it refuses that shape rather
// than guess, as it refuses malformed YAML. When text other than whitespace
// sits in that gap, a `---` that opens no YAML mapping, or one inside a fenced
// code block the gap opens, is body text (a horizontal rule or code), and the
// file is adopted as bare.
func Adopt(raw []byte, sets []FieldSet, sources []SourceEntry) ([]byte, AdoptShape, error) {
	if err := checkFieldSets(sets); err != nil {
		return nil, "", err
	}
	if bytes.HasPrefix(raw, []byte("\uFEFF")) {
		return nil, "", errors.New("the file starts with a byte order mark, which would end up in the middle of the file once frontmatter is written above it; remove the byte order mark and adopt again")
	}
	var out []byte
	var shape AdoptShape
	switch {
	case startsWithFence(raw):
		if _, _, ok := splitFrontmatterRaw(raw); !ok {
			return nil, "", errors.New("the file starts with a --- line but has no closing --- line, so its frontmatter block never ends; fix it in your editor")
		}
		out, shape = raw, AdoptShapeFenced
	default:
		var err error
		if out, shape, err = restructure(raw); err != nil {
			return nil, "", err
		}
	}
	if shape == AdoptShapeBare {
		block, err := newFrontmatterBlock(sets, sources, eolOf(raw))
		if err != nil {
			return nil, "", err
		}
		return append(block, raw...), shape, nil
	}
	out, err := ApplyFieldSets(out, sets)
	if err != nil {
		return nil, "", err
	}
	if out, err = ApplySources(out, sources); err != nil {
		return nil, "", err
	}
	return out, shape, nil
}

// startsWithFence reports whether raw's first line is exactly `---` (§4).
func startsWithFence(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte("---\n")) || bytes.HasPrefix(raw, []byte("---\r\n"))
}

// eolOf is the line ending raw uses: CRLF when its first line break is one,
// LF otherwise.
func eolOf(raw []byte) string {
	if i := bytes.IndexByte(raw, '\n'); i > 0 && raw[i-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// restructure reads a file that does not start with `---` and returns either
// the comment-first rewrite (YAML block first, then the rest of the file) or
// raw unchanged with AdoptShapeBare.
func restructure(raw []byte) ([]byte, AdoptShape, error) {
	lead := len(raw) - len(bytes.TrimLeft(raw, " \t\r\n"))
	if !bytes.HasPrefix(raw[lead:], []byte("<!--")) {
		return raw, AdoptShapeBare, nil
	}
	end := bytes.Index(raw[lead+4:], []byte("-->"))
	if end < 0 {
		return raw, AdoptShapeBare, nil
	}
	commentEnd := lead + 4 + end + 3
	open, ok := nextFenceLine(raw, commentEnd)
	if !ok {
		return raw, AdoptShapeBare, nil
	}
	gap := raw[commentEnd:open.start]
	blockStart := open.end
	closing, closed := nextFenceLine(raw, blockStart)
	if len(bytes.TrimSpace(gap)) != 0 {
		// Text between the comment and the first --- line. A --- inside a
		// fenced code block the gap opens is code (CommonMark), and one
		// that opens no YAML mapping is a horizontal rule: either way the
		// file has no frontmatter. A --- that opens a YAML mapping, with
		// something else above it, looks like frontmatter in the wrong
		// place: refuse rather than guess.
		if !opensCodeFence(gap) && closed && isNonEmptyMapping(raw[blockStart:closing.start]) {
			return nil, "", errors.New("text sits between the comment and the --- that opens the YAML block, so okfctl can't tell which part is frontmatter; move or remove that text in your editor, then adopt again")
		}
		return raw, AdoptShapeBare, nil
	}
	if !closed {
		return nil, "", errors.New("the --- line after the comment has no closing --- line, so okfctl can't tell a frontmatter block from a horizontal rule; add the closing --- or remove the line in your editor, then adopt again")
	}
	block := raw[blockStart:closing.start]
	var doc yaml.Node
	if err := yaml.Unmarshal(normalizedYAML(block), &doc); err != nil {
		return nil, "", fmt.Errorf("the YAML block after the comment does not parse, so it was not moved: %w", err)
	}
	if doc.Kind == 0 {
		return nil, "", errors.New("the --- block after the comment is empty, so okfctl can't tell a frontmatter block from a pair of horizontal rules; put the frontmatter keys in it or remove it in your editor, then adopt again")
	}
	if frontmatterMapping(&doc) == nil {
		return nil, "", errors.New("the block after the comment is not a YAML mapping of keys to values, so it is not frontmatter (OKF spec, \"Frontmatter\"), and with only blank lines above it okfctl can't tell whether its --- lines are horizontal rules; edit the file in your editor, then adopt again")
	}
	eol := eolOf(raw[open.start:])
	fence := raw[open.start:closing.end]
	var out bytes.Buffer
	out.Grow(len(raw) + 2*len(eol))
	out.Write(fence)
	if !bytes.HasSuffix(fence, []byte("\n")) {
		out.WriteString(eol)
	}
	// One blank line after the closing fence: the frontmatter parser strips
	// exactly that line, so the parsed body is everything else, unchanged.
	out.WriteString(eol)
	out.Write(raw[:open.start])
	out.Write(raw[closing.end:])
	return out.Bytes(), AdoptShapeCommentFirst, nil
}

// fenceLine is the byte span of a line that is exactly `---`, its line break
// included in end.
type fenceLine struct{ start, end int }

// nextFenceLine finds the first line at or after from that is exactly `---`
// (a trailing \r allowed). from must be a line start or the end of a comment;
// a partial first line is checked only from from onward, so text after `-->`
// on the same line never counts as a fence.
func nextFenceLine(raw []byte, from int) (fenceLine, bool) {
	pos := from
	for pos < len(raw) {
		end := len(raw)
		if i := bytes.IndexByte(raw[pos:], '\n'); i >= 0 {
			end = pos + i + 1
		}
		line := bytes.TrimSuffix(bytes.TrimSuffix(raw[pos:end], []byte("\n")), []byte("\r"))
		if bytes.Equal(line, []byte("---")) && (pos == 0 || raw[pos-1] == '\n') {
			return fenceLine{pos, end}, true
		}
		pos = end
	}
	return fenceLine{}, false
}

// normalizedYAML turns a raw block into the text the frontmatter parser hands
// to YAML (every line break an LF), so Adopt judges a block the way the
// reader will once it is moved.
func normalizedYAML(block []byte) []byte {
	var buf bytes.Buffer
	for _, line := range bytes.SplitAfter(block, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		writeYAMLLine(&buf, line)
	}
	return buf.Bytes()
}

// opensCodeFence reports whether text leaves a fenced code block open: a line
// of three or more backticks or tildes (up to three spaces of indent) opens
// one, and a later line of the same character, at least as long, closes it
// (CommonMark "Fenced code blocks").
func opensCodeFence(text []byte) bool {
	var open byte
	openLen := 0
	for _, line := range bytes.Split(text, []byte("\n")) {
		line = bytes.TrimRight(line, "\r")
		trimmed := bytes.TrimLeft(line, " ")
		if len(line)-len(trimmed) > 3 || len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
			continue
		}
		c := trimmed[0]
		n := len(trimmed) - len(bytes.TrimLeft(trimmed, string(c)))
		if n < 3 {
			continue
		}
		switch {
		case open == 0:
			open, openLen = c, n
		case c == open && n >= openLen && len(bytes.TrimSpace(trimmed[n:])) == 0:
			open, openLen = 0, 0
		}
	}
	return open != 0
}

// isNonEmptyMapping reports whether block parses as a YAML mapping with at
// least one key.
func isNonEmptyMapping(block []byte) bool {
	var doc yaml.Node
	if err := yaml.Unmarshal(normalizedYAML(block), &doc); err != nil {
		return false
	}
	m := frontmatterMapping(&doc)
	return m != nil && len(m.Content) > 0
}

// newFrontmatterBlock renders the frontmatter block for a bare file: the
// FieldSets and sources entries, written as ApplyFieldSets and ApplySources
// write them, between `---` fences, then one blank line.
func newFrontmatterBlock(sets []FieldSet, sources []SourceEntry, eol string) ([]byte, error) {
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, s := range sets {
		if err := applyFieldSet(root, s); err != nil {
			return nil, err
		}
	}
	if len(sources) > 0 {
		seq, err := sourceEntriesSequence(sources)
		if err != nil {
			return nil, err
		}
		setValue(root, "sources", seq)
	}
	var body []byte
	if len(root.Content) > 0 {
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if err := enc.Encode(root); err != nil {
			return nil, fmt.Errorf("encode frontmatter: %w", err)
		}
		_ = enc.Close()
		body = buf.Bytes()
	}
	out := "---\n" + string(body) + "---\n\n"
	if eol != "\n" {
		out = strings.ReplaceAll(out, "\n", eol)
	}
	return []byte(out), nil
}

// AdoptChange is one file in an adopt plan.
type AdoptChange struct {
	Path    string
	AbsPath string
	Shape   AdoptShape
	// Old is the file as it is on disk; New is what adopt writes. They are
	// equal when the file is already a concept and no field was set.
	Old, New []byte
}

// Changed reports whether adopt writes this file.
func (c AdoptChange) Changed() bool { return !bytes.Equal(c.Old, c.New) }

// AdoptRefusedError lists every file a plan refused, one line each, sorted by
// path. A refused plan writes nothing.
type AdoptRefusedError struct {
	Problems []string
}

func (e *AdoptRefusedError) Error() string {
	return fmt.Sprintf("%d file(s) refused; nothing was written:\n  %s", len(e.Problems), strings.Join(e.Problems, "\n  "))
}

// PlanAdopt builds the adopt plan for paths (bundle-relative, sorted, each a
// concept or a non-concept .md file the bundle loaded). Each file is read
// from disk, rewritten by Adopt, and, when it changed, stamped modified=at,
// as every okfctl node edit is. A file that would not be a concept afterward
// (no non-empty type) is refused, as `node edit` refuses an edit that drops
// one: §3.2 makes such a file a non-concept every consumer skips. Then the
// bundle is validated as if every changed file were written
// (Bundle.OverlayNode), and a finding on any adopted file refuses the plan.
// Every problem is collected, so one run reports them all; any problem means
// an *AdoptRefusedError and no plan.
func PlanAdopt(b *Bundle, paths []string, sets []FieldSet, sources []SourceEntry, at time.Time) ([]AdoptChange, error) {
	if err := checkFieldSets(sets); err != nil {
		return nil, err
	}
	var plan []AdoptChange
	var problems []string
	for _, p := range paths {
		abs := filepath.Join(b.Root, filepath.FromSlash(p))
		raw, err := os.ReadFile(abs) //nolint:gosec // G304: a file the bundle loaded from the user's own bundle
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		out, shape, err := Adopt(raw, sets, sources)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		if !bytes.Equal(out, raw) {
			if out, err = TouchModified(out, at); err != nil {
				problems = append(problems, fmt.Sprintf("%s: refresh modified: %v", p, err))
				continue
			}
		}
		if c := ClassifyMarkdown(out); c.Kind == KindMalformed {
			problems = append(problems, fmt.Sprintf("%s: the frontmatter does not parse as YAML; fix it in your editor", p))
			continue
		} else if c.Kind != KindConcept {
			problems = append(problems, fmt.Sprintf("%s: would not be a concept: it has no non-empty type; pass --set type=<type> (OKF spec, \"Concepts, assets, and other files\")", p))
			continue
		}
		plan = append(plan, AdoptChange{Path: p, AbsPath: abs, Shape: shape, Old: raw, New: out})
	}
	if len(problems) == 0 {
		adopted := map[string]bool{}
		for _, ch := range plan {
			if ch.Changed() {
				b.OverlayNode(ch.Path, ch.New)
				adopted[ch.Path] = true
			}
		}
		for _, f := range Validate(b) {
			if adopted[f.Path] {
				problems = append(problems, fmt.Sprintf("%s: %s", f.Path, f.Message))
			}
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, &AdoptRefusedError{Problems: problems}
	}
	return plan, nil
}

// AdoptApply writes every changed file in plan under root. The writes are
// journaled: if one fails, the files already written are put back, so a
// failed adopt changes nothing.
func AdoptApply(root string, plan []AdoptChange) error {
	j := &journal{root: root}
	for _, ch := range plan {
		if !ch.Changed() {
			continue
		}
		if err := j.write(ch.Path, ch.New); err != nil {
			return j.rollback(err)
		}
	}
	return nil
}

// AdoptResult is what `node adopt --format json` prints as data.
type AdoptResult struct {
	// Written is true when the files were written, false for --dry-run.
	Written bool `json:"written"`
	// Adopted counts the files whose action is adopt.
	Adopted int `json:"adopted"`
	// Nodes holds one entry per file named, sorted by path.
	Nodes []AdoptNode `json:"nodes"`
}

// AdoptNode is one file in an AdoptResult.
type AdoptNode struct {
	Path string `json:"path"`
	// Shape is the shape the file was found in: fenced, comment-first, or
	// no-frontmatter.
	Shape string `json:"shape"`
	// Action is "adopt" (the file is or would be rewritten) or "unchanged"
	// (it is already a concept and nothing was set).
	Action string `json:"action"`
	// Diff is the unified diff of the change, on --dry-run only.
	Diff string `json:"diff,omitempty"`
}

// Adopt actions.
const (
	AdoptActionAdopt     = "adopt"
	AdoptActionUnchanged = "unchanged"
)
