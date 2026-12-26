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
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

func sampleGraph() okf.Graph {
	return okf.Graph{
		Nodes: []okf.GraphNode{
			{Path: "a.md", Title: "A", Type: "Note", Neighborhood: "", Orphan: true},
			{Path: "wine/b.md", Title: "B <b>", Type: "Concept", Neighborhood: "wine"},
			{Path: "wine/c.md", Title: "C", Type: "Concept", Neighborhood: "wine"},
			{Path: "zz/d.md", Title: "D", Type: "Grape", Neighborhood: "zz", Orphan: true},
		},
		Edges: []okf.GraphEdge{
			{From: "a.md", To: "wine/b.md"},
			{From: "a.md", To: "wine/b.md"},
			{From: "a.md", To: "wine/b.md"},
			{From: "wine/b.md", To: "a.md"},
			{From: "wine/b.md", To: "wine/b.md"},
			{From: "wine/b.md", To: "wine/c.md"},
		},
	}
}

func TestCompact_Shape(t *testing.T) {
	c := Compact(sampleGraph())
	want := CompactGraph{
		Version: 1,
		Types:   []string{"Concept", "Grape", "Note"},
		Hoods:   []string{"", "wine", "zz"},
		Paths:   []string{"a.md", "wine/b.md", "wine/c.md", "zz/d.md"},
		Titles:  []string{"A", "B <b>", "C", "D"},
		Type:    []int{2, 0, 0, 1},
		Hood:    []int{0, 1, 1, 2},
		Orphan:  []int{1, 0, 0, 1},
		// Distinct neighbors either way, self excluded: a-b, b-c.
		Degree: []int{1, 2, 1, 0},
		// Distinct directed pairs in /graph.json edge order, flattened.
		Edges: []int{0, 1, 1, 0, 1, 1, 1, 2},
		// How many /graph.json edges each pair stands for.
		Count: []int{3, 1, 1, 1},
	}
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("Compact =\n%+v\nwant\n%+v", c, want)
	}
}

// Expanding the compact payload gives back /graph.json's graph exactly: same
// nodes in the same order, and every edge, duplicates included, in order.
func TestCompact_ExpandRoundTrips(t *testing.T) {
	g := sampleGraph()
	if got := Compact(g).Expand(); !reflect.DeepEqual(got, g) {
		t.Fatalf("Expand =\n%+v\nwant\n%+v", got, g)
	}
	empty := okf.Graph{}
	if got := Compact(empty).Expand(); len(got.Nodes) != 0 || len(got.Edges) != 0 {
		t.Fatalf("empty graph expands to %+v", got)
	}
}

// An empty graph still marshals every column as an array, never null, so a
// client can index them without a guard.
func TestCompactJSON_EmptyColumnsAreArrays(t *testing.T) {
	b, err := CompactJSON(okf.Graph{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "null") {
		t.Fatalf("empty compact payload has a null column: %s", b)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"types", "hoods", "p", "t", "ty", "h", "o", "d", "e", "m"} {
		if _, ok := m[k].([]any); !ok {
			t.Errorf("column %q is not an array: %v", k, m[k])
		}
	}
}

// The payload is compact JSON with <, >, and & escaped, so it can sit inside
// a <script type="application/json"> element.
func TestCompactJSON_SafeToInline(t *testing.T) {
	b, err := CompactJSON(sampleGraph())
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(string(b), "<>&\n") {
		t.Fatalf("compact JSON carries a raw <, >, &, or newline: %s", b)
	}
	if !strings.Contains(string(b), `\u003cb\u003e`) {
		t.Fatalf("title markup not escaped: %s", b)
	}
}
