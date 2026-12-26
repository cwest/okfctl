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

package clock

import (
	"strings"
	"testing"
	"time"
)

// eastern is a fixed non-UTC zone. A wall clock in it proves the unset path
// keeps the local offset (the drift-avoiding behaviour okfctl has always had)
// and the pinned path drops it for UTC.
var eastern = time.FixedZone("EST", -5*60*60)

func pinWall(t *testing.T, at time.Time) {
	t.Helper()
	t.Cleanup(SetWall(func() time.Time { return at }))
}

// Negative control: with SOURCE_DATE_EPOCH unset, Now is the wall clock,
// unchanged. Same instant, same location, so a local offset survives.
func TestNow_UnsetReturnsWallClockUnchanged(t *testing.T) {
	t.Setenv(EnvVar, "")
	wall := time.Date(2026, 10, 9, 22, 30, 15, 123, eastern)
	pinWall(t, wall)
	got := Now()
	if !got.Equal(wall) || got.Location() != eastern {
		t.Fatalf("Now() = %v (%v), want the wall clock %v (%v) untouched", got, got.Location(), wall, eastern)
	}
	if got.Format(time.RFC3339) != "2026-10-09T22:30:15-05:00" {
		t.Fatalf("unset must keep the local offset; got %s", got.Format(time.RFC3339))
	}
}

// An empty value counts as unset: a CI matrix that exports the variable with
// no value must not hard-fail every command.
func TestNow_EmptyIsUnset(t *testing.T) {
	t.Setenv(EnvVar, "")
	if err := Check(); err != nil {
		t.Fatalf("empty %s must count as unset, got %v", EnvVar, err)
	}
}

// Positive control: a valid value pins Now to that instant in UTC, whatever
// the wall clock says.
func TestNow_PinnedReturnsEpochInUTC(t *testing.T) {
	pinWall(t, time.Date(2031, 1, 2, 3, 4, 5, 0, eastern))
	for _, tc := range []struct {
		val  string
		want string
	}{
		{"0", "1970-01-01T00:00:00Z"},
		{"1791599400", "2026-10-10T02:30:00Z"},
		{"9999999999", "2286-11-20T17:46:39Z"},
		{"253402300799", "9999-12-31T23:59:59Z"},
	} {
		t.Setenv(EnvVar, tc.val)
		if err := Check(); err != nil {
			t.Fatalf("%s=%q: Check() = %v, want nil", EnvVar, tc.val, err)
		}
		got := Now()
		if got.Location() != time.UTC {
			t.Fatalf("%s=%q: pinned instant must be UTC, got %v", EnvVar, tc.val, got.Location())
		}
		if s := got.Format(time.RFC3339); s != tc.want {
			t.Fatalf("%s=%q: Now() = %s, want %s", EnvVar, tc.val, s, tc.want)
		}
	}
}

// A pinned clock reads the same instant every time: two reads with a wall
// clock that moved between them agree.
func TestNow_PinnedIgnoresWallClockMovement(t *testing.T) {
	t.Setenv(EnvVar, "1791599400")
	pinWall(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	a := Now()
	pinWall(t, time.Date(2027, 6, 15, 23, 59, 59, 0, eastern))
	b := Now()
	if !a.Equal(b) || a.Format(time.RFC3339) != b.Format(time.RFC3339) {
		t.Fatalf("pinned reads differ: %v vs %v", a, b)
	}
}

// A malformed value is a hard error that names the variable and the value.
func TestCheck_MalformedIsAnErrorNamingTheVariable(t *testing.T) {
	for _, bad := range []string{
		"abc", "1.5", "-1", "+5", " 1", "1 ", "1e9", "0x10",
		"253402300800",         // after 9999-12-31T23:59:59Z: no RFC 3339 form
		"99999999999999999999", // overflows int64
	} {
		t.Setenv(EnvVar, bad)
		err := Check()
		if err == nil {
			t.Fatalf("%s=%q: Check() = nil, want an error", EnvVar, bad)
		}
		if !strings.Contains(err.Error(), EnvVar) || !strings.Contains(err.Error(), bad) {
			t.Fatalf("%s=%q: error must name the variable and value; got %q", EnvVar, bad, err)
		}
	}
}

// Now never falls back to the wall clock on a malformed value: an entry point
// that forgot Check must crash before it writes, not stamp the real time.
func TestNow_MalformedPanicsRatherThanFallingBack(t *testing.T) {
	t.Setenv(EnvVar, "yesterday")
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("Now() with a malformed value must panic, not return the wall clock")
		}
		if !strings.Contains(r.(error).Error(), EnvVar) {
			t.Fatalf("panic must name %s; got %v", EnvVar, r)
		}
	}()
	_ = Now()
}

// Elapsed measures intervals, so SOURCE_DATE_EPOCH must not pin it: with the
// variable set, two reads a moment apart still differ, and a malformed value
// does not panic (nothing is written from it).
func TestElapsed_IgnoresSourceDateEpoch(t *testing.T) {
	t.Setenv(EnvVar, "1791599400")
	pinned := Now()
	a := Elapsed()
	time.Sleep(5 * time.Millisecond)
	b := Elapsed()
	if !b.After(a) {
		t.Fatalf("Elapsed did not advance with SOURCE_DATE_EPOCH set: %v then %v", a, b)
	}
	if a.Equal(pinned) {
		t.Fatalf("Elapsed returned the pinned instant %v", pinned)
	}
	t.Setenv(EnvVar, "yesterday")
	_ = Elapsed()
}
