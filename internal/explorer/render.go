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
	"bytes"
	"net/url"
	"strings"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// NodeHref is the href a rendered body gives a link to a concept: a fragment
// the page routes on, so the link works the same from serve and from a page
// opened from disk.
func NodeHref(path string) string { return "#node=" + url.PathEscape(path) }

// RenderBody renders a concept's Markdown body to HTML that is safe to put in
// a page, and returns the concepts its links lead to, in document order.
//
//   - Raw HTML in the body is never passed through: goldmark's safe mode
//     drops HTML blocks and inline tags, and text in code renders escaped.
//   - A link (inline, reference, or autolink, including a GFM bare URL) is
//     resolved with Bundle.ResolveLink, the §6 resolver the graph's
//     link edges come from (strict v0.3 §6.1 for body links under every
//     declared version, per §12.1), from the file fromFile. A link to a
//     concept gets NodeHref and a data-node attribute naming the concept; an
//     absolute URL keeps its address (unless it is a script or data URL) and
//     opens with no referrer; an in-page #fragment stays. Any other target, a
//     missing note, an asset, or a path outside the bundle (§6, §11.2), is
//     rendered as text in a span with class okf-unresolved, so the page never
//     links to a file serve does not read.
//   - An image keeps its source only when it is an http or https URL;
//     otherwise its alt text is shown, since serve does not serve bundle
//     files.
func RenderBody(b *okf.Bundle, fromFile, body string) (string, []string) {
	src := []byte(body)
	nr := &linkRenderer{b: b, from: fromFile}
	// The GFM extension registers renderers for its nodes (tables,
	// strikethrough, task lists); the link override is added at a higher
	// priority on the same renderer.
	// Footnotes ([^1], [^3][^3-2]) render as a footnote section. Their ids
	// carry an okf- prefix so they cannot collide with the page's own ids,
	// and every footnote link is an in-page #fragment the page scrolls to
	// inside the reading pane; definition text goes through the same link
	// override and safe mode as the rest of the body.
	md := goldmark.New(goldmark.WithExtensions(extension.GFM,
		extension.NewFootnote(extension.WithFootnoteIDPrefix("okf-"))),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(nr, 100))))
	doc := md.Parser().Parse(text.NewReader(src))
	var buf bytes.Buffer
	// Rendering to a bytes.Buffer cannot fail.
	_ = md.Renderer().Render(&buf, src, doc)
	return buf.String(), nr.targets
}

// linkRenderer overrides goldmark's link and image rendering with the §6
// resolution and href rewriting RenderBody documents. closers holds the
// closing tag of each open link, since links nest in the AST walk.
type linkRenderer struct {
	b       *okf.Bundle
	from    string
	targets []string
	closers []string
}

func (r *linkRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindLink, r.renderLink)
	reg.Register(ast.KindImage, r.renderImage)
	reg.Register(ast.KindAutoLink, r.renderAutoLink)
}

// renderAutoLink sends an autolink (`<https://…>`, `<who@host>`, or a GFM bare
// URL or address) through linkTags, so it is resolved and rewritten exactly
// like an inline link with the same destination.
func (r *linkRenderer) renderAutoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink)
	dest := string(n.URL(source))
	if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
		dest = "mailto:" + dest
	}
	open, closeTag := r.linkTags(dest, nil)
	_, _ = w.WriteString(open + esc(string(n.Label(source))) + closeTag)
	return ast.WalkSkipChildren, nil
}

func (r *linkRenderer) renderLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		last := len(r.closers) - 1
		_, _ = w.WriteString(r.closers[last])
		r.closers = r.closers[:last]
		return ast.WalkContinue, nil
	}
	n := node.(*ast.Link)
	open, closeTag := r.linkTags(string(n.Destination), n.Title)
	r.closers = append(r.closers, closeTag)
	_, _ = w.WriteString(open)
	return ast.WalkContinue, nil
}

// linkTags returns the opening and closing tags for a link to dest, and
// records dest's concept when it resolves to one.
func (r *linkRenderer) linkTags(dest string, title []byte) (string, string) {
	ref := r.b.ResolveLink(r.from, dest)
	titleAttr := ""
	if len(title) > 0 {
		titleAttr = ` title="` + esc(string(title)) + `"`
	}
	href := func() string { return esc(string(util.URLEscape([]byte(strings.TrimSpace(dest)), true))) }
	switch {
	case ref.Kind == okf.RefBundle && ref.IsConcept:
		r.targets = append(r.targets, ref.Path)
		return `<a href="` + esc(NodeHref(ref.Path)) + `" data-node="` + esc(ref.Path) + `"` + titleAttr + `>`, "</a>"
	case ref.Kind == okf.RefURL && !html.IsDangerousURL([]byte(strings.TrimSpace(dest))):
		return `<a href="` + href() + `" rel="noopener noreferrer"` + titleAttr + `>`, "</a>"
	case ref.Kind == okf.RefAnchor:
		return `<a href="` + href() + `"` + titleAttr + `>`, "</a>"
	default:
		return `<span class="okf-unresolved" title="` + esc(dest) + `">`, "</span>"
	}
}

func (r *linkRenderer) renderImage(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.Image)
	alt := esc(string(nodeText(n, source)))
	dest := strings.TrimSpace(string(n.Destination))
	lower := strings.ToLower(dest)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		_, _ = w.WriteString(`<img src="` + esc(string(util.URLEscape([]byte(dest), true))) + `" alt="` + alt + `" loading="lazy">`)
	} else {
		_, _ = w.WriteString(`<span class="okf-image">` + alt + `</span>`)
	}
	return ast.WalkSkipChildren, nil
}

// nodeText is the plain text under n (an image's alt text).
func nodeText(n ast.Node, source []byte) []byte {
	var buf bytes.Buffer
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := c.(type) {
		case *ast.Text:
			buf.Write(t.Segment.Value(source))
		case *ast.String:
			buf.Write(t.Value)
		}
		return ast.WalkContinue, nil
	})
	return buf.Bytes()
}

func esc(s string) string { return string(util.EscapeHTML([]byte(s))) }
