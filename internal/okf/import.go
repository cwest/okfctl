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
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Import turns a plain Markdown tree into a bundle. PlanImport reads the
// source and decides every file's fate without writing a byte; Apply writes
// the plan into the destination. The source is only ever read.
//
// The floor an importer must reach is small (OKF v0.3 §11.1): every
// frontmatter block parses as a YAML mapping and the reserved files agree with
// §8 and §9. To make each file a concept (§3.2 rule 1) it also needs a
// non-empty `type` (§4.1), and the type vocabulary is open, so import never
// invents one: a type comes from the file's own frontmatter, an ordered
// type-map rule, or an explicit default, and a file none of those covers is
// listed for a decision instead of imported.

// Import errors, for the CLI's envelope codes.
var (
	ErrSourceNotFound   = errors.New("source directory does not exist")
	ErrDestNotEmpty     = errors.New("destination exists and is not an empty directory")
	ErrDestInsideSource = errors.New("destination is inside the source directory")
)

// How an imported file got its type.
const (
	TypeFromFrontmatter = "frontmatter"
	TypeFromRule        = "rule"
	TypeFromDefault     = "default"
)

// What import did with a source file named like a reserved file.
const (
	CollisionRenamed = "renamed"
	CollisionSkipped = "skipped"
)

// importedSuffix is appended to the stem of a source file whose name is
// reserved (index.md, log.md): wine/index.md is imported as
// wine/index-imported.md. OKF v0.3 §3.1: producers MUST NOT use a reserved
// filename for a concept, and the generated index.md and log.md take those
// names in the bundle.
const importedSuffix = "-imported"

// TypeRule is one `glob: Type` line of a type map.
type TypeRule struct {
	Pattern string
	Type    string
	re      *regexp.Regexp
}

// ParseTypeMap reads a type map: a YAML mapping of glob patterns to type
// names, in order. The first pattern that matches a file's source-relative
// path gives its type. A pattern matches the whole path: * matches within one
// path segment, ** matches across segments ("**/" also matches no directory
// at all), and ? matches one character other than "/". Every type must be a
// non-empty string (OKF v0.3 §4.1).
func ParseTypeMap(src []byte) ([]TypeRule, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, fmt.Errorf("type map does not parse as YAML: %w", err)
	}
	m := frontmatterMapping(&doc)
	if m == nil {
		return nil, errors.New("type map must be a YAML mapping of glob patterns to type names, such as `notes/**: Note`")
	}
	seen := map[string]bool{}
	var rules []TypeRule
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Value == "" {
			return nil, fmt.Errorf("type map line %d: the pattern must be a non-empty string", k.Line)
		}
		if seen[k.Value] {
			return nil, fmt.Errorf("type map line %d: pattern %q appears twice", k.Line, k.Value)
		}
		seen[k.Value] = true
		if v.Kind != yaml.ScalarNode || v.ShortTag() == "!!null" || strings.TrimSpace(v.Value) == "" {
			return nil, fmt.Errorf("type map line %d: pattern %q needs a non-empty type name", k.Line, k.Value)
		}
		r, err := compileTypeRule(k.Value, v.Value)
		if err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	if len(rules) == 0 {
		return nil, errors.New("type map has no rules")
	}
	return rules, nil
}

func compileTypeRule(pattern, typ string) (TypeRule, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch {
		case strings.HasPrefix(pattern[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(pattern[i:], "**"):
			b.WriteString(".*")
			i++
		case pattern[i] == '*':
			b.WriteString("[^/]*")
		case pattern[i] == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return TypeRule{}, fmt.Errorf("type map pattern %q: %w", pattern, err)
	}
	return TypeRule{Pattern: pattern, Type: typ, re: re}, nil
}

// matchRule returns the first rule matching a source-relative slash path and
// its index, or -1 when none matches.
func matchRule(rules []TypeRule, rel string) (TypeRule, int) {
	for i, r := range rules {
		if r.re.MatchString(rel) {
			return r, i
		}
	}
	return TypeRule{}, -1
}

// ImportOptions configures PlanImport.
type ImportOptions struct {
	Rules       []TypeRule // ordered; first match wins
	DefaultType string     // "" means no default
	CopyAssets  bool       // copy non-Markdown files too
	NoIgnore    bool       // walk DefaultSkipDirs as well
}

// ImportReport is the result of an import, planned or written. It is the
// `bundle import --format json` payload.
type ImportReport struct {
	Source       string            `json:"source"`
	Dest         string            `json:"dest"`
	Written      bool              `json:"written"`
	Counts       ImportCounts      `json:"counts"`
	Rules        []ImportRuleCount `json:"rules"`
	DefaultType  string            `json:"default_type"`
	Files        []ImportFile      `json:"files"`
	Unmatched    []string          `json:"unmatched"`
	Skipped      []ImportSkip      `json:"skipped"`
	Collisions   []ImportCollision `json:"collisions"`
	Assets       []string          `json:"assets"`
	AssetsCopied bool              `json:"assets_copied"`
	SkippedDirs  []string          `json:"skipped_dirs"`
	// Validation is the in-process validate result of the written bundle;
	// null on a dry run.
	Validation *ImportValidation `json:"validation"`
	// ApplyCommand is the command that writes this plan; "" once written.
	ApplyCommand string   `json:"apply_command"`
	NextSteps    []string `json:"next_steps"`
}

// ImportCounts totals the report's lists.
type ImportCounts struct {
	Markdown        int `json:"markdown"`
	Imported        int `json:"imported"`
	FromFrontmatter int `json:"from_frontmatter"`
	FromRules       int `json:"from_rules"`
	FromDefault     int `json:"from_default"`
	Unmatched       int `json:"unmatched"`
	Skipped         int `json:"skipped"`
	Collisions      int `json:"collisions"`
	Assets          int `json:"assets"`
}

// ImportRuleCount is how many files one type-map rule typed.
type ImportRuleCount struct {
	Pattern string `json:"pattern"`
	Type    string `json:"type"`
	Files   int    `json:"files"`
}

// ImportFile is one Markdown file import writes.
type ImportFile struct {
	Source string `json:"source"`
	Dest   string `json:"dest"`
	Type   string `json:"type"`
	// TypeFrom is frontmatter, rule, or default.
	TypeFrom string `json:"type_from"`
	// Rule is the type-map pattern that matched, or "".
	Rule string `json:"rule"`
	// RuleType is the type the map or default would have given a file whose
	// own type won; "" otherwise.
	RuleType  string   `json:"rule_type"`
	AddedKeys []string `json:"added_keys"`
}

// ImportSkip is a source file import left out, and why.
type ImportSkip struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// ImportCollision is a source file named like a reserved file.
type ImportCollision struct {
	Source string `json:"source"`
	Dest   string `json:"dest"`
	Action string `json:"action"`
}

// ImportValidation is the validate result of a written bundle.
type ImportValidation struct {
	OK       bool          `json:"ok"`
	Findings []ImportIssue `json:"findings"`
	Warnings []ImportIssue `json:"warnings"`
}

// ImportIssue is one validate finding or warning.
type ImportIssue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ImportPlan is a planned import. Apply writes it.
type ImportPlan struct {
	Report   ImportReport
	destAbs  string
	noIgnore bool
	writes   []importWrite
	assets   []importAsset
}

type importWrite struct {
	rel     string
	content []byte
}

type importAsset struct {
	rel  string
	src  string
	mode fs.FileMode
}

// PlanImport reads the Markdown tree at source and plans its import into
// dest. It writes nothing anywhere. dest must not be inside source, and must
// be absent or an empty directory.
func PlanImport(source, dest string, opts ImportOptions) (*ImportPlan, error) {
	srcInfo, err := os.Stat(source)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrSourceNotFound, source)
		}
		return nil, err
	}
	if !srcInfo.IsDir() {
		return nil, fmt.Errorf("%w: %s is not a directory", ErrSourceNotFound, source)
	}
	// Make source absolute before resolving it, as dest is: EvalSymlinks on a
	// relative path never sees a symlink in the working directory, so the
	// two sides would not compare in the same resolved form.
	srcReal, err := resolvedRoot(source)
	if err != nil {
		return nil, err
	}
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return nil, err
	}
	destReal, err := realPathAllowMissing(destAbs)
	if err != nil {
		return nil, err
	}
	if withinRoot(srcReal, destReal) {
		return nil, fmt.Errorf("%w: %s is inside %s; import never writes into the tree it reads", ErrDestInsideSource, dest, source)
	}
	if err := checkDestEmpty(dest); err != nil {
		return nil, err
	}

	p := &ImportPlan{destAbs: destAbs, noIgnore: opts.NoIgnore}
	r := &p.Report
	r.Source, r.Dest, r.DefaultType, r.AssetsCopied = source, dest, opts.DefaultType, opts.CopyAssets
	ruleFiles := make([]int, len(opts.Rules))

	type candidate struct {
		rel string
		src []byte
	}
	var cands []candidate
	present := map[string]bool{} // every source .md, for collision targets
	err = filepath.WalkDir(srcReal, func(abs string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if abs == srcReal {
			return nil
		}
		relOS, err := filepath.Rel(srcReal, abs)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)
		// OKF v0.3 §3.2 rule 4: dot files and directories are not part of a
		// bundle, so they are neither imported nor listed.
		if IsDotPath(rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		isMD := strings.HasSuffix(rel, ".md")
		if d.Type()&fs.ModeSymlink != 0 {
			// §3.2 rule 5: a consumer does not follow links out of the
			// root; import follows none at all and says so.
			if isMD {
				r.Counts.Markdown++
			}
			r.Skipped = append(r.Skipped, ImportSkip{Path: rel, Reason: "symbolic link; import never follows links"})
			return nil
		}
		if d.IsDir() {
			if !opts.NoIgnore && DefaultSkipDirs[d.Name()] {
				r.SkippedDirs = append(r.SkippedDirs, rel)
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			r.Skipped = append(r.Skipped, ImportSkip{Path: rel, Reason: "not a regular file"})
			return nil
		}
		if !isMD {
			r.Assets = append(r.Assets, rel)
			if opts.CopyAssets {
				info, err := d.Info()
				if err != nil {
					return err
				}
				p.assets = append(p.assets, importAsset{rel: rel, src: abs, mode: info.Mode().Perm()})
			}
			return nil
		}
		r.Counts.Markdown++
		src, err := os.ReadFile(abs) //nolint:gosec // G304: reading the user's own source tree, which is import's purpose
		if err != nil {
			return err
		}
		present[rel] = true
		cands = append(cands, candidate{rel: rel, src: src})
		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, c := range cands {
		destRel := c.rel
		if base := path.Base(c.rel); ReservedFiles[strings.ToLower(base)] {
			// A source file named index.md or log.md (any case, since a
			// case-insensitive file system would make Index.md and the
			// generated index.md one file) is renamed, never overwritten.
			stem := strings.TrimSuffix(base, path.Ext(base))
			destRel = path.Join(path.Dir(c.rel), stem+importedSuffix+".md")
			if present[destRel] {
				r.Collisions = append(r.Collisions, ImportCollision{Source: c.rel, Dest: destRel, Action: CollisionSkipped})
				r.Skipped = append(r.Skipped, ImportSkip{Path: c.rel,
					Reason: fmt.Sprintf("named %s, which the bundle reserves; the rename target %s is already a file in the source", base, path.Base(destRel))})
				continue
			}
			// The rename is recorded below, once the file is known to be
			// imported: a reserved-name file that no rule types, or whose
			// frontmatter is skipped, is never written under the new name.
		}

		fm, skip := importFrontmatter(c.src)
		if skip != "" {
			r.Skipped = append(r.Skipped, ImportSkip{Path: c.rel, Reason: skip})
			continue
		}
		f := ImportFile{Source: c.rel, Dest: destRel}
		ruleType := opts.DefaultType
		rule, ruleIdx := matchRule(opts.Rules, c.rel)
		if ruleIdx >= 0 {
			ruleType = rule.Type
		}
		existing, typed := fm["type"].(string)
		switch {
		case typed && strings.TrimSpace(existing) != "":
			f.Type, f.TypeFrom, f.RuleType = existing, TypeFromFrontmatter, ruleType
		case ruleIdx >= 0:
			f.Type, f.TypeFrom, f.Rule = ruleType, TypeFromRule, rule.Pattern
		case ruleType != "":
			f.Type, f.TypeFrom = ruleType, TypeFromDefault
		default:
			r.Unmatched = append(r.Unmatched, c.rel)
			continue
		}
		content, added, err := importContent(c.src, fm, f.Type, path.Base(c.rel))
		if err != nil {
			r.Skipped = append(r.Skipped, ImportSkip{Path: c.rel, Reason: err.Error()})
			continue
		}
		f.AddedKeys = added
		switch f.TypeFrom {
		case TypeFromFrontmatter:
			r.Counts.FromFrontmatter++
		case TypeFromRule:
			r.Counts.FromRules++
			ruleFiles[ruleIdx]++
		default:
			r.Counts.FromDefault++
		}
		if destRel != c.rel {
			r.Collisions = append(r.Collisions, ImportCollision{Source: c.rel, Dest: destRel, Action: CollisionRenamed})
		}
		r.Files = append(r.Files, f)
		p.writes = append(p.writes, importWrite{rel: destRel, content: content})
	}

	for i, rule := range opts.Rules {
		r.Rules = append(r.Rules, ImportRuleCount{Pattern: rule.Pattern, Type: rule.Type, Files: ruleFiles[i]})
	}
	sort.Slice(r.Files, func(i, j int) bool { return r.Files[i].Dest < r.Files[j].Dest })
	sort.Slice(p.writes, func(i, j int) bool { return p.writes[i].rel < p.writes[j].rel })
	sort.Strings(r.Unmatched)
	sort.Slice(r.Skipped, func(i, j int) bool { return r.Skipped[i].Path < r.Skipped[j].Path })
	sort.Slice(r.Collisions, func(i, j int) bool { return r.Collisions[i].Source < r.Collisions[j].Source })
	sort.Strings(r.Assets)
	sort.Strings(r.SkippedDirs)
	r.Counts.Imported = len(r.Files)
	r.Counts.Unmatched = len(r.Unmatched)
	r.Counts.Skipped = len(r.Skipped)
	r.Counts.Collisions = len(r.Collisions)
	r.Counts.Assets = len(r.Assets)
	r.normalize()
	return p, nil
}

// normalize makes every list non-nil, so JSON readers always get [] and
// never null.
func (r *ImportReport) normalize() {
	if r.Rules == nil {
		r.Rules = []ImportRuleCount{}
	}
	if r.Files == nil {
		r.Files = []ImportFile{}
	}
	for i := range r.Files {
		if r.Files[i].AddedKeys == nil {
			r.Files[i].AddedKeys = []string{}
		}
	}
	for _, l := range []*[]string{&r.Unmatched, &r.Assets, &r.SkippedDirs, &r.NextSteps} {
		if *l == nil {
			*l = []string{}
		}
	}
	if r.Skipped == nil {
		r.Skipped = []ImportSkip{}
	}
	if r.Collisions == nil {
		r.Collisions = []ImportCollision{}
	}
}

// realPathAllowMissing resolves symlinks in abs, an absolute path whose tail
// may not exist yet: the deepest existing ancestor is resolved and the
// missing part appended.
func realPathAllowMissing(abs string) (string, error) {
	var tail []string
	cur := abs
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(append([]string{real}, tail...)...), nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

// checkDestEmpty refuses a destination that exists as anything but an empty
// directory, so import can never overwrite or mix into existing content.
func checkDestEmpty(dest string) error {
	info, err := os.Lstat(dest)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is not a directory", ErrDestNotEmpty, dest)
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%w: %s holds %d entr%s; import only writes into an absent or empty directory",
			ErrDestNotEmpty, dest, len(entries), map[bool]string{true: "y", false: "ies"}[len(entries) == 1])
	}
	return nil
}

// importFrontmatter decodes a source file's frontmatter (an empty map when it
// has none), or returns the reason the file cannot be imported safely.
func importFrontmatter(src []byte) (map[string]any, string) {
	if i := firstInvalidUTF8(src); i >= 0 {
		return nil, fmt.Sprintf("not valid UTF-8 (first bad byte at offset %d); a bundle file must be UTF-8", i)
	}
	if bytes.HasPrefix(src, []byte("\ufeff---\n")) || bytes.HasPrefix(src, []byte("\ufeff---\r\n")) {
		return nil, "starts with a byte order mark before its frontmatter, so its keys would turn into body text; remove the byte order mark and import again"
	}
	opens := bytes.HasPrefix(src, []byte("---\n")) || bytes.HasPrefix(src, []byte("---\r\n"))
	if !opens {
		return map[string]any{}, ""
	}
	if _, _, _, ok := splitFrontmatterVerbatim(src); !ok {
		return nil, "starts with a --- line but has no closing --- line, so it is unclear whether it holds frontmatter"
	}
	fm, _, _, err := ParseFrontmatterDetailed(src)
	if err != nil {
		return nil, "frontmatter does not parse as a YAML mapping: " + err.Error()
	}
	// A block that decodes to null (`~`, `null`) parses, but there is no
	// mapping to add keys to without rewriting it.
	if _, block, _, _ := splitFrontmatterVerbatim(src); !blockIsMappingOrEmpty(block) {
		return nil, "frontmatter does not parse as a YAML mapping"
	}
	if v, ok := fm["type"]; ok && v != nil {
		if _, isStr := v.(string); !isStr {
			return nil, fmt.Sprintf("frontmatter type is not a string (%T); fix it by hand, import never replaces a type", v)
		}
	}
	return fm, ""
}

// blockIsMappingOrEmpty reports whether a raw frontmatter block decodes to a
// YAML mapping, or to nothing at all (an empty block, or only comments).
func blockIsMappingOrEmpty(block []byte) bool {
	var doc yaml.Node
	if err := yaml.Unmarshal(block, &doc); err != nil {
		return false
	}
	if doc.Kind == 0 || (doc.Kind == yaml.DocumentNode && len(doc.Content) == 0) {
		return true
	}
	return frontmatterMapping(&doc) != nil
}

// absentKey reports whether a frontmatter key is missing, null, or an empty
// string: the same as absent under OKF v0.3 §11.2 rule 1.
func absentKey(fm map[string]any, key string) bool {
	v, ok := fm[key]
	if !ok || v == nil {
		return true
	}
	s, isStr := v.(string)
	return isStr && strings.TrimSpace(s) == ""
}

// importContent builds the bundle bytes for one source file: the source with
// only the missing keys added to its frontmatter (or a new block in front),
// and every body byte unchanged. Added keys: type when absent, title (first
// ATX H1, else the file stem), created when the file has neither created nor
// modified, and modified when absent. The timestamps are the clock's now,
// in the form `node new` writes.
func importContent(src []byte, fm map[string]any, typ, base string) ([]byte, []string, error) {
	type kv struct {
		key, val string
		str      bool // force a string scalar, quoted when YAML would read it as another type
	}
	var adds []kv
	if absentKey(fm, "type") {
		adds = append(adds, kv{"type", typ, true})
	}
	if absentKey(fm, "title") {
		body := src
		if _, _, tail, ok := splitFrontmatterVerbatim(src); ok {
			body = tail
		}
		title := firstATXH1(body)
		if title == "" {
			title = strings.TrimSuffix(base, path.Ext(base))
		}
		adds = append(adds, kv{"title", title, true})
	}
	stamp := stampValue(nowUTC())
	if absentKey(fm, "created") && absentKey(fm, "modified") {
		adds = append(adds, kv{"created", stamp, false})
	}
	if absentKey(fm, "modified") {
		adds = append(adds, kv{"modified", stamp, false})
	}
	var added []string
	for _, a := range adds {
		added = append(added, a.key)
	}
	scalar := func(a kv) *yaml.Node {
		n := &yaml.Node{Kind: yaml.ScalarNode, Value: a.val}
		if a.str {
			n.Tag = "!!str"
		}
		return n
	}
	set := func(m *yaml.Node) {
		for _, a := range adds {
			replaced := false
			for i := 0; i+1 < len(m.Content); i += 2 {
				if m.Content[i].Value == a.key {
					m.Content[i+1] = scalar(a)
					replaced = true
				}
			}
			if !replaced {
				m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: a.key}, scalar(a))
			}
		}
	}

	head, block, tail, hasBlock := splitFrontmatterVerbatim(src)
	if !hasBlock {
		eol := "\n"
		if usesCRLF(string(src)) {
			eol = "\r\n"
		}
		m := &yaml.Node{Kind: yaml.MappingNode}
		set(m)
		fmBytes, err := yaml.Marshal(m)
		if err != nil {
			return nil, nil, fmt.Errorf("render frontmatter: %w", err)
		}
		var out bytes.Buffer
		out.WriteString("---" + eol)
		out.Write(bytes.ReplaceAll(fmBytes, []byte("\n"), []byte(eol)))
		out.WriteString("---" + eol)
		out.Write(src)
		return out.Bytes(), added, nil
	}
	if len(adds) == 0 {
		return src, added, nil
	}

	var origDoc, editDoc yaml.Node
	if err := yaml.Unmarshal(block, &origDoc); err != nil {
		return nil, nil, fmt.Errorf("frontmatter does not parse as a YAML mapping: %w", err)
	}
	_ = yaml.Unmarshal(block, &editDoc)
	orig, edited := frontmatterMapping(&origDoc), frontmatterMapping(&editDoc)
	if orig == nil {
		// An empty block (or one holding only comments): keep it and add
		// the keys after it.
		orig, edited = &yaml.Node{Kind: yaml.MappingNode}, &yaml.Node{Kind: yaml.MappingNode}
	}
	set(edited)
	// OKF v0.3 §4: a producer that modifies a file SHOULD NOT re-serialize
	// values it did not change, and §4.1: it MUST keep keys it does not know.
	// The splice rewrites only the added or replaced entries and verifies the
	// result; when it cannot, the file is skipped rather than re-encoded.
	spliced, ok := spliceFrontmatter(block, orig, edited, spliceOpts{})
	if !ok {
		return nil, nil, errors.New("frontmatter has a layout okfctl cannot add keys to without rewriting existing ones (such as an indented mapping); add type, title, created, and modified by hand")
	}
	var out bytes.Buffer
	out.Write(head)
	out.Write(spliced)
	out.Write(tail)
	return out.Bytes(), added, nil
}

// atxH1Re matches a CommonMark ATX level-1 heading: up to three spaces, one #,
// then a space or tab or the end of the line.
var atxH1Re = regexp.MustCompile(`^ {0,3}#(?:[ \t]+(.*?))?[ \t]*$`)

// closingHashesRe is an ATX heading's optional closing sequence.
var closingHashesRe = regexp.MustCompile(`(?:^|[ \t]+)#+[ \t]*$`)

// fenceRe opens or closes a fenced code block: up to three spaces, then three
// or more backticks or tildes.
var fenceRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")

// firstATXH1 returns the text of the first ATX level-1 heading in body that is
// not inside a fenced code block, or "" when there is none. Setext headings
// and deeper levels do not count.
func firstATXH1(body []byte) string {
	s := strings.TrimPrefix(string(body), "\ufeff")
	var fence string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if m := fenceRe.FindStringSubmatch(line); m != nil {
			switch {
			case fence == "":
				fence = m[1]
			case m[1][0] == fence[0] && len(m[1]) >= len(fence) && strings.TrimSpace(line[strings.Index(line, m[1])+len(m[1]):]) == "":
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		m := atxH1Re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		text := strings.TrimSpace(closingHashesRe.ReplaceAllString(m[1], ""))
		if text != "" {
			return text
		}
	}
	return ""
}

// Apply writes the plan: the imported nodes, the assets when asked, then the
// reserved files from okfctl's own generators (the scaffolded root index.md
// declaring okf_version, one index.md per content directory, and a log.md
// with one entry recording the import). A failure part-way removes
// everything Apply created, the destination directory included.
func (p *ImportPlan) Apply() error {
	if err := checkDestEmpty(p.Report.Dest); err != nil {
		return err
	}
	// The first missing ancestor of dest (dest itself when only it is
	// missing) is the root of everything Apply creates. The journal is rooted
	// there so a rollback can remove even dest's newly created parents.
	top := p.destAbs
	for {
		parent := filepath.Dir(top)
		if _, err := os.Stat(parent); err == nil || parent == top {
			break
		}
		top = parent
	}
	base := filepath.Dir(top)
	destRel, err := filepath.Rel(base, p.destAbs)
	if err != nil {
		return err
	}
	destRel = filepath.ToSlash(destRel)
	j := &journal{root: base}
	in := func(rel string) string { return path.Join(destRel, rel) }

	err = func() error {
		if err := j.mkdirAll(destRel); err != nil {
			return err
		}
		for _, w := range p.writes {
			if err := j.mkdirAll(path.Dir(in(w.rel))); err != nil {
				return err
			}
			if err := j.write(in(w.rel), w.content); err != nil {
				return err
			}
		}
		for _, a := range p.assets {
			data, err := os.ReadFile(a.src) //nolint:gosec // G304: an asset in the user's own source tree
			if err != nil {
				return err
			}
			if err := j.mkdirAll(path.Dir(in(a.rel))); err != nil {
				return err
			}
			if err := j.write(in(a.rel), data); err != nil {
				return err
			}
			if err := os.Chmod(j.abs(in(a.rel)), a.mode); err != nil {
				return err
			}
		}
		if err := j.write(in("index.md"), []byte(scaffoldIndex)); err != nil {
			return err
		}
		var opts []LoadOption
		if p.noIgnore {
			opts = append(opts, WithNoIgnore())
		}
		b, err := Load(p.destAbs, opts...)
		if err != nil {
			return err
		}
		for _, dir := range IndexDirs(b) {
			if err := j.write(in(indexRelFor(dir)), []byte(RenderDirIndex(b, dir))); err != nil {
				return err
			}
		}
		msg := fmt.Sprintf("imported %d node(s) from %s with okfctl bundle import", len(p.Report.Files), filepath.Base(filepath.Clean(p.Report.Source)))
		return j.write(in("log.md"), []byte(newLogContent(nowUTC().Format("2006-01-02"), msg)))
	}()
	if err != nil {
		return j.rollback(err)
	}
	p.Report.Written = true
	return nil
}

// ValidateImported runs the spec-floor validate on a written bundle, as
// `okfctl validate` would, and returns its findings and warnings.
func ValidateImported(dest string, noIgnore bool) ImportValidation {
	var opts []LoadOption
	if noIgnore {
		opts = append(opts, WithNoIgnore())
	}
	v := ImportValidation{Findings: []ImportIssue{}, Warnings: []ImportIssue{}}
	b, err := Load(dest, opts...)
	if err != nil {
		v.Findings = append(v.Findings, ImportIssue{Path: "", Message: "load bundle: " + err.Error()})
		return v
	}
	for _, f := range Validate(b) {
		v.Findings = append(v.Findings, ImportIssue(f))
	}
	for _, p := range b.EscapedSymlinks {
		v.Warnings = append(v.Warnings, ImportIssue{Path: p, Message: EscapedSymlinkMessage})
	}
	for _, w := range ValidateWarnings(b) {
		v.Warnings = append(v.Warnings, ImportIssue(w))
	}
	v.OK = len(v.Findings) == 0
	return v
}
