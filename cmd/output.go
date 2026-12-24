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
	"errors"
	"fmt"
	"strings"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/spf13/cobra"
)

// envelopeAnnotation marks a command whose --format selects a command result
// (text or the JSON envelope). graph export and eval sample also take
// --format, but theirs picks a file format for exported data, and those
// commands never emit an envelope (ADR 0007).
const envelopeAnnotation = "okfctl.dev/envelope"

// Output format values for --format on an envelope command.
const (
	formatText  = "text"
	formatJSON  = "json"
	formatSARIF = "sarif"
)

// outputMode is how a command prints its result.
type outputMode int

const (
	modeText       outputMode = iota // the human report
	modeLegacyJSON                   // --json: the bare payload, unchanged
	modeEnvelope                     // --format json: the okfctl.dev/v1 envelope
	modeSARIF                        // --format sarif: a SARIF 2.1.0 log (lint only)
)

// outputFlags holds --format and the hidden legacy --json for one command.
type outputFlags struct {
	format     string
	legacyJSON bool
	sarif      bool // --format sarif is accepted
}

// formatUsage is the --format help on an envelope command without SARIF.
const formatUsage = "output format: text (the report for people) or json (the versioned JSON envelope, schema okfctl.dev/v1)"

// addOutputFlags registers --format text|json and the hidden legacy --json on
// c, and marks c as an envelope command. legacyUsage is the --json help text
// kept for anyone who reads the flag set directly; the flag is hidden from
// --help and the command reference because --format json replaces it.
func addOutputFlags(c *cobra.Command, legacyUsage string) *outputFlags {
	return addOutputFlagsUsage(c, legacyUsage, formatUsage)
}

// addOutputFlagsWithSARIF is addOutputFlags for a command that also writes
// --format sarif.
func addOutputFlagsWithSARIF(c *cobra.Command, legacyUsage string) *outputFlags {
	o := addOutputFlagsUsage(c, legacyUsage,
		"output format: text (the report for people), json (the versioned JSON envelope, schema okfctl.dev/v1), or sarif (a SARIF 2.1.0 log for code scanning)")
	o.sarif = true
	c.Annotations[sarifAnnotation] = "true"
	return o
}

// sarifAnnotation marks a command that accepts --format sarif.
const sarifAnnotation = "okfctl.dev/sarif"

// addFormatFlagOnly registers --format text|json on a command that has no
// legacy --json form: a command added after the envelope has no bare-payload
// readers to keep working, so it gets only the one machine contract.
func addFormatFlagOnly(c *cobra.Command) *outputFlags {
	o := &outputFlags{}
	c.Flags().StringVar(&o.format, "format", formatText, formatUsage)
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[envelopeAnnotation] = "true"
	return o
}

func addOutputFlagsUsage(c *cobra.Command, legacyUsage, usage string) *outputFlags {
	o := &outputFlags{}
	c.Flags().StringVar(&o.format, "format", formatText, usage)
	c.Flags().BoolVar(&o.legacyJSON, "json", false, legacyUsage)
	_ = c.Flags().MarkHidden("json")
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[envelopeAnnotation] = "true"
	return o
}

// mode resolves the flags into an output mode, or a usage error.
func (o *outputFlags) mode(c *cobra.Command) (outputMode, error) {
	if o.legacyJSON && c.Flags().Changed("format") {
		return modeText, envelope.WithCode(envelope.CodeUsage, "",
			errors.New("--json and --format cannot be combined; use --format json"))
	}
	if o.legacyJSON {
		return modeLegacyJSON, nil
	}
	switch o.format {
	case formatText:
		return modeText, nil
	case formatJSON:
		return modeEnvelope, nil
	case formatSARIF:
		if o.sarif {
			return modeSARIF, nil
		}
	}
	want := "text or json"
	if o.sarif {
		want = "text, json, or sarif"
	}
	return modeText, envelope.WithCode(envelope.CodeUnknownFormat, "",
		fmt.Errorf("unknown --format %q (want %s)", o.format, want))
}

// emit prints data in a machine mode. The legacy --json path is the exact
// MarshalIndent + Println every command used before the envelope, so its bytes
// do not move; the envelope wraps the same value, so its data member always
// equals what --json prints. what names the payload in a marshal error.
//
// data must be a type the command's JSON schema describes (cmd/schema.go);
// anything else is refused before a byte is printed, so a command cannot
// print a shape its published schema does not cover.
func emit(c *cobra.Command, m outputMode, what string, data any) error {
	return emitResult(c, m, what, data, nil, nil)
}

// emitResult is emit with every optional envelope member: total, the result
// count before --limit cut data (nil when no limit was asked for), and the
// inputs a command skipped while still producing a result (warnings). The
// command must declare each one it sets in its schema
// (outputSchema.total, outputSchema.warnings). The legacy --json array has
// nowhere to put either, so it carries data alone. With neither set it
// prints exactly what emit prints.
func emitResult(c *cobra.Command, m outputMode, what string, data any, total *int, warnings []envelope.Warning) error {
	if err := checkPayload(c, m, data); err != nil {
		return err
	}
	if len(warnings) > 0 {
		if s, ok := findOutputSchema(envelopeMeta(c).Command); !ok || !s.warnings || m != modeEnvelope {
			return fmt.Errorf("%s printed warnings, which its JSON output does not declare", envelopeMeta(c).Command)
		}
	}
	if total != nil && m == modeEnvelope {
		if s, ok := findOutputSchema(envelopeMeta(c).Command); !ok || !s.total {
			return fmt.Errorf("%s printed total, which its JSON output does not declare", envelopeMeta(c).Command)
		}
	}
	var enc []byte
	var err error
	if m == modeEnvelope {
		enc, err = envelope.OKResult(envelopeMeta(c), data, total, warnings)
	} else {
		enc, err = json.MarshalIndent(data, "", "  ")
	}
	if err != nil {
		return fmt.Errorf("marshal %s: %w", what, err)
	}
	fmt.Fprintln(c.OutOrStdout(), string(enc))
	return nil
}

// envelopeMeta names the emitting command (its path below the root, such as
// "eval transparency") and the build version `okfctl version` reports.
func envelopeMeta(c *cobra.Command) envelope.Meta {
	path := c.CommandPath()
	if r := c.Root(); r != nil && r != c {
		path = strings.TrimPrefix(path, r.Name()+" ")
	}
	return envelope.Meta{Command: path, Version: buildVersion()}
}

// gateError is a non-zero exit from a --strict gate. The command already
// printed its full result; the error only sets the exit code, so it never
// becomes an error envelope.
type gateError struct{ err error }

func (e *gateError) Error() string { return e.err.Error() }
func (e *gateError) Unwrap() error { return e.err }

// strictGate marks err as a --strict exit.
func strictGate(err error) error { return &gateError{err: err} }

// reportedError is an error already written to stdout as an error envelope.
// main exits non-zero without printing it again.
type reportedError struct{ err error }

func (e *reportedError) Error() string { return e.err.Error() }
func (e *reportedError) Unwrap() error { return e.err }

// ErrorReported reports whether err was already written to stdout as an error
// envelope, so main must not print it to stderr as well.
func ErrorReported(err error) bool {
	var r *reportedError
	return errors.As(err, &r)
}

// usageArgs wraps a cobra positional-argument validator so its error carries
// the usage code.
func usageArgs(v cobra.PositionalArgs) cobra.PositionalArgs {
	return func(c *cobra.Command, args []string) error {
		return envelope.WithCode(envelope.CodeUsage, "", v(c, args))
	}
}

// runRoot executes root with args and, when the command that failed is an
// envelope command asked for anything but text, writes the failure to stdout
// as an error envelope. Human mode and the legacy --json keep printing the
// error as prose (main's "okfctl: <err>"), exactly as before.
//
// An unknown --format value is treated as a machine request too: a caller
// that typed --format is a script, and the error it needs is the
// unknown_format code, not a sentence.
func runRoot(root *cobra.Command, args []string) error {
	root.SetArgs(args)
	c, err := root.ExecuteC()
	if err == nil || c == nil {
		return err
	}
	if c.Annotations[envelopeAnnotation] == "" || !wantsEnvelope(c, args) {
		return err
	}
	if c.Annotations[sarifAnnotation] != "" && formatValue(c, args) == formatSARIF {
		// A SARIF consumer reads stdout as a SARIF log, so an error envelope
		// there would be a JSON document of the wrong shape. The failure
		// stays prose on stderr and stdout stays empty.
		return err
	}
	var g *gateError
	if errors.As(err, &g) {
		return err // the result is already on stdout; only the exit code remains
	}
	enc, mErr := envelope.Fail(envelopeMeta(c), err)
	if mErr != nil {
		return err
	}
	fmt.Fprintln(c.OutOrStdout(), string(enc))
	return &reportedError{err: err}
}

// wantsEnvelope reports whether the invocation asked for a --format other than
// text.
func wantsEnvelope(c *cobra.Command, args []string) bool {
	v := formatValue(c, args)
	return v != "" && v != formatText
}

// formatValue returns the --format value the invocation gave, or "" when it
// gave none. The parsed flag answers when flag parsing got that far; the raw
// args answer when it stopped earlier (an unknown flag before --format).
func formatValue(c *cobra.Command, args []string) string {
	if f := c.Flags().Lookup("format"); f != nil && f.Changed {
		return f.Value.String()
	}
	for i, a := range args {
		if a == "--" {
			break
		}
		if v, ok := strings.CutPrefix(a, "--format="); ok {
			return v
		}
		if a == "--format" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}
