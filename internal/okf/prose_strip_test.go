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
	"math/rand"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Each linear scanner in prose_strip.go must return exactly what its regex's
// ReplaceAllString returns. The cases name the grammar edges of each pattern;
// the sweeps draw short bodies from that pattern's own alphabet so overlaps,
// unclosed openers, and adjacent matches come up by chance.

type stripCase struct {
	name   string
	re     *regexp.Regexp
	repl   string
	fn     func(string) string
	cases  []string
	tokens []string
}

var stripCases = []stripCase{
	{
		name: "fenced", re: fencedCodeRe, repl: " ", fn: stripFencedCode,
		cases: []string{
			"", "```", "``````", "```````", "````````", "```a```b```", "```a```b```c```",
			"~~~a~~~", "~~~a```b~~~", "```a~~~b```", "```a~~~b~~~c```", "~~~```~~~```",
			"x```\ny\n```z", "```unclosed ~~~ closed~~~", "~~~unclosed ``` closed```",
			"``` ~~~ ``` ~~~", "~~~ ``` ~~~ ```", "``~~~`~~~", "```\xff```", "ü```ö```ä",
			"```a``` ```b```", "a~~~~~~b", "~~~~", "~~~~~~~",
		},
		tokens: []string{"`", "``", "```", "~", "~~~", "a", "\n", " ", "\xff", "é"},
	},
	{
		name: "inline", re: inlineCodeRe, repl: " ", fn: stripInlineCode,
		cases: []string{
			"", "`", "``", "```", "`a`", "`a\nb`", "`a\n`b`", "a`b`c`d`e", "`\n`\n`",
			"``a``", "`ü`", "`\xff`", "x` `y", "`a`\n`b", "\n`",
		},
		tokens: []string{"`", "``", "a", "\n", " ", "\r", "é", "\xff"},
	},
	{
		name: "footnote", re: proseFootnoteDefRe, repl: " ", fn: stripFootnoteDefs,
		cases: []string{
			"", "[^1]:", "[^1]: x", "[^]: x", "[^ 1]: x", "[^1] : x", "[^1]:x\n    more\n\tmore\nend",
			"   [^1]: x", "    [^1]: x", "x [^1]: x", "a\n[^1]: x\n[^2]: y\n", "[^1]: x\n   three\n    four",
			"[^1]: x\n", "[^1]: x\n\n    after blank", "[^a\tb]: x", "[^a\rb]: x", "[^a\fb]: x", "[^ü]: x",
			"[^\xff]: x", "[^1]]: x", "[^[1]: x", "\n\n[^x]: y", "[^1]: a\n    b\n[^2]: c\n\tdd",
			"\r\n[^1]: x\r\n    y\r\n",
		},
		tokens: []string{"[^", "]", "]:", "1", " ", "   ", "    ", "\t", "\n", "\r", "x", "[", "^", ":", "\f", "é"},
	},
	{
		name: "links", re: mdLinkStripRe, repl: "$1", fn: stripMarkdownLinks,
		cases: []string{
			"", "[a](b)", "![a](b)", "!![a](b)", "[a] (b)", "[a](b", "[a]", "[[a](b)", "[a[b](c)",
			"[a]](b)", "[a](b)(c)", "[a](b))", "[](b)", "[a]()", "[a](\n)", "[a\n](b)", "[a](b)[c](d)",
			"[a](b)![c](d)", "!\n[a](b)", "x![a](b)y", "[a][b](c)", "[a](b [c](d))", "![a](b)!",
			"[ü](ö)", "[\xff](\xff)", "[a](b)!", "[x](y)![z](w)", "[a]((b))", "[a](b)](c)", "!",
			"[![img](src)](href)", "[a](<b>)",
		},
		tokens: []string{"[", "]", "(", ")", "!", "a", "b", "\n", " ", "](", "é", "\xff"},
	},
}

func TestProseStrippers_EqualRegex(t *testing.T) {
	for _, sc := range stripCases {
		for _, body := range sc.cases {
			if got, want := sc.fn(body), sc.re.ReplaceAllString(body, sc.repl); got != want {
				t.Errorf("%s %q:\n got  %q\n want %q", sc.name, body, got, want)
			}
		}
	}
}

func TestProseStrippers_RandomSweepEqualsRegex(t *testing.T) {
	for si, sc := range stripCases {
		r := rand.New(rand.NewSource(int64(400 + si)))
		for i := 0; i < 50000; i++ {
			var sb strings.Builder
			for j := r.Intn(20); j >= 0; j-- {
				sb.WriteString(sc.tokens[r.Intn(len(sc.tokens))])
			}
			body := sb.String()
			if got, want := sc.fn(body), sc.re.ReplaceAllString(body, sc.repl); got != want {
				t.Fatalf("%s %q:\n got  %q\n want %q", sc.name, body, got, want)
			}
		}
	}
}

// Every fixture bundle node body, raw (before the earlier proseBody passes),
// through each scanner: real markdown, not just the token alphabet.
func TestProseStrippers_FixtureBodiesEqualRegex(t *testing.T) {
	for _, root := range fixtureBundleRoots(t) {
		b, err := Load(root)
		if err != nil {
			continue
		}
		for p, n := range b.Nodes {
			for _, sc := range stripCases {
				if sc.fn(n.Body) != sc.re.ReplaceAllString(n.Body, sc.repl) {
					t.Errorf("%s/%s: %s scanner differs from its regex", root, p, sc.name)
				}
			}
		}
	}
}

// inlineLinkSpans must return exactly mdLinkRe's submatch indexes, the input
// scanRawLinks (and so the link graph, broken-link, and dangling-link checks)
// reads.
func TestInlineLinkSpans_EqualsRegex(t *testing.T) {
	links := stripCases[3]
	check := func(body string) {
		t.Helper()
		if got, want := inlineLinkSpans(body), mdLinkRe.FindAllStringSubmatchIndex(body, -1); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q:\n got  %v\n want %v", body, got, want)
		}
	}
	for _, body := range append(links.cases, "[a]()", "[a]()(b)", "[a[b]()", "[a]() [b](c)", "[]()") {
		check(body)
	}
	r := rand.New(rand.NewSource(410))
	for i := 0; i < 50000; i++ {
		var sb strings.Builder
		for j := r.Intn(20); j >= 0; j-- {
			sb.WriteString(links.tokens[r.Intn(len(links.tokens))])
		}
		check(sb.String())
	}
	for _, root := range fixtureBundleRoots(t) {
		b, err := Load(root)
		if err != nil {
			continue
		}
		for _, n := range b.Nodes {
			check(n.Body)
		}
	}
	if b := loadDiffCorpus(t); b != nil {
		for p, n := range b.Nodes {
			if !reflect.DeepEqual(inlineLinkSpans(n.Body), mdLinkRe.FindAllStringSubmatchIndex(n.Body, -1)) {
				t.Errorf("%s: inlineLinkSpans differs from mdLinkRe", p)
			}
			for _, sc := range stripCases {
				if sc.fn(n.Body) != sc.re.ReplaceAllString(n.Body, sc.repl) {
					t.Errorf("%s: %s scanner differs from its regex", p, sc.name)
				}
			}
		}
	}
}

func TestFindCitationsHead_EqualsRegex(t *testing.T) {
	bodies := []string{
		"", "# Citations", "## citations  ", "#Citations\n", "x\n### CITATIONS\ny", "# Citations x",
		" # Citations", "# Citationſ", "# CitationS\r", "Citations", "# Cit\nations", "#\tCitations\t",
		"# Sources\n\n# Citations\n- [a]", "# ĊITATIONS", "# CiTaTiOnS",
		"#\n\nCitations", "# Citations x\n# Citations\n", "x#Citations", "\n\n#  \r\n citations \n", "##\f\vCitations", "#Citationsx\n#citations",
	}
	for _, b := range bodies {
		if got, want := findCitationsHead(b), citationsHeadRe.FindStringIndex(b); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", b, got, want)
		}
	}
	tokens := []string{"#", "##", " ", "\t", "\n", "\r", "Citations", "citations", "CITATIONS", "ſ", "Citation", "s", "x"}
	r := rand.New(rand.NewSource(420))
	for i := 0; i < 20000; i++ {
		var sb strings.Builder
		for j := r.Intn(10); j >= 0; j-- {
			sb.WriteString(tokens[r.Intn(len(tokens))])
		}
		b := sb.String()
		if got, want := findCitationsHead(b), citationsHeadRe.FindStringIndex(b); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: got %v, want %v", b, got, want)
		}
	}
}

func TestRefDefMatches_EqualsRegex(t *testing.T) {
	check := func(body string) {
		t.Helper()
		if got, want := refDefMatches(body), refDefRe.FindAllStringSubmatchIndex(body, -1); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q:\n got  %v\n want %v", body, got, want)
		}
	}
	for _, b := range []string{
		"", "[a]: b", "[a]:b", "   [a]: b", "    [a]: b", "[a]: b \"t\"  ", "x\n[a]: b\n[c]:\td\n",
		"[a]: b\n", "\n[a]: b", "[a\n]: b", "[^1]: note", "[a]:  \n", "[a]: b\r\n[c]: d\r", "[]: b",
		"[a]]: b", "[a]: ü", "[a]: \xff", "text ]: x\n[a]: b",
	} {
		check(b)
	}
	tokens := []string{"[", "]", "]:", ":", " ", "   ", "\t", "\n", "\r", "a", "b", "^", "\"t\"", "é"}
	r := rand.New(rand.NewSource(430))
	for i := 0; i < 50000; i++ {
		var sb strings.Builder
		for j := r.Intn(16); j >= 0; j-- {
			sb.WriteString(tokens[r.Intn(len(tokens))])
		}
		check(sb.String())
	}
	for _, root := range fixtureBundleRoots(t) {
		b, err := Load(root)
		if err != nil {
			continue
		}
		for _, n := range b.Nodes {
			check(n.Body)
		}
	}
	if b := loadDiffCorpus(t); b != nil {
		for p, n := range b.Nodes {
			if !reflect.DeepEqual(refDefMatches(n.Body), refDefRe.FindAllStringSubmatchIndex(n.Body, -1)) {
				t.Errorf("%s: refDefMatches differs from refDefRe", p)
			}
		}
	}
}

func TestFindCitationsHead_BundlesEqualRegex(t *testing.T) {
	check := func(root string, b *Bundle) {
		for p, n := range b.Nodes {
			if got, want := findCitationsHead(n.Body), citationsHeadRe.FindStringIndex(n.Body); !reflect.DeepEqual(got, want) {
				t.Errorf("%s/%s: got %v, want %v", root, p, got, want)
			}
		}
	}
	for _, root := range fixtureBundleRoots(t) {
		if b, err := Load(root); err == nil {
			check(root, b)
		}
	}
	if b := loadDiffCorpus(t); b != nil {
		check(*diffCorpus, b)
	}
}
