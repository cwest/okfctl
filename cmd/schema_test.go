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
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/jsonschema"
	"github.com/cwest/okfctl/internal/okf"
)

// parseGenerated parses the schema okfctl generates for command with the
// in-repo validator, which refuses any keyword it does not check.
func parseGenerated(t *testing.T, command string) *jsonschema.Schema {
	t.Helper()
	raw, err := GenerateSchema(command)
	if err != nil {
		t.Fatalf("GenerateSchema(%q): %v", command, err)
	}
	s, err := jsonschema.ParseSchema(raw)
	if err != nil {
		t.Fatalf("schema for %q: %v", command, err)
	}
	return s
}

func decodeAny(t *testing.T, out string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return v
}

// Every command that takes --format or --json has a schema, and the schema
// registry names no command that doesn't exist. A new command that grows
// --format json without a registry entry fails here.
func TestSchema_EveryJSONCommandHasASchema(t *testing.T) {
	registered := map[string]outputSchema{}
	for _, s := range outputSchemas() {
		registered[s.command] = s
	}
	seen := map[string]bool{}
	for _, c := range walkCommands(NewRootCmd()) {
		path := strings.TrimPrefix(c.CommandPath(), "okfctl ")
		if c.Flags().Lookup("format") == nil && c.Flags().Lookup("json") == nil {
			continue
		}
		seen[path] = true
		s, ok := registered[path]
		if !ok {
			t.Errorf("%s takes --format or --json but has no schema: add it to outputSchemas in cmd/schema.go", path)
			continue
		}
		isEnvelope := c.Annotations[envelopeAnnotation] != ""
		if isEnvelope != (s.kind == kindEnvelope) {
			t.Errorf("%s: envelope annotation %v, schema kind %q", path, isEnvelope, s.kind)
		}
	}
	for p := range registered {
		if !seen[p] {
			t.Errorf("schema registered for %q, which is not a command that takes --format or --json", p)
		}
	}
}

func TestSchema_RegistryIsSortedAndComplete(t *testing.T) {
	var got []string
	for _, s := range outputSchemas() {
		got = append(got, s.command)
		if len(s.payloads) == 0 {
			t.Errorf("%s has no payload type", s.command)
		}
	}
	if !sort.StringsAreSorted(got) {
		t.Errorf("outputSchemas must be sorted by command: %v", got)
	}
	want := []string{"analyze", "bundle import", "eval sample", "eval transparency", "graph export", "lint", "node adopt", "node show", "node verify", "search"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("schema commands = %v, want %v", got, want)
	}
}

// Positive control: the real --format json output of every fixture case
// validates against its command's schema, read closed, so the document
// carries no member the schema leaves out.
func TestSchema_RealEnvelopeOutputValidates(t *testing.T) {
	for _, tc := range machineCases() {
		t.Run(tc.golden, func(t *testing.T) {
			out, _, err := runMachine(t, append(tc.args, "--format", "json")...)
			if err != nil {
				t.Fatalf("--format json: %v", err)
			}
			s := parseGenerated(t, tc.command)
			if errs := s.ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
				t.Errorf("%s output fails its schema:\n%s", tc.command, strings.Join(errs, "\n"))
			}
		})
	}
}

// Error envelopes validate too: a missing bundle and an unknown --format for
// every envelope command.
func TestSchema_ErrorEnvelopesValidate(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, s := range outputSchemas() {
		if s.kind != kindEnvelope {
			continue
		}
		base := strings.Fields(s.command)
		if s.command == "search" {
			base = append(base, "tannin")
		}
		for name, args := range map[string][]string{
			"bundle_not_found": append(append([]string{}, base...), missing, "--format", "json"),
			"unknown_format":   append(append([]string{}, base...), goodBundle, "--format", "yaml"),
		} {
			t.Run(s.command+"/"+name, func(t *testing.T) {
				out, _, err := runMachine(t, args...)
				if err == nil {
					t.Fatalf("want a failure, got none:\n%s", out)
				}
				if errs := parseGenerated(t, s.command).ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
					t.Errorf("error envelope fails its schema:\n%s\n%s", strings.Join(errs, "\n"), out)
				}
			})
		}
	}
}

// The data exports carry no envelope; their schema describes the bare JSON.
func TestSchema_ExportOutputValidates(t *testing.T) {
	empty := t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, "index.md"), []byte("---\ntype: index\n---\n# Empty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		command string
		args    []string
	}{
		{"graph export", []string{"graph", "export", goodBundle}},
		{"graph export", []string{"graph", "export", mykb}},
		{"graph export", []string{"graph", "export", empty}},
		{"eval sample", []string{"eval", "sample", "--sample", "3", goodBundle}},
		{"eval sample", []string{"eval", "sample", "--sample", "3", mykb}},
		{"eval sample", []string{"eval", "sample", empty}},
	} {
		out, _, err := runMachine(t, append(tc.args, "--format", "json")...)
		if err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if errs := parseGenerated(t, tc.command).ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
			t.Errorf("%v output fails its schema:\n%s", tc.args, strings.Join(errs, "\n"))
		}
	}
}

// Negative control: the schema rejects documents that look like okfctl
// output but break the contract, so the validation above is not a gate that
// passes everything.
func TestSchema_RejectsLookAlikeDocuments(t *testing.T) {
	lint := parseGenerated(t, "lint")
	meta := `"okfctl":{"schema":"okfctl.dev/v1","command":"lint","version":"dev"}`
	for name, doc := range map[string]string{
		"bare --json array":         `[]`,
		"wrong command":             `{"okfctl":{"schema":"okfctl.dev/v1","command":"analyze","version":"dev"},"status":"ok","data":[]}`,
		"wrong schema version":      `{"okfctl":{"schema":"okfctl.dev/v2","command":"lint","version":"dev"},"status":"ok","data":[]}`,
		"ok without data":           `{` + meta + `,"status":"ok"}`,
		"ok with null data":         `{` + meta + `,"status":"ok","data":null}`,
		"error without error":       `{` + meta + `,"status":"error"}`,
		"unknown status":            `{` + meta + `,"status":"warn","data":[]}`,
		"finding missing a member":  `{` + meta + `,"status":"ok","data":[{"check":"orphan","rule_id":"okf/graph/orphan","path":"a.md"}]}`,
		"finding without rule_id":   `{` + meta + `,"status":"ok","data":[{"check":"orphan","path":"a.md","message":"m"}]}`,
		"finding with wrong type":   `{` + meta + `,"status":"ok","data":[{"check":"orphan","rule_id":"okf/graph/orphan","path":1,"message":"m"}]}`,
		"analyze report as data":    `{` + meta + `,"status":"ok","data":{"summary":{}}}`,
		"error code not a string":   `{` + meta + `,"status":"error","error":{"code":7,"message":"m"}}`,
		"error missing its message": `{` + meta + `,"status":"error","error":{"code":"internal"}}`,
	} {
		if errs := lint.Validate(decodeAny(t, doc)); len(errs) == 0 {
			t.Errorf("%s: the lint schema accepted %s", name, doc)
		}
	}
	// Closed reading catches a member the schema does not describe; the
	// published (open) reading lets a reader ignore it, as ADR 0007 promises.
	extra := decodeAny(t, `{`+meta+`,"status":"ok","data":[{"check":"orphan","rule_id":"okf/graph/orphan","path":"a.md","message":"m","severity":"note"}]}`)
	if errs := lint.Validate(extra); len(errs) != 0 {
		t.Errorf("open reading must accept a new data member: %v", errs)
	}
	if errs := lint.ValidateClosed(extra); len(errs) == 0 {
		t.Error("closed reading must reject a data member the schema does not describe")
	}
}

// The schema states what the Go types say. Drifting a payload type changes
// the generated schema; this pins a few members so a reader of the test sees
// the link.
func TestSchema_GeneratedFromTheGoTypes(t *testing.T) {
	raw, err := GenerateSchema("lint")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["$schema"] != jsonschema.Draft202012 {
		t.Errorf("$schema = %v, want draft 2020-12", doc["$schema"])
	}
	if doc["$id"] != "https://okfctl.dev/schemas/v1/lint.schema.json" {
		t.Errorf("$id = %v", doc["$id"])
	}
	defs, _ := doc["$defs"].(map[string]any)
	finding, _ := defs["LintFinding"].(map[string]any)
	props, _ := finding["properties"].(map[string]any)
	want := map[string]bool{}
	for _, f := range reflect.VisibleFields(reflect.TypeFor[lintFindingData]()) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		want[name] = true
	}
	if len(props) != len(want) {
		t.Errorf("LintFinding schema has %d members, the Go type %d", len(props), len(want))
	}
	for name := range want {
		if _, ok := props[name]; !ok {
			t.Errorf("LintFinding schema is missing %q", name)
		}
	}
	errDef, _ := defs["Error"].(map[string]any)
	errProps, _ := errDef["properties"].(map[string]any)
	code, _ := errProps["code"].(map[string]any)
	desc, _ := code["description"].(string)
	for _, e := range envelope.Codes() {
		if !strings.Contains(desc, string(e.Code)) {
			t.Errorf("error.code description does not list %s", e.Code)
		}
	}
}

func TestSchema_AllDocumentHoldsEveryCommand(t *testing.T) {
	raw, err := GenerateAllSchemas()
	if err != nil {
		t.Fatal(err)
	}
	s, err := jsonschema.ParseSchema(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	defs, _ := doc["$defs"].(map[string]any)
	for _, o := range outputSchemas() {
		if _, ok := defs[SchemaSlug(o.command)]; !ok {
			t.Errorf("--all document has no $defs entry %q", SchemaSlug(o.command))
		}
	}
	_ = s
}

func TestSchema_DeterministicAndNewlineTerminated(t *testing.T) {
	for _, c := range append(SchemaCommands(), "") {
		gen := func() []byte {
			if c == "" {
				b, err := GenerateAllSchemas()
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			b, err := GenerateSchema(c)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		a, b := gen(), gen()
		if string(a) != string(b) {
			t.Errorf("schema for %q is not deterministic", c)
		}
		if !strings.HasSuffix(string(a), "}\n") {
			t.Errorf("schema for %q must end with exactly one newline", c)
		}
	}
}

func TestSchemaCmd_ListNamesEveryCommand(t *testing.T) {
	out, stderr, err := runMachine(t, "schema", "list")
	if err != nil {
		t.Fatalf("schema list: %v (%s)", err, stderr)
	}
	for _, s := range outputSchemas() {
		if !strings.Contains(out, s.command+"  ") {
			t.Errorf("schema list does not name %q:\n%s", s.command, out)
		}
	}
	for _, want := range []string{"array of LintFinding", "object: AnalyzeReport", "with --neighbors"} {
		if !strings.Contains(out, want) {
			t.Errorf("schema list missing %q:\n%s", want, out)
		}
	}
}

func TestSchemaCmd_ShowPrintsTheGeneratedSchema(t *testing.T) {
	want, err := GenerateSchema("eval transparency")
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"schema", "show", "eval", "transparency"},
		{"schema", "show", "eval transparency"},
		{"schema", "show", "eval-transparency"},
	} {
		out, _, err := runMachine(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if out != string(want) {
			t.Errorf("%v printed something other than the generated schema", args)
		}
	}
	all, err := GenerateAllSchemas()
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := runMachine(t, "schema", "show", "--all")
	if err != nil {
		t.Fatal(err)
	}
	if out != string(all) {
		t.Error("schema show --all printed something other than the generated document")
	}
}

func TestSchemaCmd_ShowRefusesBadArguments(t *testing.T) {
	for name, args := range map[string][]string{
		"no command":       {"schema", "show"},
		"unknown command":  {"schema", "show", "validate"},
		"--all and a name": {"schema", "show", "--all", "lint"},
	} {
		if _, _, err := runMachine(t, args...); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	_, _, err := runMachine(t, "schema", "show", "validate")
	if err == nil || !strings.Contains(err.Error(), "analyze") {
		t.Errorf("unknown command error should list the commands with a schema, got %v", err)
	}
}

// The payload a command hands to emit must be a type its schema describes.
// emit refuses anything else, so a command cannot start printing a shape the
// schema does not cover.
func TestSchema_EmitRefusesAnUndescribedPayload(t *testing.T) {
	c := NewRootCmd()
	lint, _, err := c.Find([]string{"lint"})
	if err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	lint.SetOut(&buf)
	for name, tc := range map[string]struct {
		m    outputMode
		data any
		ok   bool
	}{
		"envelope, lint's published payload":  {modeEnvelope, []lintFindingData{}, true},
		"--json, lint's legacy payload":       {modeLegacyJSON, []okf.LintFinding{}, true},
		"envelope, another command's payload": {modeEnvelope, []evalFindingData{}, false},
		"envelope, the legacy payload":        {modeEnvelope, []okf.LintFinding{}, false},
		"--json, the published payload":       {modeLegacyJSON, []lintFindingData{}, false},
		"--json, another command's payload":   {modeLegacyJSON, []okf.EvalFinding{}, false},
	} {
		buf.Reset()
		err := emit(lint, tc.m, "findings", tc.data)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok=%v", name, err, tc.ok)
		}
		if !tc.ok && buf.Len() != 0 {
			t.Errorf("%s: a refused payload still printed:\n%s", name, buf.String())
		}
	}
}

// TestSchema_RealCorpusOutputValidates runs lint, analyze, and eval
// transparency with --format json against a real bundle and validates each
// document, read closed, against its schema. Fixtures hold the shapes their
// author had in mind; a real corpus holds the rest. Set
// OKFCTL_SCHEMA_CORPUS=<bundle dir> to run it.
func TestSchema_RealCorpusOutputValidates(t *testing.T) {
	dir := os.Getenv("OKFCTL_SCHEMA_CORPUS")
	if dir == "" {
		t.Skip("set OKFCTL_SCHEMA_CORPUS to a bundle directory to validate real output")
	}
	for _, tc := range []struct {
		command string
		args    []string
	}{
		{"lint", []string{"lint", dir}},
		{"analyze", []string{"analyze", dir}},
		{"eval transparency", []string{"eval", "transparency", dir}},
		{"graph export", []string{"graph", "export", dir}},
	} {
		t.Run(tc.command, func(t *testing.T) {
			out, _, err := runMachine(t, append(tc.args, "--format", "json")...)
			if err != nil {
				t.Fatalf("%v: %v", tc.args, err)
			}
			if errs := parseGenerated(t, tc.command).ValidateClosed(decodeAny(t, out)); len(errs) != 0 {
				t.Errorf("%s output fails its schema (%d violations):\n%s", tc.command, len(errs), strings.Join(errs, "\n"))
			}
			t.Logf("%s: %d bytes validated", tc.command, len(out))
		})
	}
}

// The fixture CI feeds the full JSON Schema validator as its negative control
// must fail here too, so the two validators cannot drift apart.
func TestSchema_CINegativeControlFixtureIsRejected(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "invalid-lint-envelope.json"))
	if err != nil {
		t.Fatal(err)
	}
	errs := parseGenerated(t, "lint").Validate(decodeAny(t, string(raw)))
	if len(errs) == 0 {
		t.Fatal("testdata/invalid-lint-envelope.json passed the lint schema")
	}
	// The fixture breaks four rules at once. Each one alone must still be
	// rejected, so the fixture is not passing on a single lucky violation.
	valid := `{"okfctl":{"schema":"okfctl.dev/v1","command":"lint","version":"dev"},"status":"ok",` +
		`"data":[{"check":"orphan","rule_id":"okf/graph/orphan","path":"a.md","message":"m"}]}`
	if errs := parseGenerated(t, "lint").Validate(decodeAny(t, valid)); len(errs) != 0 {
		t.Fatalf("the repaired fixture must pass: %v", errs)
	}
	for name, broken := range map[string]string{
		"schema v2":       strings.Replace(valid, "okfctl.dev/v1", "okfctl.dev/v2", 1),
		"command analyze": strings.Replace(valid, `"command":"lint"`, `"command":"analyze"`, 1),
		"path not string": strings.Replace(valid, `"path":"a.md"`, `"path":7`, 1),
		"no message":      strings.Replace(valid, `,"message":"m"`, ``, 1),
	} {
		if errs := parseGenerated(t, "lint").Validate(decodeAny(t, broken)); len(errs) == 0 {
			t.Errorf("%s alone was accepted: %s", name, broken)
		}
	}
}
