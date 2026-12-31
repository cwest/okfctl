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

import "strings"

// Check names for the findings lint and eval transparency emit. Each one is
// the legacy `check` string a finding has always carried, and each maps to
// exactly one Rule in the registry below. CheckOneWayLink and CheckMinBacklinks
// live beside their detectors in lint_oneway.go, and CheckTitleLength and
// CheckTitleSubtitle in lint_title.go. A finding sets Check only from
// one of these constants (TestRules_NoAdHocCheckNames).
const (
	CheckOrphan                = "orphan"
	CheckMissingXref           = "missing-xref"
	CheckBrokenLink            = "broken-link"
	CheckCoverageGap           = "coverage-gap"
	CheckTypeHygiene           = "type-hygiene"
	CheckTagHygiene            = "tag-hygiene"
	CheckStatusLifecycle       = "status-lifecycle"
	CheckSpecVersion           = "spec-version"
	CheckSourceMissingResource = "source-missing-resource"
	CheckTimestampForm         = "timestamp-form"
	CheckVerifiedEvent         = "verified-event"
	CheckSupersededBy          = "superseded-by"
	CheckFootnoteDefinition    = "footnote-definition"
	CheckFootnoteRefRepeat     = "footnote-ref-repeat"
	CheckSimilarUnlinked       = "similar-unlinked"
	CheckNoSemanticNeighbors   = "no-semantic-neighbors"
	CheckStaleIndex            = "stale-index"
	CheckSimilarUnlinkedCapped = "similar-unlinked-capped"
	CheckGradeMissing          = "grade-missing"
	CheckGradeVocabulary       = "grade-vocabulary"
	CheckUncited               = "uncited"
	CheckCitationUnresolved    = "citation-unresolved"

	CheckComputationRuntime      = "computation-runtime"
	CheckComputationMissing      = "computation-missing"
	CheckComputationFileAndFence = "computation-file-and-fence"
	CheckComputationPath         = "computation-path"
	CheckComputationParameter    = "computation-parameter"
)

// Level is a rule's default severity. Every okfctl rule is advisory curation
// guidance, never a conformance failure (validate owns those), so every rule is
// a note. The values follow SARIF's result levels.
type Level string

// LevelNote is the level of every registered rule.
const LevelNote Level = "note"

// RulesReferenceURL is the published rule reference. Each rule's HelpURI is
// this page plus the rule's anchor.
const RulesReferenceURL = "https://okfctl.dev/reference/rules/"

// Rule is one registered finding type. ID is the stable identifier a CI config
// holds onto; renaming or removing one is a breaking change (ADR 0008).
type Rule struct {
	// ID is hierarchical: okf/<group>/<name>.
	ID string
	// Check is the legacy check name findings carry in their `check` member.
	Check string
	// Name is a short PascalCase name, for tools that want one (SARIF's
	// rule name).
	Name string
	// Description is one line saying what the rule flags.
	Description string
	// Level is the default severity.
	Level Level
	// HelpURI is the rule's entry on the published rule reference.
	HelpURI string
	// Command is the okfctl invocation that runs the rule.
	Command string
	// Spec names the OKF v0.3 sections the rule reads, by number and heading,
	// for the reference page. Empty when the rule is okfctl's own curation
	// judgment rather than a reading of the spec.
	Spec []string
}

// Anchor is the rule's fragment on the reference page: its ID with each "/"
// turned into "-" (okf/link/broken becomes okf-link-broken).
func (r Rule) Anchor() string { return strings.ReplaceAll(r.ID, "/", "-") }

// Commands that run the rules, as the reference page names them.
const (
	cmdLint         = "okfctl lint"
	cmdLintOneWay   = "okfctl lint --check one-way-link"
	cmdLintTitleLen = "okfctl lint --check title-length"
	cmdLintTitleSub = "okfctl lint --check title-subtitle"
	cmdLintBacklink = "okfctl lint --since <ref> --min-backlinks <n>"
	cmdLintSemantic = "okfctl lint --semantic"
	cmdEval         = "okfctl eval transparency"
)

// Spec sections the rules read, by number and heading as the v0.3 text titles
// them. Written without a section sign because the reference page shows them
// to readers (TestUserStrings_NoSectionSigns).
const (
	specFrontmatter = "4.1 Frontmatter"
	specProvenance  = "5 Provenance, trust, and lifecycle"
	specSources     = "5.1 Provenance: sources"
	specTrust       = "5.2 Trust: generated and verified"
	specLifecycle   = "5.4 Lifecycle: status and superseded_by"
	specLinks       = "6.1 Links between concepts"
	specPathFields  = "6.2 Path fields"
	specGraph       = "6.4 The bundle graph"
	specBundleMeta  = "8.1 Bundle metadata"
	specVersioning  = "12 Versioning"
	specContract    = "10.2 Contract fields"
	specComputation = "10.3 The computation"
	specConsumer    = "11.2 Consumer rules"
)

// rules is the registry, in reference-page order. Spec citations are to OKF
// v0.3 (§4.1, §5, §5.1, §5.2, §5.4, §6.1, §6.2, §6.4, §8.1, §10.2, §10.3,
// §11.2, §12) and match the
// comments on each detector. A rule with no citation is okfctl's own curation
// judgment; the spec defines none of them as a failure, which is why every
// rule is a note.
var rules = []Rule{
	// Links and the graph.
	rule("okf/link/broken", CheckBrokenLink, "BrokenLink", cmdLint,
		"a link or path field resolves to no node, but a node with that file name exists elsewhere in the bundle",
		specLinks, specPathFields),
	rule("okf/link/missing-xref", CheckMissingXref, "MissingCrossReference", cmdLint,
		"the body names another node's title but does not link to it"),
	rule("okf/link/one-way", CheckOneWayLink, "OneWayLink", cmdLintOneWay,
		"a node links to another node that does not link back (opt-in)",
		specGraph),
	rule("okf/graph/orphan", CheckOrphan, "Orphan", cmdLint,
		"no node, index.md, or log.md links to the node",
		specGraph),
	rule("okf/graph/min-backlinks", CheckMinBacklinks, "MinBacklinks", cmdLintBacklink,
		"a node added since the ref has fewer inbound links from other nodes than the minimum given (opt-in)",
		specGraph),

	// Coverage and hygiene.
	rule("okf/coverage/gap", CheckCoverageGap, "CoverageGap", cmdLint,
		"an alias a node declares is mentioned by several nodes but has no node of its own"),
	rule("okf/hygiene/type", CheckTypeHygiene, "TypeHygiene", cmdLint,
		"type values that differ only by case or a plural s",
		specFrontmatter),
	rule("okf/hygiene/tag", CheckTagHygiene, "TagHygiene", cmdLint,
		"tags that fold to one spelling by case, separators, or a plural of a tag already in use"),

	// Frontmatter.
	rule("okf/frontmatter/status-lifecycle", CheckStatusLifecycle, "StatusLifecycle", cmdLint,
		"a status the spec does not define, so the node is not stable",
		specLifecycle),
	rule("okf/frontmatter/spec-version", CheckSpecVersion, "PerNodeSpecVersion", cmdLint,
		"a per-node okf_spec_version key; the version belongs on the bundle-root index.md",
		specBundleMeta, specVersioning),
	rule("okf/frontmatter/source-missing-resource", CheckSourceMissingResource, "SourceMissingResource", cmdLint,
		"a sources entry with no resource",
		specSources),
	rule("okf/frontmatter/timestamp-form", CheckTimestampForm, "TimestampForm", cmdLint,
		"a timestamp that is neither an RFC 3339 date-time with an offset nor a plain date",
		specProvenance),
	rule("okf/frontmatter/verified-event", CheckVerifiedEvent, "VerifiedEvent", cmdLint,
		"a verified event missing its by or at key",
		specTrust),
	rule("okf/frontmatter/superseded-by", CheckSupersededBy, "SupersededBy", cmdLint,
		"a superseded_by that finds no concept, or sits on a node that is not deprecated",
		specLifecycle, specPathFields),

	// Attested Computation contracts. Only a node whose type is exactly
	// Attested Computation is checked.
	rule("okf/computation/runtime", CheckComputationRuntime, "ComputationRuntime", cmdLint,
		"an Attested Computation with no runtime, which the type requires",
		specContract, specConsumer),
	rule("okf/computation/missing", CheckComputationMissing, "ComputationMissing", cmdLint,
		"an Attested Computation that gives a consumer nothing to run: it sets no computation file, and its Computation section holds no fenced code block, so it is not attestable",
		specComputation),
	rule("okf/computation/file-and-fence", CheckComputationFileAndFence, "ComputationFileAndFence", cmdLint,
		"an Attested Computation that gives its computation both as a file and as a fenced code block",
		specComputation),
	rule("okf/computation/path", CheckComputationPath, "ComputationPath", cmdLint,
		"a computation value that is not a path, or a path that finds no file in the bundle, so the concept is not attestable",
		specComputation, specPathFields),
	rule("okf/computation/parameter", CheckComputationParameter, "ComputationParameter", cmdLint,
		"a parameters entry on an Attested Computation missing its name or type",
		specContract, specConsumer),

	// Footnotes.
	rule("okf/footnote/definition", CheckFootnoteDefinition, "FootnoteDefinition", cmdLint,
		"a footnote label defined twice, or a definition with no text"),
	rule("okf/footnote/ref-repeat", CheckFootnoteRefRepeat, "FootnoteRefRepeat", cmdLint,
		"one footnote label twice in a run of adjacent references"),

	// Semantic checks, read from the okfctl-search index.
	rule("okf/semantic/similar-unlinked", CheckSimilarUnlinked, "SimilarUnlinked", cmdLintSemantic,
		"two nodes read alike and have no link between them"),
	rule("okf/semantic/no-neighbors", CheckNoSemanticNeighbors, "NoSemanticNeighbors", cmdLintSemantic,
		"no other node reads close to this one"),
	rule("okf/semantic/stale-index", CheckStaleIndex, "StaleSemanticIndex", cmdLintSemantic,
		"nodes missing from the semantic index, which lint could not check"),
	rule("okf/semantic/similar-unlinked-capped", CheckSimilarUnlinkedCapped, "SimilarUnlinkedCapped", cmdLintSemantic,
		"similar-unlinked pairs outside the top N of both their nodes, which lint counts in one finding instead of listing"),

	// Trust: okfctl's own TACA Transparency checks, not spec rules.
	rule("okf/trust/grade-missing", CheckGradeMissing, "GradeMissing", cmdEval,
		"the node has neither an epistemic nor an authority grade"),
	rule("okf/trust/grade-vocabulary", CheckGradeVocabulary, "GradeVocabulary", cmdEval,
		"a grade value so few nodes use that it is likely a typo"),
	rule("okf/trust/uncited", CheckUncited, "Uncited", cmdEval,
		"the node cites nothing: its sources list and Citations section are empty, and it links to no other node"),
	rule("okf/trust/citation-unresolved", CheckCitationUnresolved, "CitationUnresolved", cmdEval,
		"a sources entry names a .md path in the bundle that does not exist",
		specPathFields),

	// Title hygiene, opt-in. These sit last, not with the other hygiene
	// rules: a SARIF result's ruleIndex is its rule's place in this list, so
	// a rule added mid-list would move the index of every rule after it.
	rule("okf/hygiene/title-length", CheckTitleLength, "TitleLength", cmdLintTitleLen,
		"a title longer than the bundle's title_max_chars, counted in characters (opt-in)",
		specFrontmatter),
	rule("okf/hygiene/title-subtitle", CheckTitleSubtitle, "TitleSubtitle", cmdLintTitleSub,
		"a title that carries a subtitle after an em dash, an en dash, a colon, or a semicolon followed by a space (opt-in)",
		specFrontmatter),
}

func rule(id, check, name, command, description string, spec ...string) Rule {
	r := Rule{ID: id, Check: check, Name: name, Description: description,
		Level: LevelNote, Command: command, Spec: spec}
	r.HelpURI = RulesReferenceURL + "#" + r.Anchor()
	return r
}

var rulesByCheck = func() map[string]Rule {
	m := make(map[string]Rule, len(rules))
	for _, r := range rules {
		m[r.Check] = r
	}
	return m
}()

// Rules returns every registered rule, in reference-page order. The slice is a
// copy.
func Rules() []Rule { return append([]Rule(nil), rules...) }

// RuleForCheck returns the rule a legacy check name maps to.
func RuleForCheck(check string) (Rule, bool) {
	r, ok := rulesByCheck[check]
	return r, ok
}

// assignLintRuleIDs sets each finding's RuleID from its check. An unregistered
// check gets none rather than an invented one; the registry tests keep that
// from happening for any check the code emits.
func assignLintRuleIDs(fs []LintFinding) {
	for i := range fs {
		fs[i].RuleID = rulesByCheck[fs[i].Check].ID
	}
}

func assignEvalRuleIDs(fs []EvalFinding) {
	for i := range fs {
		fs[i].RuleID = rulesByCheck[fs[i].Check].ID
	}
}
