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

package cmd

import (
	"encoding/xml"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/cwest/okfctl/internal/explorer"
	"github.com/cwest/okfctl/internal/okf"
)

// graphML emits GraphML 1.0 (http://graphml.graphdrawing.org/xmlns) for a
// Graph. Every field the JSON form carries on a node is declared as a node
// <key>, read off okf.GraphNode's json tags so a new field can't drop out of
// one format. Node and edge order is BuildGraph's (nodes by path, edges by
// from then to), so an unchanged bundle exports the same bytes every time.
// Every value passes through xml.EscapeText. Edges get positional ids
// (e0, e1, ...) because a note that links to the same target twice yields two
// identical edges, and GraphML ids must be unique.
func graphML(g okf.Graph) string {
	type field struct {
		name, typ string
		index     int
	}
	rt := reflect.TypeFor[okf.GraphNode]()
	fields := make([]field, 0, rt.NumField())
	for i := range rt.NumField() {
		f := rt.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		typ := "string"
		switch f.Type.Kind() {
		case reflect.Bool:
			typ = "boolean"
		case reflect.Int, reflect.Int64:
			typ = "long"
		}
		fields = append(fields, field{name: name, typ: typ, index: i})
	}

	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	sb.WriteString(`<graphml xmlns="http://graphml.graphdrawing.org/xmlns">` + "\n")
	for _, f := range fields {
		fmt.Fprintf(&sb, "  <key id=\"%s\" for=\"node\" attr.name=\"%s\" attr.type=\"%s\"/>\n",
			xmlEscape(f.name), xmlEscape(f.name), f.typ)
	}
	sb.WriteString(`  <graph id="okf" edgedefault="directed">` + "\n")
	for _, n := range g.Nodes {
		fmt.Fprintf(&sb, "    <node id=\"%s\">\n", xmlEscape(n.Path))
		v := reflect.ValueOf(n)
		for _, f := range fields {
			fmt.Fprintf(&sb, "      <data key=\"%s\">%s</data>\n", xmlEscape(f.name), xmlEscape(graphMLValue(v.Field(f.index))))
		}
		sb.WriteString("    </node>\n")
	}
	for i, e := range g.Edges {
		fmt.Fprintf(&sb, "    <edge id=\"e%d\" source=\"%s\" target=\"%s\"/>\n", i, xmlEscape(e.From), xmlEscape(e.To))
	}
	sb.WriteString("  </graph>\n</graphml>\n")
	return sb.String()
}

// graphMLValue renders one node field the way GraphML's attr.type reads it.
func graphMLValue(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	default:
		return v.String()
	}
}

// xmlEscape escapes s for XML text or a double-quoted attribute value.
func xmlEscape(s string) string {
	var sb strings.Builder
	// EscapeText writes to a strings.Builder, which never returns an error.
	_ = xml.EscapeText(&sb, []byte(s))
	return sb.String()
}

// The HTML export is the serve page with its graph read swapped for an
// inlined data element and its live-reload block removed. These are the exact strings swapped; graphHTML refuses
// to build a page if the embedded asset stops carrying the anchor once.
//
// The element holds the compact explorer payload (explorer.CompactGraph, the
// bytes serve sends at /api/graph), and htmlInlineLoad expands it in the
// page to the {nodes, edges} shape /graph.json has, every duplicate edge
// included, so the page draws exactly what serve draws from a fraction of the
// bytes.
const (
	htmlFetchAnchor = "fetch('/graph.json').then(r => r.json())"
	htmlInlineLoad  = "Promise.resolve(JSON.parse(document.getElementById('okfctl-graph-data').textContent))" +
		".then(c => ({nodes: c.p.map((p, i) => ({path: p, title: c.t[i], type: c.types[c.ty[i]], " +
		"neighborhood: c.hoods[c.h[i]], orphan: c.o[i] === 1})), " +
		"edges: c.m.flatMap((n, k) => Array.from({length: n}, () => ({from: c.p[c.e[2 * k]], to: c.p[c.e[2 * k + 1]]})))}))"
	htmlScriptOpen = "<script>"
	// htmlLiveBegin and htmlLiveEnd mark the page's live-reload poll of
	// /api/version. The export has no server to ask, so graphHTML cuts the
	// block out, markers included.
	htmlLiveBegin = "// live:begin\n"
	htmlLiveEnd   = "// live:end\n"
)

// graphHTML builds one self-contained page: the embedded serve visualizer
// (indexHTML, the same bytes serve writes) with the compact graph payload
// inlined in a <script type="application/json"> element and the page's fetch
// of /graph.json replaced by a read and expansion of that element. It opens
// from file:// or any subpath of a static host, with no network request. Go's
// JSON encoder writes <, >, and & as \u003c, \u003e, and \u0026, so no title
// can close the element (</script) or open a comment (<!--). serve's own page
// is never touched; the swap happens on a copy.
func graphHTML(g okf.Graph) (string, error) {
	page := string(indexHTML)
	if strings.Count(page, htmlFetchAnchor) != 1 || !strings.Contains(page, htmlScriptOpen) {
		return "", fmt.Errorf("embedded visualizer no longer loads /graph.json the way the html export expects")
	}
	begin, end := strings.Index(page, htmlLiveBegin), strings.Index(page, htmlLiveEnd)
	if begin < 0 || end < begin || strings.Count(page, htmlLiveBegin) != 1 {
		return "", fmt.Errorf("embedded visualizer no longer marks its live-reload block the way the html export expects")
	}
	page = page[:begin] + page[end+len(htmlLiveEnd):]
	raw, err := explorer.CompactJSON(g)
	if err != nil {
		return "", fmt.Errorf("marshal compact graph: %w", err)
	}
	data := string(raw)
	if strings.ContainsAny(data, "<>&") {
		return "", fmt.Errorf("graph JSON carries an unescaped <, >, or &; refusing to inline it in a script element")
	}
	page = strings.Replace(page, htmlFetchAnchor, htmlInlineLoad, 1)
	page = strings.Replace(page, htmlScriptOpen,
		`<script id="okfctl-graph-data" type="application/json">`+data+"</script>\n"+htmlScriptOpen, 1)
	return page, nil
}
