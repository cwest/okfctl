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
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AnalyzeOptions configures the proactive curation report. Zero values are
// filled with defaults by DefaultAnalyzeOptions / the command layer.
type AnalyzeOptions struct {
	// AgingDays: age (days) past which a node's freshness basis date puts it in
	// the aging advisory. This is NOT staleness: only stale_after decides that
	// (§5.2, §5.5, §11.2).
	AgingDays int
	// TimeSensitiveFraction: a time-sensitive node surfaces once its age is
	// >= TimeSensitiveFraction * AgingDays; undated marked nodes always surface.
	TimeSensitiveFraction float64
	// ThinLines: body line count (blank lines excluded) below which a node is
	// "thin".
	ThinLines int
	// ClusterMin: minimum nodes sharing a tag to flag a synthesis cluster.
	ClusterMin int
	// CoverageThreshold is passed through to Lint's coverage-gap check.
	CoverageThreshold int
}

// DefaultAnalyzeOptions returns the report defaults, mirroring the reference
// okf_analyze.py: 180-day aging advisory, 0.5 time-sensitive fraction, 15-line
// thin threshold, 3-node cluster minimum.
func DefaultAnalyzeOptions() AnalyzeOptions {
	return AnalyzeOptions{
		AgingDays:             180,
		TimeSensitiveFraction: 0.5,
		ThinLines:             15,
		ClusterMin:            3,
		CoverageThreshold:     defaultCoverageThreshold,
	}
}

func (o AnalyzeOptions) withDefaults() AnalyzeOptions {
	d := DefaultAnalyzeOptions()
	if o.AgingDays <= 0 {
		o.AgingDays = d.AgingDays
	}
	if o.TimeSensitiveFraction <= 0 {
		o.TimeSensitiveFraction = d.TimeSensitiveFraction
	}
	if o.ThinLines <= 0 {
		o.ThinLines = d.ThinLines
	}
	if o.ClusterMin <= 0 {
		o.ClusterMin = d.ClusterMin
	}
	if o.CoverageThreshold <= 0 {
		o.CoverageThreshold = d.CoverageThreshold
	}
	return o
}

// AnalyzeReport is the structured curation report across the five dimensions.
// It is JSON-serializable for the machine path (the curation sweep files
// research cards from it) and consumed by the human renderer.
type AnalyzeReport struct {
	Summary      AnalyzeSummary     `json:"summary"`
	Coverage     CoverageReport     `json:"coverage_gaps"`
	Epistemic    EpistemicReport    `json:"epistemic"`
	Lifecycle    LifecycleReport    `json:"lifecycle"`
	Freshness    FreshnessReport    `json:"freshness"`
	Connectivity ConnectivityReport `json:"connectivity"`
	Clusters     []ClusterFinding   `json:"clusters"`
	Structure    StructureReport    `json:"structure"`
}

// AnalyzeSummary carries corpus-level counts and the thresholds in effect.
type AnalyzeSummary struct {
	Nodes              int `json:"nodes"`
	TotalInternalLinks int `json:"total_internal_links"`
	AgingThresholdDays int `json:"aging_threshold_days"`
	// Deprecated: StaleThresholdDays mirrors AgingThresholdDays for one release.
	// The threshold never decided staleness (§5.5, §11.2); read
	// aging_threshold_days instead.
	StaleThresholdDays int `json:"stale_threshold_days"`
}

// AnalyzeNodeRef is a bare reference to a node by path (used where a finding
// carries no extra fields).
type AnalyzeNodeRef struct {
	Path string `json:"path"`
}

// CoverageReport groups the coverage / gap findings.
type CoverageReport struct {
	DanglingLinks  []DanglingLink   `json:"dangling_links"`
	ThinNodes      []ThinNode       `json:"thin_nodes"`
	Uncited        []AnalyzeNodeRef `json:"uncited"`
	SingleCitation []AnalyzeNodeRef `json:"single_citation"`
	KnownGaps      []string         `json:"known_gaps"`
}

// DanglingLink is a body link, or a §6.2 path field, whose in-bundle .md target
// resolves to no node. Field is empty for a body link and names the path field
// otherwise (e.g. "superseded_by", "sources[0].resource").
type DanglingLink struct {
	From   string `json:"from"`
	Target string `json:"target"`
	Field  string `json:"field,omitempty"`
}

// EpistemicReport surfaces the observed distribution of the `epistemic` grade
// key (§11 unknown key). It is OBSERVATIONAL, not a gate: analyze recognizes the
// key and reports whatever values appear so a curator can spot an outlier or
// typo, but okfctl never enum-checks or rejects a value (over-conformance on an
// unknown key is a spec violation). Untagged counts nodes with no epistemic key.
type EpistemicReport struct {
	Distribution []EpistemicCount `json:"distribution"`
	Untagged     int              `json:"untagged"`
}

// EpistemicCount is one observed epistemic value and how many nodes carry it.
type EpistemicCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// LifecycleReport surfaces the §5.4 lifecycle. Distribution is the raw status
// value per concept, absent counted as stable (§5.4/§11.2: show the raw value).
// NotCurrent lists the concepts a filter to current knowledge excludes: every
// concept that is not stable, which by §5.4 includes an unknown value.
// Observational, like the epistemic distribution; it never gates.
type LifecycleReport struct {
	Distribution []StatusCount   `json:"distribution"`
	NotCurrent   []LifecycleNode `json:"not_current"`
}

// StatusCount is one observed raw status value and how many concepts carry it.
type StatusCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
	Known bool   `json:"known"` // one of the §5.4 values
}

// LifecycleNode is a concept excluded from current knowledge (§5.4).
type LifecycleNode struct {
	Path         string `json:"path"`
	Status       string `json:"status"`                  // raw value
	Known        bool   `json:"known"`                   // one of the §5.4 values
	SupersededBy string `json:"superseded_by,omitempty"` // §5.4 replacement path, as written
}

// ThinNode is a node whose body is below the thin-lines threshold.
type ThinNode struct {
	Path      string `json:"path"`
	BodyLines int    `json:"body_lines"`
}

// FreshnessReport groups the freshness findings.
type FreshnessReport struct {
	// StaleAfter lists concepts that are stale per §5.5 (now >= stale_after) or
	// whose stale_after does not parse (never fresh, §5.5). This is the only
	// staleness signal (§11.2).
	StaleAfter []StaleAfterNode `json:"stale_after"`
	// Aging is an advisory: concepts whose freshness basis date is older than
	// the aging threshold, or that carry no basis date. It does not claim
	// staleness: per §5.2, only stale_after (§5.5) decides freshness.
	Aging []AgingNode `json:"aging"`
	// Deprecated: Stale mirrors Aging for one release under its old key. It
	// is the age heuristic, not §5.5 staleness; read aging or stale_after.
	Stale         []AgingNode         `json:"stale"`
	TimeSensitive []TimeSensitiveNode `json:"time_sensitive"`
}

// StaleAfterNode is a concept that is stale per §5.5. StaleAfter is the value
// compared (a date or RFC 3339 instant), or the raw value when Malformed.
type StaleAfterNode struct {
	Path       string `json:"path"`
	StaleAfter string `json:"stale_after"`
	Malformed  bool   `json:"malformed"`
}

// AgingNode is a node whose freshness basis date is older than the aging
// threshold, or that carries no basis date at all (AgeDays nil, Basis
// "(none)").
type AgingNode struct {
	Path    string `json:"path"`
	AgeDays *int   `json:"age_days"`
	Basis   string `json:"basis"` // the date string compared, or "(none)"
}

// TimeSensitiveNode is a marked node aged past the time-sensitive gate.
type TimeSensitiveNode struct {
	Path    string   `json:"path"`
	AgeDays *int     `json:"age_days"`
	Markers []string `json:"markers"`
}

// ConnectivityReport groups the connectivity findings.
type ConnectivityReport struct {
	Orphans      []AnalyzeNodeRef `json:"orphans"`
	WeaklyLinked []WeaklyLinked   `json:"weakly_linked"`
}

// WeaklyLinked is a node with exactly one total in-bundle link.
type WeaklyLinked struct {
	Path string `json:"path"`
	In   int    `json:"in"`
	Out  int    `json:"out"`
}

// ClusterFinding is a tag shared by >= ClusterMin nodes with no synthesis node.
type ClusterFinding struct {
	Tag   string   `json:"tag"`
	Nodes []string `json:"nodes"`
}

// StructureReport groups the structural findings.
type StructureReport struct {
	DuplicateTitles    []DuplicateGroup `json:"duplicate_titles"`
	NearDuplicateSlugs []SlugPair       `json:"near_duplicate_slugs"`
}

// DuplicateGroup is a set of node paths whose titles fold to one key.
type DuplicateGroup struct {
	Members []string `json:"members"`
}

// SlugPair is two node paths whose base names are within edit-distance 1.
type SlugPair struct {
	A string `json:"a"`
	B string `json:"b"`
}

// timeSensitiveRe mirrors the reference analyzer's heuristic markers that a
// node's knowledge is time-sensitive.
var timeSensitiveRe = regexp.MustCompile(`(?i)\b(latest|current|as of|recently|today|this year|deprecated|beta|preview|roadmap|upcoming|pricing|version \d)`)

// Analyze runs the five-dimension proactive curation report over a loaded
// bundle. It is READ-ONLY, pure (aside from the package clock for freshness),
// and deterministic (all output ordered by sort). It NEVER mutates the bundle
// and NEVER fails on findings — the caller decides exit semantics (report, not
// gate: exit 0 on a successful analysis regardless of finding count).
func Analyze(b *Bundle, opts AnalyzeOptions) AnalyzeReport {
	opts = opts.withDefaults()
	// Coverage gaps and time-sensitive markers both read the prose seam; the
	// regex passes behind it are most of an analyze run, so compute it once.
	prose := proseBodies(b)
	rep := AnalyzeReport{}
	rep.Summary = analyzeSummary(b, opts)
	rep.Coverage = analyzeCoverage(b, opts, prose)
	rep.Epistemic = analyzeEpistemic(b)
	rep.Lifecycle = analyzeLifecycle(b)
	rep.Freshness = analyzeFreshness(b, opts, prose)
	rep.Connectivity = analyzeConnectivity(b)
	rep.Clusters = analyzeClusters(b, opts)
	rep.Structure = analyzeStructure(b)
	rep.normalizeSlices()
	return rep
}

// normalizeSlices replaces nil slices with empty slices so the JSON contract is
// stable: every dimension serializes as an array ([]), never null. The machine
// consumer (curation sweep) relies on iterable arrays.
func (r *AnalyzeReport) normalizeSlices() {
	if r.Coverage.DanglingLinks == nil {
		r.Coverage.DanglingLinks = []DanglingLink{}
	}
	if r.Coverage.ThinNodes == nil {
		r.Coverage.ThinNodes = []ThinNode{}
	}
	if r.Coverage.Uncited == nil {
		r.Coverage.Uncited = []AnalyzeNodeRef{}
	}
	if r.Coverage.SingleCitation == nil {
		r.Coverage.SingleCitation = []AnalyzeNodeRef{}
	}
	if r.Coverage.KnownGaps == nil {
		r.Coverage.KnownGaps = []string{}
	}
	if r.Epistemic.Distribution == nil {
		r.Epistemic.Distribution = []EpistemicCount{}
	}
	if r.Freshness.StaleAfter == nil {
		r.Freshness.StaleAfter = []StaleAfterNode{}
	}
	if r.Freshness.Aging == nil {
		r.Freshness.Aging = []AgingNode{}
	}
	if r.Lifecycle.Distribution == nil {
		r.Lifecycle.Distribution = []StatusCount{}
	}
	if r.Lifecycle.NotCurrent == nil {
		r.Lifecycle.NotCurrent = []LifecycleNode{}
	}
	if r.Freshness.Stale == nil {
		r.Freshness.Stale = []AgingNode{}
	}
	if r.Freshness.TimeSensitive == nil {
		r.Freshness.TimeSensitive = []TimeSensitiveNode{}
	}
	if r.Connectivity.Orphans == nil {
		r.Connectivity.Orphans = []AnalyzeNodeRef{}
	}
	if r.Connectivity.WeaklyLinked == nil {
		r.Connectivity.WeaklyLinked = []WeaklyLinked{}
	}
	if r.Clusters == nil {
		r.Clusters = []ClusterFinding{}
	}
	if r.Structure.DuplicateTitles == nil {
		r.Structure.DuplicateTitles = []DuplicateGroup{}
	}
	if r.Structure.NearDuplicateSlugs == nil {
		r.Structure.NearDuplicateSlugs = []SlugPair{}
	}
}

func analyzeSummary(b *Bundle, opts AnalyzeOptions) AnalyzeSummary {
	total := 0
	for p := range b.Nodes {
		total += len(b.OutboundLinks(p))
	}
	return AnalyzeSummary{
		Nodes:              len(b.Nodes),
		TotalInternalLinks: total,
		AgingThresholdDays: opts.AgingDays,
		StaleThresholdDays: opts.AgingDays, // deprecated alias
	}
}

func analyzeCoverage(b *Bundle, opts AnalyzeOptions, prose map[string]string) CoverageReport {
	out := CoverageReport{}
	paths := sortedNodePaths(b)
	// Link scanning and citation counting are regex work per node; run them
	// across CPUs, store by index, and assemble in sorted-path order below.
	type nodeCoverage struct {
		targets   []string
		fields    []PathField
		bodyLines int
		citations int
	}
	per := make([]nodeCoverage, len(paths))
	forEachIndex(len(paths), func(i int) {
		p := paths[i]
		n := b.Nodes[p]
		per[i] = nodeCoverage{
			targets:   danglingTargets(b, p, n),
			fields:    danglingPathFields(b, p, n),
			bodyLines: bodyLineCount(n.Body),
			citations: b.SourceCitations(p),
		}
	})
	for i, p := range paths {
		c := per[i]
		// Dangling forward-links: .md targets that resolve to no node, from
		// body links and from §6.2 path fields.
		for _, tgt := range c.targets {
			out.DanglingLinks = append(out.DanglingLinks, DanglingLink{From: p, Target: tgt})
		}
		for _, f := range c.fields {
			out.DanglingLinks = append(out.DanglingLinks, DanglingLink{From: p, Target: f.Value, Field: f.Field})
		}
		// Thin nodes: non-blank body line count below the threshold.
		if bl := c.bodyLines; bl < opts.ThinLines {
			out.ThinNodes = append(out.ThinNodes, ThinNode{Path: p, BodyLines: bl})
		}
		// Citation strength: distinct §5.1 `sources`, plus the legacy body
		// `# Citations` entries they do not already cover when the bundle's
		// declared version allows the §12.1 fallback.
		switch c.citations {
		case 0:
			out.Uncited = append(out.Uncited, AnalyzeNodeRef{Path: p})
		case 1:
			out.SingleCitation = append(out.SingleCitation, AnalyzeNodeRef{Path: p})
		}
	}
	// Known coverage gaps: delegate to lint (no reimplementation).
	for _, f := range lintCoverageGapsWith(b, opts.CoverageThreshold, prose) {
		out.KnownGaps = append(out.KnownGaps, f.Message)
	}
	sort.Strings(out.KnownGaps)
	return out
}

// analyzeEpistemic tallies the observed distribution of the `epistemic` grade
// key across concept nodes (§11 unknown key: surfaced, never enum-gated). The
// distribution is ordered by count descending, then value ascending, so the
// output is deterministic and the dominant grades read first. Untagged is the
// number of nodes carrying no epistemic key.
func analyzeEpistemic(b *Bundle) EpistemicReport {
	counts := map[string]int{}
	untagged := 0
	for _, p := range sortedNodePaths(b) {
		if v, ok := b.Nodes[p].Epistemic(); ok {
			counts[v]++
		} else {
			untagged++
		}
	}
	dist := make([]EpistemicCount, 0, len(counts))
	for v, c := range counts {
		dist = append(dist, EpistemicCount{Value: v, Count: c})
	}
	sort.Slice(dist, func(i, j int) bool {
		if dist[i].Count != dist[j].Count {
			return dist[i].Count > dist[j].Count // count descending
		}
		return dist[i].Value < dist[j].Value // then value ascending
	})
	return EpistemicReport{Distribution: dist, Untagged: untagged}
}

// analyzeLifecycle tallies the raw §5.4 status of every concept and lists the
// concepts a filter to current knowledge excludes (status not stable; §5.4
// counts an unknown value as not stable). Distribution is ordered by count
// descending, then value ascending; NotCurrent is in path order.
func analyzeLifecycle(b *Bundle) LifecycleReport {
	counts := map[string]int{}
	var rep LifecycleReport
	for _, p := range sortedNodePaths(b) {
		n := b.Nodes[p]
		if n.Frontmatter == nil {
			continue
		}
		st := n.Status()
		counts[st]++
		if n.IsStable() {
			continue
		}
		ln := LifecycleNode{Path: p, Status: st, Known: n.StatusKnown()}
		if s, ok := n.Frontmatter["superseded_by"].(string); ok {
			ln.SupersededBy = strings.TrimSpace(s)
		}
		rep.NotCurrent = append(rep.NotCurrent, ln)
	}
	for v, c := range counts {
		rep.Distribution = append(rep.Distribution, StatusCount{Value: v, Count: c, Known: LifecycleStatuses[v]})
	}
	sort.Slice(rep.Distribution, func(i, j int) bool {
		if rep.Distribution[i].Count != rep.Distribution[j].Count {
			return rep.Distribution[i].Count > rep.Distribution[j].Count
		}
		return rep.Distribution[i].Value < rep.Distribution[j].Value
	})
	return rep
}

// danglingTargets returns the sorted, de-duped set of link targets in a node
// body that name an in-bundle .md file which does not exist. Resolution is the
// shared §6 resolver, so a bare target resolves from the node's directory and a
// "/"-rooted one from the bundle root. URLs (§6 rule 1), in-page anchors,
// targets outside the bundle root (external, §6), non-.md assets, and reserved
// index/log links are never dangling. §6.1: a broken link is not malformed; this
// is an advisory coverage signal, never a validate failure.
func danglingTargets(b *Bundle, nodePath string, n *Node) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range scanRawLinks(n.Body) {
		if !danglingRef(b.ResolveLink(nodePath, l.url)) {
			continue
		}
		if !seen[l.url] {
			seen[l.url] = true
			out = append(out, l.url)
		}
	}
	sort.Strings(out)
	return out
}

// danglingPathFields returns the node's §6.2 path fields that resolve (with
// the §12.1 bundle-root fallback for bundles declaring 0.2 or earlier, or no
// version) to an in-bundle .md file that does not exist, in PathFields order.
// Scope descriptors (§5.1), URLs, external values, and non-.md targets are
// skipped, the same way danglingTargets treats body links.
func danglingPathFields(b *Bundle, nodePath string, n *Node) []PathField {
	var out []PathField
	for _, f := range n.PathFields() {
		if danglingRef(b.ResolvePathField(nodePath, f.Value)) {
			out = append(out, f)
		}
	}
	return out
}

// danglingRef reports whether a resolved reference names a missing in-bundle
// concept file: an in-bundle, non-reserved .md path with nothing at it.
func danglingRef(r Ref) bool {
	return r.Kind == RefBundle && !r.Exists &&
		strings.HasSuffix(r.Path, ".md") && !IsReservedPath(r.Path)
}

// bodyLineCount counts non-blank lines in a body (matching the reference's
// body_lines: blank lines excluded).
func bodyLineCount(body string) int {
	n := 0
	for _, ln := range strings.Split(body, "\n") {
		if strings.TrimSpace(ln) != "" {
			n++
		}
	}
	return n
}

// citationEntryRe / citationOrderedRe / citationLegendRe mirror the reference
// corpus.py citation markers: bracketed keys ([1], [S1], [VERIFIED], bullet/bold
// variants), ordered-list entries (1., 2.), minus status-key legend lines. The
// bracket class is `[^\]\n]+` — a non-empty, single-line `[...]` token — so a
// label-style marker whose brackets carry spaces, em-dashes and punctuation
// (e.g. `- **[VERIFIED — cloned + RUN]** …`, widely used in the corpus) is
// counted, not only bare alphanumeric keys like `[1]`/`[P]`.
//
// citationLinkRe rejects a line whose leading `[...]` token is an ordinary
// markdown LINK — inline `[text](url)` or reference `[text][ref]` — rather than a
// citation marker. A `# Citations` section routinely carries line-start
// cross-reference links to sibling nodes; those are navigation, not sources, and
// counting them would inflate the coverage signal (the mirror-image of the
// bare-alphanumeric bug that only counted `[1]`). Go's regexp (RE2) has no
// lookahead, so the link case is detected by a separate anchored pattern and the
// line is skipped, exactly as a legend line is.
var (
	citationEntryRe   = regexp.MustCompile(`^\s*(?:[-*]\s*)?(?:\*\*)?\[[^\]\n]+\]`)
	citationOrderedRe = regexp.MustCompile(`^\s*(?:[-*]\s*)?\d+\.\s+\S`)
	citationLegendRe  = regexp.MustCompile(`^\s*(?:[-*]\s*)?(?:\*\*)?\[[^\]\n]+\](?:\*\*)?\s*=`)
	citationLinkRe    = regexp.MustCompile(`^\s*(?:[-*]\s*)?(?:\*\*)?\[[^\]\n]+\](?:\*\*)?[([]`)
	citationsHeadRe   = regexp.MustCompile(`(?im)^#+\s*Citations\s*$`)
)

// findCitationsHead is citationsHeadRe.FindStringIndex(body) for
// `(?im)^#+\s*Citations\s*$`. A match starts at a line start p where the
// regex reads one or more '#', then \s ([	\n\f\r ], which may cross lines),
// then "citations" in any case. Neither `#+` nor `\s*` can give anything back
// and still match the byte after it, so that prefix test is exact. The scan
// finds the first line start that passes it; no earlier line start can begin
// a match, so the regex's leftmost match in body[p:], shifted by p, is its
// leftmost match in body. (?i) folds 's' to U+017F ſ, which the byte test
// does not; a body holding ſ goes straight to the regex.
func findCitationsHead(body string) []int {
	if strings.IndexByte(body, '#') < 0 {
		return nil
	}
	if strings.ContainsRune(body, 'ſ') {
		return citationsHeadRe.FindStringIndex(body)
	}
	for ls := 0; ls < len(body); {
		if body[ls] == '#' && citationsHeadAt(body, ls) {
			if m := citationsHeadRe.FindStringIndex(body[ls:]); m != nil {
				return []int{m[0] + ls, m[1] + ls}
			}
			return nil
		}
		nl := strings.IndexByte(body[ls:], '\n')
		if nl < 0 {
			break
		}
		ls += nl + 1
	}
	return nil
}

// citationsHeadAt reports whether body[p:] starts with `#+\s*citations`, ASCII
// case-insensitively.
func citationsHeadAt(body string, p int) bool {
	for p < len(body) && body[p] == '#' {
		p++
	}
	for p < len(body) && isRegexpSpace(body[p]) {
		p++
	}
	const word = "citations"
	if len(body)-p < len(word) {
		return false
	}
	for i := 0; i < len(word); i++ {
		if c := body[p+i]; c != word[i] && c != word[i]-('a'-'A') {
			return false
		}
	}
	return true
}

// citationCount counts distinct entry lines under a "# Citations" heading. A
// status-key legend line ([key] = ...) and a line-start markdown link
// ([text](url) / [text][ref]) are not entries. Counting is per line so a line
// matching multiple styles counts once.
func citationCount(body string) int {
	loc := findCitationsHead(body)
	if loc == nil {
		return 0
	}
	section := body[loc[1]:]
	count := 0
	for _, line := range strings.Split(section, "\n") {
		if citationLegendRe.MatchString(line) || citationLinkRe.MatchString(line) {
			continue
		}
		if citationEntryRe.MatchString(line) || citationOrderedRe.MatchString(line) {
			count++
		}
	}
	return count
}

func analyzeFreshness(b *Bundle, opts AnalyzeOptions, prose map[string]string) FreshnessReport {
	out := FreshnessReport{}
	now := nowUTC()
	gate := opts.TimeSensitiveFraction * float64(opts.AgingDays)
	paths := sortedNodePaths(b)
	// Time-sensitive markers: the only costly per-node step, scanned across
	// CPUs and stored by index so the loop below reads them in sorted-path
	// order. Read from the prose seam so a marker that appears only inside a
	// link URL or code span (text a reader never sees) is not mistaken for a
	// genuine time-sensitive claim in the node's prose.
	markersAt := make([][]string, len(paths))
	forEachIndex(len(paths), func(i int) {
		markersAt[i] = timeSensitiveMarkers(prose[paths[i]])
	})
	for i, p := range paths {
		n := b.Nodes[p]
		// Staleness comes only from stale_after (§5.5; §11.2 "SHOULD calculate
		// staleness only from stale_after"). IsStale already reports an
		// unparseable value as not fresh (§5.5 MUST NOT treat it as fresh), and
		// the finding flags it malformed so the curator sees why (§5.5 SHOULD).
		if n.IsStale(now) {
			sn := StaleAfterNode{Path: p, Malformed: n.StaleAfterMalformed()}
			if sn.Malformed {
				sn.StaleAfter = scalarString(n.Frontmatter["stale_after"])
			} else {
				sn.StaleAfter = frontmatterTimeString(n.Frontmatter["stale_after"])
			}
			out.StaleAfter = append(out.StaleAfter, sn)
		}
		// Aging is an advisory, NOT staleness: the age of the node's freshness
		// basis date past a threshold, a nudge to re-review. §5.2: "Only
		// stale_after (§5.5) decides freshness," so this list never claims a
		// node is stale.
		basisStr, basisTime, dated := freshnessBasis(n)
		var agePtr *int
		if dated {
			age := int(now.Sub(basisTime).Hours() / 24)
			agePtr = &age
			if age > opts.AgingDays {
				out.Aging = append(out.Aging, AgingNode{Path: p, AgeDays: agePtr, Basis: basisStr})
			}
		} else {
			// No basis date -> can't tell when it was last reviewed; flag softly.
			out.Aging = append(out.Aging, AgingNode{Path: p, AgeDays: nil, Basis: "(none)"})
		}
		// Time-sensitive: marker present AND (undated OR aged past the gate).
		if markers := markersAt[i]; len(markers) > 0 {
			if agePtr == nil || float64(*agePtr) >= gate {
				out.TimeSensitive = append(out.TimeSensitive, TimeSensitiveNode{
					Path: p, AgeDays: agePtr, Markers: markers,
				})
			}
		}
	}
	// Deprecated alias: `freshness.stale` keeps its prior age-heuristic meaning
	// for one release so an existing --json consumer is not silently handed a
	// different list. Read `aging` (same content) or `stale_after` (§5.5).
	out.Stale = out.Aging
	return out
}

// freshnessBasis returns the basis date string, its parsed time, and whether a
// usable date was found. Resolution order:
//  1. n.Verified() — the LATEST §5.2 `verified[].at` content-verification
//     instant. This is the freshness axis: it records when a node's CLAIMS were
//     last re-confirmed, which is distinct from `modified` (a mechanical edit).
//     A corpus-wide reformat that only rewrites `modified` must NOT reset the
//     freshness clock, so a present `verified` date takes precedence over every
//     mechanical-edit key below.
//  2. n.Generated() — the spec's canonical `generated.at` (§5.2) with the legacy
//     `timestamp` fallback (§13.1). Generated() returns ok=false when neither
//     yields a usable date, so a zero-value `generated` mapping (an empty/absent
//     `at` and no legacy timestamp) is never read as a valid basis.
//  3. modified -> created — okfctl-native compatibility, unchanged. These keys
//     are not spec-defined; they carry our own v0.1 corpus, which records no
//     `generated`/`timestamp`/`verified`.
func freshnessBasis(n *Node) (string, time.Time, bool) {
	// §5.2: the latest content-verification instant is the truest freshness
	// basis — a node re-verified recently is fresh regardless of a mechanical
	// `modified` bump, and a node never re-verified since a bulk reformat is
	// correctly surfaced as aged. Take the max `at` across the event list.
	if latest, ok := latestVerifiedAt(n); ok {
		return latest.Format("2006-01-02"), latest, true
	}
	// §5.2 / §13.1: prefer the spec fields via the shared provenance reader.
	// Generated() reports ok on `by` alone (§5.2 requires `by`), which leaves a
	// zero `At`; freshness needs a real DATE, so require a non-zero time here.
	if g, ok := n.Generated(); ok && !g.At.IsZero() {
		return g.At.Format("2006-01-02"), g.At, true
	}
	for _, key := range []string{"modified", "created"} {
		if raw, ok := n.Frontmatter[key]; ok {
			if t, ok := frontmatterTime(raw); ok {
				return frontmatterTimeString(raw), t, true
			}
		}
	}
	return "", time.Time{}, false
}

// latestVerifiedAt returns the most recent §5.2 `verified[].at` instant across a
// node's verification events, and whether any usable date was found. Events with
// a zero `at` (a verifier recorded without a date) are ignored — freshness needs
// a real instant. When no event carries a date, ok is false and the caller falls
// through to the generated/modified/created chain.
func latestVerifiedAt(n *Node) (time.Time, bool) {
	var latest time.Time
	found := false
	for _, v := range n.Verified() {
		if v.At.IsZero() {
			continue
		}
		if !found || v.At.After(latest) {
			latest = v.At
			found = true
		}
	}
	return latest, found
}

// frontmatterTimeString renders a frontmatter date value back to a short string
// for display, without re-deriving the parse.
func frontmatterTimeString(v any) string {
	switch t := v.(type) {
	case time.Time:
		return t.UTC().Format("2006-01-02")
	case string:
		return t
	}
	return ""
}

// timeSensitiveLiterals holds, for each alternative of timeSensitiveRe, a
// lowercase literal that every match of it contains once lowercased.
var timeSensitiveLiterals = []string{
	"latest", "current", "as of", "recently", "today", "this year", "deprecated",
	"beta", "preview", "roadmap", "upcoming", "pricing", "version ",
}

// mayHaveTimeSensitiveMarker reports whether timeSensitiveRe could match a
// line, given the line and its strings.ToLower form. A false answer is exact;
// a true one only means the regex has to run. ToLower folds every (?i) case
// variant of the ASCII letters in the markers to the letter itself except
// U+017F (ſ, which (?i) folds to 's' and ToLower leaves alone), so a line
// holding ſ always goes to the regex.
func mayHaveTimeSensitiveMarker(line, lower string) bool {
	if strings.ContainsRune(line, 'ſ') {
		return true
	}
	for _, lit := range timeSensitiveLiterals {
		if strings.Contains(lower, lit) {
			return true
		}
	}
	return false
}

// timeSensitiveMarkers returns the sorted, de-duped, lowercased set of
// time-sensitive markers matched in a body (empty if none).
//
// The regex runs only on lines that may hold a marker. That gives the same
// matches as one run over the whole body: no alternative of timeSensitiveRe
// can match a newline, so no match spans two lines, and the leading \b sees
// the start of a line the same way it sees a preceding '\n' (both non-word).
// The literal prefilter decides only which lines to skip; the regex stays the
// authority for what matches and how it is spelled. The body is lowercased
// once; ToLower maps rune by rune and neither creates nor removes a '\n', so
// line i of the lowered body is line i of the body, lowercased.
func timeSensitiveMarkers(body string) []string {
	var matches []string
	lowerBody := strings.ToLower(body)
	for rest, lrest := body, lowerBody; rest != ""; {
		line, lline := rest, lrest
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			line, rest = rest[:i], rest[i+1:]
			j := strings.IndexByte(lrest, '\n')
			lline, lrest = lrest[:j], lrest[j+1:]
		} else {
			rest = ""
		}
		if mayHaveTimeSensitiveMarker(line, lline) {
			matches = append(matches, timeSensitiveRe.FindAllString(line, -1)...)
		}
	}
	if len(matches) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range matches {
		k := strings.ToLower(m)
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func analyzeConnectivity(b *Bundle) ConnectivityReport {
	out := ConnectivityReport{}
	// inboundCounts is lint's single source of truth for inbound reachability
	// (index.md confers reachability). Reusing it means analyze and lint can
	// never disagree about what is orphaned.
	inbound := inboundCounts(b)
	for _, p := range sortedNodePaths(b) {
		outCount := 0
		for _, tgt := range b.OutboundLinks(p) {
			if _, ok := b.Nodes[tgt]; ok && tgt != p {
				outCount++
			}
		}
		in := inbound[p]
		switch {
		case in == 0 && outCount == 0:
			out.Orphans = append(out.Orphans, AnalyzeNodeRef{Path: p})
		case in+outCount == 1:
			out.WeaklyLinked = append(out.WeaklyLinked, WeaklyLinked{Path: p, In: in, Out: outCount})
		}
	}
	return out
}

func analyzeClusters(b *Bundle, opts AnalyzeOptions) []ClusterFinding {
	// Adopt lint's shared, bundle-scoped tag fold (newTagFolder: case- and
	// separator-insensitive plus a vocabulary-aware plural merge) so analyze and
	// lint agree on when two spellings are one tag. Group by canonical key;
	// within a key, keep the DISTINCT node set (a node tagged both `wine` and
	// `Wine` counts once) and the lower-cased variants so the reported label is a
	// real spelling and matches main's output for a case-only cluster (wine, not
	// Wine — uppercase would otherwise sort first and change text + --json).
	fold := newTagFolder(b)
	type cluster struct {
		nodes    map[string]bool
		variants map[string]bool
	}
	byKey := map[string]*cluster{}
	for _, p := range sortedNodePaths(b) {
		for _, tag := range nodeTags(b.Nodes[p]) {
			key := fold(tag)
			if key == "" {
				continue
			}
			c := byKey[key]
			if c == nil {
				c = &cluster{nodes: map[string]bool{}, variants: map[string]bool{}}
				byKey[key] = c
			}
			c.nodes[p] = true
			c.variants[strings.ToLower(strings.TrimSpace(tag))] = true
		}
	}
	var out []ClusterFinding
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c := byKey[k]
		if len(c.nodes) < opts.ClusterMin {
			continue
		}
		members := make([]string, 0, len(c.nodes))
		for p := range c.nodes {
			members = append(members, p)
		}
		sort.Strings(members)
		// Report the lexicographically-first lower-cased variant as the cluster
		// tag: a real spelling from the corpus, deterministic across runs, and
		// matching main's lower-cased label for a case-only cluster.
		variants := make([]string, 0, len(c.variants))
		for v := range c.variants {
			variants = append(variants, v)
		}
		sort.Strings(variants)
		out = append(out, ClusterFinding{Tag: variants[0], Nodes: members})
	}
	return out
}

// nodeTags returns a node's frontmatter tags as strings (nil when absent). A
// scalar tag is treated as a single-element list. Non-string scalar elements
// (YAML parses a bare `403` as an int, `1.5` as a float, `true` as a bool) are
// coerced to their string form — the reference stringifies every tag element, so
// a numeric tag is a real tag and must still cluster.
func nodeTags(n *Node) []string {
	raw, ok := n.Frontmatter["tags"]
	if !ok {
		return nil
	}
	switch v := raw.(type) {
	case []any:
		var out []string
		for _, t := range v {
			if s := scalarToString(t); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		if s := scalarToString(v); s != "" {
			return []string{s}
		}
	}
	return nil
}

// scalarToString renders a YAML scalar (string, int, int64, float64, bool) to
// its string form, matching the reference's str(t) coercion. Non-scalar values
// (maps, nested lists) yield "".
func scalarToString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	}
	return ""
}

func analyzeStructure(b *Bundle) StructureReport {
	out := StructureReport{}
	// Duplicate / near-duplicate titles: fold to an alphanumeric-lowercase key.
	byTitle := map[string][]string{}
	for _, p := range sortedNodePaths(b) {
		key := foldTitle(nodeTitle(b.Nodes[p]))
		if key != "" {
			byTitle[key] = append(byTitle[key], p)
		}
	}
	keys := make([]string, 0, len(byTitle))
	for k := range byTitle {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if len(byTitle[k]) > 1 {
			members := append([]string(nil), byTitle[k]...)
			sort.Strings(members)
			out.DuplicateTitles = append(out.DuplicateTitles, DuplicateGroup{Members: members})
		}
	}
	// Near-duplicate slugs: base names (minus .md) within edit distance 1.
	paths := sortedNodePaths(b)
	slugs := make([]string, len(paths))
	for i, p := range paths {
		slugs[i] = strings.TrimSuffix(path.Base(p), ".md")
	}
	for i := 0; i < len(paths); i++ {
		for j := i + 1; j < len(paths); j++ {
			if slugs[i] == slugs[j] {
				continue // identical base name is a slug collision, not near-dup
			}
			if editDistanceWithin1(slugs[i], slugs[j]) {
				out.NearDuplicateSlugs = append(out.NearDuplicateSlugs, SlugPair{A: paths[i], B: paths[j]})
			}
		}
	}
	return out
}

// foldTitle folds a title to a case-insensitive alphanumeric-only key so that
// "Tannin" and "tannin!" collide, matching the reference's duplicate-title fold.
func foldTitle(title string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// editDistanceWithin1 reports whether a and b differ by at most one single-
// character insertion, deletion, or substitution. It short-circuits on a length
// gap > 1 and never computes a full DP table (O(n) with early exit).
func editDistanceWithin1(a, b string) bool {
	la, lb := len(a), len(b)
	if la == lb {
		diffs := 0
		for i := 0; i < la; i++ {
			if a[i] != b[i] {
				diffs++
				if diffs > 1 {
					return false
				}
			}
		}
		return diffs == 1 // identical handled by caller; here exactly-1 substitution
	}
	// Length differs by exactly 1: check for a single insertion/deletion.
	if la > lb {
		a, b = b, a
		la, lb = lb, la
	}
	if lb-la != 1 {
		return false
	}
	i, j, edits := 0, 0, 0
	for i < la && j < lb {
		if a[i] == b[j] {
			i++
			j++
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		j++ // skip the extra char in the longer string
	}
	return true
}
