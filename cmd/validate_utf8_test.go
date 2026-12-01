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
	"strconv"
	"strings"
	"testing"
)

// Positive control (§4: "Each concept is a UTF-8 Markdown file"): a concept
// with invalid UTF-8 in its body fails validate, and the FAIL line names the
// file and the byte offset of the first invalid sequence.
func TestConformance_ValidateCmd_Section4_InvalidUTF8Fails(t *testing.T) {
	root := t.TempDir()
	content := "---\ntype: Reference\ntitle: Tannin\n---\n\n# Tannin\n\nbad \xff\xfe bytes\n"
	mustWrite(t, filepath.Join(root, "wine", "tannin.md"), content)
	mustWrite(t, filepath.Join(root, "wine", "oak.md"), "---\ntype: Reference\ntitle: Oak\n---\n\n# Oak\n")

	out, err := runOKF(t, "validate", root)
	if err == nil {
		t.Fatalf("validate must fail on a file that is not valid UTF-8:\n%s", out)
	}
	want := "FAIL wine/tannin.md: file is not valid UTF-8 (first invalid sequence at byte offset " + strconv.Itoa(strings.Index(content, "\xff")) + ")"
	if !strings.Contains(out, want) {
		t.Errorf("validate output lacks %q:\n%s", want, out)
	}
	if strings.Contains(out, "wine/oak.md") {
		t.Errorf("a valid sibling drew a finding:\n%s", out)
	}
	if !strings.Contains(err.Error(), "1 conformance finding(s)") {
		t.Errorf("err = %v, want 1 conformance finding", err)
	}
}

// Negative control (§4): valid non-ASCII in paths, frontmatter and body is
// valid UTF-8 and passes clean.
func TestConformance_ValidateCmd_Section4_ValidNonASCIIPasses(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "café", "ñandú.md"), "---\ntype: Concept\ntitle: Ñandú\n---\n\n# Ñandú\n\nÜber 🍷 café.\n")
	mustWrite(t, filepath.Join(root, "🍷notes", "tasting.md"), "---\ntype: Note\ntitle: 🍷 Tasting\n---\n\n# 🍷 Tasting\n")
	mustWrite(t, filepath.Join(root, "🍷notes", "index.md"), "# 🍷notes\n\n- [🍷 Tasting](tasting.md)\n")

	out, err := runOKF(t, "validate", root)
	if err != nil {
		t.Fatalf("validate: %v\n%s", err, out)
	}
	if !strings.Contains(out, "OK: bundle conforms to the OKF spec floor") {
		t.Errorf("want OK line:\n%s", out)
	}
}
