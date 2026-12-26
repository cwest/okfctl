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
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/explorer"
	"github.com/cwest/okfctl/internal/okf"
)

// hostileTitle carries every character that can break out of an XML
// attribute or an HTML script element.
const hostileTitle = `Tag <&"> '</script><script>alert(1)</script><!--`

// writeHostileGraphFixture is writeGraphFixture plus a node whose title and
// path need escaping in every output format, and a self-link and duplicate
// link so the edge list carries the shapes the graph guide documents.
func writeHostileGraphFixture(t *testing.T) string {
	t.Helper()
	dir := writeGraphFixture(t)
	files := map[string]string{
		"wine/c&d.md": "---\ntype: Concept\ntitle: '" + strings.ReplaceAll(hostileTitle, "'", "''") +
			"'\n---\n\n# C\n\nSee [Alpha](a.md) and [Alpha again](a.md) and [me](c&d.md).\n",
		"root.md": "---\ntype: Note\n---\n\n# Root\n\nNo title, no neighborhood.\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// graphmlDoc is the subset of GraphML 1.0 the export writes, decoded with
// encoding/xml so the test proves the output is well formed.
type graphmlDoc struct {
	XMLName xml.Name `xml:"graphml"`
	Keys    []struct {
		ID       string `xml:"id,attr"`
		For      string `xml:"for,attr"`
		AttrName string `xml:"attr.name,attr"`
		AttrType string `xml:"attr.type,attr"`
	} `xml:"key"`
	Graph struct {
		ID          string `xml:"id,attr"`
		EdgeDefault string `xml:"edgedefault,attr"`
		Nodes       []struct {
			ID   string        `xml:"id,attr"`
			Data []graphmlData `xml:"data"`
		} `xml:"node"`
		Edges []struct {
			ID     string `xml:"id,attr"`
			Source string `xml:"source,attr"`
			Target string `xml:"target,attr"`
		} `xml:"edge"`
	} `xml:"graph"`
}

type graphmlData struct {
	Key   string `xml:"key,attr"`
	Value string `xml:",chardata"`
}

func decodeGraphML(t *testing.T, out string) graphmlDoc {
	t.Helper()
	var doc graphmlDoc
	if err := xml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("graphml output is not well-formed XML: %v\n%s", err, out)
	}
	return doc
}

func loadFixtureGraph(t *testing.T, dir string) okf.Graph {
	t.Helper()
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return okf.BuildGraph(b)
}

func TestGraphExport_GraphMLParsesAndMatchesJSONGraph(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "graphml", dir)
	if err != nil {
		t.Fatalf("graph export --format graphml: %v\n%s", err, out)
	}
	if !strings.HasPrefix(out, `<?xml version="1.0" encoding="UTF-8"?>`+"\n") {
		t.Errorf("graphml must open with an XML declaration:\n%s", out)
	}
	doc := decodeGraphML(t, out)
	if doc.XMLName.Space != "http://graphml.graphdrawing.org/xmlns" {
		t.Errorf("graphml namespace = %q", doc.XMLName.Space)
	}
	if doc.Graph.EdgeDefault != "directed" {
		t.Errorf("edgedefault = %q, want directed (a link has a direction)", doc.Graph.EdgeDefault)
	}

	g := loadFixtureGraph(t, dir)
	if len(doc.Graph.Nodes) != len(g.Nodes) || len(doc.Graph.Edges) != len(g.Edges) {
		t.Fatalf("graphml has %d nodes, %d edges; JSON graph has %d, %d",
			len(doc.Graph.Nodes), len(doc.Graph.Edges), len(g.Nodes), len(g.Edges))
	}

	// Every JSON node field is declared as a node key with the right type.
	wantKeys := map[string]string{"path": "string", "title": "string", "type": "string", "neighborhood": "string", "orphan": "boolean"}
	keyName := map[string]string{}
	for _, k := range doc.Keys {
		if k.For != "node" {
			t.Errorf("unexpected key %q for %q", k.ID, k.For)
			continue
		}
		if wantKeys[k.AttrName] != k.AttrType {
			t.Errorf("key %q: attr.type %q, want %q", k.AttrName, k.AttrType, wantKeys[k.AttrName])
		}
		keyName[k.ID] = k.AttrName
	}
	if len(keyName) != len(wantKeys) {
		t.Errorf("graphml declares %d node keys, want %d: %v", len(keyName), len(wantKeys), keyName)
	}

	// Attributes round-trip: decoding the XML gives back BuildGraph's values,
	// the hostile title included, byte for byte.
	for i, n := range g.Nodes {
		x := doc.Graph.Nodes[i]
		got := map[string]string{}
		for _, d := range x.Data {
			got[keyName[d.Key]] = d.Value
		}
		want := map[string]string{
			"path": n.Path, "title": n.Title, "type": n.Type,
			"neighborhood": n.Neighborhood, "orphan": strconv.FormatBool(n.Orphan),
		}
		if x.ID != n.Path {
			t.Errorf("node %d id = %q, want %q", i, x.ID, n.Path)
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("node %s %s = %q, want %q", n.Path, k, got[k], v)
			}
		}
	}
	for i, e := range g.Edges {
		x := doc.Graph.Edges[i]
		if x.Source != e.From || x.Target != e.To {
			t.Errorf("edge %d = %s->%s, want %s->%s", i, x.Source, x.Target, e.From, e.To)
		}
		if x.ID != "e"+strconv.Itoa(i) {
			t.Errorf("edge %d id = %q, want e%d (duplicate links need distinct ids)", i, x.ID, i)
		}
	}
}

func TestGraphExport_GraphMLEscapesHostileTitle(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "graphml", dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "</script>") || strings.Contains(out, `<&">`) {
		t.Errorf("graphml carries the raw hostile title:\n%s", out)
	}
	if !strings.Contains(out, "Tag &lt;&amp;&#34;&gt;") {
		t.Errorf("graphml must escape <&\"> in the title:\n%s", out)
	}
	if !strings.Contains(out, `id="wine/c&amp;d.md"`) {
		t.Errorf("graphml must escape & in a node id attribute:\n%s", out)
	}
}

func TestGraphExport_GraphMLDeterministic(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	out1, err1 := runOKF(t, "graph", "export", "--format", "graphml", dir)
	out2, err2 := runOKF(t, "graph", "export", "--format", "graphml", dir)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if out1 != out2 {
		t.Fatal("graph export graphml not byte-identical across runs")
	}
}

// Golden: the small fixture's GraphML, pinned so an accidental change to the
// shape shows up as a diff in review.
func TestGraphExport_GraphMLGolden(t *testing.T) {
	dir := writeGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "graphml", dir)
	if err != nil {
		t.Fatal(err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>
<graphml xmlns="http://graphml.graphdrawing.org/xmlns">
  <key id="path" for="node" attr.name="path" attr.type="string"/>
  <key id="title" for="node" attr.name="title" attr.type="string"/>
  <key id="type" for="node" attr.name="type" attr.type="string"/>
  <key id="neighborhood" for="node" attr.name="neighborhood" attr.type="string"/>
  <key id="orphan" for="node" attr.name="orphan" attr.type="boolean"/>
  <graph id="okf" edgedefault="directed">
    <node id="wine/a.md">
      <data key="path">wine/a.md</data>
      <data key="title">Alpha</data>
      <data key="type">Concept</data>
      <data key="neighborhood">wine</data>
      <data key="orphan">false</data>
    </node>
    <node id="wine/b.md">
      <data key="path">wine/b.md</data>
      <data key="title">Beta</data>
      <data key="type">Concept</data>
      <data key="neighborhood">wine</data>
      <data key="orphan">false</data>
    </node>
    <edge id="e0" source="wine/a.md" target="wine/b.md"/>
  </graph>
</graphml>
`
	if out != want {
		t.Errorf("graphml golden mismatch:\n--- got\n%s\n--- want\n%s", out, want)
	}
}

// inlinedGraph pulls the JSON data element out of the HTML export.
var inlinedGraphRE = regexp.MustCompile(`(?s)<script id="okfctl-graph-data" type="application/json">(.*?)</script>`)

func TestGraphExport_HTMLInlinesGraphAndNeverFetches(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "html", dir)
	if err != nil {
		t.Fatalf("graph export --format html: %v\n%s", err, out)
	}
	if !strings.HasPrefix(out, "<!DOCTYPE html>") {
		t.Errorf("html export must be a full page:\n%.200s", out)
	}
	for _, banned := range []string{"fetch(", "/graph.json", "http://", "https://", "XMLHttpRequest", " src=", " href="} {
		if strings.Contains(out, banned) {
			t.Errorf("html export must load nothing over the network, found %q", banned)
		}
	}
	m := inlinedGraphRE.FindAllStringSubmatch(out, -1)
	if len(m) != 1 {
		t.Fatalf("want exactly one inlined graph data element, got %d", len(m))
	}
	// The element holds the compact payload, which expands to BuildGraph's
	// graph exactly.
	var inlined explorer.CompactGraph
	if err := json.Unmarshal([]byte(m[0][1]), &inlined); err != nil {
		t.Fatalf("inlined graph is not JSON: %v", err)
	}
	g := loadFixtureGraph(t, dir)
	want, _ := json.Marshal(g)
	got, _ := json.Marshal(inlined.Expand())
	if !bytes.Equal(want, got) {
		t.Errorf("inlined graph differs from BuildGraph:\n%s\nvs\n%s", got, want)
	}
}

// The hostile title can't close the data element or open a comment: the
// page holds exactly the script elements the embedded asset has, plus the one
// data element.
func TestGraphExport_HTMLEscapesHostileTitle(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "html", dir)
	if err != nil {
		t.Fatal(err)
	}
	m := inlinedGraphRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatal("no inlined graph data element")
	}
	data := m[1]
	for _, raw := range []string{"<", ">", "&", "</script", "<!--"} {
		if strings.Contains(data, raw) {
			t.Errorf("inlined JSON carries a raw %q", raw)
		}
	}
	lower := strings.ToLower(out)
	if got, want := strings.Count(lower, "<script"), strings.Count(strings.ToLower(string(indexHTML)), "<script")+1; got != want {
		t.Errorf("page has %d <script tags, want %d", got, want)
	}
	if got, want := strings.Count(lower, "</script"), strings.Count(strings.ToLower(string(indexHTML)), "</script")+1; got != want {
		t.Errorf("page has %d </script tags, want %d", got, want)
	}
	if strings.Contains(out, "alert(1)</script>") {
		t.Error("hostile title broke out of the data element")
	}
}

func TestGraphExport_HTMLDeterministic(t *testing.T) {
	dir := writeHostileGraphFixture(t)
	out1, _ := runOKF(t, "graph", "export", "--format", "html", dir)
	out2, _ := runOKF(t, "graph", "export", "--format", "html", dir)
	if out1 != out2 {
		t.Fatal("graph export html not byte-identical across runs")
	}
}

// The HTML export is the serve page with one data element added, one fetch
// swapped for it, and the live-reload block removed, nothing else: one
// visualizer, not two.
func TestGraphExport_HTMLIsTheServePage(t *testing.T) {
	dir := writeGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "html", dir)
	if err != nil {
		t.Fatal(err)
	}
	stripped := inlinedGraphRE.ReplaceAllString(out, "")
	stripped = strings.Replace(stripped, "\n<script>", "<script>", 1)
	stripped = strings.Replace(stripped, htmlInlineLoad, htmlFetchAnchor, 1)
	page := string(indexHTML)
	begin, end := strings.Index(page, htmlLiveBegin), strings.Index(page, htmlLiveEnd)
	if begin < 0 || end < begin {
		t.Fatal("serve page has no live-reload block")
	}
	if want := page[:begin] + page[end+len(htmlLiveEnd):]; stripped != want {
		t.Errorf("html export differs from the embedded serve page beyond the inlined data and the live block")
	}
	if strings.Contains(out, "/api/version") || strings.Contains(out, "live:begin") {
		t.Error("html export still carries the live-reload block")
	}
	// Cutting the block must not cut the first draw: the export still
	// starts, with the plain one-shot load.
	if !strings.Contains(out, "let start = load;") || !strings.Contains(out, "\nstart();\n") || strings.Contains(out, "start = () =>") {
		t.Error("html export no longer draws its graph once on load")
	}
}

// Positive control for the cut: the page serve sends does poll /api/version,
// so removing the block from the export is a real difference, not a no-op.
func TestServePage_PollsVersion(t *testing.T) {
	page := string(indexHTML)
	if strings.Count(page, htmlLiveBegin) != 1 || strings.Count(page, htmlLiveEnd) != 1 {
		t.Fatalf("serve page must carry exactly one %q ... %q block", htmlLiveBegin, htmlLiveEnd)
	}
	block := page[strings.Index(page, htmlLiveBegin):strings.Index(page, htmlLiveEnd)]
	if !strings.Contains(block, "fetch('/api/version'") {
		t.Error("live block does not poll /api/version")
	}
}

func TestGraphExport_UnknownFormatListsAllFormats(t *testing.T) {
	dir := writeGraphFixture(t)
	_, err := runOKF(t, "graph", "export", dir, "--format", "png")
	if err == nil {
		t.Fatal("unknown --format should exit non-zero")
	}
	if want := `unknown format "png" (want json, dot, graphml, or html)`; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

// Negative control: json and dot output are unchanged by the new formats.
func TestGraphExport_JSONAndDOTUnchanged(t *testing.T) {
	dir := writeGraphFixture(t)
	js, err := runOKF(t, "graph", "export", dir)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := `{
  "nodes": [
    {
      "path": "wine/a.md",
      "title": "Alpha",
      "type": "Concept",
      "neighborhood": "wine",
      "orphan": false
    },
    {
      "path": "wine/b.md",
      "title": "Beta",
      "type": "Concept",
      "neighborhood": "wine",
      "orphan": false
    }
  ],
  "edges": [
    {
      "from": "wine/a.md",
      "to": "wine/b.md"
    }
  ]
}
`
	if js != wantJSON {
		t.Errorf("json export changed:\n%s", js)
	}
	dot, err := runOKF(t, "graph", "export", "--format", "dot", dir)
	if err != nil {
		t.Fatal(err)
	}
	wantDOT := "digraph okf {\n  rankdir=LR;\n  \"wine/a.md\" [label=\"Alpha\"];\n  \"wine/b.md\" [label=\"Beta\"];\n  \"wine/a.md\" -> \"wine/b.md\";\n}\n"
	if dot != wantDOT {
		t.Errorf("dot export changed:\n%s", dot)
	}
}

// Negative control: serve delivers exactly the pinned page. The exports patch
// a copy at export time and never the asset serve writes, so this hash moves
// only when a change edits assets/index.html on purpose. It moved last for
// the Focus explorer, which replaced the whole-graph drawing with one note's
// neighborhood, a reading pane, and an outline, and reads /api/graph.
func TestServeHandler_ByteIdenticalToPinnedPage(t *testing.T) {
	const pinnedPageSHA256 = "e541b09bfdf81a2fc8ae4c6c55a6b47c751dceed322191dc24190cd8aece3e27"
	dir := writeGraphFixture(t)
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newServeHandler(b)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	sum := sha256.Sum256(rec.Body.Bytes())
	if got := hex.EncodeToString(sum[:]); got != pinnedPageSHA256 {
		t.Errorf("serve / sha256 = %s, want the pinned page %s", got, pinnedPageSHA256)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("serve / Content-Type = %q", ct)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/graph.json", nil))
	want := "{\n  \"nodes\": [\n    {\n      \"path\": \"wine/a.md\",\n      \"title\": \"Alpha\",\n      \"type\": \"Concept\",\n      \"neighborhood\": \"wine\",\n      \"orphan\": false\n    },\n    {\n      \"path\": \"wine/b.md\",\n      \"title\": \"Beta\",\n      \"type\": \"Concept\",\n      \"neighborhood\": \"wine\",\n      \"orphan\": false\n    }\n  ],\n  \"edges\": [\n    {\n      \"from\": \"wine/a.md\",\n      \"to\": \"wine/b.md\"\n    }\n  ]\n}\n"
	if rec.Body.String() != want {
		t.Errorf("serve /graph.json changed:\n%s", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("serve /graph.json Content-Type = %q", ct)
	}
}

// Every field the JSON graph carries on a node is a declared GraphML key, so
// a field added to okf.GraphNode can't silently drop out of the GraphML.
func TestGraphExport_GraphMLDeclaresEveryJSONNodeField(t *testing.T) {
	dir := writeGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "graphml", dir)
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeGraphML(t, out)
	declared := map[string]bool{}
	for _, k := range doc.Keys {
		declared[k.AttrName] = true
	}
	rt := reflect.TypeFor[okf.GraphNode]()
	for i := range rt.NumField() {
		name, _, _ := strings.Cut(rt.Field(i).Tag.Get("json"), ",")
		if !declared[name] {
			t.Errorf("JSON node field %q has no GraphML key", name)
		}
	}
	if len(declared) != rt.NumField() {
		t.Errorf("GraphML declares %d keys, JSON node has %d fields", len(declared), rt.NumField())
	}
	if et := reflect.TypeFor[okf.GraphEdge](); et.NumField() != 2 {
		t.Errorf("okf.GraphEdge gained a field; carry it as a GraphML edge key")
	}
}

// The html export inlines the compact explorer payload, and the page's own
// load expression (htmlInlineLoad, run under node against the inlined
// element) yields exactly the payload serve sends at /api/graph, okf_version
// included, which expands to the graph graph export prints, duplicate edges
// included. So the offline page draws what serve draws.
func TestGraphExport_HTMLInlineLoadIsServesPayload(t *testing.T) {
	node := nodeBin(t)
	dir := writeHostileGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "html", dir)
	if err != nil {
		t.Fatal(err)
	}
	m := inlinedGraphRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatal("no inlined graph data element")
	}
	dataFile := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(dataFile, []byte(m[1]), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "const fs = require('fs');\n" +
		"const document = { getElementById: () => ({ textContent: fs.readFileSync(process.argv[process.argv.length - 1], 'utf8') }) };\n" +
		htmlInlineLoad + ".then(g => process.stdout.write(JSON.stringify(g)));\n"
	cmd := exec.Command(node, "-e", script, dataFile)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	got, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	b, err := okf.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	newServeHandler(b).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/graph", nil))
	var fromPage, fromServe explorer.CompactGraph
	if err := json.Unmarshal(got, &fromPage); err != nil {
		t.Fatalf("page load is not the compact payload: %v\n%s", err, got)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fromServe); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromPage, fromServe) {
		t.Fatalf("page loads\n%+v\nserve sends\n%+v", fromPage, fromServe)
	}
	if want := loadFixtureGraph(t, dir); !reflect.DeepEqual(fromPage.Expand(), want) {
		t.Fatalf("page payload expands to\n%+v\nwant\n%+v", fromPage.Expand(), want)
	}
}

// The export has no server, so it carries no route only serve answers: the
// reading pane shows a note's facts and links and says plainly that its text
// needs serve, rather than failing a fetch. Positive control: serve's page
// does call /api/node and /api/search.
func TestGraphExport_HTMLDegradesWithoutNodeRoute(t *testing.T) {
	dir := writeGraphFixture(t)
	out, err := runOKF(t, "graph", "export", "--format", "html", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/api/node", "/api/search", "/api/version", "/api/graph"} {
		if strings.Contains(out, route) {
			t.Errorf("html export still names %s", route)
		}
		if route != "/api/graph" && !strings.Contains(string(indexHTML), "'"+route) {
			t.Errorf("serve page never calls %s; the export cut is a no-op", route)
		}
	}
	if !strings.Contains(out, "Run <code>okfctl serve</code> on the bundle to read each note here.") {
		t.Error("html export does not explain why a note's text is missing")
	}
}

// The export of a real-corpus-sized bundle stays small: the page itself (the
// embedded explorer, without the graph) is pinned under 100 KB, so the graph
// payload dominates the file and a bundle's export grows only with its graph.
func TestGraphExport_HTMLPageSize(t *testing.T) {
	const maxPage = 100 * 1024
	if n := len(indexHTML); n > maxPage {
		t.Errorf("embedded explorer is %d bytes, over the %d pin", n, maxPage)
	}
	t.Logf("embedded explorer: %d bytes", len(indexHTML))
}
