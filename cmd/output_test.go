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

package cmd

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// runMachine runs args through the same seam Execute uses (runRoot), with
// stdout and stderr captured apart, as main sees them.
func runMachine(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := NewRootCmd()
	var o, e bytes.Buffer
	root.SetOut(&o)
	root.SetErr(&e)
	err = runRoot(root, args)
	return o.String(), e.String(), err
}

// machineCase is one command invocation whose --json output was captured from
// main @ fad4a17 into testdata/machine-output/<golden>.golden. The goldens are
// the compatibility contract: --json stays the bare payload, byte for byte.
type machineCase struct {
	golden  string
	command string   // envelope okfctl.command
	args    []string // everything except the output flag
}

var (
	goodBundle = filepath.Join("..", "testdata", "good-bundle")
	badBundle  = filepath.Join("..", "testdata", "bad-frontmatter")
	mykb       = filepath.Join("..", "testdata", "transcripts", "curation-health", "mykb")
)

func machineCases() []machineCase {
	return []machineCase{
		{"analyze", "analyze", []string{"analyze", goodBundle}},
		{"lint", "lint", []string{"lint", badBundle}},
		{"lint-clean", "lint", []string{"lint", goodBundle}},
		{"lint-mykb", "lint", []string{"lint", mykb}},
		{"search", "search", []string{"search", "tannin", goodBundle}},
		{"search-empty", "search", []string{"search", "zzzz", goodBundle}},
		{"search-mykb", "search", []string{"search", "acidity", mykb}},
		{"search-neighbors", "search", []string{"search", "--neighbors", "wine/tannin.md", goodBundle}},
		{"eval-transparency", "eval transparency", []string{"eval", "transparency", goodBundle}},
		{"eval-transparency-mykb", "eval transparency", []string{"eval", "transparency", mykb}},
	}
}

func readGolden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "testdata", "machine-output", name+".golden"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Negative control: the legacy --json flag still prints today's bare payload,
// byte for byte, so the shipped skills and existing scripts keep parsing it.
func TestOutput_LegacyJSONByteIdenticalToMain(t *testing.T) {
	for _, tc := range machineCases() {
		t.Run(tc.golden, func(t *testing.T) {
			out, _, err := runMachine(t, append(tc.args, "--json")...)
			if err != nil {
				t.Fatalf("--json: %v", err)
			}
			if want := readGolden(t, tc.golden); out != want {
				t.Errorf("--json output moved from main:\n got %s\nwant %s", out, want)
			}
		})
	}
}

type decodedEnvelope struct {
	Okfctl envelope.Meta   `json:"okfctl"`
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
	Error  *envelope.Error `json:"error"`
}

func decodeEnvelope(t *testing.T, out string) decodedEnvelope {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	var env decodedEnvelope
	if err := dec.Decode(&env); err != nil {
		t.Fatalf("stdout is not one envelope: %v\n%s", err, out)
	}
	if dec.More() {
		t.Fatalf("stdout carries more than one JSON value:\n%s", out)
	}
	return env
}

// Positive control: --format json wraps the payload, and the envelope's data
// is byte-identical (re-indented to top level) to what --json prints.
func TestOutput_FormatJSONDataEqualsLegacyJSON(t *testing.T) {
	for _, tc := range machineCases() {
		t.Run(tc.golden, func(t *testing.T) {
			legacy, _, err := runMachine(t, append(tc.args, "--json")...)
			if err != nil {
				t.Fatal(err)
			}
			out, _, err := runMachine(t, append(tc.args, "--format", "json")...)
			if err != nil {
				t.Fatalf("--format json: %v", err)
			}
			env := decodeEnvelope(t, out)
			if env.Okfctl.Schema != envelope.Schema || env.Okfctl.Command != tc.command || env.Okfctl.Version != buildVersion() {
				t.Errorf("okfctl block = %+v; want schema %s, command %q, version %q", env.Okfctl, envelope.Schema, tc.command, buildVersion())
			}
			if env.Status != envelope.StatusOK || env.Error != nil {
				t.Errorf("status = %q, error = %+v", env.Status, env.Error)
			}
			got := string(reindent(t, env.Data)) + "\n"
			if tc.command == "lint" || tc.command == "eval transparency" {
				got = stripRuleIDs(t, tc.command, env.Data)
			}
			if tc.command == "search" && !slices.Contains(tc.args, "--neighbors") {
				got = stripBundles(t, env.Data)
			}
			if got != legacy {
				t.Errorf("data differs from --json:\n got %s\nwant %s", got, legacy)
			}
		})
	}
}

// stripRuleIDs checks that every finding in an envelope's data carries the
// rule_id its check is registered under, then drops rule_id and marshals the
// rest the way --json does. What remains must equal --json byte for byte: the
// envelope adds rule_id and changes nothing else.
func stripRuleIDs(t *testing.T, command string, raw []byte) string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	check := func(c, id string) {
		r, ok := okf.RuleForCheck(c)
		if !ok || id != r.ID {
			t.Errorf("finding %q has rule_id %q, want %q", c, id, r.ID)
		}
	}
	var v any
	if command == "lint" {
		var fs []lintFindingData
		if err := dec.Decode(&fs); err != nil {
			t.Fatal(err)
		}
		legacy := []okf.LintFinding{}
		for _, f := range fs {
			check(f.Check, f.RuleID)
			legacy = append(legacy, okf.LintFinding{Check: f.Check, Path: f.Path, Message: f.Message, From: f.From, To: f.To})
		}
		v = legacy
	} else {
		var fs []evalFindingData
		if err := dec.Decode(&fs); err != nil {
			t.Fatal(err)
		}
		legacy := []okf.EvalFinding{}
		for _, f := range fs {
			check(f.Check, f.RuleID)
			legacy = append(legacy, okf.EvalFinding{Check: f.Check, Path: f.Path, Message: f.Message})
		}
		v = legacy
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out) + "\n"
}

// stripBundles checks that every lexical search result in an envelope's data
// names its bundle, then drops bundle and marshals the rest the way --json
// does. What remains must equal --json byte for byte: the envelope adds
// bundle and changes nothing else.
func stripBundles(t *testing.T, raw []byte) string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var rs []searchResultData
	if err := dec.Decode(&rs); err != nil {
		t.Fatal(err)
	}
	legacy := []okf.SearchResult{}
	for _, r := range rs {
		if r.Bundle == "" {
			t.Errorf("%s: result has no bundle", r.Path)
		}
		legacy = append(legacy, okf.SearchResult{Path: r.Path, Title: r.Title, Type: r.Type,
			Neighborhood: r.Neighborhood, MatchedOn: r.MatchedOn})
	}
	out, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out) + "\n"
}

// Negative control: --format text (explicit or default) is the human report,
// unchanged, and never JSON.
func TestOutput_FormatTextIsTheHumanReport(t *testing.T) {
	def, _, err := runMachine(t, "lint", badBundle)
	if err != nil {
		t.Fatal(err)
	}
	explicit, _, err := runMachine(t, "lint", "--format", "text", badBundle)
	if err != nil {
		t.Fatal(err)
	}
	if def != explicit {
		t.Errorf("--format text differs from the default:\n%s\nvs\n%s", explicit, def)
	}
	if !strings.HasSuffix(def, "1 lint finding(s)\n") || strings.HasPrefix(def, "{") || strings.HasPrefix(def, "[") {
		t.Errorf("default lint output is not the human report:\n%s", def)
	}
}

func assertErrorEnvelope(t *testing.T, stdout, stderr string, err error, command string, code envelope.Code) decodedEnvelope {
	t.Helper()
	if err == nil {
		t.Fatal("want a non-zero exit (an error), got nil")
	}
	if !ErrorReported(err) {
		t.Errorf("error not marked reported; main would print it twice")
	}
	if stderr != "" {
		t.Errorf("stderr must stay empty under --format json, got %q", stderr)
	}
	env := decodeEnvelope(t, stdout)
	if env.Status != envelope.StatusError || env.Data != nil || env.Error == nil {
		t.Fatalf("want an error envelope, got %s", stdout)
	}
	if env.Okfctl.Schema != envelope.Schema || env.Okfctl.Command != command {
		t.Errorf("okfctl block = %+v", env.Okfctl)
	}
	if env.Error.Code != code {
		t.Errorf("code = %q, want %q", env.Error.Code, code)
	}
	if !envelope.Registered(env.Error.Code) {
		t.Errorf("emitted code %q is not registered", env.Error.Code)
	}
	if env.Error.Message != err.Error() {
		t.Errorf("message = %q, want the human error text %q", env.Error.Message, err.Error())
	}
	return env
}

func TestOutput_ErrorEnvelope_BundleNotFound(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, args := range [][]string{
		{"lint", missing},
		{"analyze", missing},
		{"search", "x", missing},
		{"eval", "transparency", missing},
	} {
		t.Run(args[0], func(t *testing.T) {
			stdout, stderr, err := runMachine(t, append(args, "--format", "json")...)
			cmdPath := args[0]
			if args[0] == "eval" {
				cmdPath = "eval transparency"
			}
			env := assertErrorEnvelope(t, stdout, stderr, err, cmdPath, envelope.CodeBundleNotFound)
			if env.Error.Path != missing {
				t.Errorf("path = %q, want %q", env.Error.Path, missing)
			}
			if !strings.HasPrefix(env.Error.Message, "load bundle: ") {
				t.Errorf("message = %q", env.Error.Message)
			}
		})
	}
}

func TestOutput_ErrorEnvelope_UnknownFormat(t *testing.T) {
	for _, args := range [][]string{
		{"lint", "--format", "yaml", goodBundle},
		{"lint", "--format=yaml", goodBundle},
		{"analyze", "--format", "xml", goodBundle},
		{"search", "--format", "csv", "tannin", goodBundle},
		{"eval", "transparency", "--format", "md", goodBundle},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, err := runMachine(t, args...)
			cmdPath := args[0]
			if args[0] == "eval" {
				cmdPath = "eval transparency"
			}
			assertErrorEnvelope(t, stdout, stderr, err, cmdPath, envelope.CodeUnknownFormat)
		})
	}
}

// Each other classified failure reaches the envelope under its own code.
func TestOutput_ErrorEnvelope_ClassifiedCodes(t *testing.T) {
	notGit := t.TempDir()
	if err := os.WriteFile(filepath.Join(notGit, "a.md"), []byte("---\ntype: Concept\ntitle: A\n---\n\nA.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(notGit))
	cases := []struct {
		args []string
		code envelope.Code
	}{
		{[]string{"lint", "--bogus", goodBundle}, envelope.CodeUsage},
		{[]string{"lint", goodBundle, "extra"}, envelope.CodeUsage},
		{[]string{"lint", "--json", goodBundle}, envelope.CodeUsage}, // --json with --format
		{[]string{"lint", "--min-backlinks", "-1", goodBundle}, envelope.CodeUsage},
		{[]string{"lint", "--check", "nope", goodBundle}, envelope.CodeUnknownCheck},
		{[]string{"lint", "--semantic", goodBundle}, envelope.CodeSemanticIndexMissing},
		{[]string{"lint", "--since", "-x", goodBundle}, envelope.CodeInvalidGitRef},
		{[]string{"lint", "--since", "HEAD", notGit}, envelope.CodeNotAGitRepo},
		{[]string{"search", "--neighbors", "wine/tannin.md", goodBundle, "b"}, envelope.CodeUsage},
		{[]string{"search", "x", goodBundle, "b", "--json"}, envelope.CodeUsage}, // --json with --format
		{[]string{"search", "--field", "nope", "x", goodBundle}, envelope.CodeUnknownField},
		{[]string{"search", "--neighbors", "nope.md", goodBundle}, envelope.CodeNodeNotFound},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, err := runMachine(t, append(tc.args, "--format", "json")...)
			assertErrorEnvelope(t, stdout, stderr, err, tc.args[0], tc.code)
		})
	}
}

// Negative control: in human mode and under the legacy --json a failure is
// still prose for main to print ("okfctl: <err>"), with nothing on stdout.
func TestOutput_HumanAndLegacyErrorsStayProse(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, args := range [][]string{
		{"lint", missing},
		{"lint", "--json", missing},
		{"lint", "--format", "text", missing},
		{"search", "--json", "--neighbors", "nope.md", goodBundle},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, _, err := runMachine(t, args...)
			if err == nil {
				t.Fatal("want an error")
			}
			if ErrorReported(err) {
				t.Error("human/legacy error marked reported; main would not print it")
			}
			if stdout != "" {
				t.Errorf("stdout must stay empty on a human/legacy failure, got %q", stdout)
			}
		})
	}
}

// A --strict exit under --format json keeps the result envelope (status ok,
// the findings) as the only thing on stdout; the exit code alone says the
// gate failed, exactly as --json --strict does today.
func TestOutput_StrictGateKeepsResultEnvelope(t *testing.T) {
	for _, args := range [][]string{
		{"lint", "--strict", badBundle},
		{"eval", "transparency", "--strict", goodBundle},
	} {
		t.Run(args[0], func(t *testing.T) {
			stdout, _, err := runMachine(t, append(args, "--format", "json")...)
			if err == nil {
				t.Fatal("--strict with findings must exit non-zero")
			}
			if ErrorReported(err) {
				t.Error("a strict gate is not an error envelope; main must still print the count")
			}
			env := decodeEnvelope(t, stdout)
			if env.Status != envelope.StatusOK || env.Error != nil || len(env.Data) < 3 {
				t.Errorf("want the ok result envelope, got %s", stdout)
			}
		})
	}
}

// --format text|json is on exactly the result commands, and the hidden
// legacy --json on exactly the ones that printed --json before the envelope
// (a command added after it has no bare-payload readers, so it gets only
// --format). The data exports (graph export, eval sample) keep their own
// --format, a file format, and never emit an envelope.
func TestOutput_EnvelopeCommandsAndDataExports(t *testing.T) {
	// value: whether the command keeps the legacy --json
	want := map[string]bool{
		"okfctl analyze":           true,
		"okfctl lint":              true,
		"okfctl search":            true,
		"okfctl eval transparency": true,
		"okfctl node show":         false,
		"okfctl node adopt":        false,
		"okfctl node verify":       true,
		"okfctl bundle import":     false,
	}
	got := map[string]bool{}
	for _, c := range walkCommands(NewRootCmd()) {
		if c.Annotations[envelopeAnnotation] == "" {
			continue
		}
		got[c.CommandPath()] = true
		f := c.Flags().Lookup("json")
		if legacy := want[c.CommandPath()]; legacy && (f == nil || !f.Hidden) {
			t.Errorf("%s: --json must exist and be hidden", c.CommandPath())
		} else if !legacy && f != nil {
			t.Errorf("%s: a command added after the envelope must not take --json", c.CommandPath())
		}
		if ff := c.Flags().Lookup("format"); ff == nil || ff.DefValue != formatText {
			t.Errorf("%s: --format must default to text", c.CommandPath())
		}
	}
	for p := range want {
		if !got[p] {
			t.Errorf("%s is not an envelope command", p)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s is an envelope command but not in the expected set", p)
		}
	}

	for _, args := range [][]string{
		{"graph", "export", goodBundle},
		{"eval", "sample", "--sample", "1", goodBundle},
	} {
		out, _, err := runMachine(t, append(args, "--format", "json")...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if strings.Contains(out, `"schema": "okfctl.dev/v1"`) {
			t.Errorf("%v: a data export must stay unwrapped:\n%s", args, out)
		}
	}
}

// --json is hidden from help but still documented in the flag's own usage
// text, so it does not appear in --help output.
func TestOutput_LegacyJSONHiddenFromHelp(t *testing.T) {
	out, err := runOKF(t, "lint", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "--json") {
		t.Errorf("--json must be hidden from help:\n%s", out)
	}
	if !strings.Contains(out, "--format string") {
		t.Errorf("--format must be in help:\n%s", out)
	}
}

// TestOutput_NoAdHocErrorCodes closes the door the registry test leaves open:
// outside internal/envelope, nothing converts a string into an envelope.Code,
// and every WithCode call names one of the registered Code constants. With
// TestRegistry_EveryCodeConstantIsRegistered that makes every code an
// envelope can carry a registered one.
func TestOutput_NoAdHocErrorCodes(t *testing.T) {
	consts := map[string]bool{}
	fset := token.NewFileSet()
	envFiles, _ := filepath.Glob(filepath.Join("..", "internal", "envelope", "*.go"))
	for _, f := range envFiles {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				if id, ok := vs.Type.(*ast.Ident); ok && id.Name == "Code" {
					for _, n := range vs.Names {
						consts[n.Name] = true
					}
				}
			}
		}
	}
	if len(consts) < 5 {
		t.Fatalf("found %d Code constants; the scan is broken", len(consts))
	}
	calls := 0
	for _, dir := range []string{".", filepath.Join("..", "internal")} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || d.Name() == "node_modules" || d.Name() == "envelope") {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, p, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "envelope" {
					return true
				}
				switch sel.Sel.Name {
				case "Code":
					t.Errorf("%s: converts a value to envelope.Code; use a registered constant", fset.Position(call.Pos()))
				case "WithCode":
					calls++
					arg, ok := call.Args[0].(*ast.SelectorExpr)
					if !ok || !consts[arg.Sel.Name] {
						t.Errorf("%s: WithCode's code is not a registered envelope constant", fset.Position(call.Pos()))
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls < 10 {
		t.Fatalf("found only %d WithCode calls; the scan is not reaching the source", calls)
	}
}

// The usage-error helpers must not change a cobra validator's verdict.
func TestOutput_UsageArgsKeepsVerdict(t *testing.T) {
	v := usageArgs(cobra.MaximumNArgs(1))
	if err := v(&cobra.Command{}, []string{"a"}); err != nil {
		t.Errorf("one arg: %v", err)
	}
	err := v(&cobra.Command{}, []string{"a", "b"})
	if c, _ := envelope.CodeOf(err); err == nil || c != envelope.CodeUsage {
		t.Errorf("two args: err=%v code=%q", err, c)
	}
}

// The envelope must keep Go's HTML-safe escaping (\u0026 for &, \u003c for <)
// exactly as --json prints it; a real corpus has titles with "&" in them.
func TestOutput_FormatJSONKeepsEscapingOfLegacyJSON(t *testing.T) {
	dir := mkAnalyzeBundle(t, map[string]string{
		"a.md": "---\ntype: Concept\ntitle: Salt & <pepper>\n---\n\n# Salt & pepper\n\nSeasoning.\n",
	})
	legacy, _, err := runMachine(t, "search", "--json", "salt", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(legacy, `Salt \u0026 \u003cpepper\u003e`) {
		t.Fatalf("fixture does not exercise escaping:\n%s", legacy)
	}
	out, _, err := runMachine(t, "search", "--format", "json", "salt", dir)
	if err != nil {
		t.Fatal(err)
	}
	// stripBundles re-marshals, so check the envelope's own bytes too.
	if !strings.Contains(out, `Salt \u0026 \u003cpepper\u003e`) {
		t.Errorf("the envelope lost --json's escaping:\n%s", out)
	}
	env := decodeEnvelope(t, out)
	if got := stripBundles(t, env.Data); got != legacy {
		t.Errorf("data differs from --json:\n got %s\nwant %s", got, legacy)
	}
}

// reindent compacts raw JSON and indents it the way --json prints, so a test
// can compare an envelope's data with the bare payload byte for byte.
func reindent(t *testing.T, raw []byte) []byte {
	t.Helper()
	var c, out bytes.Buffer
	if err := json.Compact(&c, raw); err != nil {
		t.Fatalf("compact: %v", err)
	}
	if err := json.Indent(&out, c.Bytes(), "", "  "); err != nil {
		t.Fatalf("indent: %v", err)
	}
	return out.Bytes()
}
