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

package searchcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/clock"
)

// A malformed SOURCE_DATE_EPOCH fails okfctl-search before it runs, naming the
// variable, and writes no index (issue #143).
func TestPlugin_MalformedSourceDateEpochFailsBeforeWriting(t *testing.T) {
	dir := writeSearchBundle(t)
	t.Setenv(clock.EnvVar, "not-a-number")
	_, err := runPlugin(t, "index", "build", dir)
	if err == nil || !strings.Contains(err.Error(), clock.EnvVar) {
		t.Fatalf("index build with a malformed %s: want an error naming it, got %v", clock.EnvVar, err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".okfctl")); !os.IsNotExist(statErr) {
		t.Fatalf("a refused run must write nothing; .okfctl exists (stat err %v)", statErr)
	}
}

// Negative control: a valid value lets the same command run.
func TestPlugin_ValidSourceDateEpochRuns(t *testing.T) {
	dir := writeSearchBundle(t)
	t.Setenv(clock.EnvVar, "1791599400")
	if out, err := runPlugin(t, "index", "build", dir); err != nil {
		t.Fatalf("index build with a valid %s: %v\n%s", clock.EnvVar, err, out)
	}
}
