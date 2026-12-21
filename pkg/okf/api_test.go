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

package okf_test

import (
	"os"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/apisurface"
)

// apiFile is the committed public surface of this package. ADR 0010: the
// facade aliases internal/okf types, so an exported field or method added
// there is public API here with no edit to this package. This file makes
// every such change a diff in review.
const apiFile = "api.txt"

// TestAPISurface_NoDrift fails when the exported surface of pkg/okf (its
// functions, constants, aliases, and every exported field and method the
// aliases reach) differs from api.txt. Regenerate with:
//
//	go run ./cmd/gendocs
func TestAPISurface_NoDrift(t *testing.T) {
	got, leaks, err := apisurface.Package(apisurface.FacadePath, apisurface.InnerPath, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(leaks) != 0 {
		t.Errorf("the public API reaches internal/okf types with no alias in pkg/okf: %s.\n"+
			"A caller can hold these values but cannot name their type. Add an alias for each, or stop exposing it (ADR 0010).",
			strings.Join(leaks, ", "))
	}
	want, err := os.ReadFile(apiFile)
	if err != nil {
		t.Fatalf("read %s: %v\nGenerate it with: go run ./cmd/gendocs", apiFile, err)
	}
	if got != string(want) {
		t.Errorf("pkg/okf's public API differs from the committed %s.\n"+
			"If the change is intended, regenerate it with:\n\n    go run ./cmd/gendocs\n\n"+
			"and commit the diff so the API change is reviewed (ADR 0010).\n%s",
			apiFile, apisurface.Diff(string(want), got))
	}
}
