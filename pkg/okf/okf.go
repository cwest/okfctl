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

import iokf "github.com/cwest/okfctl/internal/okf"

// Load reads the bundle rooted at root. It walks the tree once and parses
// every Markdown file, and it writes nothing.
//
// A .md file with a non-empty type is a concept; one with no frontmatter or
// no type is not (OKF v0.3 section 3.2, rule 2), and ValidateWarnings names
// it. BuildGraph lists the concepts. Vendored and derived directories
// (node_modules, dist, and the like) are skipped and named by
// Bundle.SkippedDirs unless WithNoIgnore is passed. A symlink that resolves
// outside root is not read and is named by Bundle.EscapedSymlinks.
//
// Load fails only when root cannot be walked. A bundle that does not conform
// to the spec still loads; Validate reports what is wrong with it.
func Load(root string, opts ...LoadOption) (*Bundle, error) {
	b, err := iokf.Load(root, opts...)
	if err != nil {
		return nil, err
	}
	return &Bundle{b: b}, nil
}

// WithNoIgnore makes Load walk every directory, including the vendored and
// derived ones it skips by default. Dot directories are never part of a
// bundle.
func WithNoIgnore() LoadOption { return iokf.WithNoIgnore() }

// Validate checks that b conforms to the OKF spec (OKF v0.3 section 11.1) and
// returns one Finding per violation, sorted by path. An empty result means
// the bundle conforms. It is what okfctl validate prints as FAIL lines.
//
// It never rejects a type value it does not know: the spec leaves type open.
func Validate(b *Bundle) []Finding { return iokf.Validate(b.b) }

// ValidateWarnings returns the .md files that are not concepts because they
// have no frontmatter or no type (OKF v0.3 section 3.2, rule 2). They do not
// affect conformance. okfctl validate prints them as warnings.
func ValidateWarnings(b *Bundle) []Finding { return iokf.ValidateWarnings(b.b) }

// Lint runs the structural curation checks okfctl lint runs by default, plus
// any opt-in checks named in opts.Checks, and returns findings sorted by path
// and then check. Findings are advice, never spec failures. Each carries the
// stable rule ID from okfctl's rule registry in RuleID.
//
// Lint does not run the semantic checks (they need an embedding index), does
// not read the bundle's .okf lint_checks key, and does not scope to a git
// range; okfctl lint does those around this call.
func Lint(b *Bundle, opts LintOptions) []LintFinding { return iokf.Lint(b.b, opts) }

// OptionalLintChecks lists the check names LintOptions.Checks accepts.
func OptionalLintChecks() []string { return iokf.OptionalLintChecks() }

// Analyze builds the curation report okfctl analyze prints: coverage,
// epistemic and lifecycle distributions, freshness, connectivity, synthesis
// clusters, and structure. A zero field in opts takes its default.
//
// Freshness is measured from okfctl's clock: the SOURCE_DATE_EPOCH instant
// when that variable is set, else the current time. A SOURCE_DATE_EPOCH that
// is not a whole number of seconds makes Analyze panic, as it makes okfctl
// exit before any work.
func Analyze(b *Bundle, opts AnalyzeOptions) AnalyzeReport { return iokf.Analyze(b.b, opts) }

// DefaultAnalyzeOptions returns the thresholds okfctl analyze uses when no
// flag overrides them.
func DefaultAnalyzeOptions() AnalyzeOptions { return iokf.DefaultAnalyzeOptions() }

// BuildGraph returns b's concept-node link graph (OKF v0.3 section 6.4), the
// value okfctl graph export --format json prints. Nodes are sorted by path
// and edges by source and then target.
func BuildGraph(b *Bundle) Graph { return iokf.BuildGraph(b.b) }

// Search runs a case-insensitive substring query over b's concept nodes, the
// lexical search okfctl search runs. field limits where the query must match;
// FieldAny matches the title, a tag, the type, or the body. An empty query
// returns nothing. Results are sorted by path.
func Search(b *Bundle, query string, field SearchField) []SearchResult {
	return iokf.Search(b.b, query, field)
}

// Neighborhood returns the concept nodes within depth links of start,
// following links in both directions, sorted by distance and then path. The
// start node is not included and a depth below 1 counts as 1. ok is false
// when start is not a concept path in b. It is okfctl search --neighbors.
func Neighborhood(b *Bundle, start string, depth int) (results []NeighborResult, ok bool) {
	return iokf.Neighborhood(b.b, start, depth)
}
