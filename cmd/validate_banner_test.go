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
	"testing"
)

// TestValidate_ConformantBanner_Section11_1 pins the line a passing validate
// prints. OKF v0.3 §11.1 calls a bundle that meets its rules "conformant",
// so the banner says the bundle conforms to the spec version okfctl checks.
// The templates run adds the overlay to the same sentence.
func TestValidate_ConformantBanner_Section11_1(t *testing.T) {
	dir := filepath.Join("..", "testdata", "good-bundle")
	out, err := runOKF(t, "validate", dir)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if want := "OK: bundle conforms to OKF v0.3\n"; out != want {
		t.Fatalf("validate printed %q, want %q", out, want)
	}
}
