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
	"strings"
	"testing"
)

// Positive and negative control at the CLI: lint passes without --strict and
// fails under --strict on the repeat the old range rewrite left, naming the
// check; validate stays clean, since the spec does not forbid it.
func TestLint_StrictFailsOnRepeatedFootnoteRef_Section4_2(t *testing.T) {
	dir := mkPromoteCLIBundle(t, map[string]string{
		"index.md": "---\ntitle: B\ndescription: repro bundle\n---\n# B\n\n- [N](n.md)\n",
		"n.md": "---\ntype: Concept\ntitle: N\ndescription: repro node\nsources:\n  - id: \"1\"\n    resource: https://example.com/one\n  - id: \"2\"\n    resource: https://example.com/two\n  - id: \"3\"\n    resource: https://example.com/three\n---\n# Body\n\n" +
			"Tied to the facts in [^1][^2][^3][^3].\n\n[^1]: One.\n[^2]: Two.\n[^3]: Three.\n",
	})
	if out, err := runOKF(t, "validate", dir); err != nil {
		t.Fatalf("validate must pass (the spec does not forbid a repeat): %v\n%s", err, out)
	}
	if out, err := runOKF(t, "lint", dir); err != nil || !strings.Contains(out, "footnote-ref-repeat") {
		t.Fatalf("lint without --strict reports and exits 0: err=%v\n%s", err, out)
	}
	out, err := runOKF(t, "lint", "--strict", dir)
	if err == nil {
		t.Fatalf("lint --strict must fail on a repeated footnote reference:\n%s", out)
	}
	for _, w := range []string{"footnote-ref-repeat", "[^1][^2][^3][^3]", "[^3]"} {
		if !strings.Contains(out, w) {
			t.Errorf("lint output missing %q:\n%s", w, out)
		}
	}
}
