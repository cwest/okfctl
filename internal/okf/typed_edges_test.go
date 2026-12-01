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
	"reflect"
	"sort"
	"testing"
)

// §6.4: the bundle graph has two kinds of edges, links (§6.1) and path fields
// (§6.2). TypedEdges reports both kinds, each tagged, so a caller can tell
// them apart; OutboundLinks keeps its untyped, de-duplicated view.
func TestTypedEdges_TagsLinksAndPathFields(t *testing.T) {
	b := mkGraphBundle(t, map[string]string{
		"index.md": "---\nokf_version: \"0.3\"\n---\n\n# KB\n",
		"guide/wine.md": "---\ntype: Wine\nsources:\n  - resource: oak.md\n  - resource: /oak.md\n---\n\n" +
			"See [oak](oak.md) and [cork](cork.md).\n",
		"guide/oak.md": gnode("Wood", "Oak", ""),
		"oak.md":       gnode("Wood", "Root oak", ""),
		"cork.md":      gnode("Material", "Cork", ""),
	})
	got := b.TypedEdges()
	want := []TypedEdge{
		{From: "guide/wine.md", To: "guide/oak.md", Kind: EdgeLink},
		{From: "guide/wine.md", To: "guide/oak.md", Kind: EdgePathField},
		{From: "guide/wine.md", To: "oak.md", Kind: EdgePathField},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TypedEdges:\n got %+v\nwant %+v", got, want)
	}
	// The untyped graph is unchanged: one entry per link occurrence, plus a
	// path-field target only when no edge to it exists yet.
	outs := append([]string(nil), b.OutboundLinks("guide/wine.md")...)
	sort.Strings(outs)
	if !reflect.DeepEqual(outs, []string{"guide/oak.md", "oak.md"}) {
		t.Fatalf("OutboundLinks changed: %v", outs)
	}
}

func TestTypedEdges_KindString(t *testing.T) {
	if EdgeLink.String() != "link" || EdgePathField.String() != "path" {
		t.Fatalf("kind names: %q %q", EdgeLink, EdgePathField)
	}
}
