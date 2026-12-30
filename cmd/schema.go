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
	"fmt"
	"reflect"
	"strings"
	"text/tabwriter"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/jsonschema"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// schemaBaseURL is where okfctl.dev publishes the schemas; each document's
// $id is this plus <slug>.schema.json. The path carries the envelope schema
// version, so a v2 envelope gets new URLs and v1 readers keep theirs.
const schemaBaseURL = "https://okfctl.dev/schemas/v1/"

// Output kinds. An envelope command wraps its result in the okfctl.dev/v1
// envelope under --format json (ADR 0007); an export writes a bare JSON file
// format and never carries the envelope.
const (
	kindEnvelope = "envelope"
	kindExport   = "export"
)

// payload is one Go type a command prints as JSON.
type payload struct {
	typ reflect.Type
	// when names the flag that selects this payload, for a command that
	// prints more than one shape ("" for the default).
	when string
}

// outputSchema ties a command to the Go types it prints as JSON. The schema
// okfctl publishes for the command is generated from payloads, and emit
// refuses a payload whose type is not listed here, so the printed JSON and
// the published schema come from the same place.
//
// legacy lists the types the hidden --json flag prints instead, where they
// differ from payloads (lint and eval transparency print findings without
// rule_id there, ADR 0008). They are accepted by emit on the --json path only
// and are never published: --json is frozen byte for byte by golden files.
type outputSchema struct {
	command  string
	kind     string
	summary  string
	payloads []payload
	legacy   []reflect.Type
	// warnings is true for a command whose ok envelope may carry the
	// warnings member: inputs it skipped while still producing a result.
	warnings bool
	// total is true for a command whose ok envelope may carry the total
	// member: how many results there were before --limit cut data.
	total bool
}

// outputSchemas lists every command that prints JSON, sorted by command.
// TestSchema_EveryJSONCommandHasASchema fails when a command takes --format
// or --json and has no entry here.
func outputSchemas() []outputSchema {
	return []outputSchema{
		{
			command:  "analyze",
			kind:     kindEnvelope,
			summary:  "The curation report: coverage, epistemic grades, lifecycle, freshness, connectivity, clusters, and structure.",
			payloads: []payload{{typ: reflect.TypeFor[okf.AnalyzeReport]()}},
		},
		{
			command:  "bundle import",
			kind:     kindEnvelope,
			summary:  "The import report: counts per type rule, the files to import or imported, files with no type, skipped files and why, renamed reserved names, and, after --write, the validate result.",
			payloads: []payload{{typ: reflect.TypeFor[okf.ImportReport]()}},
		},
		{
			command:  "eval sample",
			kind:     kindExport,
			summary:  "The eval-set worksheet: one scaffold per sampled node, with blanks for a judge to fill.",
			payloads: []payload{{typ: reflect.TypeFor[[]okf.NodeEvalScaffold]()}},
		},
		{
			command:  "eval transparency",
			kind:     kindEnvelope,
			summary:  "Transparency findings, sorted by path, then check.",
			payloads: []payload{{typ: reflect.TypeFor[[]evalFindingData]()}},
			legacy:   []reflect.Type{reflect.TypeFor[[]okf.EvalFinding]()},
		},
		{
			command:  "graph export",
			kind:     kindExport,
			summary:  "The link graph between concept nodes: nodes with an orphan flag, and edges.",
			payloads: []payload{{typ: reflect.TypeFor[okf.Graph]()}},
		},
		{
			command:  "lint",
			kind:     kindEnvelope,
			summary:  "Lint findings, sorted by path, then check.",
			payloads: []payload{{typ: reflect.TypeFor[[]lintFindingData]()}},
			legacy:   []reflect.Type{reflect.TypeFor[[]okf.LintFinding]()},
		},
		{
			command:  "node adopt",
			kind:     kindEnvelope,
			summary:  "The files node adopt rewrote, or would rewrite, into concepts: each file's shape, its action, and on --dry-run its unified diff.",
			payloads: []payload{{typ: reflect.TypeFor[okf.AdoptResult]()}},
		},
		{
			command:  "node show",
			kind:     kindEnvelope,
			summary:  "One concept node: its bundle-relative path, its type, every frontmatter key, and its Markdown body.",
			payloads: []payload{{typ: reflect.TypeFor[nodeShowData]()}},
		},
		{
			command:  "node verify",
			kind:     kindEnvelope,
			summary:  "The verified event node verify appended, or would append, and the action taken on each node named.",
			payloads: []payload{{typ: reflect.TypeFor[okf.VerifyResult]()}},
		},
		{
			command: "search",
			kind:    kindEnvelope,
			summary: "Lexical matches, each naming its bundle, sorted by bundle, then path; or with --neighbors, the nodes near a start node sorted by depth, then path. With --limit, data holds at most that many results and total says how many there were before the cut. Warnings name the bundle directories a multi-bundle search skipped.",
			payloads: []payload{
				{typ: reflect.TypeFor[[]searchResultData]()},
				{typ: reflect.TypeFor[[]okf.NeighborResult](), when: "--neighbors"},
			},
			// --json prints the lexical results without bundle, as v0.16.0 did.
			legacy:   []reflect.Type{reflect.TypeFor[[]okf.SearchResult](), reflect.TypeFor[[]okf.NeighborResult]()},
			warnings: true,
			total:    true,
		},
	}
}

// SchemaCommands returns the commands okfctl publishes a schema for.
func SchemaCommands() []string {
	var out []string
	for _, s := range outputSchemas() {
		out = append(out, s.command)
	}
	return out
}

// SchemaSlug is a command's name in a file name or a $defs key:
// "eval transparency" becomes "eval-transparency".
func SchemaSlug(command string) string {
	return strings.ReplaceAll(command, " ", "-")
}

func findOutputSchema(command string) (outputSchema, bool) {
	for _, s := range outputSchemas() {
		if s.command == command || SchemaSlug(s.command) == command {
			return s, true
		}
	}
	return outputSchema{}, false
}

// checkPayload refuses to print a value whose type the command's schema does
// not describe: a published payload type under --format json, or a legacy
// type under --json.
func checkPayload(c *cobra.Command, m outputMode, data any) error {
	command := envelopeMeta(c).Command
	s, ok := findOutputSchema(command)
	if !ok {
		return fmt.Errorf("no JSON schema is registered for %s", command)
	}
	t := reflect.TypeOf(data)
	allowed := make([]reflect.Type, 0, len(s.payloads)+len(s.legacy))
	for _, p := range s.payloads {
		allowed = append(allowed, p.typ)
	}
	if m == modeLegacyJSON && len(s.legacy) > 0 {
		allowed = s.legacy
	}
	for _, a := range allowed {
		if a == t {
			return nil
		}
	}
	return fmt.Errorf("%s printed a %v, which its JSON schema does not describe", command, t)
}

// schemaSet builds the schemas for every registered command from one
// reflector, so a Go type shared by two commands has one definition.
type schemaSet struct {
	r       *jsonschema.Reflector
	meta    *jsonschema.Node
	errDef  *jsonschema.Node
	warnDef *jsonschema.Node
	envProp *jsonschema.Properties
	envReq  []string
}

// publishedNames gives the envelope's finding types their reader-facing
// names in $defs; the Go types are unexported wrappers in this package.
var publishedNames = map[reflect.Type]string{
	reflect.TypeFor[lintFindingData]():  "LintFinding",
	reflect.TypeFor[evalFindingData]():  "EvalFinding",
	reflect.TypeFor[searchResultData](): "SearchResult",
	reflect.TypeFor[nodeShowData]():     "Node",
}

func newSchemaSet() (*schemaSet, error) {
	r := jsonschema.NewReflector()
	for t, name := range publishedNames {
		r.Rename(t, name)
	}
	if _, err := r.Schema(reflect.TypeFor[envelope.Envelope]()); err != nil {
		return nil, err
	}
	env, _ := r.Def("Envelope")
	meta, _ := r.Def("Meta")
	errDef, ok := r.Def("Error")
	if !ok || meta == nil || env == nil {
		return nil, fmt.Errorf("reflecting the envelope produced no Envelope, Meta, or Error definition")
	}
	// The envelope's members, from the Go type. A member added to or removed
	// from envelope.Envelope must be placed in the branches below on purpose.
	want := []string{"okfctl", "status", "data", "total", "error", "warnings"}
	if got := env.Properties.Keys(); strings.Join(got, ",") != strings.Join(want, ",") {
		return nil, fmt.Errorf("envelope.Envelope members are %v; cmd/schema.go places exactly %v", got, want)
	}
	errDef = errDef.Clone()
	code, _ := errDef.Properties.Get("code")
	code.Pattern = "^[a-z][a-z0-9_]*$"
	code.Description = registeredCodesDescription()
	warnDef, ok := r.Def("Warning")
	if !ok {
		return nil, fmt.Errorf("reflecting the envelope produced no Warning definition")
	}
	warnDef = warnDef.Clone()
	warnDef.Description = "An input the command skipped while still producing a result."
	wcode, _ := warnDef.Properties.Get("code")
	wcode.Pattern = code.Pattern
	wcode.Description = code.Description
	return &schemaSet{r: r, meta: meta, errDef: errDef, warnDef: warnDef, envProp: env.Properties, envReq: env.Required}, nil
}

func registeredCodesDescription() string {
	var names []string
	for _, e := range envelope.Codes() {
		names = append(names, string(e.Code))
	}
	return "A registered error code. A later release can add codes, so treat one you " +
		"don't know as a failure. Registered codes: " + strings.Join(names, ", ") + "."
}

// data returns the schema of a command's data: one payload as is, several
// as anyOf. A slice payload is printed as [] when empty, never null, so the
// top level does not admit null.
func (ss *schemaSet) data(s outputSchema) (*jsonschema.Node, error) {
	var alts []*jsonschema.Node
	for _, p := range s.payloads {
		n, err := ss.r.Schema(p.typ)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.command, err)
		}
		n = jsonschema.NonNull(n)
		if p.when != "" {
			n.Description = "With " + p.when + "."
		}
		alts = append(alts, n)
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return &jsonschema.Node{AnyOf: alts}, nil
}

// body returns the schema for a command's output, without $schema, $id, or
// $defs.
func (ss *schemaSet) body(s outputSchema) (*jsonschema.Node, error) {
	data, err := ss.data(s)
	if err != nil {
		return nil, err
	}
	title := "okfctl " + s.command + " --format json"
	if s.kind == kindExport {
		data.Title = title
		if data.Description == "" {
			data.Description = s.summary + " A data export: never wrapped in the envelope."
		}
		return data, nil
	}
	meta := ss.meta.Clone()
	schemaProp, _ := meta.Properties.Get("schema")
	schemaProp.Const = envelope.Schema
	cmdProp, _ := meta.Properties.Get("command")
	cmdProp.Const = s.command

	branch := func(status, member string, schema *jsonschema.Node) *jsonschema.Node {
		props := jsonschema.NewProperties()
		for _, k := range ss.envProp.Keys() {
			switch k {
			case "okfctl":
				props.Set(k, meta)
			case "status":
				props.Set(k, &jsonschema.Node{Type: jsonschema.Types{"string"}, Const: status})
			case member:
				props.Set(k, schema)
			case "total":
				// Optional, ok envelopes only, and only for a command that
				// takes --limit; present only when the caller set one.
				if s.total && status == envelope.StatusOK {
					props.Set(k, &jsonschema.Node{
						Description: "With --limit: how many results there were before the limit cut data.",
						Type:        jsonschema.Types{"integer"},
					})
				}
			case "warnings":
				// Optional, ok envelopes only, and only for a command that
				// can skip an input and still answer.
				if s.warnings && status == envelope.StatusOK {
					props.Set(k, &jsonschema.Node{Type: jsonschema.Types{"array"}, Items: &jsonschema.Node{Ref: "#/$defs/Warning"}})
				}
			}
		}
		return &jsonschema.Node{
			Type:       jsonschema.Types{"object"},
			Properties: props,
			Required:   append(append([]string(nil), ss.envReq...), member),
		}
	}
	return &jsonschema.Node{
		Title: title,
		Description: s.summary + " The okfctl.dev/v1 envelope: status ok carries data, " +
			"status error carries error. Ignore members you don't know.",
		OneOf: []*jsonschema.Node{
			branch(envelope.StatusOK, "data", data),
			branch(envelope.StatusError, "error", &jsonschema.Node{Ref: "#/$defs/Error"}),
		},
	}, nil
}

// defs returns the $defs a node needs: every definition it references,
// transitively.
func (ss *schemaSet) defs(roots ...*jsonschema.Node) map[string]*jsonschema.Node {
	all := ss.r.Defs()
	all["Error"] = ss.errDef
	all["Warning"] = ss.warnDef
	out := map[string]*jsonschema.Node{}
	var walk func(n *jsonschema.Node)
	walk = func(n *jsonschema.Node) {
		if n == nil {
			return
		}
		if name, ok := strings.CutPrefix(n.Ref, "#/$defs/"); ok {
			if _, done := out[name]; !done {
				if d, ok := all[name]; ok {
					out[name] = d
					walk(d)
				}
			}
		}
		if n.Properties != nil {
			for _, k := range n.Properties.Keys() {
				p, _ := n.Properties.Get(k)
				walk(p)
			}
		}
		walk(n.Items)
		walk(n.AdditionalProperties)
		for _, a := range n.AnyOf {
			walk(a)
		}
		for _, a := range n.OneOf {
			walk(a)
		}
	}
	for _, r := range roots {
		walk(r)
	}
	return out
}

func encodeSchema(n *jsonschema.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(n); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// GenerateSchema renders the JSON Schema (draft 2020-12) for one command's
// JSON output, generated from the Go types the command prints.
func GenerateSchema(command string) ([]byte, error) {
	s, ok := findOutputSchema(command)
	if !ok {
		return nil, fmt.Errorf("no JSON schema for %q (commands with one: %s)", command, strings.Join(SchemaCommands(), ", "))
	}
	ss, err := newSchemaSet()
	if err != nil {
		return nil, err
	}
	body, err := ss.body(s)
	if err != nil {
		return nil, err
	}
	doc := body.Clone()
	doc.Schema = jsonschema.Draft202012
	doc.ID = schemaBaseURL + SchemaSlug(s.command) + ".schema.json"
	doc.Defs = ss.defs(body)
	return encodeSchema(doc)
}

// GenerateAllSchemas renders one document holding every command's schema
// under $defs, keyed by slug. The document itself accepts the output of any
// of those commands.
func GenerateAllSchemas() ([]byte, error) {
	ss, err := newSchemaSet()
	if err != nil {
		return nil, err
	}
	bodies := map[string]*jsonschema.Node{}
	var refs []*jsonschema.Node
	for _, s := range outputSchemas() {
		b, err := ss.body(s)
		if err != nil {
			return nil, err
		}
		bodies[SchemaSlug(s.command)] = b
		refs = append(refs, &jsonschema.Node{Ref: "#/$defs/" + SchemaSlug(s.command)})
	}
	var roots []*jsonschema.Node
	for _, b := range bodies {
		roots = append(roots, b)
	}
	defs := ss.defs(roots...)
	for slug, b := range bodies {
		if _, clash := defs[slug]; clash {
			return nil, fmt.Errorf("$defs name %q is both a command and a Go type", slug)
		}
		defs[slug] = b
	}
	return encodeSchema(&jsonschema.Node{
		Schema: jsonschema.Draft202012,
		ID:     schemaBaseURL + "all.schema.json",
		Title:  "okfctl JSON output",
		Description: "Every JSON shape okfctl prints, one $defs entry per command, keyed " +
			"by the command name with spaces as dashes. The document accepts the output of any of them.",
		AnyOf: refs,
		Defs:  defs,
	})
}

// shapeOf describes a payload type for schema list.
func shapeOf(t reflect.Type) string {
	name := func(t reflect.Type) string {
		if n, ok := publishedNames[t]; ok {
			return n
		}
		return t.Name()
	}
	switch t.Kind() {
	case reflect.Slice:
		return "array of " + name(t.Elem())
	case reflect.Struct:
		return "object: " + name(t)
	}
	return t.String()
}

func newSchemaCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "schema",
		Short: "Print the JSON Schema for each command's JSON output",
		Long: "schema describes the JSON okfctl prints. list names each command that prints " +
			"JSON and the shape of what it prints. show prints a command's JSON Schema " +
			"(draft 2020-12), generated from the Go types the command prints, so it can't " +
			"fall behind the code.\n\n" +
			"analyze, lint, search, and eval transparency print the versioned envelope under " +
			"--format json. graph export and eval sample write a bare JSON file format with no envelope.",
	}
	c.AddCommand(newSchemaListCmd(), newSchemaShowCmd())
	return c
}

func newSchemaListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List each command that prints JSON, and the shape it prints",
		Long: "list prints one line per command that prints JSON: the command, whether its " +
			"output is the versioned envelope or a bare export, and the shape of the data. " +
			"okfctl schema show <command> prints the full schema.",
		Example: "  okfctl schema list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "COMMAND\tOUTPUT\tDATA")
			for _, s := range outputSchemas() {
				var shapes []string
				for _, p := range s.payloads {
					shape := shapeOf(p.typ)
					if p.when != "" {
						shape = "with " + p.when + ", " + shape
					}
					shapes = append(shapes, shape)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\n", s.command, s.kind, strings.Join(shapes, "; "))
			}
			return w.Flush()
		},
	}
}

func newSchemaShowCmd() *cobra.Command {
	var all bool
	c := &cobra.Command{
		Use:   "show <command> | --all",
		Short: "Print the JSON Schema for one command's JSON output, or for all of them",
		Long: "show prints the JSON Schema (draft 2020-12) for a command's JSON output. Name " +
			"the command as you type it (eval transparency) or with a dash (eval-transparency). " +
			"--all prints one document that holds every command's schema.\n\n" +
			"The schema is generated from the Go types okfctl prints. The same documents are " +
			"published at https://okfctl.dev/schemas/v1/.",
		Example: "  # The schema for lint --format json\n" +
			"  okfctl schema show lint\n\n" +
			"  # Every schema in one document\n" +
			"  okfctl schema show --all",
		RunE: func(cmd *cobra.Command, args []string) error {
			var out []byte
			var err error
			switch {
			case all && len(args) > 0:
				return fmt.Errorf("give a command or --all, not both")
			case all:
				out, err = GenerateAllSchemas()
			case len(args) == 0:
				return fmt.Errorf("name a command (one of: %s), or use --all", strings.Join(SchemaCommands(), ", "))
			default:
				out, err = GenerateSchema(strings.Join(args, " "))
			}
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(out)
			return err
		},
	}
	c.Flags().BoolVar(&all, "all", false, "print every command's schema as one document")
	return c
}
