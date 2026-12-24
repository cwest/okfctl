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
	"slices"

	iokf "github.com/cwest/okfctl/internal/okf"
)

// ADR 0010 decides how types are exposed. Bundle is a small struct of its own,
// because okfctl's bundle type carries an in-memory mutator, the link
// resolver, and the provenance model, none of which is part of this API. The
// result and option types are aliases for okfctl's own types: their fields are
// already the JSON okfctl prints, which ADR 0007 promises, and they have no
// methods. Every exported field of an aliased type is public API; api.txt
// lists them all.

// Bundle is a loaded bundle. Get one from Load and pass it to the functions
// in this package. It is read-only: nothing here changes it or the files it
// was read from.
type Bundle struct {
	b *iokf.Bundle
}

// Root returns the directory Load was given.
func (b *Bundle) Root() string { return b.b.Root }

// OkfVersion returns the OKF version okfctl reads the bundle as: the version
// it declares, or okfctl's default when it declares none.
func (b *Bundle) OkfVersion() string { return b.b.OkfVersion }

// DeclaredOkfVersion returns the okf_version the bundle declares in its root
// index.md (or the legacy .okf file), or "" when it declares none (OKF v0.3
// section 12).
func (b *Bundle) DeclaredOkfVersion() string { return b.b.DeclaredOkfVersion }

// SkippedDirs returns the bundle-relative paths of the vendored and derived
// directories Load skipped, sorted. It is empty after WithNoIgnore.
func (b *Bundle) SkippedDirs() []string { return slices.Clone(b.b.SkippedDirs) }

// EscapedSymlinks returns the bundle-relative paths of the symlinks Load did
// not read because they resolve outside the bundle root (OKF v0.3 section
// 3.2, rule 5), sorted.
func (b *Bundle) EscapedSymlinks() []string { return slices.Clone(b.b.EscapedSymlinks) }

// LoadOption changes how Load walks a bundle.
type LoadOption = iokf.LoadOption

// Finding is one conformance violation or warning. Path is bundle-relative.
type Finding = iokf.Finding

// LintFinding is one curation finding. Check is the check name and RuleID the
// stable rule ID (okf/link/broken for broken-link).
type LintFinding = iokf.LintFinding

// LintOptions configures Lint.
type LintOptions = iokf.LintOptions

// AnalyzeOptions configures Analyze. A zero field takes its default.
type AnalyzeOptions = iokf.AnalyzeOptions

// The parts of an AnalyzeReport, one type per dimension and finding.
type (
	AnalyzeReport      = iokf.AnalyzeReport
	AnalyzeSummary     = iokf.AnalyzeSummary
	AnalyzeNodeRef     = iokf.AnalyzeNodeRef
	CoverageReport     = iokf.CoverageReport
	DanglingLink       = iokf.DanglingLink
	ThinNode           = iokf.ThinNode
	EpistemicReport    = iokf.EpistemicReport
	EpistemicCount     = iokf.EpistemicCount
	LifecycleReport    = iokf.LifecycleReport
	StatusCount        = iokf.StatusCount
	LifecycleNode      = iokf.LifecycleNode
	FreshnessReport    = iokf.FreshnessReport
	StaleAfterNode     = iokf.StaleAfterNode
	AgingNode          = iokf.AgingNode
	TimeSensitiveNode  = iokf.TimeSensitiveNode
	ConnectivityReport = iokf.ConnectivityReport
	WeaklyLinked       = iokf.WeaklyLinked
	ClusterFinding     = iokf.ClusterFinding
	StructureReport    = iokf.StructureReport
	DuplicateGroup     = iokf.DuplicateGroup
	SlugPair           = iokf.SlugPair
)

// Graph is a bundle's concept-node link graph.
type Graph = iokf.Graph

// GraphNode is one concept node in a Graph.
type GraphNode = iokf.GraphNode

// GraphEdge is one resolved link between two concept nodes in a Graph.
type GraphEdge = iokf.GraphEdge

// SearchField names where a Search query must match.
type SearchField = iokf.SearchField

// The fields a Search query can be limited to.
const (
	FieldAny   = iokf.FieldAny
	FieldTitle = iokf.FieldTitle
	FieldTag   = iokf.FieldTag
	FieldType  = iokf.FieldType
	FieldBody  = iokf.FieldBody
)

// SearchResult is one Search hit and the fields it matched on.
type SearchResult = iokf.SearchResult

// NeighborResult is one node Neighborhood reached and its distance in links.
type NeighborResult = iokf.NeighborResult
