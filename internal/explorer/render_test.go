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

package explorer

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

func writeBundle(t *testing.T, files map[string]string) *okf.Bundle {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const concept = "---\ntype: Concept\ntitle: %s\n---\n\n"

func node(title, body string) string {
	return strings.Replace(concept, "%s", title, 1) + body
}

func renderFixture(t *testing.T) *okf.Bundle {
	return writeBundle(t, map[string]string{
		"index.md":      "# KB\n\n- [A](wine/a.md)\n",
		"wine/b.md":     node("B", "# B\n"),
		"grapes/n.md":   node("N", "# N\n"),
		"wine/pic.png":  "png",
		"wine/plain.md": "no frontmatter\n",
		"wine/hostile.md": node("H", "Before.\n\n<script>alert(1)</script>\n\nInline <img src=x onerror=alert(2)> tag and <b>bold</b>.\n\n"+
			"```html\n<script>alert(3)</script>\n```\n\nAnd `<script>alert(4)</script>` inline.\n"),
		"wine/a.md": node("A", "Links: [b](b.md), [b again](./b.md \"T\"), [n](../grapes/n.md#x), "+
			"[root](/wine/b.md), [missing](nope.md), [asset](pic.png), [plain](plain.md), "+
			"[out](../../etc/passwd), [web](https://example.com/a?q=1&r=2), [js](javascript:alert(1)), "+
			"[anchor](#sec), [ref][r] and ![alt text](pic.png) ![web img](https://example.com/i.png)\n\n"+
			"[r]: b.md\n\n```go\nx := 1 // [not a link](b.md)\n```\n"),
	})
}

// Every in-bundle link the renderer rewrites is a concept the graph has an
// edge to, in document order, and no other link is.
func TestRenderBody_LinksAgreeWithResolver(t *testing.T) {
	b := renderFixture(t)
	out, targets := RenderBody(b, "wine/a.md", b.Nodes["wine/a.md"].Body)
	want := []string{"wine/b.md", "wine/b.md", "grapes/n.md", "wine/b.md", "wine/b.md"}
	if !reflect.DeepEqual(targets, want) {
		t.Fatalf("targets = %v, want %v", targets, want)
	}
	for _, s := range []string{
		`<a href="#node=wine%2Fb.md" data-node="wine/b.md">b</a>`,
		`<a href="#node=wine%2Fb.md" data-node="wine/b.md" title="T">b again</a>`,
		`<a href="#node=grapes%2Fn.md" data-node="grapes/n.md">n</a>`,
		`<a href="https://example.com/a?q=1&amp;r=2" rel="noopener noreferrer">web</a>`,
		`<a href="#sec">anchor</a>`,
		`<span class="okf-unresolved" title="nope.md">missing</span>`,
		`<span class="okf-unresolved" title="pic.png">asset</span>`,
		`<span class="okf-unresolved" title="plain.md">plain</span>`,
		`<span class="okf-unresolved" title="../../etc/passwd">out</span>`,
		`<span class="okf-image">alt text</span>`,
		`<img src="https://example.com/i.png" alt="web img" loading="lazy">`,
		`[not a link](b.md)`,
	} {
		if !strings.Contains(out, s) {
			t.Errorf("rendered body lacks %s\n%s", s, out)
		}
	}
	if strings.Contains(strings.ToLower(out), "javascript:") && strings.Contains(out, `href="javascript`) {
		t.Errorf("a javascript: link kept its href:\n%s", out)
	}
}

// Positive control: raw HTML in the body is dropped, never passed through.
// Negative control: the same markup inside code renders as escaped text.
func TestRenderBody_EscapesRawHTML(t *testing.T) {
	b := renderFixture(t)
	out, _ := RenderBody(b, "wine/hostile.md", b.Nodes["wine/hostile.md"].Body)
	low := strings.ToLower(out)
	for _, bad := range []string{"<script", "onerror", "<img", "<b>"} {
		if strings.Contains(low, bad) {
			t.Errorf("raw HTML %q passed through:\n%s", bad, out)
		}
	}
	for _, s := range []string{"&lt;script&gt;alert(3)&lt;/script&gt;", "<code>&lt;script&gt;alert(4)&lt;/script&gt;</code>", "Before."} {
		if !strings.Contains(out, s) {
			t.Errorf("code text %q missing:\n%s", s, out)
		}
	}
}

// GFM extension nodes (a table, strikethrough, a task list) render; the
// renderer must carry the extension renderers the parser's nodes need.
func TestRenderBody_GFMExtensions(t *testing.T) {
	b := writeBundle(t, map[string]string{
		"index.md": "# KB\n",
		"b.md":     node("B", "# B\n"),
		"a.md":     node("A", "| h | i |\n|---|---|\n| [b](b.md) | ~~old~~ |\n\n- [x] done\n- [ ] todo\n"),
	})
	out, targets := RenderBody(b, "a.md", b.Nodes["a.md"].Body)
	for _, s := range []string{"<table>", "<del>old</del>", `type="checkbox"`, `data-node="b.md"`} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %s:\n%s", s, out)
		}
	}
	if !reflect.DeepEqual(targets, []string{"b.md"}) {
		t.Errorf("targets %v", targets)
	}
}

// Autolinks (`<https://…>`, `<x@y>`) and GFM bare URLs go through the same
// link path as inline links: an absolute URL opens with no referrer, a
// script URL is not linked, and none of them is a concept edge.
func TestRenderBody_AutoLinksUseResolver(t *testing.T) {
	b := writeBundle(t, map[string]string{
		"index.md": "# KB\n",
		"wine/auto.md": node("Auto", "Angle <https://angle.example/x?a=1&b=2>, bare https://bare.example/y and www.www.example/z, "+
			"mail <who@mail.example>, bare mail me@bare.example, script <javascript:alert(1)>.\n"),
	})
	out, targets := RenderBody(b, "wine/auto.md", b.Nodes["wine/auto.md"].Body)
	if len(targets) != 0 {
		t.Errorf("autolinks produced concept targets %v", targets)
	}
	for _, want := range []string{
		`<a href="https://angle.example/x?a=1&amp;b=2" rel="noopener noreferrer">https://angle.example/x?a=1&amp;b=2</a>`,
		`<a href="https://bare.example/y" rel="noopener noreferrer">https://bare.example/y</a>`,
		`<a href="http://www.www.example/z" rel="noopener noreferrer">www.www.example/z</a>`,
		`<a href="mailto:who@mail.example" rel="noopener noreferrer">who@mail.example</a>`,
		`<a href="mailto:me@bare.example" rel="noopener noreferrer">me@bare.example</a>`,
		`<span class="okf-unresolved" title="javascript:alert(1)">javascript:alert(1)</span>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in:\n%s", want, out)
		}
	}
	if strings.Contains(strings.ToLower(out), `href="javascript`) || strings.Contains(out, `href=""`) {
		t.Errorf("script autolink linked:\n%s", out)
	}
}

// Footnotes render (positive control): a reference, a multi-reference like
// `[^3][^3-2]`, and their definitions become a footnote section whose
// links are in-page anchors (no href leaves the explorer), and a link inside
// a definition still goes through the §6 resolver and the no-referrer rule.
func TestRenderBody_Footnotes(t *testing.T) {
	b := writeBundle(t, map[string]string{
		"index.md": "# KB\n",
		"b.md":     node("B", "# B\n"),
		"a.md": node("A", "Claim one.[^1] Claim two.[^3][^3-2]\n\n"+
			"[^1]: See [b](b.md).\n"+
			"[^3]: Source <https://src.example/x>.\n"+
			"[^3-2]: Second <script>alert(1)</script> source.\n"),
	})
	out, targets := RenderBody(b, "a.md", b.Nodes["a.md"].Body)
	if strings.Contains(out, "[^") {
		t.Errorf("raw footnote markers left:\n%s", out)
	}
	for _, s := range []string{
		`class="footnotes"`, `role="doc-noteref"`, `role="doc-backlink"`,
		`href="#okf-fn:1"`, `href="#okf-fn:2"`, `href="#okf-fn:3"`, `id="okf-fn:3"`,
		`data-node="b.md"`,
		`<a href="https://src.example/x" rel="noopener noreferrer">`,
	} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %s:\n%s", s, out)
		}
	}
	if strings.Contains(out, "<script") {
		t.Errorf("raw HTML in a footnote passed through:\n%s", out)
	}
	for _, href := range hrefs(out) {
		if !strings.HasPrefix(href, "#") && !strings.HasPrefix(href, "https://") {
			t.Errorf("footnote href leaves the explorer: %q", href)
		}
	}
	if !reflect.DeepEqual(targets, []string{"b.md"}) {
		t.Errorf("targets %v", targets)
	}
}

// Negative control: `[^x]` inside a code span or a fenced block is code, not
// a footnote reference, so it stays literal and no footnote section appears.
func TestRenderBody_FootnoteMarkersInCodeStayLiteral(t *testing.T) {
	b := writeBundle(t, map[string]string{
		"index.md": "# KB\n",
		"a.md":     node("A", "Write `[^x]` for a note.\n\n```\nsee [^y]\n```\n"),
	})
	out, _ := RenderBody(b, "a.md", b.Nodes["a.md"].Body)
	for _, s := range []string{"<code>[^x]</code>", "see [^y]"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing literal %s:\n%s", s, out)
		}
	}
	if strings.Contains(out, "footnote") {
		t.Errorf("code rendered as a footnote:\n%s", out)
	}
}

func hrefs(s string) []string {
	var out []string
	for _, part := range strings.Split(s, `href="`)[1:] {
		out = append(out, part[:strings.IndexByte(part, '"')])
	}
	return out
}
