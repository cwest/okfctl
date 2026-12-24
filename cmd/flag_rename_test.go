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
	"strings"
	"testing"
)

// TestRenamedFlags_OldNameStillWorks covers each renamed okfctl flag. The
// new name runs silently; the old name prints the same stdout, one notice
// line on stderr, and is gone from --help.
func TestRenamedFlags_OldNameStillWorks(t *testing.T) {
	trust := filepath.Join("..", "testdata", "transcripts", "curation-health", "mykb")
	sem := semanticBundle(t)
	buildTestIndex(t, sem)
	for _, tc := range []struct {
		cmd      []string
		help     []string
		old, new string
		value    string
		dir      string
	}{
		{[]string{"eval", "transparency"}, []string{"eval", "transparency"}, "grade-vocabulary-floor", "min-grade-vocabulary", "1", trust},
		{[]string{"lint", "--semantic"}, []string{"lint"}, "isolation-floor", "min-neighbor-score", "1.01", sem},
	} {
		t.Run(tc.new, func(t *testing.T) {
			args := func(flag string) []string {
				a := append([]string{}, tc.cmd...)
				return append(a, "--"+flag, tc.value, tc.dir)
			}
			newOut, newErr, err := runOKFSplit(t, args(tc.new)...)
			if err != nil {
				t.Fatalf("--%s: %v", tc.new, err)
			}
			if newErr != "" {
				t.Fatalf("--%s wrote to stderr: %q", tc.new, newErr)
			}
			oldOut, oldErr, err := runOKFSplit(t, args(tc.old)...)
			if err != nil {
				t.Fatalf("--%s: %v", tc.old, err)
			}
			if oldOut != newOut {
				t.Errorf("--%s stdout differs from --%s:\n old %q\n new %q", tc.old, tc.new, oldOut, newOut)
			}
			want := "okfctl: --" + tc.old + " is deprecated; use --" + tc.new + " instead\n"
			if oldErr != want {
				t.Errorf("--%s stderr = %q, want %q", tc.old, oldErr, want)
			}
			help, _, err := runOKFSplit(t, append(tc.help, "--help")...)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(help, tc.old) || !strings.Contains(help, "--"+tc.new) {
				t.Errorf("help must list --%s and hide --%s:\n%s", tc.new, tc.old, help)
			}
		})
	}
}
