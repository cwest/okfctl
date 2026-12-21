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

package refdocs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/okf"
)

// TestRulesReference_NoDrift is the drift gate for the rule reference: the
// committed page must equal a fresh render of the registry.
func TestRulesReference_NoDrift(t *testing.T) {
	committed, err := os.ReadFile(filepath.Join(repoRoot, RulesPath))
	if err != nil {
		t.Fatalf("read %s: %v\nRegenerate with: go run ./cmd/gendocs", RulesPath, err)
	}
	if string(committed) != RulesReference() {
		t.Errorf("%s is out of date with the rule registry.\nRegenerate it with:\n\n    go run ./cmd/gendocs\n\n"+
			"Never hand-edit the committed file.", RulesPath)
	}
}

// Every rule's help URI resolves to an anchor the page declares, exactly
// once (positive control), and the page declares no anchor that is not a rule
// (negative control: a stale entry left behind would point nowhere real).
func TestRulesReference_EveryHelpURIHasItsAnchor(t *testing.T) {
	page := RulesReference()
	want := map[string]bool{}
	for _, r := range okf.Rules() {
		frag := strings.TrimPrefix(r.HelpURI, okf.RulesReferenceURL+"#")
		if frag == r.HelpURI {
			t.Errorf("rule %s help URI %q is not on %s", r.ID, r.HelpURI, okf.RulesReferenceURL)
			continue
		}
		want[frag] = true
		if n := strings.Count(page, `<a id="`+frag+`"></a>`); n != 1 {
			t.Errorf("rule %s: anchor %q appears %d times on the page", r.ID, frag, n)
		}
	}
	if got := strings.Count(page, `<a id="`); got != len(want) {
		t.Errorf("page declares %d anchors, registry has %d rules", got, len(want))
	}
}

// The page text carries no section sign: readers see it on okfctl.dev.
func TestRulesReference_NoSectionSigns(t *testing.T) {
	if strings.Contains(RulesReference(), "\u00a7") {
		t.Error("the rule reference carries a section sign; name the spec section in words")
	}
}
