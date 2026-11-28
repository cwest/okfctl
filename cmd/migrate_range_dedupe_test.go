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
	"path/filepath"
	"strings"
	"testing"
)

// rangeSharedCLINode is the reported reproduction: entry [2] lists its own
// page and source [3]'s page, so the plan maps ref key 2 to "2 3".
const rangeSharedCLINode = "---\ntype: Note\ntitle: N\ndescription: d\ncreated: 2026-01-01T00:00:00Z\nmodified: 2026-01-01T00:00:00Z\n---\n\n# Body\n\n" +
	"Claim one [1], two [2], three [3].\n\n" +
	"# Citations\n\n" +
	"[1] One. <https://example.com/one>\n\n" +
	"[2] Two. <https://example.com/two> and <https://example.com/three>\n\n" +
	"[3] Three. <https://example.com/three>\n\n" +
	"# Source notes\n\n" +
	"Tied to the facts in [1]–[3].\n"

// §4.2: `migrate --apply --dry-run` expands the range [1]–[3] to each
// footnote once, while the bare [2] still cites both of its sources. The
// applied bundle passes lint --strict, so footnote-ref-repeat stays silent.
func TestMigrate_RangeOverSharedSourceDedupes_Section4_2(t *testing.T) {
	dir := mkPromoteCLIBundle(t, map[string]string{
		"index.md": "# KB\n\n- [n](/n.md)\n",
		"n.md":     rangeSharedCLINode,
	})
	planPath := filepath.Join(t.TempDir(), "p.json")
	if out, err := runOKF(t, "migrate", dir, "--plan", planPath, "--generated-by", "human:casey"); err != nil {
		t.Fatalf("plan: %v\n%s", err, out)
	}
	out, err := runOKF(t, "migrate", dir, "--apply", "--dry-run", "--plan", planPath)
	if err != nil {
		t.Fatalf("dry-run: %v\n%s", err, out)
	}
	for _, w := range []string{
		"+Claim one [^1], two [^2][^3], three [^3].",
		"+Tied to the facts in [^1][^2][^3].",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("dry-run output missing %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "[^3][^3]") {
		t.Errorf("dry-run output repeats a footnote:\n%s", out)
	}
	if out, err := runOKF(t, "migrate", dir, "--apply", "--plan", planPath); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if out, err := runOKF(t, "lint", "--strict", dir); err != nil || strings.Contains(out, "footnote-ref-repeat") {
		t.Errorf("lint --strict on the migrated bundle: %v\n%s", err, out)
	}
}
