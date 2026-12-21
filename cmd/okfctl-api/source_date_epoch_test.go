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

package main

import (
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/clock"
)

// A malformed SOURCE_DATE_EPOCH fails okfctl-api before the server starts,
// naming the variable (issue #143). The loopback address and a real bundle
// make the hook the only thing that can refuse.
func TestServe_MalformedSourceDateEpochRefusedBeforeStart(t *testing.T) {
	t.Setenv(clock.EnvVar, "1.5")
	_, err := runPlugin(t, "serve", "--addr", "127.0.0.1:0", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), clock.EnvVar) {
		t.Fatalf("serve with a malformed %s: want an error naming it, got %v", clock.EnvVar, err)
	}
}
