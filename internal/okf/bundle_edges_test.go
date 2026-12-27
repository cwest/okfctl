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
	"testing"
)

// buildEdges computes each node's edges concurrently; per node they must equal
// the serial derivation, in link order, with path-field edges appended only
// when not already present.
func TestBuildEdges_EqualsSerial(t *testing.T) {
	files := map[string]string{
		"index.md": "---\ntype: Index\ntitle: Index\n---\n\n# Index\n",
	}
	for i := 0; i < 40; i++ {
		body := fmt.Sprintf("Links [a](n%02d.md), [b](/n%02d.md), [a again](n%02d.md), [ext](https://x.test/), [gone](missing.md).\n",
			(i+1)%40, (i+7)%40, (i+1)%40)
		files[fmt.Sprintf("n%02d.md", i)] = fmt.Sprintf("---\ntype: Concept\ntitle: N%d\nsuperseded_by: n%02d.md\n---\n\n%s", i, (i+3)%40, body)
	}
	b := mkLintBundle(t, files)
	for path, n := range b.Nodes {
		var want []string
		for _, l := range scanNodeLinks(b, path, n.Body) {
			want = append(want, l.resolved)
		}
		for _, tgt := range b.pathFieldConcepts(path, n) {
			if !containsString(want, tgt) {
				want = append(want, tgt)
			}
		}
		if !sameStrings(b.OutboundLinks(path), want) {
			t.Errorf("%s: edges %q, serial %q", path, b.OutboundLinks(path), want)
		}
	}
}
