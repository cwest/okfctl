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

package apiserver

import (
	"net/http"
	"strings"
	"testing"
)

// TestSearch_MinRecencyWeightRenamed pins the rename of decay_floor to
// min_recency_weight. Positive control: the new name works and is the one
// the range check quotes. Negative control: the old name, in either
// separator spelling, answers byte for byte what the new name answers, so no
// caller that sends decay_floor sees a different result.
func TestSearch_MinRecencyWeightRenamed(t *testing.T) {
	dir := decayBundleDir(t)
	fixedNow(t)
	h := NewHandler(loadBundle(t, dir), buildIndex(t, dir))
	base := "/api/v1/search?q=" + qesc(decayReproQuery) + "&k=5&half_life=90"

	want := mustOK(t, h, base+"&min_recency_weight=0")
	for _, old := range []string{"decay_floor", "decay-floor"} {
		if got := mustOK(t, h, base+"&"+old+"=0"); got != want {
			t.Errorf("%s=0 answered differently from min_recency_weight=0:\n got  %s\n want %s", old, got, want)
		}
	}
	if def := mustOK(t, h, base); def == want {
		t.Fatal("min_recency_weight=0 matched the default; the parameter is not being read")
	}

	// Both names in one request: the new name wins, whatever the order.
	for _, q := range []string{"&decay_floor=0.9&min_recency_weight=0", "&min_recency_weight=0&decay_floor=0.9"} {
		if got := mustOK(t, h, base+q); got != want {
			t.Errorf("%s: the new name must win:\n got  %s\n want %s", q, got, want)
		}
	}

	for _, p := range []string{"min_recency_weight", "decay_floor"} {
		rec := doSearch(t, h, base+"&"+p+"=2")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s=2 = %d, want 400", p, rec.Code)
		}
		if got := strings.TrimSpace(rec.Body.String()); got != `"min_recency_weight" must be in [0, 1]` {
			t.Errorf("%s=2 body = %q, want the message in the new name", p, got)
		}
	}
}

func mustOK(t *testing.T, h http.Handler, target string) string {
	t.Helper()
	rec := doSearch(t, h, target)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s = %d: %s", target, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}
