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
	"strconv"
	"strings"
	"testing"
)

// OKF §4: "Each concept is a UTF-8 Markdown file." These tests pin validate to
// that rule for every file the bundle loads as a concept or reserved file: a
// file that is not valid UTF-8 fails, and the finding names the file and the
// byte offset of the first invalid sequence. Valid non-ASCII (paths, keys,
// values, body) must stay silent — the negative control.

// utf8Findings returns the findings that report invalid UTF-8.
func utf8Findings(fs []Finding) []Finding {
	var out []Finding
	for _, f := range fs {
		if strings.Contains(f.Message, "not valid UTF-8") {
			out = append(out, f)
		}
	}
	return out
}

func TestValidate_Section4_InvalidUTF8InBodyFails(t *testing.T) {
	dir := t.TempDir()
	content := "---\ntype: Reference\ntitle: Tannin\n---\n\n# Tannin\n\nbad \xff\xfe bytes\n"
	writeReserved(t, dir, "wine/tannin.md", content)

	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := utf8Findings(Validate(b))
	if len(got) != 1 {
		t.Fatalf("want 1 UTF-8 finding, got %v", Validate(b))
	}
	if got[0].Path != "wine/tannin.md" {
		t.Errorf("path = %q, want wine/tannin.md", got[0].Path)
	}
	off := strings.Index(content, "\xff")
	if want := "byte offset " + itoa(off); !strings.Contains(got[0].Message, want) {
		t.Errorf("message %q does not name %q", got[0].Message, want)
	}
}

func TestValidate_Section4_InvalidUTF8InFrontmatterFails(t *testing.T) {
	dir := t.TempDir()
	content := "---\ntype: Reference\ntitle: Tan\xffnin\n---\n\n# Tannin\n"
	writeReserved(t, dir, "wine/tannin.md", content)

	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := utf8Findings(Validate(b))
	if len(got) != 1 || got[0].Path != "wine/tannin.md" {
		t.Fatalf("want 1 UTF-8 finding on wine/tannin.md, got %v", Validate(b))
	}
	if want := "byte offset " + itoa(strings.Index(content, "\xff")); !strings.Contains(got[0].Message, want) {
		t.Errorf("message %q does not name %q", got[0].Message, want)
	}
}

func TestValidate_Section4_InvalidUTF8InReservedFilesFails(t *testing.T) {
	for _, rel := range []string{"über/index.md", "index.md", "log.md", "wine/log.md"} {
		t.Run(rel, func(t *testing.T) {
			dir := t.TempDir()
			writeNode(t, dir, "über/tannin.md", "Reference", "Tannin")
			// An orphaned continuation byte: the #295 shape.
			content := "# \xbcber\n\n- [Tannin](tannin.md)\n"
			if strings.HasSuffix(rel, "log.md") {
				content = "# Log\n\n## 2026-12-01\n\n- \xbc\n"
			}
			writeReserved(t, dir, rel, content)

			b, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			got := utf8Findings(Validate(b))
			if len(got) != 1 || got[0].Path != rel {
				t.Fatalf("want 1 UTF-8 finding on %s, got %v", rel, Validate(b))
			}
			if want := "byte offset " + itoa(strings.Index(content, "\xbc")); !strings.Contains(got[0].Message, want) {
				t.Errorf("message %q does not name %q", got[0].Message, want)
			}
		})
	}
}

// Negative control: valid non-ASCII in directory names, file names,
// frontmatter and body passes clean.
func TestValidate_Section4_ValidNonASCIIPasses(t *testing.T) {
	dir := t.TempDir()
	writeReserved(t, dir, "café/ñandú.md", "---\ntype: Référence\ntitle: Ñandú\ntags:\n  - café\n---\n\n# Ñandú\n\nÜber 🍷 café.\n")
	writeReserved(t, dir, "Über/straße.md", "---\ntype: Concept\ntitle: Straße\n---\n\n# Straße\n")
	writeReserved(t, dir, "🍷notes/tasting.md", "---\ntype: Note\ntitle: 🍷 Tasting\n---\n\n# 🍷 Tasting\n")
	writeReserved(t, dir, "Über/index.md", "# Über\n\n- [Straße](straße.md)\n")
	writeReserved(t, dir, "🍷notes/index.md", "# 🍷notes\n\n- [🍷 Tasting](tasting.md)\n")
	writeReserved(t, dir, "log.md", "# Log\n\n## 2026-12-01\n\n- Added ñandú\n")

	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f := Validate(b); len(f) != 0 {
		t.Errorf("valid non-ASCII must pass conformance; got %v", f)
	}
}

// Negative control: a .md with no frontmatter is not a concept (§3.2 rule 2)
// and does not affect conformance (§11.1), so its encoding is not checked.
func TestValidate_Section4_NonConceptInvalidUTF8DoesNotFail(t *testing.T) {
	dir := t.TempDir()
	writeNode(t, dir, "wine/tannin.md", "Reference", "Tannin")
	writeReserved(t, dir, "wine/README.md", "# Notes \xff\n")

	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f := Validate(b); len(f) != 0 {
		t.Errorf("a non-concept must not fail conformance; got %v", f)
	}
}

func TestFirstInvalidUTF8(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", -1},
		{"ascii", -1},
		{"café 🍷 ñandú", -1},
		{"\xff", 0},
		{"ab\xff\xfe", 2},
		{"é\xbc", 2},         // orphaned continuation byte after a valid rune
		{"x\xe2\x82", 1},     // truncated 3-byte sequence at EOF
		{"\xed\xa0\x80", 0},  // UTF-16 surrogate encoded in UTF-8 is invalid
		{"ok\xc0\xafok", 2},  // overlong encoding
		{"🍷\xf0\x9f\x8d", 4}, // truncated 4-byte sequence
	}
	for _, c := range cases {
		if got := firstInvalidUTF8([]byte(c.in)); got != c.want {
			t.Errorf("firstInvalidUTF8(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
