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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cwest/okfctl/internal/clock"
)

func statsGeneratedAt(t *testing.T) string {
	t.Helper()
	h := NewHandler(loadBundle(t, writeBundle(t)), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/stats", nil))
	var got statsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("stats body: %v", err)
	}
	return got.GeneratedAt
}

// /api/v1/stats generated_at reads the one okfctl clock, so SOURCE_DATE_EPOCH
// pins it (issue #143). Positive control: pinned, the wall clock is ignored.
// Negative control: unset, generated_at is the wall clock in UTC, as before.
func TestStats_GeneratedAtHonoursSourceDateEpoch(t *testing.T) {
	wall := time.Date(2031, 5, 6, 7, 8, 9, 0, time.FixedZone("EST", -5*60*60))
	t.Cleanup(clock.SetWall(func() time.Time { return wall }))

	t.Setenv(clock.EnvVar, "1791599400")
	if got := statsGeneratedAt(t); got != "2026-10-10T02:30:00Z" {
		t.Fatalf("pinned generated_at = %q, want 2026-10-10T02:30:00Z", got)
	}

	t.Setenv(clock.EnvVar, "")
	if got := statsGeneratedAt(t); got != "2031-05-06T12:08:09Z" {
		t.Fatalf("unset generated_at = %q, want the wall clock in UTC 2031-05-06T12:08:09Z", got)
	}
}
