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
	"strings"
	"testing"
)

const xrefIndex = "---\ntype: Index\ntitle: Index\n---\n\n# Index\n\n- [A](a.md)\n- [Tannin](wine/tannin.md)\n"

// xrefPlanFor builds a bundle with a.md holding body and wine/tannin.md titled
// Tannin, and plans the missing-xref fix.
func xrefPlanFor(t *testing.T, body string, extra map[string]string) (*Bundle, *XrefFixPlan) {
	t.Helper()
	files := map[string]string{
		"index.md":       xrefIndex,
		"a.md":           "---\ntype: Concept\ntitle: A\n---\n\n" + body,
		"wine/tannin.md": lintDoc("Concept", "Tannin", "Astringency."),
	}
	for k, v := range extra {
		files[k] = v
	}
	b := mkLintBundle(t, files)
	plan, err := PlanXrefFix(b, XrefFixOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return b, plan
}

func xrefNewBody(t *testing.T, plan *XrefFixPlan, src string) string {
	t.Helper()
	c, ok := plan.Content[src]
	if !ok {
		t.Fatalf("no planned content for %s; plan %+v", src, plan.Links)
	}
	s := string(c)
	return s[strings.Index(s, "\n---\n")+5:]
}

// Positive control (#411): two mentions, exactly one link, on the first.
func TestXrefFix_LinksFirstMentionOnly(t *testing.T) {
	_, plan := xrefPlanFor(t, "Tannin dries the palate. Later, tannin softens.\n", nil)
	if len(plan.Links) != 1 {
		t.Fatalf("want one link, got %+v", plan.Links)
	}
	got := xrefNewBody(t, plan, "a.md")
	want := "\n[Tannin](/wine/tannin.md) dries the palate. Later, tannin softens.\n"
	if got != want {
		t.Fatalf("body:\n got %q\nwant %q", got, want)
	}
	l := plan.Links[0]
	if l.Text != "Tannin" || l.Target != "wine/tannin.md" || l.Line != 6 {
		t.Fatalf("link %+v", l)
	}
}

// The matched text is kept as written, case included.
func TestXrefFix_KeepsMentionCase(t *testing.T) {
	_, plan := xrefPlanFor(t, "Soft tannin here.\n", nil)
	if got := xrefNewBody(t, plan, "a.md"); got != "\nSoft [tannin](/wine/tannin.md) here.\n" {
		t.Fatalf("body %q", got)
	}
}

// Negative controls (#411): code span, fenced code, existing link text, a
// footnote definition, and frontmatter are never linked. The first linkable
// mention after all of them is the one that gets the link.
func TestXrefFix_NeverLinksNonProse(t *testing.T) {
	cases := map[string]string{
		"code span":      "Run `tannin --x` first.\n\nThen Tannin.\n",
		"fenced code":    "```\nTannin\n```\n\nThen Tannin.\n",
		"link text":      "See [Tannin notes](https://example.com/t).\n\nThen Tannin.\n",
		"footnote def":   "A claim.[^1]\n\n[^1]: Tannin study, 2020.\n\nThen Tannin.\n",
		"footnote ref":   "A claim [^tannin].\n\nThen Tannin.\n\n[^tannin]: Source.\n",
		"bare url":       "See https://example.com/tannin for more.\n\nThen Tannin.\n",
		"autolink":       "See <https://example.com/tannin>.\n\nThen Tannin.\n",
		"html comment":   "<!-- Tannin -->\n\nThen Tannin.\n",
		"image alt":      "![Tannin chart](chart.png)\n\nThen Tannin.\n",
		"reference text": "See [Tannin][t].\n\nThen Tannin.\n\n[t]: https://example.com\n",
		"ref definition": "[tannin]: https://example.com/tannin\n\nThen Tannin.\n\nSee [the source][tannin].\n",
		"indented code":  "Example config:\n\n    level: Tannin\n\nThen Tannin.\n",
		"tab code":       "Example config:\n\n\tlevel: Tannin\n\nThen Tannin.\n",
		"pre block":      "<pre>\nmeasure Tannin\n</pre>\n\nThen Tannin.\n",
		"pre inline":     "Output: <pre class=\"x\">Tannin\nlevels</pre>\n\nThen Tannin.\n",
		// Left as plain text by the parser, so only the bracket and URL masks
		// keep a link out of them.
		"non-linkified url":  "Copy s3://bucket/tannin first.\n\nThen Tannin.\n",
		"unresolved ref":     "See [Tannin][nope] here.\n\nThen Tannin.\n",
		"unresolved bracket": "A [draft about Tannin] note.\n\nThen Tannin.\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, plan := xrefPlanFor(t, body, nil)
			if len(plan.Links) != 1 {
				t.Fatalf("want one link, got %+v (skipped %+v)", plan.Links, plan.Skipped)
			}
			if plan.Links[0].Before != "Then Tannin." {
				t.Fatalf("linked the wrong mention: %+v", plan.Links[0])
			}
		})
	}
}

// Named repros from review: each once planned a link inside code.
func TestXrefFix_NeverLinksCodeRepros(t *testing.T) {
	cases := map[string]string{
		"indented code (F1)":            "Example config:\n\n    cluster: Tannin\n\nThen Tannin.\n",
		"pre body (F1)":                 "<pre>\ndeploy to Tannin\n</pre>\n\nThen Tannin.\n",
		"quoted indented code (F3)":     "> quote\n>\n>     code Tannin\n\nThen Tannin.\n",
		"inline html code element (F4)": "Use <code>Tannin</code> here.\n\nThen Tannin.\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, plan := xrefPlanFor(t, body, nil)
			if len(plan.Links) != 1 || plan.Links[0].Before != "Then Tannin." {
				t.Fatalf("want one link on the prose mention, got %+v (skipped %+v)", plan.Links, plan.Skipped)
			}
		})
	}
}

// xrefCodeForms are bodies holding "Tannin" only inside one code form: block
// forms open with a paragraph and a blank line so an indented block is code.
// The tab form uses two tabs so it stays code under every container prefix
// (a tab after a container marker counts only to the next tab stop).
var xrefCodeForms = map[string][]string{
	"indented 4-space": {"Intro:", "", "    level Tannin"},
	"tab":              {"Intro:", "", "		level Tannin"},
	"fenced backticks": {"```", "Tannin", "```"},
	"fenced tildes":    {"~~~", "Tannin", "~~~"},
	"pre block":        {"<pre>", "measure Tannin", "</pre>"},
	"inline pre":       {"Out: <pre>Tannin</pre> done."},
	"code element":     {"Use <code>Tannin</code> here."},
	"kbd element":      {"Press <kbd>Tannin</kbd> now."},
	"samp element":     {"Got <samp>Tannin</samp> back."},
	"tt element":       {"Old <tt>Tannin</tt> style."},
	"var element":      {"Set <var>Tannin</var> first."},
	"upper CODE":       {"Use <CODE>Tannin</CODE> here."},
	"nested in code":   {"Use <code>x *Tannin* y</code> here."},
	"html anchor":      {`See <a href="https://example.com">Tannin</a> here.`},
	"backtick span":    {"Use `Tannin` here."},
	"html block":       {"<div>", "Tannin", "</div>"},
	"html comment":     {"Text <!-- Tannin --> here."},
}

// xrefContainers wrap a form's lines: the first line gets first, the rest
// get cont (trailing spaces trimmed on a blank line).
var xrefContainers = map[string]struct{ first, cont string }{
	"top level":              {"", ""},
	"blockquote":             {"> ", "> "},
	"list item":              {"-   ", "    "},
	"blockquote > list item": {"> -   ", ">     "},
	"list item > blockquote": {"-   > ", "    > "},
}

// Generated matrix: every code form in every container. No planned edit may
// land in the code, and the trailing top-level prose mention is the one linked.
func TestXrefFix_NeverLinksCodeMatrix(t *testing.T) {
	for fname, form := range xrefCodeForms {
		for cname, c := range xrefContainers {
			var lines []string
			for i, l := range form {
				p := c.cont
				if i == 0 {
					p = c.first
				}
				lines = append(lines, strings.TrimRight(p+l, " "))
			}
			body := strings.Join(lines, "\n") + "\n\nLater Tannin.\n"
			t.Run(fname+" in "+cname, func(t *testing.T) {
				_, plan := xrefPlanFor(t, body, nil)
				if len(plan.Links) != 1 || plan.Links[0].Before != "Later Tannin." {
					t.Fatalf("body %q: want one link on \"Later Tannin.\", got %+v (skipped %+v)", body, plan.Links, plan.Skipped)
				}
				got := xrefNewBody(t, plan, "a.md")
				if !strings.HasPrefix(got, "\n"+strings.Join(lines, "\n")+"\n") {
					t.Fatalf("code region changed: %q", got)
				}
			})
		}
	}
}

// Negative controls for the prose allowlist: an indented list continuation is
// prose, not an indented code block; a tag that merely starts with "pre"
// (<presigned>) opens no pre span; text inside other inline HTML (<span>,
// <em>) is prose; a mention in a quote, a list item, a heading, emphasis and a
// table cell is prose. Each mention still gets the link.
func TestXrefFix_CodeBlockMaskSparesProse(t *testing.T) {
	cases := map[string]struct{ body, before string }{
		"list continuation": {"- First item\n\n    Tannin dries the palate.\n", "    Tannin dries the palate."},
		"presigned tag":     {"Fetch the <presigned> url.\n\nThen Tannin.\n", "Then Tannin."},
		"span element":      {"A <span>Tannin</span> note.\n", "A <span>Tannin</span> note."},
		"em element":        {"An <em>old Tannin</em> note.\n", "An <em>old Tannin</em> note."},
		"self-closed br":    {"Line<br/>Tannin here.\n", "Line<br/>Tannin here."},
		"blockquote":        {"> Tannin dries.\n", "> Tannin dries."},
		"nested list":       {"- a\n  - Tannin dries.\n", "  - Tannin dries."},
		"heading":           {"## About Tannin\n", "## About Tannin"},
		"emphasis":          {"Very *dry Tannin* here.\n", "Very *dry Tannin* here."},
		"strikethrough":     {"Very ~~dry Tannin~~ here.\n", "Very ~~dry Tannin~~ here."},
		"table cell":        {"| a | b |\n|---|---|\n| x | Tannin |\n", "| x | Tannin |"},
		"after closed code": {"Use <code>x</code> then Tannin.\n", "Use <code>x</code> then Tannin."},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, plan := xrefPlanFor(t, c.body, nil)
			if len(plan.Links) != 1 || plan.Links[0].Before != c.before {
				t.Fatalf("want one link on %q, got %+v (skipped %+v)", c.before, plan.Links, plan.Skipped)
			}
		})
	}
}

// A title that appears only in frontmatter is not a mention: no finding, no
// edit.
func TestXrefFix_FrontmatterNeverLinked(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"index.md":       xrefIndex,
		"a.md":           "---\ntype: Concept\ntitle: A\ndescription: Tannin notes\ntags: [tannin]\n---\n\nNothing here.\n",
		"wine/tannin.md": lintDoc("Concept", "Tannin", "Astringency."),
	})
	plan, err := PlanXrefFix(b, XrefFixOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Links) != 0 || len(plan.Content) != 0 {
		t.Fatalf("frontmatter mention planned: %+v", plan.Links)
	}
}

// A pair whose only mentions sit where a link can't go is reported as
// skipped, and the source is left unchanged.
func TestXrefFix_OnlyUnlinkableMentionIsSkipped(t *testing.T) {
	_, plan := xrefPlanFor(t, "See https://example.com/tannin today.\n", nil)
	if len(plan.Links) != 0 || len(plan.Content) != 0 {
		t.Fatalf("planned %+v", plan.Links)
	}
	if len(plan.Skipped) != 1 || plan.Skipped[0].Target != "wine/tannin.md" {
		t.Fatalf("skipped %+v", plan.Skipped)
	}
}

// #419: a mention inside a legacy body `# Citations` entry (Appendix B,
// §12.1) is citation text, never linked. With no prose mention left, the pair
// is skipped and missing-xref still reports it.
func TestXrefFix_CitationOnlyMentionSkipped(t *testing.T) {
	cases := map[string]string{
		"bracket key":   "A claim.[1]\n\n# Citations\n\n[1] Tannin study, 2020. https://example.com/t\n",
		"bold key":      "A claim.\n\n## Citations\n\n- **[8]** Tannin Project. https://example.com/p\n",
		"ordered":       "A claim.\n\n# Citations\n\n1. Tannin Project. https://example.com/p\n",
		"wrapped entry": "A claim.\n\n# Citations\n\n[1] A long report on\n    Tannin and oak, 2021.\n",
		"group heading": "A claim.\n\n# Citations\n\n## Primary\n\n[1] Tannin study.\n",
		"legend line":   "A claim.\n\n# Citations\n\n[V] = Tannin verified\n\n[1] A study.\n",
		"crlf":          "A claim.\r\n\r\n# Citations\r\n\r\n[1] Tannin study.\r\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			b, plan := xrefPlanFor(t, body, nil)
			if len(plan.Links) != 0 || len(plan.Content) != 0 {
				t.Fatalf("linked a citation mention: %+v", plan.Links)
			}
			if len(plan.Skipped) != 1 || plan.Skipped[0].Target != "wine/tannin.md" {
				t.Fatalf("skipped %+v", plan.Skipped)
			}
			if fs := findingsFor(Lint(b, LintOptions{}), CheckMissingXref); len(fs) != 1 {
				t.Fatalf("want the finding still reported, got %+v", fs)
			}
		})
	}
}

// #419: a footnote definition (§4.2, §5.1), continuation lines included, is
// citation text too. proseBody already drops it, so it is never a finding and
// never linked.
func TestXrefFix_FootnoteDefinitionNeverLinked(t *testing.T) {
	b, plan := xrefPlanFor(t, "A claim.[^s1]\n\n[^s1]: Tannin study, 2020.\n    Tannin again, continued.\n", nil)
	if len(plan.Links) != 0 || len(plan.Content) != 0 || len(plan.Skipped) != 0 {
		t.Fatalf("planned %+v, skipped %+v", plan.Links, plan.Skipped)
	}
	if fs := findingsFor(Lint(b, LintOptions{}), CheckMissingXref); len(fs) != 0 {
		t.Fatalf("footnote text reported: %+v", fs)
	}
}

// #419: a citation mention followed by a prose mention links the prose one,
// and the citation entry stays byte for byte.
func TestXrefFix_CitationMentionFallsThroughToProse(t *testing.T) {
	body := "# Citations\n\n[1] Tannin study, 2020.\n\n# Notes\n\nTannin dries the palate.\n"
	_, plan := xrefPlanFor(t, body, nil)
	if len(plan.Links) != 1 || plan.Links[0].Before != "Tannin dries the palate." {
		t.Fatalf("want the prose mention linked, got %+v", plan.Links)
	}
	want := "\n# Citations\n\n[1] Tannin study, 2020.\n\n# Notes\n\n[Tannin](/wine/tannin.md) dries the palate.\n"
	if got := xrefNewBody(t, plan, "a.md"); got != want {
		t.Fatalf("body:\n got %q\nwant %q", got, want)
	}
}

// Negative control for #419: only the Citations section is passed over. A
// prose line that opens with a bracket token, a heading that merely contains
// the word, and the prose after the section still link.
func TestXrefFix_CitationSkipSparesProse(t *testing.T) {
	cases := map[string]struct{ body, before string }{
		"prose before section": {"Tannin first.\n\n# Citations\n\n[1] Tannin study.\n", "Tannin first."},
		"bracket outside":      {"[1] Tannin is not a citation here.\n", "...Tannin is not a citation here."},
		"citations in heading": {"# Citations policy\n\nTannin first.\n", "Tannin first."},
		"after section":        {"# Citations\n\n[1] A study.\n\n# Notes\n\nTannin first.\n", "Tannin first."},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, plan := xrefPlanFor(t, c.body, nil)
			if len(plan.Links) != 1 {
				t.Fatalf("want one link, got %+v (skipped %+v)", plan.Links, plan.Skipped)
			}
			if got := plan.Links[0].Before; !strings.HasSuffix(got, strings.TrimPrefix(c.before, "...")) {
				t.Fatalf("linked the wrong mention: %+v", plan.Links[0])
			}
		})
	}
}

// Negative control (#411): a node that already links the target is untouched,
// however many unlinked mentions it holds.
func TestXrefFix_AlreadyLinkedPairUntouched(t *testing.T) {
	_, plan := xrefPlanFor(t, "Tannin first. Later [the tannin node](wine/tannin.md).\n", nil)
	if len(plan.Links) != 0 || len(plan.Content) != 0 {
		t.Fatalf("already-linked pair planned: %+v", plan.Links)
	}
}

// The ignore list (.okf xref_ignore) keeps a common-word title out of both
// the check and the fix, case-insensitively.
func TestXrefFix_IgnoreList(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"index.md":       xrefIndex,
		"a.md":           lintDoc("Concept", "A", "The grain of the wood. Tannin too."),
		"wine/tannin.md": lintDoc("Concept", "Tannin", "Astringency."),
		"grain.md":       lintDoc("Concept", "Grain", "Loads data."),
	})
	plan, err := PlanXrefFix(b, XrefFixOptions{Ignore: []string{"GRAIN"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range plan.Links {
		if l.Target == "grain.md" {
			t.Fatalf("ignored title linked: %+v", l)
		}
	}
	if len(plan.Links) != 1 {
		t.Fatalf("want the Tannin link only, got %+v", plan.Links)
	}
	for _, f := range findingsFor(Lint(b, LintOptions{XrefIgnore: []string{"grain"}}), CheckMissingXref) {
		if strings.Contains(f.Message, "grain.md") {
			t.Fatalf("ignored title reported: %+v", f)
		}
	}
	// Control: without the ignore list the finding is there.
	found := false
	for _, f := range findingsFor(Lint(b, LintOptions{}), CheckMissingXref) {
		if strings.Contains(f.Message, "grain.md") {
			found = true
		}
	}
	if !found {
		t.Fatal("grain finding missing without the ignore list")
	}
}

// A mention joined into a longer identifier by -, _ or . is skipped for the
// next plain one (positive control); a / join, a sentence-final period and a
// possessive still link (negative controls).
func TestXrefFix_SkipsJoinedIdentifiers(t *testing.T) {
	cases := map[string]struct{ body, wantBefore string }{
		"hyphen before":   {"The gke-labs org. Later GKE.\n", "The gke-labs org. Later GKE."},
		"hyphen after":    {"Use tannin-free oak. Then Tannin.\n", "Use tannin-free oak. Then Tannin."},
		"dot join":        {"See podsnapshot.tannin.io first. Then Tannin.\n", "See podsnapshot.tannin.io first. Then Tannin."},
		"slash links":     {"See kubernetes-sigs/tannin today.\n", "See kubernetes-sigs/tannin today."},
		"sentence period": {"All about Tannin. Done.\n", "All about Tannin. Done."},
		"possessive":      {"Tannin's role.\n", "Tannin's role."},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			extra := map[string]string{"gke.md": lintDoc("Concept", "GKE", "x")}
			_, plan := xrefPlanFor(t, c.body, extra)
			var got []XrefLink
			for _, l := range plan.Links {
				if l.Source == "a.md" {
					got = append(got, l)
				}
			}
			if len(got) != 1 || got[0].Before != c.wantBefore {
				t.Fatalf("links %+v", got)
			}
			after := got[0].After
			for _, bad := range []string{"gke-labs](", "](/wine/tannin.md)-free", "](/wine/tannin.md).io"} {
				if strings.Contains(after, bad) {
					t.Fatalf("linked a joined identifier: %q", after)
				}
			}
			switch name {
			case "hyphen before":
				if !strings.HasSuffix(after, "Later [GKE](/gke.md).") {
					t.Fatalf("after %q", after)
				}
			case "slash links":
				if !strings.Contains(after, "kubernetes-sigs/[tannin](/wine/tannin.md)") {
					t.Fatalf("after %q", after)
				}
			}
		})
	}
}

// Overlapping titles: the longer one wins the span, and the shorter one takes
// its next free mention.
func TestXrefFix_LongerTitleWinsOverlap(t *testing.T) {
	_, plan := xrefPlanFor(t, "Claude Code uses Claude. Claude again.\n", map[string]string{
		"cc.md":     lintDoc("Concept", "Claude Code", "Tool."),
		"claude.md": lintDoc("Concept", "Claude", "Model."),
	})
	got := xrefNewBody(t, plan, "a.md")
	want := "\n[Claude Code](/cc.md) uses [Claude](/claude.md). Claude again.\n"
	if got != want {
		t.Fatalf("body:\n got %q\nwant %q", got, want)
	}
}

// Destination form follows the bundle: file-relative links in the majority
// give a file-relative destination; every URL resolves to its target.
func TestXrefFix_DestinationFollowsBundleForm(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"index.md":       xrefIndex,
		"notes/a.md":     lintDoc("Concept", "A", "See [b](b.md) and [c](../c.md). Tannin."),
		"notes/b.md":     lintDoc("Concept", "B", "x"),
		"c.md":           lintDoc("Concept", "C", "x"),
		"wine/tannin.md": lintDoc("Concept", "Tannin", "Astringency."),
	})
	plan, err := PlanXrefFix(b, XrefFixOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Links) != 1 || plan.Links[0].URL != "../wine/tannin.md" {
		t.Fatalf("want ../wine/tannin.md, got %+v", plan.Links)
	}
	if r := b.ResolveLink("notes/a.md", plan.Links[0].URL); r.Path != "wine/tannin.md" {
		t.Fatalf("URL resolves to %q", r.Path)
	}
}

// Idempotent (#411): applying the plan and planning again plans nothing, and
// lint then reports no missing-xref for the pair.
func TestXrefFix_SecondRunChangesNothing(t *testing.T) {
	b, plan := xrefPlanFor(t, "Tannin dries. Tannin again.\n", nil)
	for src, c := range plan.Content {
		if err := os.WriteFile(filepath.Join(b.Root, src), c, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b2, err := Load(b.Root)
	if err != nil {
		t.Fatal(err)
	}
	if fs := findingsFor(Lint(b2, LintOptions{}), CheckMissingXref); len(fs) != 0 {
		t.Fatalf("missing-xref after fix: %+v", fs)
	}
	again, err := PlanXrefFix(b2, XrefFixOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Links) != 0 || len(again.Content) != 0 {
		t.Fatalf("second plan not empty: %+v", again.Links)
	}
}

// The fix and the check share one detector: every finding is either planned
// or skipped, never silently dropped.
func TestXrefFix_PlanCoversEveryFinding(t *testing.T) {
	b, plan := xrefPlanFor(t, "Tannin. See https://x.test/claude-code. Claude Code.\n", map[string]string{
		"cc.md": lintDoc("Concept", "Claude Code", "Tool."),
	})
	fs := findingsFor(Lint(b, LintOptions{}), CheckMissingXref)
	if got := len(plan.Links) + len(plan.Skipped); got != len(fs) {
		t.Fatalf("links+skipped = %d, findings = %d", got, len(fs))
	}
}

// A CRLF body is spliced in place: other bytes, line endings included, stay.
func TestXrefFix_CRLFPreserved(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"index.md":       xrefIndex,
		"a.md":           "---\r\ntype: Concept\r\ntitle: A\r\n---\r\n\r\nTannin here.\r\nNext line.\r\n",
		"wine/tannin.md": lintDoc("Concept", "Tannin", "Astringency."),
	})
	plan, err := PlanXrefFix(b, XrefFixOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := "---\r\ntype: Concept\r\ntitle: A\r\n---\r\n\r\n[Tannin](/wine/tannin.md) here.\r\nNext line.\r\n"
	if got := string(plan.Content["a.md"]); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestXrefIgnoreFromSidecar(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".okf"), []byte("xref_ignore: [grain, 'Baseline', Codex]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := XrefIgnoreFromSidecar(dir)
	if strings.Join(got, "|") != "grain|Baseline|Codex" {
		t.Fatalf("got %q", got)
	}
	if XrefIgnoreFromSidecar(t.TempDir()) != nil {
		t.Fatal("no sidecar should give nil")
	}
}

func TestLineWindow(t *testing.T) {
	line := strings.Repeat("a", 100) + " Tannin " + strings.Repeat("b", 100)
	s := strings.Index(line, "Tannin")
	before, after := lineWindow(line, s, s+6, "[Tannin](/t.md)")
	if !strings.HasPrefix(before, "...") || !strings.HasSuffix(before, "...") {
		t.Fatalf("before not cut: %q", before)
	}
	if !strings.Contains(after, " [Tannin](/t.md) ") {
		t.Fatalf("after %q", after)
	}
}

// The fix reads the same detector as the check: a title quoted only in the
// label of an in-bundle link is no finding, so it is neither linked nor listed
// as skipped. The external-label pair is still a finding the fix cannot link.
func TestXrefFix_InBundleLabelIsNoFinding(t *testing.T) {
	extra := map[string]string{"b.md": "---\ntype: Concept\ntitle: Oak and Tannin\n---\n\nBarrels.\n"}
	_, plan := xrefPlanFor(t, "See [Oak and Tannin](b.md).\n", extra)
	if len(plan.Links) != 0 || len(plan.Skipped) != 0 {
		t.Fatalf("in-bundle label: links %+v skipped %+v", plan.Links, plan.Skipped)
	}
	_, plan = xrefPlanFor(t, "See [Tannin](https://example.com/t).\n", nil)
	if len(plan.Links) != 0 || len(plan.Skipped) != 1 || plan.Skipped[0].Target != "wine/tannin.md" {
		t.Fatalf("external label: links %+v skipped %+v", plan.Links, plan.Skipped)
	}
}
