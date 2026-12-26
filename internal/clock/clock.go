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

// Package clock is okfctl's one source of the current time. Every timestamp
// okfctl writes, and every "now" it measures an age from, comes from Now, so
// the SOURCE_DATE_EPOCH convention from the Reproducible Builds project
// (https://reproducible-builds.org/specs/source-date-epoch/) reaches all of
// them at once: two runs under the same value write the same bytes.
//
// With SOURCE_DATE_EPOCH unset (or empty), Now is time.Now(): the real wall
// clock in the machine's local location, exactly as okfctl behaved before this
// package existed. The local offset is load-bearing there: created/modified
// are stamped in it so the recorded calendar day matches the author-local day
// git records for the commit (see internal/okf/timestamps.go).
//
// With it set, Now is that instant rendered in UTC (a Z offset), the
// Reproducible Builds convention ("SHOULD use UTC"), so the bytes do not
// depend on the TZ of the machine that ran the command. OKF v0.3 section 5
// (Provenance, trust, and lifecycle; "Timestamps") accepts an RFC 3339
// date-time with any explicit offset, Z included, so the pinned form stays on
// the conformant side of the spec.
//
// TestNoDirectWallClockOutsideClock fails the build on any time.Now,
// time.Since, or time.Until outside this package.
package clock

import (
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

// EnvVar is the environment variable that pins the clock.
const EnvVar = "SOURCE_DATE_EPOCH"

// maxEpoch is 9999-12-31T23:59:59Z, the last second RFC 3339 can write (its
// year is four digits). The Reproducible Builds spec allows any value up to
// 2^63-1, but okfctl writes every pinned instant as RFC 3339, so a larger
// value has no valid rendering and is refused as malformed rather than
// written as a timestamp no consumer can parse.
const maxEpoch = 253402300799

// wall is the real clock. Tests replace it with SetWall to prove output does
// not depend on when a command ran.
var wall atomic.Pointer[func() time.Time]

func init() {
	f := time.Now
	wall.Store(&f)
}

// SetWall replaces the wall clock Now reads when SOURCE_DATE_EPOCH is unset,
// and returns a function that restores the previous one. It exists for tests,
// in this package and others, that need to run a command "at" two different
// real times; shipped code never calls it.
func SetWall(f func() time.Time) (restore func()) {
	prev := wall.Swap(&f)
	return func() { wall.Store(prev) }
}

// Pinned reports the instant SOURCE_DATE_EPOCH pins, in UTC. ok is false when
// the variable is unset or empty. err is non-nil when it is set to anything
// other than a whole number of seconds from 0 to 253402300799.
func Pinned() (at time.Time, ok bool, err error) {
	v, set := os.LookupEnv(EnvVar)
	if !set || v == "" {
		return time.Time{}, false, nil
	}
	// Digits only: strconv.ParseInt would also take a sign ("+5", "-1"), and
	// the spec's form is exactly the output of `date +%s`.
	for _, r := range v {
		if r < '0' || r > '9' {
			return time.Time{}, false, malformed(v)
		}
	}
	n, perr := strconv.ParseInt(v, 10, 64)
	if perr != nil || n > maxEpoch {
		return time.Time{}, false, malformed(v)
	}
	return time.Unix(n, 0).UTC(), true, nil
}

func malformed(v string) error {
	return fmt.Errorf("%s=%q is not a valid Unix time: it must be a whole number of seconds since 1970-01-01T00:00:00Z, from 0 to %d (the output of `date +%%s`); unset it to use the current time", EnvVar, v, int64(maxEpoch))
}

// Check validates SOURCE_DATE_EPOCH. Every binary's root command calls it
// before any subcommand runs, so a malformed value exits non-zero with
// nothing written.
func Check() error {
	_, _, err := Pinned()
	return err
}

// Now returns the current time: the SOURCE_DATE_EPOCH instant in UTC when the
// variable is set, else the wall clock unchanged.
//
// A malformed value panics rather than falling back to the wall clock. The
// entry points reject it with Check before any work starts, so reaching the
// panic means an entry point skipped Check, and crashing is the only outcome
// that cannot silently write a non-reproducible timestamp.
func Now() time.Time {
	at, ok, err := Pinned()
	if err != nil {
		panic(err)
	}
	if ok {
		return at
	}
	return (*wall.Load())()
}

// Elapsed returns the real wall clock for measuring how long something took
// or how long ago it happened inside one process: a cache's refresh interval,
// a timeout. SOURCE_DATE_EPOCH does not apply, because it pins the timestamps
// okfctl writes, and a pinned interval clock never advances; a cache measured
// on it would never look at the disk again. Never write its value anywhere.
func Elapsed() time.Time {
	return (*wall.Load())()
}
