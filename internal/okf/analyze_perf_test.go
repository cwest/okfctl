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
	"encoding/json"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// proseBody and timeSensitiveMarkers skip work whose trigger text is absent.
// That is a speed-up, never a change in output. The reference versions below
// are the plain regex forms they replaced; every test here pins the fast form
// to them byte for byte.

func proseBodyReference(n *Node) string {
	body := n.Body
	if s, ok := splitFrontmatter([]byte(body)); ok {
		body = string(s.body)
	}
	body = fencedCodeRe.ReplaceAllString(body, " ")
	body = inlineCodeRe.ReplaceAllString(body, " ")
	body = proseFootnoteDefRe.ReplaceAllString(body, " ")
	body = refLinkDefRe.ReplaceAllString(body, " ")
	body = mdLinkStripRe.ReplaceAllString(body, "$1")
	body = autolinkRe.ReplaceAllString(body, " ")
	return body
}

func timeSensitiveMarkersReference(body string) []string {
	matches := timeSensitiveRe.FindAllString(body, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range matches {
		k := strings.ToLower(m)
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// proseEdgeBodies are the shapes that could make a skip unsound: a trigger
// that only appears after an earlier pass rewrites the text, partial triggers,
// and each pass on its own.
var proseEdgeBodies = []string{
	"",
	"plain prose with no markup at all",
	"```go\ncode\n```",
	"~~~\ncode\n~~~ after",
	"``not a fence`` and `inline`",
	"two backticks `` only",
	"a single ` backtick",
	"[^1]: a footnote definition\n    continued\n",
	"[^ not a footnote",
	"[label]: https://example.com \"Title\"\n",
	"]: stray",
	"[text](https://example.com/latest) and ![alt](/img.png)",
	"](stray",
	"<https://example.com/x> and <http://y>",
	"<http not closed",
	// A link strip that exposes an autolink trigger: `<` + `[http://x](y)`
	// becomes `<http://x` + `>`.
	"<[http://x](y)>",
	"<[https://x/today](y)> tail",
	// A fence removal that leaves `]` and `(` on either side of the space.
	"[a]```x```(b)",
	"`[`](x)",
	"---\ntype: Concept\n---\nbody [link](u) `c`",
	"---\nnot closed\nbody `x`",
	"[^a]: one\n[b]: http://u\n[c](d) <https://e> `f` ```g```",
	"\r\n```\r\ncode\r\n```\r\n",
	"ſ ſtrange ẞ unicode [ü](ö) `ä`",
}

func TestProseBody_EqualsRegexReference(t *testing.T) {
	for _, body := range proseEdgeBodies {
		n := &Node{Body: body}
		if got, want := proseBody(n), proseBodyReference(n); got != want {
			t.Errorf("body %q:\n got  %q\n want %q", body, got, want)
		}
	}
}

// A seeded random sweep over the trigger alphabet: short bodies built from
// every token a pass keys on, so trigger-after-rewrite cases arise by chance.
func TestProseBody_RandomSweepEqualsRegexReference(t *testing.T) {
	tokens := []string{"`", "```", "~~~", "[", "]", "(", ")", "^", ":", "<", ">", "http://", "https://",
		"!", "\n", "    ", "\t", " ", "a", "latest", "x", "---\n", "\"t\"", "'t'"}
	r := rand.New(rand.NewSource(387))
	for i := 0; i < 20000; i++ {
		var sb strings.Builder
		for j := r.Intn(24); j >= 0; j-- {
			sb.WriteString(tokens[r.Intn(len(tokens))])
		}
		n := &Node{Body: sb.String()}
		if got, want := proseBody(n), proseBodyReference(n); got != want {
			t.Fatalf("body %q:\n got  %q\n want %q", n.Body, got, want)
		}
	}
}

func TestTimeSensitiveMarkers_EqualsRegexReference(t *testing.T) {
	bodies := []string{
		"", "nothing here", "the LATEST release", "Latest and latest and LaTeSt",
		"currently current", "as of today", "As Of 2026", "asof", "recently", "Today",
		"this year", "This  year", "deprecated beta preview", "Roadmap upcoming PRICING",
		"version 2", "Version x", "version 10.1", "versions 2", "subversion 2",
		"nonlatest", "latest_x", "x_latest", "betamax", "alphabeta",
		// (?i) folds s to ſ (U+017F) and k to K (U+212A); the regex matches
		// these spellings, so the prefilter must not drop them.
		"lateſt", "aſ of", "recently ſ", "thiſ year", "verſion 3",
		"\u212A latest", "İstanbul today", "ÀLATEST", "日本 current",
		// The scan runs per line: a marker split by a newline must stay
		// unmatched, and one at a line edge must still match.
		"as\nof", "this\nyear", "version\n2", "late\nst", "x\nlatest\ny", "latest\n", "\ntoday",
		"a\n\nb current\r\nbeta\r", "xlatest\nlatestx\n_latest",
	}
	for _, b := range bodies {
		if got, want := timeSensitiveMarkers(b), timeSensitiveMarkersReference(b); !reflect.DeepEqual(got, want) {
			t.Errorf("body %q: got %q, want %q", b, got, want)
		}
	}
}

func TestTimeSensitiveMarkers_RandomSweepEqualsRegexReference(t *testing.T) {
	tokens := []string{"latest", "LATEST", "lateſt", "current", "as", " ", "of", "as of", "today", "this", "year",
		"deprecated", "beta", "preview", "roadmap", "upcoming", "pricing", "version", "Version", "2", "x", "_",
		"ſ", "\u212A", "İ", "é", "\n", "\n", "\r\n", "recently"}
	r := rand.New(rand.NewSource(388))
	for i := 0; i < 20000; i++ {
		var sb strings.Builder
		for j := r.Intn(12); j >= 0; j-- {
			sb.WriteString(tokens[r.Intn(len(tokens))])
		}
		b := sb.String()
		if got, want := timeSensitiveMarkers(b), timeSensitiveMarkersReference(b); !reflect.DeepEqual(got, want) {
			t.Fatalf("body %q: got %q, want %q", b, got, want)
		}
	}
}

// Every bundle the repo ships as a fixture: proseBody agrees with the
// reference on every node, and Analyze agrees with a serial run of the
// reference freshness pass.
func TestProseBody_FixturesEqualRegexReference(t *testing.T) {
	roots := fixtureBundleRoots(t)
	if len(roots) == 0 {
		t.Fatal("no fixture bundles found")
	}
	for _, root := range roots {
		b, err := Load(root)
		if err != nil {
			continue // a fixture that fails to load is not a prose case
		}
		assertProseAgrees(t, root, b)
	}
}

// With -diff-corpus <bundle dir> (diff_corpus_test.go), the same differential
// runs over a real corpus, which holds shapes no fixture anticipated.
func TestProseBody_CorpusEqualsRegexReference(t *testing.T) {
	b := loadDiffCorpus(t)
	if b == nil {
		t.Skip("pass -diff-corpus <bundle dir>")
	}
	assertProseAgrees(t, *diffCorpus, b)
	t.Logf("%s: %d nodes agree", *diffCorpus, len(b.Nodes))
}

func assertProseAgrees(t *testing.T, root string, b *Bundle) {
	t.Helper()
	for p, n := range b.Nodes {
		got, want := proseBody(n), proseBodyReference(n)
		if got != want {
			t.Errorf("%s/%s: proseBody differs from the regex reference", root, p)
			continue
		}
		if g, w := timeSensitiveMarkers(got), timeSensitiveMarkersReference(want); !reflect.DeepEqual(g, w) {
			t.Errorf("%s/%s: markers %q, reference %q", root, p, g, w)
		}
	}
	opts := DefaultAnalyzeOptions().withDefaults()
	got := analyzeFreshness(b, opts, proseBodies(b))
	want := analyzeFreshnessReference(b, opts)
	gj, _ := json.Marshal(got)
	wj, _ := json.Marshal(want)
	if string(gj) != string(wj) {
		t.Errorf("%s: parallel freshness differs from the serial reference\n got  %s\n want %s", root, gj, wj)
	}
	gc, _ := json.Marshal(analyzeCoverage(b, opts, proseBodies(b)))
	wc, _ := json.Marshal(analyzeCoverageReference(b, opts))
	if string(gc) != string(wc) {
		t.Errorf("%s: parallel coverage differs from the serial reference\n got  %s\n want %s", root, gc, wc)
	}
}

// analyzeCoverageReference is the serial coverage pass the parallel one
// replaced.
func analyzeCoverageReference(b *Bundle, opts AnalyzeOptions) CoverageReport {
	out := CoverageReport{}
	for _, p := range sortedNodePaths(b) {
		n := b.Nodes[p]
		for _, tgt := range danglingTargets(b, p, n) {
			out.DanglingLinks = append(out.DanglingLinks, DanglingLink{From: p, Target: tgt})
		}
		for _, f := range danglingPathFields(b, p, n) {
			out.DanglingLinks = append(out.DanglingLinks, DanglingLink{From: p, Target: f.Value, Field: f.Field})
		}
		if bl := bodyLineCount(n.Body); bl < opts.ThinLines {
			out.ThinNodes = append(out.ThinNodes, ThinNode{Path: p, BodyLines: bl})
		}
		switch b.SourceCitations(p) {
		case 0:
			out.Uncited = append(out.Uncited, AnalyzeNodeRef{Path: p})
		case 1:
			out.SingleCitation = append(out.SingleCitation, AnalyzeNodeRef{Path: p})
		}
	}
	for _, f := range lintCoverageGaps(b, opts.CoverageThreshold) {
		out.KnownGaps = append(out.KnownGaps, f.Message)
	}
	sort.Strings(out.KnownGaps)
	return out
}

// analyzeFreshnessReference is the serial freshness pass the parallel one
// replaced, kept to pin report order and content.
func analyzeFreshnessReference(b *Bundle, opts AnalyzeOptions) FreshnessReport {
	out := FreshnessReport{}
	now := nowUTC()
	gate := opts.TimeSensitiveFraction * float64(opts.AgingDays)
	for _, p := range sortedNodePaths(b) {
		n := b.Nodes[p]
		if n.IsStale(now) {
			sn := StaleAfterNode{Path: p, Malformed: n.StaleAfterMalformed()}
			if sn.Malformed {
				sn.StaleAfter = scalarString(n.Frontmatter["stale_after"])
			} else {
				sn.StaleAfter = frontmatterTimeString(n.Frontmatter["stale_after"])
			}
			out.StaleAfter = append(out.StaleAfter, sn)
		}
		basisStr, basisTime, dated := freshnessBasis(n)
		var agePtr *int
		if dated {
			age := int(now.Sub(basisTime).Hours() / 24)
			agePtr = &age
			if age > opts.AgingDays {
				out.Aging = append(out.Aging, AgingNode{Path: p, AgeDays: agePtr, Basis: basisStr})
			}
		} else {
			out.Aging = append(out.Aging, AgingNode{Path: p, AgeDays: nil, Basis: "(none)"})
		}
		if markers := timeSensitiveMarkersReference(proseBodyReference(n)); len(markers) > 0 {
			if agePtr == nil || float64(*agePtr) >= gate {
				out.TimeSensitive = append(out.TimeSensitive, TimeSensitiveNode{Path: p, AgeDays: agePtr, Markers: markers})
			}
		}
	}
	out.Stale = out.Aging
	return out
}

// fixtureBundleRoots returns every directory under the repo's testdata and
// conformance trees that holds an index.md or a .md concept file.
func fixtureBundleRoots(t *testing.T) []string {
	t.Helper()
	var roots []string
	for _, top := range []string{"../../testdata", "../../conformance/cases", "testdata"} {
		_ = filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			ents, _ := os.ReadDir(p)
			for _, e := range ents {
				if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
					roots = append(roots, p)
					break
				}
			}
			return nil
		})
	}
	return roots
}

// A synthetic bundle shaped like a real knowledge base: prose with
// time-sensitive words, links, code, footnotes, and reference definitions.
func writeAnalyzeBenchBundle(tb testing.TB, dir string, n int) {
	tb.Helper()
	r := rand.New(rand.NewSource(1))
	words := strings.Fields("knowledge format bundle graph link source verify concept tannin acidity " +
		"search index status draft stable review curator schema export render page node edge the a of and " +
		"latest current today roadmap pricing beta Version")
	for i := 0; i < n; i++ {
		var sb strings.Builder
		fmt.Fprintf(&sb, "---\ntype: Concept\ntitle: Node %05d %s\ntags: [%s, t%d]\nmodified: 2025-%02d-%02d\n",
			i, words[i%len(words)], words[(i+3)%len(words)], i%40, 1+i%12, 1+i%28)
		if i%3 == 0 {
			fmt.Fprintf(&sb, "sources:\n  - id: s1\n    resource: https://example.com/%d\n    title: Example\n", i)
		}
		fmt.Fprintf(&sb, "---\n\n# Node %05d\n\n", i)
		for p := 0; p < 30; p++ {
			for w := 0; w < 60; w++ {
				sb.WriteString(words[r.Intn(len(words))])
				sb.WriteByte(' ')
				switch r.Intn(40) {
				case 0:
					fmt.Fprintf(&sb, "[Node %05d](/d%d/n%05d.md) ", r.Intn(n), r.Intn(8), r.Intn(n))
				case 1:
					sb.WriteString("`inline code` ")
				case 2:
					sb.WriteString("<https://example.com/x> ")
				case 3:
					sb.WriteString("[^s1] ")
				}
			}
			sb.WriteString("\n\n")
			if p%10 == 9 {
				sb.WriteString("```go\nfmt.Println(\"latest\")\n```\n\n")
			}
		}
		sb.WriteString("[^s1]: Example source.\n[ref]: https://example.com/ref\n")
		full := filepath.Join(dir, fmt.Sprintf("d%d", i%8), fmt.Sprintf("n%05d.md", i))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(sb.String()), 0o644); err != nil {
			tb.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "index.md"), []byte("# Bench\n"), 0o644); err != nil {
		tb.Fatal(err)
	}
}

// BenchmarkAnalyze runs the whole report over a 2,000-node synthetic bundle,
// about the size of a 4x copy of a real knowledge base by node count.
func BenchmarkAnalyze(b *testing.B) {
	dir := b.TempDir()
	writeAnalyzeBenchBundle(b, dir, 2000)
	bundle, err := Load(dir)
	if err != nil {
		b.Fatal(err)
	}
	opts := DefaultAnalyzeOptions()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Analyze(bundle, opts)
	}
}

func BenchmarkProseBodies(b *testing.B) {
	dir := b.TempDir()
	writeAnalyzeBenchBundle(b, dir, 2000)
	bundle, err := Load(dir)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = proseBodies(bundle)
	}
}

func TestAnalyzeBenchBundle_Shape(t *testing.T) {
	dir := t.TempDir()
	writeAnalyzeBenchBundle(t, dir, 40)
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Nodes) != 40 {
		t.Fatalf("got %d nodes, want 40", len(b.Nodes))
	}
	rep := Analyze(b, DefaultAnalyzeOptions())
	if len(rep.Freshness.TimeSensitive) == 0 {
		t.Error("bench bundle produced no time-sensitive nodes; it would not exercise the marker path")
	}
}
