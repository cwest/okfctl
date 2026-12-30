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
	"strings"
	"testing"
)

// adoptComment and adoptYAML are the parts of a comment-first file: an
// authoring-notes comment, then a YAML block, then the body.
const (
	adoptComment = "<!--\nAuthoring notes.\n- one: two\n-->"
	adoptYAML    = "title: \"Governed Growth, Part 1\"   # display\nsurface: Bluesky\ntype: post\nstatus: published\n"
	adoptRest    = "\n\"We approved the model\" is a decision.\n\n---\n\nA horizontal rule above.\n"
)

func commentFirst() []byte {
	return []byte(adoptComment + "\n---\n" + adoptYAML + "---\n" + adoptRest)
}

// §4 positive control: a comment-first file is rewritten so the YAML block is
// the first thing in the file, byte for byte, and the comment opens the body.
// The body after the closing fence is byte-identical.
func TestAdopt_S4_CommentFirstMovesYAMLToLineOne(t *testing.T) {
	out, shape, err := Adopt(commentFirst(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if shape != AdoptShapeCommentFirst {
		t.Errorf("shape = %q, want %q", shape, AdoptShapeCommentFirst)
	}
	want := "---\n" + adoptYAML + "---\n" + "\n" + adoptComment + "\n" + adoptRest
	if string(out) != want {
		t.Fatalf("adopted bytes differ\n got: %q\nwant: %q", out, want)
	}
	c := ClassifyMarkdown(out)
	if c.Kind != KindConcept {
		t.Fatalf("adopted file is %v (%s), want a concept", c.Kind, c.Reason)
	}
	if !strings.HasPrefix(c.Body, adoptComment+"\n") {
		t.Errorf("parsed body does not open with the comment:\n%s", c.Body)
	}
	if !strings.HasSuffix(c.Body, adoptRest) {
		t.Errorf("parsed body does not end with the original body bytes:\n%q", c.Body)
	}
}

// §4: --set edits apply after the move, and every key the edit does not name
// keeps its bytes (comment included).
func TestAdopt_S4_CommentFirstThenSets(t *testing.T) {
	sets := []FieldSet{{Key: "publication_status", Values: []string{"published"}}, {Key: "status", Values: []string{""}}}
	out, _, err := Adopt(commentFirst(), sets, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantFM := "title: \"Governed Growth, Part 1\"   # display\nsurface: Bluesky\ntype: post\npublication_status: published\n"
	if !bytes.HasPrefix(out, []byte("---\n"+wantFM+"---\n")) {
		t.Fatalf("frontmatter not edited in place:\n%s", out)
	}
	if !bytes.HasSuffix(out, []byte("\n"+adoptComment+"\n"+adoptRest)) {
		t.Fatalf("body changed:\n%s", out)
	}
}

// §4 positive control: a file with no frontmatter gets a block holding the
// --set pairs, and its parsed body is the original file byte for byte.
func TestAdopt_S4_BareFileGetsBlockBodyByteIdentical(t *testing.T) {
	for _, raw := range []string{
		"<!-- repo:managed -->\n# KCD Texas\n\nOne day of talks.\n",
		"# Plain\n\nNo comment at all.\n",
		"\nStarts with a blank line.\n",
		// A comment, then prose, then a horizontal rule: the --- is not a
		// fence, so this is a bare file, not a misplaced frontmatter.
		"<!-- repo:managed -->\n# Dossier\n\nCompiled 2026-07-29.\n\n---\n\n## The argument\n\n| Act | Min |\n|---|---|\n| 1 | 6 |\n\n---\n",
		// A comment, prose, then a fenced code example that holds a
		// frontmatter block: a --- inside a fenced code block is code
		// (CommonMark), so this is a bare file too.
		"<!-- repo:managed -->\n# Sheets\n\nA sheet looks like this:\n\n```markdown\n---\nevent: kubecon\nstatus: draft\n---\n# Review\n```\n\nMore prose.\n",
		"<!-- c -->\nProse.\n\n~~~~\n---\nk: v\n---\n~~~~\n",
	} {
		sets := []FieldSet{{Key: "type", Values: []string{"venue"}}, {Key: "tags", Values: []string{"talks,texas"}}}
		out, shape, err := Adopt([]byte(raw), sets, nil)
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if shape != AdoptShapeBare {
			t.Errorf("%q: shape = %q, want %q", raw, shape, AdoptShapeBare)
		}
		wantHead := "---\ntype: venue\ntags: [talks, texas]\n---\n\n"
		if string(out) != wantHead+raw {
			t.Errorf("adopted bytes differ\n got: %q\nwant: %q", out, wantHead+raw)
		}
		c := ClassifyMarkdown(out)
		if c.Kind != KindConcept || c.Body != raw {
			t.Errorf("%q: kind %v, parsed body %q; want a concept whose body is the original file", raw, c.Kind, c.Body)
		}
	}
}

// §4: sources entries land in the new block of a bare file too.
func TestAdopt_S4_BareFileSources(t *testing.T) {
	src := []SourceEntry{{{Key: "resource", Value: "https://kcdtexas.org/"}, {Key: "id", Value: "1"}}}
	out, _, err := Adopt([]byte("# KCD\n"), []FieldSet{{Key: "type", Values: []string{"venue"}}}, src)
	if err != nil {
		t.Fatal(err)
	}
	want := "---\ntype: venue\nsources:\n  - resource: \"https://kcdtexas.org/\"\n    id: \"1\"\n---\n\n# KCD\n"
	if string(out) != want {
		t.Errorf("got %q\nwant %q", out, want)
	}
}

// §4: an already top-fenced file is not restructured; the edit is exactly what
// ApplyFieldSets (node edit --set) writes.
func TestAdopt_S4_FencedIsStructureNoOp(t *testing.T) {
	raw := []byte("---\ntype: post\ntitle: x   # keep\n---\n\n<!-- a comment in the body -->\nBody.\n")
	sets := []FieldSet{{Key: "status", Values: []string{"draft"}}}
	out, shape, err := Adopt(raw, sets, nil)
	if err != nil {
		t.Fatal(err)
	}
	if shape != AdoptShapeFenced {
		t.Errorf("shape = %q, want %q", shape, AdoptShapeFenced)
	}
	want, err := ApplyFieldSets(raw, sets)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, want) {
		t.Errorf("fenced adopt differs from ApplyFieldSets\n got: %q\nwant: %q", out, want)
	}
	if same, _, _ := Adopt(raw, nil, nil); !bytes.Equal(same, raw) {
		t.Errorf("fenced adopt with no edits changed the file: %q", same)
	}
}

// §4 negative control: YAML after the comment that does not parse is refused,
// and nothing is returned to write.
func TestAdopt_S4_CommentFirstMalformedYAMLRefused(t *testing.T) {
	raw := []byte(adoptComment + "\n---\ntitle: [unclosed\ntype: post\n---\nBody.\n")
	out, _, err := Adopt(raw, nil, nil)
	if err == nil || out != nil {
		t.Fatalf("want a refusal and no bytes, got err=%v out=%q", err, out)
	}
	if !strings.Contains(err.Error(), "does not parse") {
		t.Errorf("error does not say the YAML does not parse: %v", err)
	}
}

// §4 negative control: a YAML block that is not a mapping is refused.
func TestAdopt_S4_CommentFirstNonMappingRefused(t *testing.T) {
	raw := []byte(adoptComment + "\n---\n- a\n- b\n---\nBody.\n")
	if _, _, err := Adopt(raw, nil, nil); err == nil || !strings.Contains(err.Error(), "not a YAML mapping") {
		t.Fatalf("want a not-a-mapping refusal, got %v", err)
	}
}

// §4 negative control: a comment, then text, then a YAML mapping between ---
// fences is ambiguous (the block is not where §4 puts frontmatter, and
// something else sits above it), so it is refused rather than guessed at.
func TestAdopt_S4_TextBetweenCommentAndYAMLRefused(t *testing.T) {
	raw := []byte(adoptComment + "\nA stray line.\n---\n" + adoptYAML + "---\nBody.\n")
	out, _, err := Adopt(raw, []FieldSet{{Key: "type", Values: []string{"post"}}}, nil)
	if err == nil || out != nil {
		t.Fatalf("want a refusal and no bytes, got err=%v out=%q", err, out)
	}
	if !strings.Contains(err.Error(), "between the comment and the ---") {
		t.Errorf("error does not name the text between: %v", err)
	}
}

// §4 negative control: a comment-first file whose block never closes is
// refused.
func TestAdopt_S4_CommentFirstUnclosedFenceRefused(t *testing.T) {
	raw := []byte(adoptComment + "\n---\ntype: post\nBody with no closing fence.\n")
	if _, _, err := Adopt(raw, nil, nil); err == nil || !strings.Contains(err.Error(), "no closing ---") {
		t.Fatalf("want an unclosed-fence refusal, got %v", err)
	}
}

// §4 negative controls: with only blank lines between a leading comment and
// the first --- line, that line opens a frontmatter block or is a horizontal
// rule, and adopt can't tell which unless it opens a closed, non-empty YAML
// mapping. A horizontal rule, an unclosed ---, and an empty --- --- block are
// each refused with an error that says so, and no bytes come back to write.
func TestAdopt_S4_CommentThenAmbiguousFenceRefused(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"horizontal rule", adoptComment + "\n\n---\n\nSome prose after a rule.\n\n---\n\nMore.\n", "not a YAML mapping"},
		{"unclosed fence", adoptComment + "\n---\n\n# Heading\n\nProse.\n", "no closing --- line"},
		{"empty block", adoptComment + "\n---\n---\n\nEmpty yaml.\n", "is empty"},
		{"blank-only block", adoptComment + "\n\n---\n\n---\nBody.\n", "is empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.raw)
			orig := bytes.Clone(raw)
			out, shape, err := Adopt(raw, []FieldSet{{Key: "type", Values: []string{"post"}}}, nil)
			if err == nil || out != nil || shape != "" {
				t.Fatalf("want a refusal and no bytes, got err=%v shape=%q out=%q", err, shape, out)
			}
			if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "horizontal rule") {
				t.Errorf("error does not explain the refusal (want %q and \"horizontal rule\"): %v", tc.want, err)
			}
			if !bytes.Equal(raw, orig) {
				t.Errorf("input bytes changed: %q", raw)
			}
		})
	}
}

// §4 positive control for the refusals above: a comment, blank lines, then a
// closed YAML mapping is still adopted as comment-first.
func TestAdopt_S4_CommentThenBlankLinesThenMappingAdopted(t *testing.T) {
	raw := []byte(adoptComment + "\n\n\n---\n" + adoptYAML + "---\n" + adoptRest)
	out, shape, err := Adopt(raw, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if shape != AdoptShapeCommentFirst {
		t.Fatalf("shape = %q, want %q", shape, AdoptShapeCommentFirst)
	}
	want := "---\n" + adoptYAML + "---\n\n" + adoptComment + "\n\n\n" + adoptRest
	if string(out) != want {
		t.Errorf("got %q\nwant %q", out, want)
	}
	if c := ClassifyMarkdown(out); c.Kind != KindConcept {
		t.Errorf("kind = %v, want a concept", c.Kind)
	}
}

// §4: a CRLF file stays CRLF on both shapes.
func TestAdopt_S4_CRLFKept(t *testing.T) {
	cf := strings.ReplaceAll(string(commentFirst()), "\n", "\r\n")
	out, _, err := Adopt([]byte(cf), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(out), "\n") != strings.Count(string(out), "\r\n") {
		t.Errorf("comment-first CRLF file gained a bare LF: %q", out)
	}
	bare := "# KCD\r\n\r\nText.\r\n"
	out, _, err = Adopt([]byte(bare), []FieldSet{{Key: "type", Values: []string{"venue"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\r\ntype: venue\r\n---\r\n\r\n" + bare; string(out) != want {
		t.Errorf("bare CRLF: got %q, want %q", out, want)
	}
}

// §4 conformance negative control: Adopt is an explicit rewrite; the reader is
// unchanged. A comment-first file is still not a concept, because §4 says the
// file MUST start with a line that is exactly `---`.
func TestAdopt_S4_ReaderStillRejectsCommentFirst(t *testing.T) {
	c := ClassifyMarkdown(commentFirst())
	if c.Kind != KindNonConcept || c.Reason != "no frontmatter" {
		t.Fatalf("comment-first file classified %v (%q), want a non-concept with no frontmatter", c.Kind, c.Reason)
	}
}

// §4: a byte order mark would land in the middle of the file once a block is
// written above it, so adopt refuses it (bundle import refuses it too).
func TestAdopt_S4_ByteOrderMarkRefused(t *testing.T) {
	for _, raw := range []string{"\uFEFF# BOM note\n", "\uFEFF" + string(commentFirst())} {
		if out, _, err := Adopt([]byte(raw), []FieldSet{{Key: "type", Values: []string{"x"}}}, nil); err == nil || out != nil {
			t.Errorf("BOM file adopted: %q", out)
		} else if !strings.Contains(err.Error(), "byte order mark") {
			t.Errorf("error does not name the byte order mark: %v", err)
		}
	}
}

// --set refusals from ApplyFieldSets hold on a bare file too.
func TestAdopt_BareFileRefusedSet(t *testing.T) {
	if _, _, err := Adopt([]byte("# x\n"), []FieldSet{{Key: "created", Values: []string{"2026-01-01"}}}, nil); err == nil {
		t.Fatal("--set created on a bare file was accepted")
	}
}
