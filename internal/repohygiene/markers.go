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

// Package repohygiene holds checks over the repository's own tracked files
// that no other gate covers. Its tests run in the build-test job's
// `go test ./...` step.
package repohygiene

import (
	"bytes"
	"strings"
)

// Marker is one git conflict marker line found in a file.
type Marker struct {
	Line int    // 1-based line number
	Text string // the line, without its line ending
}

// ConflictMarkers returns every line in src that git writes into a conflicted
// file: one that starts with "<<<<<<< " or ">>>>>>> ", or is exactly
// "=======". Matching is anchored to the whole line start, so a Markdown table
// rule, a setext underline of another length, an indented example, or an
// inline mention in prose or a code span is not a marker.
func ConflictMarkers(src []byte) []Marker {
	var found []Marker
	for i, raw := range bytes.Split(src, []byte("\n")) {
		line := strings.TrimSuffix(string(raw), "\r")
		if strings.HasPrefix(line, "<<<<<<< ") ||
			strings.HasPrefix(line, ">>>>>>> ") ||
			line == "=======" {
			found = append(found, Marker{Line: i + 1, Text: line})
		}
	}
	return found
}

// markerExclusions lists tracked files, by repo-relative path, that may hold
// conflict marker lines on purpose, each with its reason. Only a test fixture
// that exists to exercise marker handling, or a generated vendored file,
// belongs here. The list is empty: nothing in the tree needs one today, the
// marker tests build their markers at run time, and node_modules is not
// tracked.
var markerExclusions = map[string]string{}

// isBinary reports whether data looks like a binary file, using git's own
// heuristic: a NUL byte in the first 8000 bytes.
func isBinary(data []byte) bool {
	n := min(len(data), 8000)
	return bytes.IndexByte(data[:n], 0) >= 0
}
