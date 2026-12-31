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
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// sidecarXrefIgnoreKey is the .okf key listing node titles missing-xref
// never reports and lint --fix missing-xref never links: a comma-separated
// list, matched case-insensitively, e.g. "xref_ignore: grain, baseline". It
// is the guard for a title that is also a common word.
const sidecarXrefIgnoreKey = "xref_ignore"

// XrefIgnoreFromSidecar returns the titles the bundle's .okf sidecar lists
// under xref_ignore, trimmed, in order, empties dropped. A YAML flow list
// ("[grain, baseline]") is read the same as the bare comma form. A missing
// sidecar or key yields nil.
func XrefIgnoreFromSidecar(root string) []string {
	raw := strings.TrimSpace(readOkfSidecar(root)[sidecarXrefIgnoreKey])
	raw = strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	var out []string
	for _, part := range strings.Split(raw, ",") {
		s := strings.Trim(strings.TrimSpace(part), `"'`)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// xrefPair is one missing-xref finding: source's prose body names target's
// title (lowercased in key) without linking to target.
type xrefPair struct {
	source, target, key string
}

// missingXrefPairs is the detector behind missing-xref, shared by the lint
// check and the fix so the two can never disagree about which pairs exist.
// A title shared by more than one node is ambiguous and never matched; a
// title in ignore (lowercased keys) is never matched either.
//
// The label of a link that resolves to a concept node of the bundle is not
// read: it names the node the link already goes to, so a title quoted inside
// it ("[Foo, Bar, and Baz](other.md)" quoting "Bar") is part of that node's
// name, not a concept this node discusses. The label of an external or broken
// link is still prose a reader sees.
//
// The check reports every pair; the fix links the pairs that have a linkable
// mention and lists the rest as skipped (a title seen only as the text of an
// external link, for example: the pair is a real missing-xref, but no edit can
// nest a link there).
func missingXrefPairs(b *Bundle, prose map[string]string, ignore map[string]bool) []xrefPair {
	titleToPath := map[string]string{}
	ambiguous := map[string]bool{}
	for path, n := range b.Nodes {
		t := strings.ToLower(strings.TrimSpace(nodeTitle(n)))
		if t == "" {
			continue
		}
		if _, seen := titleToPath[t]; seen {
			ambiguous[t] = true
			continue
		}
		titleToPath[t] = path
	}
	// An ambiguous or ignored title can never produce a finding, so it stays
	// out of the index. The index reports, per body, exactly the titles
	// containsWord would match, in sorted order.
	var titles []string
	for t := range titleToPath {
		if !ambiguous[t] && !ignore[t] {
			titles = append(titles, t)
		}
	}
	idx := newTitleIndex(titles)

	paths := sortedNodePaths(b)
	perNode := make([][]xrefPair, len(paths))
	ForEachIndex(len(paths), func(i int) {
		path := paths[i]
		mentioned := idx.matches(strings.ToLower(prose[path]))
		if len(mentioned) == 0 {
			return
		}
		// Only a node that mentions some title pays for the label pass;
		// blanking labels can remove mentions, never add one.
		if body, ok := blankInBundleLabels(b, path, b.Nodes[path].Body); ok {
			mentioned = idx.matches(strings.ToLower(proseBody(&Node{Body: body})))
		}
		linked := linkedTargets(b, path, b.Nodes[path])
		for _, title := range mentioned {
			target := titleToPath[title]
			if target == path || linked[target] {
				continue // its own title, or already linked
			}
			perNode[i] = append(perNode[i], xrefPair{source: path, target: target, key: title})
		}
	})
	var out []xrefPair
	for _, ps := range perNode {
		out = append(out, ps...)
	}
	return out
}

// ignoreSet lowercases and trims titles into a lookup set.
func ignoreSet(titles []string) map[string]bool {
	if len(titles) == 0 {
		return nil
	}
	out := make(map[string]bool, len(titles))
	for _, t := range titles {
		if k := strings.ToLower(strings.TrimSpace(t)); k != "" {
			out[k] = true
		}
	}
	return out
}

// XrefFixOptions configures PlanXrefFix.
type XrefFixOptions struct {
	// Ignore lists titles never linked (the .okf xref_ignore key).
	Ignore []string
	// Sources, when non-nil, limits the fix to these source node paths (the
	// lint --since scope).
	Sources map[string]bool
}

// XrefLink is one planned link: the first linkable mention of Target's title
// in Source, wrapped in a Markdown link to Target.
type XrefLink struct {
	Source string `json:"source"`
	Target string `json:"target"`
	// Text is the mention as written in the body, case included; it becomes
	// the link text.
	Text string `json:"text"`
	// URL is the link destination written into the body.
	URL string `json:"url"`
	// Line is the 1-based line of the mention in Source's file.
	Line int `json:"line"`
	// Before and After are the mention's line, cut to a window around the
	// mention, without and with the link.
	Before string `json:"before"`
	After  string `json:"after"`
}

// XrefSkip is a missing-xref pair the fix cannot link: every mention of the
// title sits where a link can't go.
type XrefSkip struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Title  string `json:"title"`
}

// XrefFixPlan is the full set of edits a missing-xref fix would make.
type XrefFixPlan struct {
	// Links is every planned link, sorted by source then line.
	Links []XrefLink
	// Skipped is every pair with no linkable mention, sorted by source then
	// target.
	Skipped []XrefSkip
	// Content is the new file content for each changed source, before the
	// modified stamp.
	Content map[string][]byte
}

// Sources returns the changed source paths, sorted.
func (p *XrefFixPlan) Sources() []string {
	out := make([]string, 0, len(p.Content))
	for s := range p.Content {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// PlanXrefFix plans the fix for every missing-xref finding: in each source,
// the first linkable mention of the target's title becomes a Markdown link to
// the target, with the mention kept as written for the link text. It reads
// node files from disk and writes nothing.
//
// A mention is linkable when it is in the prose body (proseBody, the seam
// missing-xref reads, so never in a code span, a link destination, a URL in
// angle brackets, a reference or footnote definition, or frontmatter) and is
// also running prose to a reader (xrefBlockedMask: plain text under prose
// containers only, so never in any code block, an HTML block, raw HTML or an
// inline code element, link or image text, or a bare URL), where a link
// would nest or break the construct, and outside every legacy body
// `# Citations` section, where it would rewrite a citation entry. When two
// titles' mentions overlap, the longer title is linked.
//
// The destination takes the form the bundle's own body links use most
// (§6 rule 2 `/`-rooted or §6 rule 3 file-relative), `/`-rooted on a tie or
// when the bundle has no links; each URL is checked to resolve to its target
// (§6.1) before it is planned.
func PlanXrefFix(b *Bundle, opts XrefFixOptions) (*XrefFixPlan, error) {
	ignore := ignoreSet(opts.Ignore)
	pairs := missingXrefPairs(b, proseBodies(b), ignore)
	bySource := map[string][]xrefPair{}
	for _, p := range pairs {
		if opts.Sources != nil && !opts.Sources[p.source] {
			continue
		}
		bySource[p.source] = append(bySource[p.source], p)
	}
	form := bundleLinkForm(b)
	plan := &XrefFixPlan{Content: map[string][]byte{}}
	sources := make([]string, 0, len(bySource))
	for s := range bySource {
		sources = append(sources, s)
	}
	sort.Strings(sources)
	for _, src := range sources {
		n := b.Nodes[src]
		raw, err := os.ReadFile(filepath.Join(b.Root, filepath.FromSlash(src))) //nolint:gosec // G304: reading the user's own bundle node
		if err != nil {
			return nil, err
		}
		links, skips, content := planSourceXrefs(b, n, raw, bySource[src], form)
		plan.Links = append(plan.Links, links...)
		plan.Skipped = append(plan.Skipped, skips...)
		if content != nil {
			plan.Content[src] = content
		}
	}
	return plan, nil
}

// planSourceXrefs plans the links for one source node. It returns nil
// content when nothing is linked.
func planSourceXrefs(b *Bundle, n *Node, raw []byte, pairs []xrefPair, form RefForm) ([]XrefLink, []XrefSkip, []byte) {
	skipAll := func() []XrefSkip {
		var out []XrefSkip
		for _, p := range pairs {
			out = append(out, XrefSkip{Source: p.source, Target: p.target, Title: nodeTitle(b.Nodes[p.target])})
		}
		sortSkips(out)
		return out
	}
	body := n.Body
	// The edit is spliced into the file's own bytes. A body the loader
	// re-encoded (so it is no longer the file's tail) is left alone.
	if !strings.HasSuffix(string(raw), body) {
		return nil, skipAll(), nil
	}
	bodyOff := len(raw) - len(body)
	blocked := xrefBlockedMask(body)

	// Longest title first, so an overlap goes to the more specific title.
	sort.SliceStable(pairs, func(i, j int) bool {
		if len(pairs[i].key) != len(pairs[j].key) {
			return len(pairs[i].key) > len(pairs[j].key)
		}
		return pairs[i].key < pairs[j].key
	})
	type pick struct {
		p    xrefPair
		s, e int
		url  string
	}
	var picks []pick
	var skips []XrefSkip
	taken := func(s, e int) bool {
		for _, k := range picks {
			if s < k.e && k.s < e {
				return true
			}
		}
		return false
	}
	for _, p := range pairs {
		url := xrefURL(n.Path, p.target, form)
		if r := b.ResolveLink(n.Path, url); r.Kind != RefBundle || r.Path != p.target {
			skips = append(skips, XrefSkip{Source: p.source, Target: p.target, Title: nodeTitle(b.Nodes[p.target])})
			continue
		}
		s, e, ok := firstLinkableMention(body, p.key, blocked, taken)
		if !ok {
			skips = append(skips, XrefSkip{Source: p.source, Target: p.target, Title: nodeTitle(b.Nodes[p.target])})
			continue
		}
		picks = append(picks, pick{p: p, s: s, e: e, url: url})
	}
	sortSkips(skips)
	if len(picks) == 0 {
		return nil, skips, nil
	}
	sort.Slice(picks, func(i, j int) bool { return picks[i].s < picks[j].s })

	var links []XrefLink
	var nb strings.Builder
	last := 0
	for _, k := range picks {
		text := body[k.s:k.e]
		ls := strings.LastIndexByte(body[:k.s], '\n') + 1
		le := lineEnd(body, k.e)
		link := "[" + text + "](" + k.url + ")"
		before, after := lineWindow(body[ls:le], k.s-ls, k.e-ls, link)
		links = append(links, XrefLink{
			Source: n.Path,
			Target: k.p.target,
			Text:   text,
			URL:    k.url,
			Line:   strings.Count(string(raw[:bodyOff+k.s]), "\n") + 1,
			Before: before,
			After:  after,
		})
		nb.WriteString(body[last:k.s])
		nb.WriteString(link)
		last = k.e
	}
	nb.WriteString(body[last:])
	content := make([]byte, 0, bodyOff+nb.Len())
	content = append(content, raw[:bodyOff]...)
	content = append(content, nb.String()...)
	return links, skips, content
}

func sortSkips(s []XrefSkip) {
	sort.Slice(s, func(i, j int) bool {
		if s[i].Source != s[j].Source {
			return s[i].Source < s[j].Source
		}
		return s[i].Target < s[j].Target
	})
}

// xrefURL renders target as a link destination from source in form, with
// parentheses percent-encoded so the destination can't close the link early.
func xrefURL(source, target string, form RefForm) string {
	u := linkURLFor(source, target, form)
	return strings.NewReplacer("(", "%28", ")", "%29").Replace(u)
}

// bundleLinkForm returns the §6 form most of the bundle's resolved body links
// to concepts use: FormRootAbs (`/`-rooted) or FormFileRel. A tie, or a
// bundle with no such links, gets FormRootAbs, the form that reads the same
// from every file.
func bundleLinkForm(b *Bundle) RefForm {
	rootAbs, fileRel := 0, 0
	for path, n := range b.Nodes {
		for _, l := range scanNodeLinks(b, path, n.Body) {
			switch l.form {
			case FormRootAbs:
				rootAbs++
			case FormFileRel:
				fileRel++
			}
		}
	}
	if fileRel > rootAbs {
		return FormFileRel
	}
	return FormRootAbs
}

// xrefMarker stands in for a candidate mention when asking proseBody whether
// the mention is prose. It holds no byte any proseBody pattern names and no
// word byte, so swapping it in changes no span boundary.
const xrefMarker = "\x01\x02\x01"

// firstLinkableMention returns the byte span of the first whole-phrase,
// case-insensitive occurrence of key (a lowercased title) in body that is
// linkable: visible in proseBody, outside the blocked mask, not part of a
// joined identifier (joinedIdentifier), and not overlapping a span taken
// reports.
func firstLinkableMention(body, key string, blocked []bool, taken func(s, e int) bool) (int, int, bool) {
	for s := 0; s < len(body); {
		e, ok := foldMatchAt(body, s, key)
		if ok && (s == 0 || !isWordByte(body[s-1])) && (e == len(body) || !isWordByte(body[e])) &&
			!joinedIdentifier(body, s, e) &&
			!anyBlocked(blocked, s, e) && (taken == nil || !taken(s, e)) && proseVisible(body, s, e) {
			return s, e, true
		}
		_, w := utf8.DecodeRuneInString(body[s:])
		s += w
	}
	return 0, 0, false
}

// joinedIdentifier reports whether body[s:e] is one part of a longer name
// joined by "-", "_" or "." to a letter or digit on either side: "vllm" in
// vllm-torchtpu, "gke" in gke-labs, "codex" in openai-codex. Such a name is a
// different thing (often a node of its own), so the fix skips that mention
// and links the next one instead. A "/" join is not skipped: owner/repo
// names the project itself.
func joinedIdentifier(body string, s, e int) bool {
	joiner := func(c byte) bool { return c == '-' || c == '_' || c == '.' }
	if s >= 2 && joiner(body[s-1]) && isWordByte(body[s-2]) {
		return true
	}
	return e+1 < len(body) && joiner(body[e]) && isWordByte(body[e+1])
}

// proseVisible reports whether body[s:e] survives proseBody: the same seam
// missing-xref matches in, so the fix links only what the check counted.
func proseVisible(body string, s, e int) bool {
	probe := body[:s] + xrefMarker + body[e:]
	return strings.Contains(proseBody(&Node{Body: probe}), xrefMarker)
}

// foldMatchAt reports whether body holds key at byte s under simple case
// folding, and where the match ends.
func foldMatchAt(body string, s int, key string) (int, bool) {
	i := s
	for _, kr := range key {
		if i >= len(body) {
			return 0, false
		}
		br, w := utf8.DecodeRuneInString(body[i:])
		if br != kr && !foldEqual(br, kr) {
			return 0, false
		}
		i += w
	}
	return i, true
}

func foldEqual(a, b rune) bool {
	if unicode.ToLower(a) == unicode.ToLower(b) {
		return true
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}

func anyBlocked(blocked []bool, s, e int) bool {
	for i := s; i < e; i++ {
		if blocked[i] {
			return true
		}
	}
	return false
}

// xrefBareURLRe matches a bare URL in running text: a scheme, "://", and the
// run of non-space bytes after it. GFM autolinks only some of these, so every
// scheme stays blocked here: a link must never be spliced into a URL.
var xrefBareURLRe = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s<>]*`)

// xrefParser parses a body the way a GFM renderer reads it, footnotes
// included, so the fix sees the blocks and inlines a reader sees.
var xrefParser = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote)).Parser()

// xrefProseKinds are the only nodes a linkable mention's text may sit under:
// containers whose text a reader sees as running prose. Any other ancestor
// (code of every kind, an HTML block or raw HTML, a link, image, autolink, a
// footnote) makes the text non-prose. It is an allowlist on purpose: a
// construct nobody listed is non-prose by default.
var xrefProseKinds = map[ast.NodeKind]bool{
	ast.KindDocument:         true,
	ast.KindParagraph:        true,
	ast.KindTextBlock:        true,
	ast.KindHeading:          true,
	ast.KindList:             true,
	ast.KindListItem:         true,
	ast.KindBlockquote:       true,
	ast.KindEmphasis:         true,
	extast.KindStrikethrough: true,
	extast.KindTable:         true,
	extast.KindTableHeader:   true,
	extast.KindTableRow:      true,
	extast.KindTableCell:     true,
}

// xrefCodeTags are inline HTML elements whose content is code (or, for <a>, a
// link) to a reader: text between an opening tag and its close is non-prose.
// Text inside any other inline element (<span>, <em>) stays prose.
var xrefCodeTags = map[string]bool{
	"code": true, "kbd": true, "samp": true, "tt": true, "pre": true,
	"var": true, "script": true, "style": true, "a": true,
}

// xrefTagRe reads one HTML tag: an optional "/", the element name, and a
// trailing "/" when the tag closes itself.
var xrefTagRe = regexp.MustCompile(`^<(/?)([A-Za-z][A-Za-z0-9-]*)[^>]*?(/?)>$`)

// xrefBlockedMask marks the bytes of body where a link can't be inserted.
// Everything is blocked except prose text (xrefProseSegments). Inside prose,
// anything in square brackets (link text goldmark left as text, an
// unresolved reference, a footnote reference) and bare URLs stay blocked,
// where a link would nest or break the construct, and so does every
// `# Citations` section (citationSectionSpans), where a link would rewrite a
// citation entry. Bracket depth resets at a
// blank line, so one stray "[" can't block the rest of the body; a
// backslash-escaped bracket doesn't count.
func xrefBlockedMask(body string) []bool {
	blocked := make([]bool, len(body))
	for i := range blocked {
		blocked[i] = true
	}
	for _, seg := range xrefProseSegments(body) {
		for i := seg[0]; i < seg[1]; i++ {
			blocked[i] = false
		}
	}
	depth := 0
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c == '\\' && i+1 < len(body):
			if depth > 0 {
				blocked[i], blocked[i+1] = true, true
			}
			i++
			continue
		case c == '[':
			depth++
		case c == ']' && depth > 0:
			blocked[i] = true
			depth--
			continue
		case c == '\n' && strings.HasPrefix(strings.TrimLeft(body[i+1:], " \t"), "\n"):
			depth = 0
		}
		if depth > 0 {
			blocked[i] = true
		}
	}
	for _, m := range xrefBareURLRe.FindAllStringIndex(body, -1) {
		for i := m[0]; i < m[1]; i++ {
			blocked[i] = true
		}
	}
	for _, sp := range citationSectionSpans(body) {
		for i := sp[0]; i < sp[1]; i++ {
			blocked[i] = true
		}
	}
	return blocked
}

// citationSectionSpans returns the byte span of every legacy body
// `# Citations` section in body (v0.3 Appendix B, read under §12.1), each
// found by citationSectionSpan, the recognizer migrate removes the list with:
// heading to the next heading of the same or a higher level. Every entry in
// it is citation text, so the fix never links there; it links the next prose
// mention, or skips the pair (#419).
func citationSectionSpans(body string) [][2]int {
	var out [][2]int
	for off := 0; off < len(body); {
		s, e, ok := citationSectionSpan(body[off:])
		if !ok {
			break
		}
		out = append(out, [2]int{off + s, off + e})
		off += e
	}
	return out
}

// xrefProseSegments returns the byte ranges of body that hold prose: the
// segments of ast.Text nodes whose every ancestor is in xrefProseKinds and
// that sit outside any inline code element (xrefCodeTags). Code-element depth
// is tracked in document order and reset at each block, since an inline
// element can't outlive the block that holds it.
func xrefProseSegments(body string) [][2]int {
	src := []byte(body)
	doc := xrefParser.Parse(text.NewReader(src))
	var out [][2]int
	codeDepth := 0
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if n.Type() == ast.TypeBlock {
			codeDepth = 0
		}
		switch n.Kind() {
		case ast.KindRawHTML:
			codeDepth = xrefTagDepth(n.(*ast.RawHTML), src, codeDepth)
			return ast.WalkSkipChildren, nil
		case ast.KindText:
			if codeDepth == 0 {
				seg := n.(*ast.Text).Segment
				out = append(out, [2]int{seg.Start, seg.Stop})
			}
			return ast.WalkContinue, nil
		}
		if !xrefProseKinds[n.Kind()] {
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return out
}

// xrefTagDepth returns depth after the inline HTML r: one deeper for an
// opening code-element tag, one shallower (not below zero) for its close.
// A comment, a self-closing tag or any other element leaves depth unchanged.
func xrefTagDepth(r *ast.RawHTML, src []byte, depth int) int {
	var b strings.Builder
	for i := 0; i < r.Segments.Len(); i++ {
		seg := r.Segments.At(i)
		b.Write(seg.Value(src))
	}
	m := xrefTagRe.FindStringSubmatch(strings.TrimSpace(b.String()))
	switch {
	case m == nil || !xrefCodeTags[strings.ToLower(m[2])] || m[3] == "/":
		return depth
	case m[1] == "/":
		return max(depth-1, 0)
	default:
		return depth + 1
	}
}

// xrefWindow is how many bytes of context lineWindow keeps on each side of a
// mention.
const xrefWindow = 60

// lineWindow returns line before and after replacing line[s:e] with repl,
// each cut to xrefWindow bytes of context either side of the mention (on rune
// boundaries), with "..." marking a cut.
func lineWindow(line string, s, e int, repl string) (string, string) {
	from := s - xrefWindow
	if from <= 0 {
		from = 0
	} else {
		for from < s && !utf8.RuneStart(line[from]) {
			from++
		}
	}
	to := e + xrefWindow
	if to >= len(line) {
		to = len(line)
	} else {
		for to > e && !utf8.RuneStart(line[to]) {
			to--
		}
	}
	pre, post := "", ""
	if from > 0 {
		pre = "..."
	}
	if to < len(line) {
		post = "..."
	}
	before := pre + line[from:to] + post
	after := pre + line[from:s] + repl + line[e:to] + post
	return before, after
}

// blankInBundleLabels returns body with the label of every link that resolves
// to a concept node of the bundle overwritten by spaces, and whether it
// changed anything. Inline links `[label](target)` and reference usages
// (`[text][ref]`, `[ref][]`, `[ref]`) whose definition resolves in-bundle are
// both covered; images, external links, and links that resolve to no concept
// node keep their label. Resolution is the shared §6 resolver scanNodeLinks
// uses, so "in-bundle" here means exactly what an edge means.
func blankInBundleLabels(b *Bundle, fromFile, body string) (string, bool) {
	inBundle := func(start, end int) bool {
		l, ok := newRawLink(body, start, end)
		if !ok {
			return false
		}
		r := b.ResolveLink(fromFile, l.url)
		return r.Kind == RefBundle && r.IsConcept
	}
	var spans [][2]int
	for _, loc := range inlineLinkSpans(body) {
		// The link text is the run after the LAST `[` before `](`: a stray
		// earlier `[` on the line is prose, not part of the label.
		open := loc[0] + strings.LastIndexByte(body[loc[0]:loc[2]-2], '[')
		if open > 0 && body[open-1] == '!' {
			continue // image, not a link
		}
		if inBundle(loc[2], loc[3]) {
			spans = append(spans, [2]int{open + 1, loc[2] - 2})
		}
	}
	if strings.Contains(body, "]:") {
		spans = append(spans, inBundleRefUsages(body, inBundle)...)
	}
	if len(spans) == 0 {
		return body, false
	}
	out := []byte(body)
	for _, s := range spans {
		for k := s[0]; k < s[1]; k++ {
			if out[k] != '\n' {
				out[k] = ' '
			}
		}
	}
	return string(out), true
}

// inBundleRefUsages returns the label spans of reference-link usages
// (`[text][ref]`, `[ref][]`, `[ref]`) whose definition resolves in-bundle.
// Reference labels match case-insensitively, so only the short label is
// lowered, as a set key; every offset stays in body coordinates because
// lowering can change a rune's byte length.
func inBundleRefUsages(body string, inBundle func(start, end int) bool) [][2]int {
	defs := refDefMatches(body)
	refs := map[string]bool{}
	for _, def := range defs {
		label := body[def[2]:def[3]]
		if strings.HasPrefix(label, "^") || !inBundle(def[4], def[5]) {
			continue
		}
		refs[strings.ToLower(label)] = true
	}
	if len(refs) == 0 {
		return nil
	}
	inDef := func(at int) bool {
		for _, d := range defs {
			if at >= d[0] && at < d[1] {
				return true
			}
		}
		return false
	}
	var spans [][2]int
	for i := 0; ; {
		j := strings.IndexByte(body[i:], '[')
		if j < 0 {
			break
		}
		at := i + j
		k := strings.IndexByte(body[at+1:], ']')
		if k < 0 {
			break // no `]` after at, so none after a later `[`
		}
		end := at + 1 + k // the `]` closing this group
		i = at + 1
		if !refs[strings.ToLower(body[at+1:end])] {
			continue
		}
		var next byte
		if end+1 < len(body) {
			next = body[end+1]
		}
		if next == ':' || inDef(at) {
			continue // a definition, not a usage
		}
		if next == '(' {
			continue // an inline link's text, resolved above
		}
		spans = append(spans, [2]int{at + 1, end})
		if at > 0 && body[at-1] == ']' {
			// `[text][ref]`: the visible label is the text before.
			if t := strings.LastIndexByte(body[:at-1], '['); t >= 0 {
				spans = append(spans, [2]int{t + 1, at - 1})
			}
		}
		i = end + 1
	}
	return spans
}
