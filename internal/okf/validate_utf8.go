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
	"strconv"
	"unicode/utf8"
)

// firstInvalidUTF8 returns the byte offset of the first invalid UTF-8
// sequence in src, or -1 when src is valid UTF-8. Overlong encodings,
// surrogate halves and truncated sequences are all invalid, matching
// utf8.Valid.
func firstInvalidUTF8(src []byte) int {
	for i := 0; i < len(src); {
		r, size := utf8.DecodeRune(src[i:])
		if r == utf8.RuneError && size == 1 {
			return i
		}
		i += size
	}
	return -1
}

// markEncoding records on n whether src, the file's raw bytes, is valid
// UTF-8 (§4). It returns n for chaining at the Load call sites.
func markEncoding(n *Node, src []byte) *Node {
	if utf8.Valid(src) {
		return n
	}
	n.InvalidUTF8 = true
	n.InvalidUTF8Offset = firstInvalidUTF8(src)
	return n
}

// encodingFinding returns the §4 finding for a node whose source is not
// valid UTF-8, and false when the source is valid.
func encodingFinding(path string, n *Node) (Finding, bool) {
	if !n.InvalidUTF8 {
		return Finding{}, false
	}
	return Finding{
		Path:    path,
		Message: "file is not valid UTF-8 (first invalid sequence at byte offset " + strconv.Itoa(n.InvalidUTF8Offset) + "); OKF Markdown files are UTF-8 (OKF spec, \"Concept documents\")",
	}, true
}
