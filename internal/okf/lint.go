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
	"path"
	"regexp"
	"sort"
	"strings"
)

// LintFinding is one judgment-worthy observation about bundle health. Unlike a
// validate Finding (a conformance violation), a lint finding is curation
// guidance — never a format failure.
type LintFinding struct {
	// Check is the legacy check name. The full set, each with its stable rule
	// ID, is the registry in rules.go (Rules, RuleForCheck).
	Check string `json:"check"`
	// RuleID is the stable registered rule ID for Check (okf/link/broken for
	// broken-link). It is left out of this type's JSON so the legacy --json
	// payload stays byte-identical; the --format json envelope carries it as
	// rule_id (ADR 0008).
	RuleID  string `json:"-"`
	Path    string `json:"path"` // node path the finding is about ("" for bundle-level findings)
	Message string `json:"message"`
	// From and To name the unreciprocated edge of a one-way-link finding, so a
	// caller can list the missing backlinks (To should link back to From).
	// Empty, and omitted from JSON, for every other check.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// LintOptions configures the deterministic structural checks.
type LintOptions struct {
	// CoverageThreshold is the number of distinct nodes that must mention a
	// term (with no node of its own) before it is reported as a coverage gap.
	// Zero means the default (3).
	CoverageThreshold int
	// Checks names opt-in checks to run on top of the default set (see
	// OptionalLintChecks). Unknown names are ignored here; the CLI rejects
	// them before calling Lint.
	Checks []string
	// TitleMaxChars is the rune limit the title-length check applies. Zero
	// means the default (DefaultTitleMaxChars). It has no effect unless
	// Checks names title-length.
	TitleMaxChars int
}

const defaultCoverageThreshold = 3

// Lint runs the deterministic, stdlib-only structural checks over a bundle and
// returns findings sorted by path then check. It never mutates the bundle.
func Lint(b *Bundle, opts LintOptions) []LintFinding {
	threshold := opts.CoverageThreshold
	if threshold <= 0 {
		threshold = defaultCoverageThreshold
	}

	// missing-xref and coverage-gap both read every node's prose body; the
	// regex passes behind it are the costliest step of a lint run, so compute
	// it once here.
	prose := proseBodies(b)
	checks := []func() []LintFinding{
		func() []LintFinding { return lintOrphans(b) },
		func() []LintFinding { return lintMissingXrefsWith(b, prose) },
		func() []LintFinding { return lintBrokenLinks(b) },
		func() []LintFinding { return lintCoverageGapsWith(b, threshold, prose) },
		func() []LintFinding { return lintTypeHygiene(b) },
		func() []LintFinding { return lintTagHygiene(b) },
		func() []LintFinding { return lintStatusLifecycle(b) },
		func() []LintFinding { return lintSpecVersion(b) },
		func() []LintFinding { return lintSourceMissingResource(b) },
		func() []LintFinding { return lintTimestampForms(b) },
		func() []LintFinding { return lintVerifiedEvents(b) },
		func() []LintFinding { return lintSupersededBy(b) },
		func() []LintFinding { return lintComputations(b) },
		func() []LintFinding { return lintFootnoteDefinitions(b) },
		func() []LintFinding { return lintFootnoteRefRepeats(b) },
	}
	var titles TitleRules
	oneWay := false
	for _, c := range opts.Checks {
		switch c {
		case CheckOneWayLink:
			oneWay = true
		case CheckTitleLength:
			titles.MaxChars = opts.TitleMaxChars
			if titles.MaxChars <= 0 {
				titles.MaxChars = DefaultTitleMaxChars
			}
		case CheckTitleSubtitle:
			titles.ForbidSubtitle = true
		}
	}
	if oneWay {
		checks = append(checks, func() []LintFinding { return lintOneWayLinks(b) })
	}
	if titles != (TitleRules{}) {
		checks = append(checks, func() []LintFinding { return lintTitles(b, titles) })
	}
	// Every check only reads the bundle, so they run concurrently; results are
	// concatenated in the order above, so the sort below sees the same input
	// sequence a serial run would.
	results := make([][]LintFinding, len(checks))
	ForEachIndex(len(checks), func(i int) { results[i] = checks[i]() })
	var findings []LintFinding
	for _, r := range results {
		findings = append(findings, r...)
	}

	SortLintFindings(findings)
	assignLintRuleIDs(findings)
	return findings
}

// computeInboundCounts returns, for every concept node, the number of DISTINCT sources
// that link to it — including the reserved index.md (the bundle's front door).
// Callers use inboundCounts, which computes it once per bundle.
func computeInboundCounts(b *Bundle) map[string]int {
	// src -> set of resolved targets, so a source linking the same target twice
	// counts once.
	counts := map[string]int{}
	for target := range b.Nodes {
		counts[target] = 0
	}

	seen := map[string]map[string]bool{} // target -> set of sources
	add := func(src, target string) {
		if _, ok := b.Nodes[target]; !ok {
			return // only count inbound to concept nodes
		}
		if src == target {
			return // a self-link does not rescue a node from orphanhood
		}
		if seen[target] == nil {
			seen[target] = map[string]bool{}
		}
		if !seen[target][src] {
			seen[target][src] = true
			counts[target]++
		}
	}

	// Concept nodes: the §6.4 bundle graph (links and path-field edges), the
	// same edges BuildGraph exports, so graph and lint agree on orphans.
	for src := range b.Nodes {
		for _, tgt := range b.OutboundLinks(src) {
			add(src, tgt)
		}
	}
	// Reserved files (index.md especially) also confer reachability.
	for src, n := range b.Reserved {
		for _, l := range scanNodeLinks(b, src, n.Body) {
			if l.resolved != "" {
				add(src, l.resolved)
			}
		}
	}
	return counts
}

func lintOrphans(b *Bundle) []LintFinding {
	counts := inboundCounts(b)
	var out []LintFinding
	for path := range b.Nodes {
		if counts[path] == 0 {
			out = append(out, LintFinding{
				Check:   CheckOrphan,
				Path:    path,
				Message: fmt.Sprintf("orphan: %s has no inbound links (unreachable by traversal)", path),
			})
		}
	}
	return out
}

// Non-prose span patterns stripped by proseBody. Ordered application (fenced
// code -> inline code -> markdown links -> autolinks) below.
var (
	// A ```...``` (or ~~~...~~~) fenced code block, across lines.
	fencedCodeRe = regexp.MustCompile("(?s)```.*?```|~~~.*?~~~")
	// An inline `code span`. Non-greedy, single-line (a stray backtick won't eat
	// the rest of the body).
	inlineCodeRe = regexp.MustCompile("`[^`\n]*`")
	// A markdown link/image: keep the visible TEXT, drop the destination. The
	// text a reader sees is genuine prose; the URL is not. Applied as a
	// replacement to $1 (the label), so `[Foo](http://x)` -> `Foo` and an image
	// `![alt](src)` -> `alt` (harmless — alt is not a URL either way).
	mdLinkStripRe = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	// A bare autolink `<https://...>` — a URL the reader sees rendered as a link,
	// never running prose.
	autolinkRe = regexp.MustCompile(`<https?://[^>\s]*>`)
	// A reference-style link DEFINITION line: `[label]: destination "optional
	// title"`, with up to three leading spaces per CommonMark. The destination is
	// a SINGLE link-destination token — either an angle-bracketed `<...>` run or a
	// run of non-whitespace characters — optionally followed by a title in
	// double quotes, single quotes, or parentheses. Constraining the destination
	// this way is what distinguishes a real definition (never seen by a reader)
	// from a prose FOOTNOTE line such as `[9]: Charlie provides the counterpoint`,
	// whose text after `]:` is running prose a reader sees and must be preserved.
	// Only the label of a real definition is ever a reader-visible identifier, and
	// it is an internal handle, not prose; the destination and title are never
	// seen. Strip the whole matched line. Multi-line via (?m) so `^`/`$` anchor
	// each definition line.
	refLinkDefRe = regexp.MustCompile(`(?m)^ {0,3}\[[^\]]+\]:[ 	]*(?:<[^>]*>|\S+)(?:[ 	]+(?:"[^"]*"|'[^']*'|\([^)]*\)))?[ 	]*$`)
	// A footnote DEFINITION `[^id]: text`, with up to three leading spaces, plus
	// any continuation lines indented four spaces or a tab. OKF v0.3 §5.1 makes
	// the footnote label a sources[].id and the definition the source's citation
	// text, which consumers do not parse; it is not body prose, so a node title
	// or time marker inside it is never a reader-written concept. The inline
	// `[^id]` reference in the body is left alone.
	proseFootnoteDefRe = regexp.MustCompile(`(?m)^ {0,3}\[\^[^\]\s]+\]:.*(?:\n(?: {4}|\t).*)*`)
)

// proseBody returns the node's prose body: the text a READER actually sees, with
// non-prose spans removed. It strips (1) any leading YAML frontmatter fence, (2)
// fenced and inline code, (3) inline markdown link DESTINATIONS while preserving
// link TEXT, (4) bare autolink URLs, and (5) reference-style link DEFINITION
// lines (`[label]: url "title"`) — their destinations are never seen while the
// visible reference USAGE label (`[text][label]`) is left intact as prose, and
// (6) `[^id]:` footnote definition blocks, which are §5.1 citation text. This
// is the single seam every prose-matching check (missing-xref, coverage-gap
// candidate terms, time-sensitive markers) must route through, so a title or
// marker that appears only inside a URL, a code span, or frontmatter is never
// mistaken for a concept a reader wrote.
//
// Link grammar covered: inline `[text](url)`/`![alt](url)`, bare autolinks
// `<url>`, and reference DEFINITIONS `[label]: url` whose destination is a single
// link-destination token (± an optional title). Reference USAGES keep their
// visible label, and a `[n]: running prose` FOOTNOTE line — which is not a
// definition because its text after `]:` is many words, not one destination
// token — is preserved as the prose a reader sees. Nested-bracket and multi-line
// definition edge cases are not handled; the corpus does not use them.
//
// The graph, dangling-link, and edge passes deliberately do NOT use this seam:
// they need the raw link destinations and read n.Body directly via
// scanNodeLinks / danglingTargets.
//
// For a well-formed node the loader already stripped frontmatter, so the fence
// step is a no-op; when a node's frontmatter fails to parse, the loader
// preserves the whole file as Body (so validate can flag it) and this strips the
// leading `---` ... `---` fence from that raw text using the same splitter as
// the loader, so the fence detection can never diverge.
//
// Each pass runs only when the text it is about to rewrite holds a literal
// every match of its pattern must contain, so a skipped pass is one that would
// have replaced nothing. The check reads the body as the earlier passes left
// it, never the original, because a rewrite can create a trigger (stripping
// `[http://x](y)` out of `<[http://x](y)>` leaves `<http://x>`). Four passes
// use the linear scanners in prose_strip.go, each held byte-identical to its
// regex below by differential tests; the regexes remain the specification.
func proseBody(n *Node) string {
	body := n.Body
	if strings.HasPrefix(body, "---") {
		if s, ok := splitFrontmatter([]byte(body)); ok {
			body = string(s.body)
		}
	}
	if strings.Contains(body, "```") || strings.Contains(body, "~~~") {
		body = stripFencedCode(body) // fencedCodeRe
	}
	if strings.IndexByte(body, '`') >= 0 {
		body = stripInlineCode(body) // inlineCodeRe
	}
	if strings.Contains(body, "[^") {
		body = stripFootnoteDefs(body) // proseFootnoteDefRe
	}
	if strings.Contains(body, "]:") {
		body = refLinkDefRe.ReplaceAllString(body, " ")
	}
	if strings.Contains(body, "](") {
		body = stripMarkdownLinks(body) // mdLinkStripRe
	}
	if strings.Contains(body, "<http") {
		body = autolinkRe.ReplaceAllString(body, " ")
	}
	return body
}

// linkedTargets returns the set of node paths a given node already links to.
func linkedTargets(b *Bundle, path string, n *Node) map[string]bool {
	out := map[string]bool{}
	for _, l := range scanNodeLinks(b, path, n.Body) {
		if l.resolved != "" {
			out[l.resolved] = true
		}
	}
	return out
}

// lintMissingXrefsWith reports a node whose prose body names another node's
// unambiguous title without linking to it, over precomputed prose bodies
// (prose[path] == proseBody(b.Nodes[path])).
func lintMissingXrefsWith(b *Bundle, prose map[string]string) []LintFinding {
	// Map every concept node's title (lowercased) to its path. A title shared by
	// more than one node is AMBIGUOUS: a bare mention cannot be attributed to a
	// single node, so it is dropped (recorded as "" and skipped below) rather
	// than resolved to whichever node happened to load last.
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
	// An ambiguous title can never produce a finding, so it stays out of the
	// index. The index reports, per body, exactly the titles containsWord
	// would match, in sorted order (the deterministic per-node title order).
	var titles []string
	for t := range titleToPath {
		if !ambiguous[t] {
			titles = append(titles, t)
		}
	}
	idx := newTitleIndex(titles)

	paths := make([]string, 0, len(b.Nodes))
	for path := range b.Nodes {
		paths = append(paths, path)
	}
	perNode := make([][]LintFinding, len(paths))
	ForEachIndex(len(paths), func(i int) {
		path := paths[i]
		n := b.Nodes[path]
		mentioned := idx.matches(strings.ToLower(prose[path]))
		if len(mentioned) == 0 {
			return
		}
		linked := linkedTargets(b, path, n)
		for _, title := range mentioned {
			target := titleToPath[title]
			if target == path {
				continue // a node mentioning its own title is not a missing xref
			}
			if linked[target] {
				continue // already links to it
			}
			perNode[i] = append(perNode[i], LintFinding{
				Check:   CheckMissingXref,
				Path:    path,
				Message: fmt.Sprintf("missing-xref: %s mentions %q but does not link to %s", path, nodeTitle(b.Nodes[target]), target),
			})
		}
	})
	var out []LintFinding
	for _, fs := range perNode {
		out = append(out, fs...)
	}
	return out
}

// containsWord reports whether needle appears in haystack as a whole-phrase
// occurrence (bounded by non-alphanumeric chars or string edges). Both args are
// expected lowercased by the caller.
func containsWord(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	from := 0
	for {
		i := strings.Index(haystack[from:], needle)
		if i < 0 {
			return false
		}
		start := from + i
		end := start + len(needle)
		leftOK := start == 0 || !isWordByte(haystack[start-1])
		rightOK := end == len(haystack) || !isWordByte(haystack[end])
		if leftOK && rightOK {
			return true
		}
		from = start + 1
	}
}

func isWordByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// lintBrokenLinks reports a dangling internal link ONLY when it looks like a
// DEFECT rather than a genuine coverage gap. The discriminator: a node with the
// same basename exists elsewhere in the bundle. That catches moved and mistyped
// paths — the migration hazard behind any `node mv`, directory reorg, or
// wikilink-to-Markdown rewrite — and stays quiet for a genuinely unwritten
// concept (which has no node anywhere, so nothing shares its basename). The gap
// case remains analyze's advisory coverage_gaps.dangling_links; this only ADDS a
// gate, it does not move that signal.
//
// The finding names BOTH the bad target and the resolved candidate path, so the
// fix is obvious without a second lookup. If several nodes share the basename,
// all candidates are listed (sorted) rather than guessing one.
//
// The check covers body links (§6.1) and §6.2 path fields (resource,
// sources[].resource, computation, executor.resource, attester.resource,
// superseded_by), both resolved by the shared §6 resolver. A path-field finding
// names the field. Scope descriptors (§5.1), URLs, assets, and values outside
// the bundle root are never broken links.
func lintBrokenLinks(b *Bundle) []LintFinding {
	byBase := nodesByBasename(b)
	hint := func(from, tgt string) string { return brokenLinkHint(b, byBase, from, tgt) }

	paths := sortedNodePaths(b)
	perNode := make([][]LintFinding, len(paths))
	ForEachIndex(len(paths), func(i int) {
		p := paths[i]
		n := b.Nodes[p]
		var out []LintFinding
		for _, tgt := range danglingTargets(b, p, n) {
			if h := hint(p, tgt); h != "" {
				out = append(out, LintFinding{
					Check:   CheckBrokenLink,
					Path:    p,
					Message: fmt.Sprintf("broken-link: %s links to %s which resolves to no node; %s", p, tgt, h),
				})
			}
		}
		for _, f := range danglingPathFields(b, p, n) {
			if h := hint(p, f.Value); h != "" {
				out = append(out, LintFinding{
					Check: CheckBrokenLink,
					Path:  p,
					Message: fmt.Sprintf("broken-link: %s path field %s: %s resolves to no node (OKF spec, \"Path fields\"); %s",
						p, f.Field, f.Value, h),
				})
			}
		}
		perNode[i] = out
	})
	var out []LintFinding
	for _, fs := range perNode {
		out = append(out, fs...)
	}
	return out
}

// nodesByBasename maps each node basename to the sorted node paths carrying it.
func nodesByBasename(b *Bundle) map[string][]string {
	byBase := map[string][]string{}
	for p := range b.Nodes {
		base := path.Base(p)
		byBase[base] = append(byBase[base], p)
	}
	for base := range byBase {
		sort.Strings(byBase[base])
	}
	return byBase
}

// brokenLinkHint returns the "did you mean" suggestion for a target dangling
// from the file from, or "" when no node shares its basename (a coverage gap,
// not a defect). A non-empty hint is exactly the condition under which
// broken-link reports, so superseded-by shares this predicate to avoid a second
// finding for the same value. Each candidate is written in the form that
// resolves from `from` under every declared version: the `/`-rooted path (§6
// rule 2). A bare bundle-relative path resolves from the bundle root only if
// `from` sits there, so elsewhere it can echo the very value that failed to
// resolve.
func brokenLinkHint(b *Bundle, byBase map[string][]string, from, tgt string) string {
	link := tgt
	if i := strings.IndexAny(link, "#?"); i >= 0 {
		link = link[:i]
	}
	var candidates []string
	for _, c := range byBase[path.Base(link)] {
		// Prefer the `/`-rooted form, else the relative path from `from`.
		// Keep the first that resolves to c and differs from what the
		// author wrote; never suggest the unresolved value back.
		for _, form := range []RefForm{FormRootAbs, FormFileRel} {
			s := linkURLFor(from, c, form)
			if s == link {
				continue
			}
			if r := b.ResolveLink(from, s); r.Kind == RefBundle && r.Path == c {
				candidates = append(candidates, s)
				break
			}
		}
	}
	switch len(candidates) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("did you mean %s?", candidates[0])
	default:
		return fmt.Sprintf("did you mean one of: %s?", strings.Join(candidates, ", "))
	}
}

// lintCoverageGaps reports KNOWN concept terms — terms some node declares as a
// title or alias — that have no node of their own yet are referenced by
// `threshold` or more DISTINCT nodes (via a plain-text mention or another node's
// alias declaration).
//
// Precision rules (increment 8): a candidate must be a real concept, not prose.
//   - A term is "covered" (not a gap) when it equals an existing node's title.
//   - A term is a gap CANDIDATE only when it is "known": declared as a title or
//     alias somewhere in the corpus. Bare capitalized prose words/phrases that
//     no node ever names as a concept (sentence-initial "The"/"This", ALLCAPS
//     values like "VERIFIED", passing proper nouns like "Google Cloud") are not
//     concepts and are never reported.
//   - Single capitalized words are dropped unless declared as an alias — the bar
//     is "multiword OR a known/declared term".
//
// This targets the real corpus: matching capitalized prose surfaces produced
// 2,276 findings dominated by stopwords, ALLCAPS status values, and proper
// nouns; keying on declared concepts keeps only defensibly-real gaps.
func lintCoverageGaps(b *Bundle, threshold int) []LintFinding {
	return lintCoverageGapsWith(b, threshold, proseBodies(b))
}

// lintCoverageGapsWith is lintCoverageGaps over precomputed prose bodies
// (prose[path] == proseBody(b.Nodes[path])).
func lintCoverageGapsWith(b *Bundle, threshold int, prose map[string]string) []LintFinding {
	// A concept is "covered" when a node's TITLE names it: either the title
	// equals the term, or the term is a whole-phrase prefix of the title. The
	// prefix case is what credits a node whose title elaborates on the concept
	// it is about — e.g. a node titled "Block Buzz vs. Discord as the Hermes
	// channel" IS the home for "Block Buzz", so cross-linking "Block Buzz" from
	// other nodes must not report it as an uncovered gap. Aliases remain a
	// candidate/known-concept signal below (a term some node declares as an
	// alias is a KNOWN concept), but do not by themselves confer a home node —
	// an alias on an unrelated node still leaves the aliased concept without its
	// own node, which is a real gap.
	covered := map[string]bool{}
	for _, n := range b.Nodes {
		t := strings.ToLower(strings.TrimSpace(nodeTitle(n)))
		if t == "" {
			continue
		}
		covered[t] = true
		for _, term := range titlePrefixTerms(t) {
			covered[term] = true
		}
	}

	// Known concept terms declared as an alias by some node, keyed lowercased to
	// a canonical display form. A title that has a node is covered above; a
	// title without a node is unusual but still a known concept. Nodes are
	// visited in sorted path order so that, when several nodes declare the same
	// alias in different case, the display spelling is the one from the
	// lexicographically first node path rather than whichever one map iteration
	// happened to reach first.
	declared := map[string]string{}
	for _, path := range sortedPaths(b.Nodes) {
		for _, a := range nodeAliases(b.Nodes[path]) {
			key := strings.ToLower(strings.TrimSpace(a))
			if key == "" || covered[key] {
				continue
			}
			if _, ok := declared[key]; !ok {
				declared[key] = strings.TrimSpace(a)
			}
		}
	}

	// Count distinct nodes referencing each known term — a plain-text multiword
	// mention in the body, or the term declared as an alias by that node.
	mentions := map[string]map[string]bool{}
	note := func(key, path string) {
		if mentions[key] == nil {
			mentions[key] = map[string]bool{}
		}
		mentions[key][path] = true
	}
	// candidateTerms is the costly step and reads only one body, so it runs
	// across CPUs first. The loop below stays serial; it only adds to sets,
	// so its result does not depend on visit order.
	termPaths := make([]string, 0, len(b.Nodes))
	for path := range b.Nodes {
		termPaths = append(termPaths, path)
	}
	termsOf := make([][]string, len(termPaths))
	ForEachIndex(len(termPaths), func(i int) {
		termsOf[i] = candidateTerms(prose[termPaths[i]])
	})
	for i, path := range termPaths {
		n := b.Nodes[path]
		// Alias declarations by this node.
		for _, a := range nodeAliases(n) {
			key := strings.ToLower(strings.TrimSpace(a))
			if key != "" && !covered[key] {
				note(key, path)
			}
		}
		// Plain-text multiword concept mentions in this node's body.
		for _, term := range termsOf[i] {
			key := strings.ToLower(term)
			if covered[key] {
				continue // already has a node
			}
			if _, ok := declared[key]; !ok {
				continue // not a known/declared concept — prose noise, skip
			}
			note(key, path)
		}
	}

	var out []LintFinding
	keys := make([]string, 0, len(mentions))
	for k := range mentions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if len(mentions[k]) >= threshold {
			out = append(out, LintFinding{
				Check:   CheckCoverageGap,
				Path:    "",
				Message: fmt.Sprintf("coverage-gap: %q is referenced by %d nodes but has no node of its own", declared[k], len(mentions[k])),
			})
		}
	}
	return out
}

// titlePrefixTerms returns leading whole-word prefixes of a (lowercased) node
// title, so a concept term that a title elaborates on is credited as covered.
// A title like "block buzz vs. discord as the hermes channel" yields
// {"block buzz"} — the first run of words before a hard boundary, accumulated
// word by word. A boundary is sentence/clause punctuation, a comparison
// connective ("vs"/"versus"/"and"/"or"), or a standalone dash separator
// (em-dash "—", en-dash "–", or a spaced hyphen "-"): the words after it name a
// different or contrasted concept, not the leading one. So "design systems —
// the umbrella discipline" yields {"design", "design systems"}, not the trailing
// "design systems — the umbrella" fragment. This credits a node whose title
// leads with the concept it is about (so "Block Buzz" is covered by that node)
// without crediting an unrelated tail phrase. Single-word prefixes are included
// so a one-word concept declared as an alias and leading its own node's title
// is covered too. Only multi-word terms and declared aliases are ever matched
// against this set (see lintCoverageGaps / candidateTerms), so admitting the
// single-word prefix here cannot resurface bare-prose noise.
func titlePrefixTerms(title string) []string {
	// A dash separator — em-dash "—", en-dash "–", or a spaced/fused hyphen —
	// ends the leading run. Normalize by giving every dash whitespace on both
	// sides so a fused "systems—the" splits into distinct fields, then the run
	// stops at the resulting standalone dash token.
	norm := title
	for _, d := range []string{"—", "–", "-"} {
		norm = strings.ReplaceAll(norm, d, " "+d+" ")
	}
	fields := strings.Fields(norm)
	var lead []string
	for _, w := range fields {
		trimmed := strings.Trim(w, ".,;:!?()[]\"'`*_")
		// Stop at a clause/sentence boundary, a comparison connective, or a
		// standalone dash separator: the words after it describe a different or
		// contrasted concept, not the leading one this node is named for.
		switch trimmed {
		case "", "—", "–", "-", "vs", "versus", "and", "or":
			return prefixes(lead)
		}
		lead = append(lead, trimmed)
		// A trailing sentence/clause terminator on the original word ends the run.
		if strings.ContainsAny(w[len(w)-1:], ".,;:!?") {
			break
		}
	}
	return prefixes(lead)
}

// prefixes returns every leading whole-phrase prefix of lead, shortest first:
// {"a", "a b", "a b c", ...}.
func prefixes(lead []string) []string {
	var out []string
	for i := 1; i <= len(lead); i++ {
		out = append(out, strings.Join(lead[:i], " "))
	}
	return out
}

// nodeAliases returns the node's declared aliases (frontmatter `aliases:` list),
// as strings. A non-list or absent value yields nil.
func nodeAliases(n *Node) []string {
	raw, ok := n.Frontmatter["aliases"]
	if !ok {
		return nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, v := range list {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// candidateTerms extracts multiword Title-Case concept phrases from a body (e.g.
// "Malolactic Fermentation"). A phrase is a run of two or more consecutive
// capitalized words. Runs break at common English stopwords so that a
// sentence-initial "The"/"This"/"A"/"An" or a connective ("Of", "And") never
// starts or joins a phrase — that noise class (single capitalized words and
// stopword-led fragments) is what made the check unusable on the real corpus.
// Single-word candidates are intentionally excluded here; a single-word concept
// is admitted only when it is a declared alias (see lintCoverageGaps).
func candidateTerms(body string) []string {
	var terms []string
	seen := map[string]bool{}
	var cur []string
	flush := func() {
		if len(cur) >= 2 {
			term := strings.Join(cur, " ")
			if !seen[term] {
				seen[term] = true
				terms = append(terms, term)
			}
		}
		cur = nil
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue // skip headings (a node's own title heading is noise)
		}
		for _, w := range strings.Fields(line) {
			trimmed := strings.Trim(w, ".,;:!?()[]\"'`*_")
			if isCapitalizedWord(trimmed) && !isStopword(trimmed) {
				cur = append(cur, trimmed)
			} else {
				flush()
			}
		}
		flush()
	}
	return terms
}

// stopwords are common English function words that, when capitalized, signal
// sentence-initial position or a connective rather than a concept boundary.
var stopwords = map[string]bool{
	"a": true, "an": true, "the": true, "this": true, "that": true,
	"these": true, "those": true, "it": true, "its": true, "and": true,
	"or": true, "but": true, "nor": true, "for": true, "so": true,
	"yet": true, "as": true, "at": true, "by": true, "in": true,
	"of": true, "on": true, "to": true, "up": true, "off": true,
	"out": true, "over": true, "under": true, "with": true, "from": true,
	"into": true, "onto": true, "upon": true, "about": true, "above": true,
	"below": true, "after": true, "before": true, "between": true,
	"during": true, "through": true, "because": true, "while": true,
	"when": true, "where": true, "why": true, "how": true, "what": true,
	"which": true, "who": true, "whom": true, "whose": true, "if": true,
	"then": true, "else": true, "than": true, "too": true, "very": true,
	"just": true, "not": true, "no": true, "yes": true, "all": true,
	"any": true, "both": true, "each": true, "few": true, "more": true,
	"most": true, "other": true, "some": true, "such": true, "only": true,
	"own": true, "same": true, "here": true, "there": true, "now": true,
	"also": true, "however": true, "thus": true, "hence": true,
	"therefore": true, "instead": true, "rather": true, "once": true,
	"every": true, "our": true, "their": true, "his": true, "her": true,
	"my": true, "your": true, "us": true, "them": true, "me": true,
	"him": true, "is": true, "are": true, "was": true, "were": true,
	"be": true, "been": true, "being": true, "has": true, "have": true,
	"had": true, "do": true, "does": true, "did": true, "will": true,
	"would": true, "can": true, "could": true, "should": true, "may": true,
	"might": true, "must": true, "shall": true,
}

func isStopword(w string) bool { return stopwords[strings.ToLower(w)] }

func isCapitalizedWord(w string) bool {
	if w == "" {
		return false
	}
	if w[0] < 'A' || w[0] > 'Z' {
		return false
	}
	for i := 1; i < len(w); i++ {
		c := w[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

// lintTypeHygiene warns when two or more distinct `type` values fold to the same
// canonical form (case + trailing-'s' plural), which usually signals accidental
// drift. Anti-taxonomy stands: genuinely distinct types are never flagged.
func lintTypeHygiene(b *Bundle) []LintFinding {
	// canonical -> set of raw type values.
	groups := map[string]map[string]bool{}
	for _, n := range b.Nodes {
		raw := strings.TrimSpace(n.Type())
		if raw == "" {
			continue
		}
		c := canonType(raw)
		if groups[c] == nil {
			groups[c] = map[string]bool{}
		}
		groups[c][raw] = true
	}

	var out []LintFinding
	canons := make([]string, 0, len(groups))
	for c := range groups {
		canons = append(canons, c)
	}
	sort.Strings(canons)
	for _, c := range canons {
		if len(groups[c]) > 1 {
			variants := make([]string, 0, len(groups[c]))
			for v := range groups[c] {
				variants = append(variants, v)
			}
			sort.Strings(variants)
			out = append(out, LintFinding{
				Check:   CheckTypeHygiene,
				Path:    "",
				Message: fmt.Sprintf("type-hygiene: near-duplicate type values likely refer to one type: %s", strings.Join(variants, ", ")),
			})
		}
	}
	return out
}

// lintTagHygiene warns when two or more distinct `tags` values fold to the same
// canonical form, which usually signals accidental drift on the other §4.1
// cross-cutting field every consumer routes and filters on. The `--tag` scope
// filter and the /api/v1/search `tag` parameter match exactly and
// case-sensitively, so one tag spelled three ways is three disjoint result sets;
// this surfaces that drift the same way type-hygiene does for `type`.
//
// The fold is the bundle-scoped tagFolder: case- and separator-insensitive, plus
// a vocabulary-aware plural merge (see newTagFolder). Anti-taxonomy stands (PRD
// §7.4): it flags only spellings that fold to ONE value, never two genuinely
// distinct values, and it is a warning class — never a validate rejection. The
// message lists each variant with its per-node count, variants ordered
// most-common-first (the dominant spelling to normalize toward leads), ties
// broken alphabetically.
func lintTagHygiene(b *Bundle) []LintFinding {
	fold := newTagFolder(b)

	// canonical -> raw tag value -> set of node paths carrying it.
	groups := map[string]map[string]map[string]bool{}
	for _, n := range b.Nodes {
		seen := map[string]bool{} // dedupe a repeated tag within one node
		for _, raw := range n.Tags() {
			raw = strings.TrimSpace(raw)
			if raw == "" || seen[raw] {
				continue
			}
			seen[raw] = true
			c := fold(raw)
			if c == "" {
				continue
			}
			if groups[c] == nil {
				groups[c] = map[string]map[string]bool{}
			}
			if groups[c][raw] == nil {
				groups[c][raw] = map[string]bool{}
			}
			groups[c][raw][n.Path] = true
		}
	}

	var out []LintFinding
	canons := make([]string, 0, len(groups))
	for c := range groups {
		canons = append(canons, c)
	}
	sort.Strings(canons)
	for _, c := range canons {
		if len(groups[c]) < 2 {
			continue
		}
		variants := make([]string, 0, len(groups[c]))
		for v := range groups[c] {
			variants = append(variants, v)
		}
		// Order variants most-common-first so the dominant spelling to
		// normalize toward leads the message; ties broken alphabetically for a
		// deterministic order.
		sort.Slice(variants, func(i, j int) bool {
			ni, nj := len(groups[c][variants[i]]), len(groups[c][variants[j]])
			if ni != nj {
				return ni > nj
			}
			return variants[i] < variants[j]
		})
		parts := make([]string, 0, len(variants))
		for _, v := range variants {
			n := len(groups[c][v])
			parts = append(parts, fmt.Sprintf("%s (%d %s)", v, n, pluralNodes(n)))
		}
		out = append(out, LintFinding{
			Check:   CheckTagHygiene,
			Path:    "",
			Message: fmt.Sprintf("tag-hygiene: near-duplicate tag values likely refer to one tag: %s", strings.Join(parts, ", ")),
		})
	}
	return out
}

// pluralNodes returns "node" for a count of 1, "nodes" otherwise.
func pluralNodes(n int) string {
	if n == 1 {
		return "node"
	}
	return "nodes"
}

// canonFold is the shared base fold: case-insensitive, trimmed, and singular
// (drop a single trailing 's'). It is the one place `type` and `tags`
// near-duplicate grouping agree on, so the tool can never apply two different
// folds to the same kind of §4.1 value. It is separator-SENSITIVE by design —
// separator-insensitivity is a tag-only layer (see canonTag) and must not leak
// into the type path.
func canonFold(s string) string {
	c := strings.ToLower(strings.TrimSpace(s))
	if len(c) > 1 && strings.HasSuffix(c, "s") {
		c = c[:len(c)-1]
	}
	return c
}

// canonType folds a `type` value for near-duplicate grouping. It is exactly the
// shared base fold (case + trim + single trailing 's'); it deliberately does NOT
// add tag's separator or plural rules, so type-hygiene behavior is unchanged by
// the shared extraction.
func canonType(s string) string { return canonFold(s) }

// canonTag computes a tag's base key: lower-cased, trimmed, and
// separator-insensitive. It does NOT strip plurals — pluralization is a
// vocabulary-aware, bundle-scoped decision made by newTagFolder, because a
// plural should only fold onto a stem the corpus actually attests. Two tags that
// differ only in case or in how a compound is joined share a base key:
//
//	Run Book / run-book / run_book / runbook  ->  runbook
//
// Separators are '-', '_', space, and — per Unicode UAX #29 — a '/' or '.' with
// a letter on BOTH sides (node.js == nodejs, ci/cd == cicd), so a leading '.'
// stays word-internal-free (.net does not fold onto net).
func canonTag(s string) string {
	c := strings.ToLower(strings.TrimSpace(s))
	c = tagSeparators.Replace(c)
	c = dropLetterFlankedSeparators(c, '/', '.')
	return c
}

// tagSeparators are the always-intra-tag separators (§4.1 tags are free-form): a
// hyphen, underscore, or space. Two tags that differ only in how a compound is
// joined (home-lab vs homelab, run book vs runbook) are one value spelled two
// ways.
var tagSeparators = strings.NewReplacer("-", "", "_", "", " ", "")

// dropLetterFlankedSeparators removes each listed rune only when a letter sits on
// both sides of it (UAX #29 word boundaries: a letter-flanked '.' or '/' is
// word-internal). This folds node.js->nodejs and ci/cd->cicd while leaving a
// leading/trailing or non-letter-flanked separator in place (.net stays apart
// from net).
func dropLetterFlankedSeparators(s string, seps ...rune) string {
	isSep := func(r rune) bool {
		for _, x := range seps {
			if r == x {
				return true
			}
		}
		return false
	}
	rs := []rune(s)
	var out []rune
	for i, r := range rs {
		if isSep(r) && i > 0 && i < len(rs)-1 &&
			isLetter(rs[i-1]) && isLetter(rs[i+1]) {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

func isLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// pluralInvariants are forms that LOOK like plurals but are not — Porter2's
// exceptional set (the Snowball English stemmer's invariant forms). A tag in this
// set is never plural-stripped, so `news` stays `news` (not `new`) and `bias`
// stays `bias` (not `bia`). See https://snowballstem.org/algorithms/english/.
var pluralInvariants = map[string]bool{
	"news": true, "atlas": true, "cosmos": true, "bias": true,
	"caress": true, "gas": true,
}

// kstemPlural returns the de-pluralized candidate stems for a base-key tag, most
// specific first, per the plural() rules of KStem (the UMass CIIR stemmer shipped
// as Lucene's KStemmer.java, plural()). It is a STEM GENERATOR, not a decision:
// the caller folds onto a candidate only if the bundle attests it (see
// newTagFolder), so a nonsense stem is never reported. Guards:
//
//   - letters-only words only (k8s, v1, oauth2 are left alone);
//   - length > 2;
//   - a plain final 's' is stripped only when length > 3 and the word does not
//     end in 'ss' or 'ous' (keeps aws, ops, ios, dns, class, famous);
//   - '-ies' -> try '-ie' then '-y'; '-es' -> try dropping 's' then 'es',
//     skipping the '-e' candidate after a double 's' (crosses, processes);
//   - Porter2 invariants (news, atlas, cosmos, bias, …) are never stripped.
//
// This is an adaptation of KStem's plural(): KStem decides between candidates
// with an English dictionary; here the bundle's own tag vocabulary is the
// dictionary, which is exactly what a near-duplicate finding needs (two attested
// spellings) and means no out-of-vocabulary stem can ever surface.
func kstemPlural(w string) []string {
	if len(w) <= 2 || !lettersOnly(w) || pluralInvariants[w] {
		return nil
	}
	if !strings.HasSuffix(w, "s") {
		return nil
	}
	switch {
	case strings.HasSuffix(w, "ies"):
		// calories -> calorie (try) then category: policies -> policy.
		stem := w[:len(w)-3]
		return []string{stem + "ie", stem + "y"}
	case strings.HasSuffix(w, "es"):
		stem := w[:len(w)-2] // drop "es"
		var cands []string
		// Try dropping just the 's' (…e) UNLESS the char before "es" is itself
		// 's' (crosses -> cross, not crosse; processes -> process, not processe).
		doubleS := len(stem) > 0 && stem[len(stem)-1] == 's'
		if !doubleS {
			cands = append(cands, w[:len(w)-1]) // drop 's' -> …e
		}
		cands = append(cands, stem) // drop 'es'
		return cands
	default:
		// plain trailing 's': strip only when len>3, not 'ss', not 'ous'.
		if len(w) > 3 && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "ous") {
			return []string{w[:len(w)-1]}
		}
		return nil
	}
}

func lettersOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isLetter(r) {
			return false
		}
	}
	return true
}

// newTagFolder returns a bundle-scoped fold that maps a raw tag to its canonical
// form. The fold is two-pass and VOCABULARY-AWARE, which is why it takes the
// bundle: a plural is folded onto its stem only when that stem is itself an
// attested base key in this bundle. Pass 1 collects every attested base key
// (canonTag of every tag on every node). Pass 2 resolves a tag by walking its
// KStem plural candidates and folding onto the first one the bundle attests;
// absent any attested candidate the base key is canonical as-is. This keeps the
// anti-taxonomy posture (nonsense stems can never be reported) and makes lint and
// analyze agree on when two spellings are one tag.
func newTagFolder(b *Bundle) func(string) string {
	attested := map[string]bool{}
	for _, n := range b.Nodes {
		for _, raw := range n.Tags() {
			if base := canonTag(raw); base != "" {
				attested[base] = true
			}
		}
	}
	return func(raw string) string {
		base := canonTag(raw)
		if base == "" {
			return ""
		}
		for _, cand := range kstemPlural(base) {
			if attested[cand] {
				return cand
			}
		}
		return base
	}
}
