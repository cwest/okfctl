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
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every validate rule needs a fixture that trips it and a lookalike that does
// not. A rule is one message `okfctl validate` can print. The okf names
// cmd/validate.go uses are listed in validateCmdRefs, and a test parses that
// file, so a new name fails until it is listed. Each listed name is one kind
// of message source:
//   - findings: a function that builds Finding or DriftFinding literals. Each
//     literal with a Message is a rule, keyed by its enclosing function and the
//     message shape (string literals kept, everything computed replaced by %v);
//   - message: a const whose value validate prints, or a func returning
//     (string, bool) whose non-empty message validate prints. Each such
//     message is a rule, keyed by the const or func name;
//   - none: a name that is not a message (a type, a version, the template
//     resolver).
//
// The test below parses this package's source, so a new rule with no entry in
// validateRuleFixtures fails it, and so does an entry whose rule is gone.
//
// Each rule carries:
//   - positive cases: a bundle that breaks the rule, and the path the finding
//     must name. A rule can have several, one per way it is reached;
//   - negative cases: a bundle that looks like it breaks the rule and does
//     not. No finding of that rule's shape may appear.
//
// A finding counts toward a rule when its message matches the shape, so a
// positive case proves that rule fired, not some other one on the same file.

// ruleBundle builds the bundle a case runs against. dir is an empty temp dir.
type ruleBundle func(t *testing.T, dir string) *Bundle

type rulePositive struct {
	name  string
	build ruleBundle
	path  string // the finding must name this bundle-relative path
}

type ruleNegative struct {
	name  string
	build ruleBundle
}

type ruleFixture struct {
	positive []rulePositive
	negative []ruleNegative
}

// files writes files into dir and loads it.
func files(fs map[string]string) ruleBundle {
	return func(t *testing.T, dir string) *Bundle {
		t.Helper()
		for rel, content := range fs {
			writeFile(t, dir, rel, content)
		}
		b, err := Load(dir)
		if err != nil {
			t.Fatalf("Load(%s): %v", dir, err)
		}
		return b
	}
}

// withShell adds a clean root index and one concept to fs, so a case only
// differs from a conformant bundle in the file it is about.
func withShell(fs map[string]string) ruleBundle {
	all := map[string]string{
		"index.md":      "# Index\n\n* [Note](notes/note.md) - a concept.\n",
		"notes/note.md": "---\ntype: Concept\ntitle: Note\n---\n\n# Note\n",
	}
	for k, v := range fs {
		all[k] = v
	}
	return files(all)
}

// logBundle is withShell plus a log.md with the given content.
func logBundle(log string) ruleBundle { return withShell(map[string]string{"log.md": log}) }

// driftBundle commits one node whose `modified` is the given day, with the
// commit dated 2026-07-20.
func driftBundle(modified string) ruleBundle {
	return func(t *testing.T, dir string) *Bundle {
		t.Helper()
		initRepo(t, dir)
		writeFile(t, dir, "index.md", "# Index\n")
		writeFile(t, dir, "wine/tannin.md", "---\ntype: Concept\ntitle: Tannin\ncreated: 2026-01-01T00:00:00Z\nmodified: "+modified+"\n---\n\n# Tannin\n")
		commitAt(t, dir, "add tannin", time.Date(2026, 7, 20, 9, 30, 0, 0, time.UTC))
		b, err := Load(dir)
		if err != nil {
			t.Fatalf("Load(%s): %v", dir, err)
		}
		return b
	}
}

// templateBundle is withShell plus a template for type Rezept carrying the
// given frontmatter lines, and the given node at küche/strudel.md.
func templateBundle(tmplFields, node string) ruleBundle {
	return withShell(map[string]string{
		"templates/rezept.md": "---\ntype: Type Template\ntitle: Rezept\ntarget_type: Rezept\n" + tmplFields + "---\n\n# Rezept\n",
		"küche/strudel.md":    node,
	})
}

// escapeBundle is withShell plus a link a.md whose target target returns,
// given the bundle dir and a second temp dir outside it.
func escapeBundle(target func(bundle, outside string) string) ruleBundle {
	return func(t *testing.T, dir string) *Bundle {
		t.Helper()
		outside := t.TempDir()
		writeFile(t, outside, "secret.md", "---\ntype: Concept\n---\n# Outside\n")
		writeFile(t, dir, "notes/inside.md", "---\ntype: Concept\n---\n# Inside\n")
		if err := os.Symlink(target(dir, outside), filepath.Join(dir, "a.md")); err != nil {
			t.Skipf("symlinks unsupported here: %v", err)
		}
		return withShell(nil)(t, dir)
	}
}

// inMemory returns a hand-built bundle, for rules Load never lets a file reach.
func inMemory(b *Bundle) ruleBundle {
	return func(*testing.T, string) *Bundle { return b }
}

const legalLog = "# Log\n\n## 2026-01-03\n\n* added a note\n"

var validateRuleFixtures = map[string]ruleFixture{
	// §11.1 rule 1: a concept's frontmatter has to parse as a YAML mapping.
	"Validate: unparseable frontmatter": {
		positive: []rulePositive{{"broken yaml", withShell(map[string]string{"broken.md": "---\ntype: [unterminated\n---\n# Broken\n"}), "broken.md"}},
		negative: []ruleNegative{{"valid yaml with a flow list", withShell(map[string]string{"ok.md": "---\ntype: Concept\ntags: [a, b]\n---\n# OK\n"})}},
	},
	// §4.1: a concept has a non-empty type. Load never puts a type-less file in
	// Nodes, so only a hand-built bundle reaches this.
	"Validate: missing or empty required field: type": {
		positive: []rulePositive{{"blank type", inMemory(&Bundle{
			Nodes:    map[string]*Node{"a.md": {Path: "a.md", Frontmatter: map[string]any{"type": "  "}}},
			Reserved: map[string]*Node{},
		}), "a.md"}},
		negative: []ruleNegative{{"unknown type value", inMemory(&Bundle{
			Nodes:    map[string]*Node{"a.md": {Path: "a.md", Frontmatter: map[string]any{"type": "Whatever"}}},
			Reserved: map[string]*Node{},
		})}},
	},
	// §3.2 rule 2: a .md with no frontmatter or no type is not a concept; the
	// validator warns.
	"ValidateWarnings: not a concept (%v); skipped, does not affect conformance (OKF spec, \"Concepts, assets, and other files\")": {
		positive: []rulePositive{
			{"no frontmatter", withShell(map[string]string{"orphan.md": "# Orphan\n"}), "orphan.md"},
			{"frontmatter without type", withShell(map[string]string{"typeless.md": "---\ntitle: T\n---\n# T\n"}), "typeless.md"},
		},
		negative: []ruleNegative{{"typed concept", withShell(map[string]string{"typed.md": "---\ntype: Concept\n---\n# T\n"})}},
	},
	// §8: a reserved index's frontmatter, when present, has to parse.
	"validateReservedIndex: unparseable frontmatter": {
		positive: []rulePositive{{"broken root index block", files(map[string]string{"index.md": "---\nokf_version: [\n---\n# Index\n"}), "index.md"}},
		negative: []ruleNegative{{"root index with no block", files(map[string]string{"index.md": "# Index\n"})}},
	},
	// §8: only the bundle-root index may carry frontmatter (§8.1).
	"validateReservedIndex: index files contain no frontmatter; only the bundle-root index may carry frontmatter (OKF spec, \"Index files\")": {
		positive: []rulePositive{
			{"empty block on a sub index", withShell(map[string]string{"notes/index.md": "---\n---\n# Notes\n"}), "notes/index.md"},
			{"keyed block on a sub index", withShell(map[string]string{"notes/index.md": "---\ntitle: Notes\n---\n# Notes\n"}), "notes/index.md"},
		},
		negative: []ruleNegative{
			{"sub index with no block", withShell(map[string]string{"notes/index.md": "# Notes\n"})},
			{"root index with bundle metadata", files(map[string]string{"index.md": "---\nokf_version: \"0.2\"\ntitle: KB\n---\n# Index\n"})},
		},
	},
	// §8.1: the root index carries bundle metadata and extension keys, not
	// concept keys.
	"validateReservedIndex: bundle-root index frontmatter carries bundle metadata (okf_version, title, description, license) and extension keys only (OKF spec, \"Bundle metadata\"); found concept key: %v": {
		positive: []rulePositive{{"type on the root index", files(map[string]string{"index.md": "---\ntype: Index\n---\n# Index\n"}), "index.md"}},
		negative: []ruleNegative{{"metadata plus an extension key", files(map[string]string{"index.md": "---\nokf_version: \"0.2\"\nlicense: Apache-2.0\nx-team: kb\n---\n# Index\n"})}},
	},
	// §9: a log's frontmatter, when present, has to parse.
	"validateReservedLog: unparseable frontmatter": {
		positive: []rulePositive{{"broken log block", logBundle("---\na: [\n---\n# Log\n"), "log.md"}},
		negative: []ruleNegative{{"plain log", logBundle(legalLog)}},
	},
	// §9: a log opens with a `# ` title and carries no frontmatter.
	"validateReservedLog: log.md must begin with a `# ` title heading; a frontmatter block is not permitted (OKF spec, \"Log files\")": {
		positive: []rulePositive{
			{"frontmatter block", logBundle("---\na: b\n---\n# Log\n"), "log.md"},
			{"no title", logBundle("Log\n\n## 2026-01-03\n\n* x\n"), "log.md"},
		},
		negative: []ruleNegative{
			{"title then entries", logBundle(legalLog)},
			{"empty log", logBundle("")},
		},
	},
	// §9: every `## ` heading in a log is a YYYY-MM-DD date.
	"validateReservedLog: date heading %v is not a valid YYYY-MM-DD date": {
		positive: []rulePositive{
			{"impossible date", logBundle("# Log\n\n## 2026-13-45\n\n* x\n"), "log.md"},
			{"prose heading", logBundle("# Log\n\n## last Tuesday\n\n* x\n"), "log.md"},
		},
		negative: []ruleNegative{{"last day of a month", logBundle("# Log\n\n## 2026-01-31\n\n* x\n")}},
	},
	// §9: date headings are newest first.
	"validateReservedLog: date headings are not newest first: %v before %v": {
		positive: []rulePositive{{"ascending", logBundle("# Log\n\n## 2026-01-01\n\n* a\n\n## 2026-01-02\n\n* b\n"), "log.md"}},
		negative: []ruleNegative{
			{"descending", logBundle("# Log\n\n## 2026-01-02\n\n* b\n\n## 2026-01-01\n\n* a\n")},
			{"equal", logBundle("# Log\n\n## 2026-01-02\n\n* b\n\n## 2026-01-02\n\n* a\n")},
		},
	},
	// §9: entries are grouped under date headings. The inline-dated bullet
	// AppendLog used to write is not, wherever it sits.
	"validateReservedLog: log has legacy dated bullets not grouped under date headings; run `okfctl log append` to regroup": {
		positive: []rulePositive{
			{"before the first heading", logBundle("# Log\n\n- 2026-01-02 — added a note\n"), "log.md"},
			{"inside a date group", logBundle("# Log\n\n## 2026-01-03\n\n* newer entry\n- 2026-01-01 — older entry a merge left here\n"), "log.md"},
		},
		negative: []ruleNegative{
			{"prose entry that starts with a date", logBundle("# Log\n\n## 2026-01-03\n\n- 2026-01-01 was when the import ran\n")},
			{"regrouped entry", logBundle(legalLog)},
		},
	},
	// §9: a log with entries has at least one date heading.
	"validateReservedLog: log has no ISO 8601 date headings (OKF spec, \"Log files\")": {
		positive: []rulePositive{{"entries, no heading", logBundle("# Log\n\nsomething happened\n"), "log.md"}},
		negative: []ruleNegative{
			{"bundle init scaffold", logBundle(logHeader + logPlaceholder)},
			{"title only", logBundle("# Log\n")},
		},
	},
	// §4: each concept is a UTF-8 Markdown file. Reserved files too.
	"encodingFinding: file is not valid UTF-8 (first invalid sequence at byte offset %v); OKF Markdown files are UTF-8 (OKF spec, \"Concept documents\")": {
		positive: []rulePositive{
			{"concept with a stray continuation byte", withShell(map[string]string{"bad.md": "---\ntype: Concept\n---\n# Bad \x80 byte\n"}), "bad.md"},
			{"index with a truncated sequence", files(map[string]string{"index.md": "# \xc3\n"}), "index.md"},
			{"log with an invalid lead byte", logBundle("# Log \xff\n"), "log.md"},
		},
		negative: []ruleNegative{{"multi-byte runes", withShell(map[string]string{"über.md": "---\ntype: Concept\ntitle: Über 🍷\n---\n# Über 🍷 café\n"})}},
	},
	// Git drift: `modified` disagrees with the file's last commit day.
	"DriftFindings: modified %v disagrees with git last-commit %v; run `okfctl node refresh` to fix it (or `okfctl node edit` per node)": {
		positive: []rulePositive{{"modified before the commit day", driftBundle("2026-07-01T00:00:00Z"), "wine/tannin.md"}},
		negative: []ruleNegative{{"modified on the commit day", driftBundle("2026-07-20T09:30:00Z")}},
	},
	// Template overlay (validate --templates): a governed node lacks a
	// required field. Warning-class, never conformance (PRD §9.4, OKF §11).
	"TemplateDriftWith: missing required field: %v (template %v)": {
		positive: []rulePositive{{"field absent", templateBundle("required_fields: [summary]\n", "---\ntype: Rezept\ntitle: Strudel\n---\n\n# Strudel\n"), "küche/strudel.md"}},
		negative: []ruleNegative{
			{"field present", templateBundle("required_fields: [summary]\n", "---\ntype: Rezept\ntitle: Strudel\nsummary: Äpfel im Teig\n---\n\n# Strudel\n")},
			{"type with no template", templateBundle("required_fields: [summary]\n", "---\ntype: Mehlspeise\ntitle: Strudel\n---\n\n# Strudel\n")},
		},
	},
	// Template overlay: a governed node lacks a body section heading.
	"TemplateDriftWith: missing body section: %v (template %v)": {
		positive: []rulePositive{{"heading absent", templateBundle("body_sections: [Zutaten]\n", "---\ntype: Rezept\ntitle: Strudel\n---\n\n# Strudel\n"), "küche/strudel.md"}},
		negative: []ruleNegative{{"heading in another case", templateBundle("body_sections: [Zutaten]\n", "---\ntype: Rezept\ntitle: Strudel\n---\n\n# Strudel\n\n## zutaten\n")}},
	},
	// §8.1, §12: index.md and the legacy .okf sidecar declare different
	// okf_version values. The index wins and validate warns.
	"VersionConflict: okf_version %v in the bundle-root index.md disagrees with %v in the legacy .okf sidecar; the index.md declaration wins": {
		positive: []rulePositive{{"index 0.3, sidecar 0.2", files(map[string]string{"index.md": "---\nokf_version: \"0.3\"\n---\n# Index\n", ".okf": "okf_version: 0.2\n"}), "index.md"}},
		negative: []ruleNegative{
			{"both 0.3", files(map[string]string{"index.md": "---\nokf_version: \"0.3\"\n---\n# Index\n", ".okf": "okf_version: \"0.3\"\n"})},
			{"sidecar only", files(map[string]string{"index.md": "# Index\n", ".okf": "okf_version: 0.2\n"})},
		},
	},
	// §3.2 rule 5, §11.2: a symlink that resolves outside the bundle root is
	// not read, and validate warns.
	"EscapedSymlinkMessage: symlink resolves outside the bundle root; not read": {
		positive: []rulePositive{{"link to a file outside", escapeBundle(func(_, outside string) string { return filepath.Join(outside, "secret.md") }), "a.md"}},
		negative: []ruleNegative{{"link to a file inside", escapeBundle(func(bundle, _ string) string { return filepath.Join(bundle, "notes", "inside.md") })}},
	},
}

// validateCmdRefs lists every okf name cmd/validate.go uses and the kind of
// message source it is (see the comment at the top of this file).
var validateCmdRefs = map[string]string{
	"Validate":              "findings",
	"ValidateWarnings":      "findings",
	"DriftFindings":         "findings",
	"TemplateDriftWith":     "findings",
	"VersionConflict":       "message",
	"EscapedSymlinkMessage": "message",
	"DriftFinding":          "none", // the type
	"ResolveTemplates":      "none", // returns templates, not messages
	"SpecVersion":           "none", // the version in the OK banner
}

// TestValidateRules_EveryValidateSourceIsListed parses cmd/validate.go and
// fails when it uses an okf name validateCmdRefs does not list, or when a
// listed message source is no longer used. It is the boundary of the coverage
// gate: a new kind of message validate prints shows up as a new name here.
func TestValidateRules_EveryValidateSourceIsListed(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "cmd", "validate.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "okf" {
				used[sel.Sel.Name] = true
			}
		}
		return true
	})
	for name := range used {
		if _, ok := validateCmdRefs[name]; !ok {
			t.Errorf("cmd/validate.go uses okf.%s, which validateCmdRefs does not list; add it with its kind, and fixtures if it prints a message", name)
		}
	}
	// A stale "none" entry gates nothing, so only a stale message source fails.
	for name, kind := range validateCmdRefs {
		if !used[name] && kind != "none" {
			t.Errorf("validateCmdRefs lists okf.%s, which cmd/validate.go no longer uses", name)
		}
	}
}

// TestValidateRules_EveryRuleHasFixtures fails when a Finding literal in the
// package source has no entry in validateRuleFixtures, or an entry names a
// rule the source no longer has.
func TestValidateRules_EveryRuleHasFixtures(t *testing.T) {
	inSource := findingRules(t, ".")
	if len(inSource) == 0 {
		t.Fatal("found no Finding literals in the package source; the scanner is broken")
	}
	var missing, stale []string
	for key, where := range inSource {
		if _, ok := validateRuleFixtures[key]; !ok {
			missing = append(missing, key+"  ("+where+")")
		}
	}
	for key := range validateRuleFixtures {
		if _, ok := inSource[key]; !ok {
			stale = append(stale, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	for _, k := range missing {
		t.Errorf("rule has no fixtures; add a positive and a negative case to validateRuleFixtures:\n  %s", k)
	}
	for _, k := range stale {
		t.Errorf("validateRuleFixtures names a rule the source does not emit (renamed or removed?):\n  %s", k)
	}
}

// TestValidateRules_Fixtures runs every case: each positive case must produce
// a finding of its rule on its path, each negative case none of that rule.
func TestValidateRules_Fixtures(t *testing.T) {
	keys := make([]string, 0, len(validateRuleFixtures))
	for k := range validateRuleFixtures {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fx := validateRuleFixtures[key]
		re := shapeRegexp(key)
		t.Run(ruleTestName(key), func(t *testing.T) {
			if len(fx.positive) == 0 || len(fx.negative) == 0 {
				t.Fatalf("rule needs at least one positive and one negative case (has %d, %d)", len(fx.positive), len(fx.negative))
			}
			for _, pc := range fx.positive {
				t.Run("positive/"+pc.name, func(t *testing.T) {
					fs := allValidateFindings(pc.build(t, t.TempDir()))
					for _, f := range fs {
						if f.Path == pc.path && re.MatchString(f.Message) {
							return
						}
					}
					t.Errorf("want a finding on %s matching %q; got %+v", pc.path, re, fs)
				})
			}
			for _, nc := range fx.negative {
				t.Run("negative/"+nc.name, func(t *testing.T) {
					for _, f := range allValidateFindings(nc.build(t, t.TempDir())) {
						if re.MatchString(f.Message) {
							t.Errorf("lookalike tripped the rule: %+v", f)
						}
					}
				})
			}
		})
	}
}

// TestValidateRules_ShapeScanner pins the scanner on a source snippet, so a
// broken scanner cannot make the coverage test pass by finding nothing.
func TestValidateRules_ShapeScanner(t *testing.T) {
	dir := t.TempDir()
	src := `package okf
import ("fmt"; "strconv")
func a() []Finding { return []Finding{{Path: "p", Message: "plain"}} }
func b(n int) Finding { return Finding{Path: "p", Message: fmt.Sprintf("x %q y %d", "s", n)} }
func c(n int) Finding { return Finding{Message: "off " + strconv.Itoa(n) + " end"} }
func d() Finding { return Finding{} }
func e() LintFinding { return LintFinding{Message: "not a validate finding"} }
func f() []DriftFinding { return []DriftFinding{{Message: fmt.Sprintf("drift %s", "x")}} }
func VersionConflict(ok bool) (string, bool) {
	if !ok { return "", false }
	return fmt.Sprintf("v %q "+"w", "x"), true
}
const EscapedSymlinkMessage = "escaped"
const OtherMessage = "not printed by validate"
`
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	got := findingRules(t, dir)
	want := []string{"EscapedSymlinkMessage: escaped", "VersionConflict: v %v w", "a: plain", "b: x %v y %v", "c: off %v end", "f: drift %v"}
	var keys []string
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if strings.Join(keys, "|") != strings.Join(want, "|") {
		t.Errorf("findingRules = %q, want %q", keys, want)
	}
	if re := shapeRegexp("b: x %v y %v"); !re.MatchString(`x "s" y 3`) || re.MatchString("x s z 3") {
		t.Errorf("shapeRegexp(b) = %q matches wrongly", re)
	}
}

// allValidateFindings collects every message validate can print, from each
// source validateCmdRefs lists, as Findings. The template overlay runs with
// the templates validate --templates resolves.
func allValidateFindings(b *Bundle) []Finding {
	var out []Finding
	out = append(out, Validate(b)...)
	out = append(out, ValidateWarnings(b)...)
	for _, p := range b.EscapedSymlinks {
		out = append(out, Finding{Path: p, Message: EscapedSymlinkMessage})
	}
	tmpls := Templates(b)
	if b.Root != "" {
		out = append(out, DriftFindings(b)...)
		if rt, err := ResolveTemplates(b, ""); err == nil {
			tmpls = rt.ByType
		}
		if msg, ok := VersionConflict(b); ok {
			out = append(out, Finding{Path: "index.md", Message: msg})
		}
	}
	for _, d := range TemplateDriftWith(b, tmpls) {
		out = append(out, Finding{Path: d.Path, Message: d.Message})
	}
	return out
}

// findingRules maps "name: shape" to a source position for every rule in the
// non-test .go files of dir: each Finding or DriftFinding composite literal
// with a Message, keyed by its enclosing function, and each message from a
// "message" source in validateCmdRefs, keyed by its own name.
func findingRules(t *testing.T, dir string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	out := map[string]string{}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", p, err)
		}
		for _, decl := range f.Decls {
			if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.CONST {
				for _, spec := range gd.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, name := range vs.Names {
						if validateCmdRefs[name.Name] == "message" && i < len(vs.Values) {
							out[name.Name+": "+messageShape(vs.Values[i])] = fset.Position(name.Pos()).String()
						}
					}
				}
				continue
			}
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if validateCmdRefs[fn.Name.Name] == "message" {
				// Each return whose message is not "" is one rule.
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if rs, ok := n.(*ast.ReturnStmt); ok && len(rs.Results) > 0 {
						if shape := messageShape(rs.Results[0]); shape != "" {
							out[fn.Name.Name+": "+shape] = fset.Position(rs.Pos()).String()
						}
					}
					return true
				})
				continue
			}
			record := func(cl *ast.CompositeLit) {
				for _, el := range cl.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Message" {
						out[fn.Name.Name+": "+messageShape(kv.Value)] = fset.Position(cl.Pos()).String()
					}
				}
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				cl, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				if isFindingIdent(cl.Type) {
					record(cl)
				}
				// Elements of a []Finding{...} literal may omit their type.
				if at, ok := cl.Type.(*ast.ArrayType); ok && isFindingIdent(at.Elt) {
					for _, el := range cl.Elts {
						if inner, ok := el.(*ast.CompositeLit); ok && inner.Type == nil {
							record(inner)
						}
					}
				}
				return true
			})
		}
	}
	return out
}

// isFindingIdent reports whether e names a type validate prints findings of:
// Finding, or DriftFinding from the template overlay.
func isFindingIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && (id.Name == "Finding" || id.Name == "DriftFinding")
}

var fmtVerb = regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`)

// messageShape renders a Message expression: string literals verbatim, a
// fmt.Sprintf format with its verbs as %v, anything else as %v.
func messageShape(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			if s, err := strconv.Unquote(v.Value); err == nil {
				return s
			}
		}
	case *ast.BinaryExpr:
		if v.Op == token.ADD {
			return messageShape(v.X) + messageShape(v.Y)
		}
	case *ast.ParenExpr:
		return messageShape(v.X)
	case *ast.CallExpr:
		if sel, ok := v.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && len(v.Args) > 0 {
			// The format may be one literal or a "+" of literals.
			return fmtVerb.ReplaceAllString(messageShape(v.Args[0]), "%v")
		}
	}
	return "%v"
}

// shapeRegexp turns a "func: shape" key into a regexp for the message.
func shapeRegexp(key string) *regexp.Regexp {
	shape := key[strings.Index(key, ": ")+2:]
	parts := strings.Split(shape, "%v")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$")
}

// ruleTestName shortens a key to a readable subtest name.
func ruleTestName(key string) string {
	if len(key) > 70 {
		key = key[:70]
	}
	return key
}
