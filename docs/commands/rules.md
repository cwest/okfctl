# Rule reference

Every finding `okfctl lint` and `okfctl eval transparency` report belongs to
one rule on this page. With `--format json`, each finding carries its rule's ID
as `rule_id`, next to the older `check` name. A CI job that waives or counts
findings should key on `rule_id`.

Rule IDs are stable. A release can add a rule, but renaming or removing one
is a breaking change that ships only in a major release, with release notes
that say so. Every rule is a `note`: lint and eval transparency give curation
advice, and only `--strict` turns a finding into a failed build. `validate`
checks the spec itself and has no rule IDs.

This page is generated from the rule registry in the okfctl source
(`internal/okf/rules.go`), and a test fails when the two disagree.

| Rule ID | Check | Run by | What it flags |
|---|---|---|---|
| [`okf/link/broken`](#okf-link-broken) | `broken-link` | `okfctl lint` | a link or path field resolves to no node, but a node with that file name exists elsewhere in the bundle |
| [`okf/link/missing-xref`](#okf-link-missing-xref) | `missing-xref` | `okfctl lint` | the body names another node's title but does not link to it |
| [`okf/link/one-way`](#okf-link-one-way) | `one-way-link` | `okfctl lint --check one-way-link` | a node links to another node that does not link back (opt-in) |
| [`okf/graph/orphan`](#okf-graph-orphan) | `orphan` | `okfctl lint` | no node, index.md, or log.md links to the node |
| [`okf/graph/min-backlinks`](#okf-graph-min-backlinks) | `min-backlinks` | `okfctl lint --since <ref> --min-backlinks <n>` | a node added since the ref has fewer inbound links from other nodes than the minimum given (opt-in) |
| [`okf/coverage/gap`](#okf-coverage-gap) | `coverage-gap` | `okfctl lint` | an alias a node declares is mentioned by several nodes but has no node of its own |
| [`okf/hygiene/type`](#okf-hygiene-type) | `type-hygiene` | `okfctl lint` | type values that differ only by case or a plural s |
| [`okf/hygiene/tag`](#okf-hygiene-tag) | `tag-hygiene` | `okfctl lint` | tags that fold to one spelling by case, separators, or a plural of a tag already in use |
| [`okf/frontmatter/status-lifecycle`](#okf-frontmatter-status-lifecycle) | `status-lifecycle` | `okfctl lint` | a status the spec does not define, so the node is not stable |
| [`okf/frontmatter/spec-version`](#okf-frontmatter-spec-version) | `spec-version` | `okfctl lint` | a per-node okf_spec_version key; the version belongs on the bundle-root index.md |
| [`okf/frontmatter/source-missing-resource`](#okf-frontmatter-source-missing-resource) | `source-missing-resource` | `okfctl lint` | a sources entry with no resource |
| [`okf/frontmatter/timestamp-form`](#okf-frontmatter-timestamp-form) | `timestamp-form` | `okfctl lint` | a timestamp that is neither an RFC 3339 date-time with an offset nor a plain date |
| [`okf/frontmatter/verified-event`](#okf-frontmatter-verified-event) | `verified-event` | `okfctl lint` | a verified event missing its by or at key |
| [`okf/frontmatter/superseded-by`](#okf-frontmatter-superseded-by) | `superseded-by` | `okfctl lint` | a superseded_by that finds no concept, or sits on a node that is not deprecated |
| [`okf/computation/runtime`](#okf-computation-runtime) | `computation-runtime` | `okfctl lint` | an Attested Computation with no runtime, which the type requires |
| [`okf/computation/missing`](#okf-computation-missing) | `computation-missing` | `okfctl lint` | an Attested Computation that gives a consumer nothing to run: it sets no computation file, and its Computation section holds no fenced code block, so it is not attestable |
| [`okf/computation/file-and-fence`](#okf-computation-file-and-fence) | `computation-file-and-fence` | `okfctl lint` | an Attested Computation that gives its computation both as a file and as a fenced code block |
| [`okf/computation/path`](#okf-computation-path) | `computation-path` | `okfctl lint` | a computation value that is not a path, or a path that finds no file in the bundle, so the concept is not attestable |
| [`okf/computation/parameter`](#okf-computation-parameter) | `computation-parameter` | `okfctl lint` | a parameters entry on an Attested Computation missing its name or type |
| [`okf/footnote/definition`](#okf-footnote-definition) | `footnote-definition` | `okfctl lint` | a footnote label defined twice, or a definition with no text |
| [`okf/footnote/ref-repeat`](#okf-footnote-ref-repeat) | `footnote-ref-repeat` | `okfctl lint` | one footnote label twice in a run of adjacent references |
| [`okf/semantic/similar-unlinked`](#okf-semantic-similar-unlinked) | `similar-unlinked` | `okfctl lint --semantic` | two nodes read alike and have no link between them |
| [`okf/semantic/no-neighbors`](#okf-semantic-no-neighbors) | `no-semantic-neighbors` | `okfctl lint --semantic` | no other node reads close to this one |
| [`okf/semantic/stale-index`](#okf-semantic-stale-index) | `stale-index` | `okfctl lint --semantic` | nodes missing from the semantic index, which lint could not check |
| [`okf/semantic/similar-unlinked-capped`](#okf-semantic-similar-unlinked-capped) | `similar-unlinked-capped` | `okfctl lint --semantic` | similar-unlinked pairs outside the top N of both their nodes, which lint counts in one finding instead of listing |
| [`okf/trust/grade-missing`](#okf-trust-grade-missing) | `grade-missing` | `okfctl eval transparency` | the node has neither an epistemic nor an authority grade |
| [`okf/trust/grade-vocabulary`](#okf-trust-grade-vocabulary) | `grade-vocabulary` | `okfctl eval transparency` | a grade value so few nodes use that it is likely a typo |
| [`okf/trust/uncited`](#okf-trust-uncited) | `uncited` | `okfctl eval transparency` | the node cites nothing: its sources list and Citations section are empty, and it links to no other node |
| [`okf/trust/citation-unresolved`](#okf-trust-citation-unresolved) | `citation-unresolved` | `okfctl eval transparency` | a sources entry names a .md path in the bundle that does not exist |
| [`okf/hygiene/title-length`](#okf-hygiene-title-length) | `title-length` | `okfctl lint --check title-length` | a title longer than the bundle's title_max_chars, counted in characters (opt-in) |
| [`okf/hygiene/title-subtitle`](#okf-hygiene-title-subtitle) | `title-subtitle` | `okfctl lint --check title-subtitle` | a title that carries a subtitle after an em dash, an en dash, a colon, or a semicolon followed by a space (opt-in) |

<a id="okf-link-broken"></a>

## `okf/link/broken`

A link or path field resolves to no node, but a node with that file name exists elsewhere in the bundle.

- Check: `broken-link`
- Name: `BrokenLink`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 6.1 Links between concepts; 6.2 Path fields

<a id="okf-link-missing-xref"></a>

## `okf/link/missing-xref`

The body names another node's title but does not link to it.

- Check: `missing-xref`
- Name: `MissingCrossReference`
- Level: `note`
- Run by: `okfctl lint`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-link-one-way"></a>

## `okf/link/one-way`

A node links to another node that does not link back (opt-in).

- Check: `one-way-link`
- Name: `OneWayLink`
- Level: `note`
- Run by: `okfctl lint --check one-way-link`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 6.4 The bundle graph

<a id="okf-graph-orphan"></a>

## `okf/graph/orphan`

No node, index.md, or log.md links to the node.

- Check: `orphan`
- Name: `Orphan`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 6.4 The bundle graph

<a id="okf-graph-min-backlinks"></a>

## `okf/graph/min-backlinks`

A node added since the ref has fewer inbound links from other nodes than the minimum given (opt-in).

- Check: `min-backlinks`
- Name: `MinBacklinks`
- Level: `note`
- Run by: `okfctl lint --since <ref> --min-backlinks <n>`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 6.4 The bundle graph

<a id="okf-coverage-gap"></a>

## `okf/coverage/gap`

An alias a node declares is mentioned by several nodes but has no node of its own.

- Check: `coverage-gap`
- Name: `CoverageGap`
- Level: `note`
- Run by: `okfctl lint`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-hygiene-type"></a>

## `okf/hygiene/type`

Type values that differ only by case or a plural s.

- Check: `type-hygiene`
- Name: `TypeHygiene`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 4.1 Frontmatter

<a id="okf-hygiene-tag"></a>

## `okf/hygiene/tag`

Tags that fold to one spelling by case, separators, or a plural of a tag already in use.

- Check: `tag-hygiene`
- Name: `TagHygiene`
- Level: `note`
- Run by: `okfctl lint`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-frontmatter-status-lifecycle"></a>

## `okf/frontmatter/status-lifecycle`

A status the spec does not define, so the node is not stable.

- Check: `status-lifecycle`
- Name: `StatusLifecycle`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 5.4 Lifecycle: status and superseded_by

<a id="okf-frontmatter-spec-version"></a>

## `okf/frontmatter/spec-version`

A per-node okf_spec_version key; the version belongs on the bundle-root index.md.

- Check: `spec-version`
- Name: `PerNodeSpecVersion`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 8.1 Bundle metadata; 12 Versioning

<a id="okf-frontmatter-source-missing-resource"></a>

## `okf/frontmatter/source-missing-resource`

A sources entry with no resource.

- Check: `source-missing-resource`
- Name: `SourceMissingResource`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 5.1 Provenance: sources

<a id="okf-frontmatter-timestamp-form"></a>

## `okf/frontmatter/timestamp-form`

A timestamp that is neither an RFC 3339 date-time with an offset nor a plain date.

- Check: `timestamp-form`
- Name: `TimestampForm`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 5 Provenance, trust, and lifecycle

<a id="okf-frontmatter-verified-event"></a>

## `okf/frontmatter/verified-event`

A verified event missing its by or at key.

- Check: `verified-event`
- Name: `VerifiedEvent`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 5.2 Trust: generated and verified

<a id="okf-frontmatter-superseded-by"></a>

## `okf/frontmatter/superseded-by`

A superseded_by that finds no concept, or sits on a node that is not deprecated.

- Check: `superseded-by`
- Name: `SupersededBy`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 5.4 Lifecycle: status and superseded_by; 6.2 Path fields

<a id="okf-computation-runtime"></a>

## `okf/computation/runtime`

An Attested Computation with no runtime, which the type requires.

- Check: `computation-runtime`
- Name: `ComputationRuntime`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 10.2 Contract fields; 11.2 Consumer rules

<a id="okf-computation-missing"></a>

## `okf/computation/missing`

An Attested Computation that gives a consumer nothing to run: it sets no computation file, and its Computation section holds no fenced code block, so it is not attestable.

- Check: `computation-missing`
- Name: `ComputationMissing`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 10.3 The computation

<a id="okf-computation-file-and-fence"></a>

## `okf/computation/file-and-fence`

An Attested Computation that gives its computation both as a file and as a fenced code block.

- Check: `computation-file-and-fence`
- Name: `ComputationFileAndFence`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 10.3 The computation

<a id="okf-computation-path"></a>

## `okf/computation/path`

A computation value that is not a path, or a path that finds no file in the bundle, so the concept is not attestable.

- Check: `computation-path`
- Name: `ComputationPath`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 10.3 The computation; 6.2 Path fields

<a id="okf-computation-parameter"></a>

## `okf/computation/parameter`

A parameters entry on an Attested Computation missing its name or type.

- Check: `computation-parameter`
- Name: `ComputationParameter`
- Level: `note`
- Run by: `okfctl lint`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 10.2 Contract fields; 11.2 Consumer rules

<a id="okf-footnote-definition"></a>

## `okf/footnote/definition`

A footnote label defined twice, or a definition with no text.

- Check: `footnote-definition`
- Name: `FootnoteDefinition`
- Level: `note`
- Run by: `okfctl lint`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-footnote-ref-repeat"></a>

## `okf/footnote/ref-repeat`

One footnote label twice in a run of adjacent references.

- Check: `footnote-ref-repeat`
- Name: `FootnoteRefRepeat`
- Level: `note`
- Run by: `okfctl lint`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-semantic-similar-unlinked"></a>

## `okf/semantic/similar-unlinked`

Two nodes read alike and have no link between them.

- Check: `similar-unlinked`
- Name: `SimilarUnlinked`
- Level: `note`
- Run by: `okfctl lint --semantic`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-semantic-no-neighbors"></a>

## `okf/semantic/no-neighbors`

No other node reads close to this one.

- Check: `no-semantic-neighbors`
- Name: `NoSemanticNeighbors`
- Level: `note`
- Run by: `okfctl lint --semantic`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-semantic-stale-index"></a>

## `okf/semantic/stale-index`

Nodes missing from the semantic index, which lint could not check.

- Check: `stale-index`
- Name: `StaleSemanticIndex`
- Level: `note`
- Run by: `okfctl lint --semantic`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-semantic-similar-unlinked-capped"></a>

## `okf/semantic/similar-unlinked-capped`

Similar-unlinked pairs outside the top N of both their nodes, which lint counts in one finding instead of listing.

- Check: `similar-unlinked-capped`
- Name: `SimilarUnlinkedCapped`
- Level: `note`
- Run by: `okfctl lint --semantic`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-trust-grade-missing"></a>

## `okf/trust/grade-missing`

The node has neither an epistemic nor an authority grade.

- Check: `grade-missing`
- Name: `GradeMissing`
- Level: `note`
- Run by: `okfctl eval transparency`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-trust-grade-vocabulary"></a>

## `okf/trust/grade-vocabulary`

A grade value so few nodes use that it is likely a typo.

- Check: `grade-vocabulary`
- Name: `GradeVocabulary`
- Level: `note`
- Run by: `okfctl eval transparency`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-trust-uncited"></a>

## `okf/trust/uncited`

The node cites nothing: its sources list and Citations section are empty, and it links to no other node.

- Check: `uncited`
- Name: `Uncited`
- Level: `note`
- Run by: `okfctl eval transparency`
- Spec: okfctl's own curation check, not a rule the OKF spec states

<a id="okf-trust-citation-unresolved"></a>

## `okf/trust/citation-unresolved`

A sources entry names a .md path in the bundle that does not exist.

- Check: `citation-unresolved`
- Name: `CitationUnresolved`
- Level: `note`
- Run by: `okfctl eval transparency`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 6.2 Path fields

<a id="okf-hygiene-title-length"></a>

## `okf/hygiene/title-length`

A title longer than the bundle's title_max_chars, counted in characters (opt-in).

- Check: `title-length`
- Name: `TitleLength`
- Level: `note`
- Run by: `okfctl lint --check title-length`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 4.1 Frontmatter

<a id="okf-hygiene-title-subtitle"></a>

## `okf/hygiene/title-subtitle`

A title that carries a subtitle after an em dash, an en dash, a colon, or a semicolon followed by a space (opt-in).

- Check: `title-subtitle`
- Name: `TitleSubtitle`
- Level: `note`
- Run by: `okfctl lint --check title-subtitle`
- Spec: [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md), 4.1 Frontmatter
