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

// Package okf is the core in-memory model for an OKF bundle.
// It must not import cobra or any CLI package.
package okf

// Node is a single OKF concept: its bundle-relative path is its identity,
// its frontmatter carries typed metadata (type is required, OKF §4.1), and body
// holds the Markdown after the frontmatter block.
type Node struct {
	Path        string         // bundle-relative, e.g. "wine/tannin.md"
	Frontmatter map[string]any // parsed YAML frontmatter
	Body        string         // markdown after the frontmatter
	// HasFrontmatterBlock records whether a leading `---\n ... \n---` block was
	// physically present in the source, independent of whether it carried any
	// keys. Frontmatter is an empty (non-nil) map for BOTH "no block" and an
	// empty block (`---\n---`); this bit is the only way to tell them apart,
	// which §8/§12 validation needs (a present empty block is a violation).
	HasFrontmatterBlock bool
	// RawFrontmatter is the frontmatter block exactly as it appears in the
	// source, from the opening `---` through the closing fence line and its line
	// break. It is set only for reserved files (index.md, log.md), and it is
	// empty when no block is present. `index build` writes the bundle-root
	// index's block back from these bytes: OKF v0.3 §8.1 says a producer that
	// regenerates index.md MUST keep the existing root frontmatter, and §4 says
	// it SHOULD NOT re-serialize values it did not change.
	RawFrontmatter string
	// BodyLine is the 1-based line of the source file that Body starts on, so
	// a finding read from Body can name a file line. Zero when unknown (a Node
	// built in memory); readers treat it as 1.
	BodyLine int
	// InvalidUTF8 records that the source file is not valid UTF-8 (§4: "Each
	// concept is a UTF-8 Markdown file"), and InvalidUTF8Offset is the byte
	// offset of the first invalid sequence. Load sets both from the raw bytes,
	// which are gone once the file is parsed into strings; Validate reports
	// them. A Node built in memory leaves InvalidUTF8 false.
	InvalidUTF8       bool
	InvalidUTF8Offset int
}

// Type returns the node's type value ("" if absent or not a string).
func (n *Node) Type() string {
	if v, ok := n.Frontmatter["type"].(string); ok {
		return v
	}
	return ""
}

// Tags returns the node's frontmatter tags (§4.1), nil when absent. Tags are an
// optional YAML list; a scalar tag normalizes to a one-element list and non-string
// scalars coerce to their string form. This is the exported accessor for callers
// outside the package (e.g. semantic-search filters) that need a node's tags
// without reaching into frontmatter directly.
func (n *Node) Tags() []string {
	return nodeTags(n)
}
