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
	"sort"
	"strings"
	"time"

	"github.com/cwest/okfctl/internal/okf"
)

// NodeLink is one end of a graph edge as the reading pane lists it.
type NodeLink struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

// NodeGenerated is a concept's §5.2 generated family: who produced the
// current content and when. At is "" when no date is known.
type NodeGenerated struct {
	By string `json:"by"`
	At string `json:"at"`
}

// NodeSource is one provenance entry (Bundle.Provenance): a §5.1 sources
// entry, or under the §12.1 fallback a legacy body # Citations entry. Node is
// set when the resource resolves (§6.2) to a concept of the bundle.
type NodeSource struct {
	Resource string `json:"resource"`
	Title    string `json:"title,omitempty"`
	Text     string `json:"text,omitempty"`
	Legacy   bool   `json:"legacy"`
	Node     string `json:"node,omitempty"`
}

// NodePayload is the GET /api/node body.
type NodePayload struct {
	Path         string         `json:"path"`
	Title        string         `json:"title"`
	Type         string         `json:"type"`
	Neighborhood string         `json:"neighborhood"`
	Orphan       bool           `json:"orphan"`
	Status       string         `json:"status"`
	Description  string         `json:"description"`
	Tags         []string       `json:"tags"`
	Generated    *NodeGenerated `json:"generated"`
	Sources      []NodeSource   `json:"sources"`
	HTML         string         `json:"html"`
	Outbound     []NodeLink     `json:"outbound"`
	Inbound      []NodeLink     `json:"inbound"`
}

// BuildNodePayload assembles the reading-pane view of the concept at path.
// gn is the concept's node in g, and out and in are its distinct graph
// neighbors (g's edges), so the pane and the graph show the same links.
//
//   - type and title: §4.1 (title falls back to the file name, as the graph's).
//   - status: §5.4, the raw value, with an absent status read as stable.
//   - generated: §5.2, with the legacy v0.1 timestamp fallback (§12.1).
//   - sources: §5.1, with the legacy body # Citations fallback for a bundle
//     declaring 0.2 or earlier or no version (§12.1).
func BuildNodePayload(b *okf.Bundle, gn okf.GraphNode, out, in []NodeLink) NodePayload {
	n := b.Nodes[gn.Path]
	html, _ := RenderBody(b, gn.Path, n.Body)
	p := NodePayload{
		Path:         gn.Path,
		Title:        gn.Title,
		Type:         gn.Type,
		Neighborhood: gn.Neighborhood,
		Orphan:       gn.Orphan,
		Status:       n.Status(),
		Description:  stringFM(n, "description"),
		Tags:         tags(n),
		Sources:      []NodeSource{},
		HTML:         html,
		Outbound:     out,
		Inbound:      in,
	}
	if g, ok := n.Generated(); ok {
		p.Generated = &NodeGenerated{By: string(g.By), At: formatTime(g.At)}
	}
	for _, e := range b.Provenance(gn.Path) {
		s := NodeSource{Resource: e.Resource, Title: e.Title, Text: e.Text, Legacy: e.Legacy}
		if e.Resource != "" {
			if r := b.ResolvePathField(gn.Path, e.Resource); r.Kind == okf.RefBundle && r.IsConcept {
				s.Node = r.Path
			}
		}
		p.Sources = append(p.Sources, s)
	}
	return p
}

// formatTime writes a date YAML read as midnight UTC as the date it was
// written as, and any other instant as RFC 3339, as node show does.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if t.Location() == time.UTC && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0 {
		return t.Format(time.DateOnly)
	}
	return t.Format(time.RFC3339Nano)
}

func stringFM(n *okf.Node, key string) string {
	s, _ := n.Frontmatter[key].(string)
	return strings.TrimSpace(s)
}

// tags returns the frontmatter tags that are strings, in order; never nil.
func tags(n *okf.Node) []string {
	out := []string{}
	switch v := n.Frontmatter["tags"].(type) {
	case []any:
		for _, t := range v {
			if s, ok := t.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
	case string:
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// neighbors returns, for every node of g, its distinct outbound and inbound
// neighbors as NodeLinks sorted by path. A self-link is listed both ways, as
// the graph draws it.
func neighbors(g okf.Graph) (map[string][]NodeLink, map[string][]NodeLink) {
	title := make(map[string]string, len(g.Nodes))
	for _, n := range g.Nodes {
		title[n.Path] = n.Title
	}
	outSet := map[string]map[string]bool{}
	inSet := map[string]map[string]bool{}
	add := func(m map[string]map[string]bool, a, b string) {
		if m[a] == nil {
			m[a] = map[string]bool{}
		}
		m[a][b] = true
	}
	for _, e := range g.Edges {
		add(outSet, e.From, e.To)
		add(inSet, e.To, e.From)
	}
	flatten := func(m map[string]map[string]bool) map[string][]NodeLink {
		res := make(map[string][]NodeLink, len(g.Nodes))
		for _, n := range g.Nodes {
			links := make([]NodeLink, 0, len(m[n.Path]))
			for p := range m[n.Path] {
				links = append(links, NodeLink{Path: p, Title: title[p]})
			}
			sort.Slice(links, func(i, j int) bool { return links[i].Path < links[j].Path })
			res[n.Path] = links
		}
		return res
	}
	return flatten(outSet), flatten(inSet)
}
