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

package okf

import (
	"flag"
	"testing"
)

// diffCorpus names a real bundle for the differential tests to run over in
// addition to the fixtures. A real corpus holds shapes no fixture anticipated:
//
//	go test ./internal/okf/ -run 'EqualsRegex|EqualRegex|BundlesEqual' -diff-corpus <bundle dir>
//
// It is a test flag rather than an environment variable so that the path
// reaches Load only from the test binary's command line.
var diffCorpus = flag.String("diff-corpus", "", "bundle directory for the prose differential tests")

// loadDiffCorpus loads the -diff-corpus bundle, or returns nil when the flag
// is unset.
func loadDiffCorpus(t *testing.T) *Bundle {
	t.Helper()
	if *diffCorpus == "" {
		return nil
	}
	b, err := Load(*diffCorpus)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
