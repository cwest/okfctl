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

// Package envelope is okfctl's machine-output contract: the one JSON shape
// every command result takes under --format json, and the registry of error
// codes a failure can carry. docs/adr/0007-machine-output-contract.md records
// the decision and the stability promise.
//
// A result:
//
//	{"okfctl": {"schema": "okfctl.dev/v1", "command": "lint", "version": "v0.16.0"},
//	 "status": "ok",
//	 "data": <the command's payload, the same value --json prints>}
//
// A failure:
//
//	{"okfctl": {...}, "status": "error",
//	 "error": {"code": "bundle_not_found", "message": "...", "path": "./missing"}}
package envelope

import (
	"encoding/json"
	"errors"
	"sort"
)

// Schema names the envelope contract. It moves only when the envelope itself
// changes shape incompatibly (ADR 0007), never with the release version.
const Schema = "okfctl.dev/v1"

// Status values.
const (
	StatusOK    = "ok"
	StatusError = "error"
)

// Meta identifies who emitted an envelope. OK and Fail fill Schema.
type Meta struct {
	Schema  string `json:"schema"`
	Command string `json:"command"`
	Version string `json:"version"`
}

// Error is the error member of a failed envelope.
type Error struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

// Warning is one input a command skipped while still producing a result,
// such as one unreadable bundle among several searched. It has the shape of
// Error, and its code comes from the same registry.
type Warning struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

// Envelope is the top-level machine-output document. Field order is the
// order a reader sees: who emitted it, whether it worked, then the payload,
// how many results there were before a limit cut it, then any inputs skipped
// on the way. Total and Warnings appear only in an ok envelope and only when
// set, so every envelope printed before they existed keeps its bytes.
type Envelope struct {
	Okfctl   Meta      `json:"okfctl"`
	Status   string    `json:"status"`
	Data     any       `json:"data,omitempty"`
	Total    *int      `json:"total,omitempty"`
	Error    *Error    `json:"error,omitempty"`
	Warnings []Warning `json:"warnings,omitempty"`
}

// OK wraps a command's payload. data must be the exact value the command's
// legacy --json output marshals, so the two can never disagree; a nil slice
// should already be normalized to an empty one by the caller.
func OK(m Meta, data any) ([]byte, error) {
	m.Schema = Schema
	return json.MarshalIndent(Envelope{Okfctl: m, Status: StatusOK, Data: data}, "", "  ")
}

// OKWithWarnings is OK plus the inputs the command skipped. With no warnings
// it prints exactly what OK prints.
func OKWithWarnings(m Meta, data any, warnings []Warning) ([]byte, error) {
	return OKResult(m, data, nil, warnings)
}

// OKResult is OK with every optional member: total, the number of results
// before a limit cut data (nil when nothing asked for a limit), and the inputs
// the command skipped. With neither it prints exactly what OK prints.
func OKResult(m Meta, data any, total *int, warnings []Warning) ([]byte, error) {
	m.Schema = Schema
	return json.MarshalIndent(Envelope{Okfctl: m, Status: StatusOK, Data: data, Total: total, Warnings: warnings}, "", "  ")
}

// Fail renders err as a failed envelope. The code and path come from the
// nearest WithCode in err's chain; an error nobody classified reports
// CodeInternal. The message is err's text, the same words human mode prints.
func Fail(m Meta, err error) ([]byte, error) {
	m.Schema = Schema
	code, path := CodeOf(err)
	return json.MarshalIndent(Envelope{
		Okfctl: m,
		Status: StatusError,
		Error:  &Error{Code: code, Message: err.Error(), Path: path},
	}, "", "  ")
}

// codedError attaches a registered code, and optionally the path the failure
// is about, to an error without changing its message.
type codedError struct {
	code Code
	path string
	err  error
}

func (e *codedError) Error() string { return e.err.Error() }
func (e *codedError) Unwrap() error { return e.err }

// WithCode classifies err. The message and the error chain are unchanged, so
// human mode prints exactly what it printed before. A nil err stays nil.
func WithCode(code Code, path string, err error) error {
	if err == nil {
		return nil
	}
	return &codedError{code: code, path: path, err: err}
}

// CodeOf returns the code and path of the nearest WithCode in err's chain, or
// CodeInternal and "" when there is none.
func CodeOf(err error) (Code, string) {
	var ce *codedError
	if errors.As(err, &ce) {
		return ce.code, ce.path
	}
	return CodeInternal, ""
}

// Code is a registered error code. Callers branch on it; it never changes
// meaning within a schema version.
type Code string

// The registered codes. Every constant here must have a registry entry (a
// test enforces it), and no code reaches an envelope except through one of
// these constants.
const (
	CodeBundleNotFound          Code = "bundle_not_found"
	CodeBundleUnreadable        Code = "bundle_unreadable"
	CodeConfirmationRequired    Code = "confirmation_required"
	CodeDestInsideSource        Code = "dest_inside_source"
	CodeDestNotEmpty            Code = "dest_not_empty"
	CodeGitFailed               Code = "git_failed"
	CodeInternal                Code = "internal"
	CodeInvalidGitRef           Code = "invalid_git_ref"
	CodeNodeNotFound            Code = "node_not_found"
	CodeNotABundle              Code = "not_a_bundle"
	CodeNotAGitRepo             Code = "not_a_git_repo"
	CodePathOutsideBundle       Code = "path_outside_bundle"
	CodeSemanticIndexMismatch   Code = "semantic_index_mismatch"
	CodeSemanticIndexMissing    Code = "semantic_index_missing"
	CodeSemanticIndexUnreadable Code = "semantic_index_unreadable"
	CodeSourceNotFound          Code = "source_not_found"
	CodeUnknownCheck            Code = "unknown_check"
	CodeUnknownField            Code = "unknown_field"
	CodeUnknownFormat           Code = "unknown_format"
	CodeUsage                   Code = "usage"
)

// Entry is one registry row: a code and what it means to a caller.
type Entry struct {
	Code    Code
	Meaning string
}

var registry = map[Code]string{
	CodeBundleNotFound:          "the bundle directory does not exist",
	CodeBundleUnreadable:        "the bundle exists but okfctl could not read it (permissions or I/O)",
	CodeConfirmationRequired:    "a guard refused a bulk write as a likely mistake; re-run with --yes to write it anyway",
	CodeDestInsideSource:        "the destination directory is inside the source directory, so import would write into the tree it reads",
	CodeDestNotEmpty:            "the destination exists and is not an empty directory, so import would mix into or overwrite it",
	CodeGitFailed:               "a git command okfctl ran to scope the result failed",
	CodeInternal:                "an error okfctl has not classified; the message carries the detail",
	CodeInvalidGitRef:           "git cannot resolve the ref given, or the ref begins with a dash",
	CodeNodeNotFound:            "the node path given is not a node in the bundle",
	CodeNotABundle:              "the path given is a file, or a directory with no Markdown files, so it is not a bundle",
	CodeNotAGitRepo:             "the option needs git history and the bundle is not in a git repository",
	CodePathOutsideBundle:       "the path given is absolute, climbs out of the bundle root, or goes through a symlink that leads out of it, so okfctl does not read it",
	CodeSemanticIndexMismatch:   "the semantic index was built with a different model and cannot be scored",
	CodeSemanticIndexMissing:    "a semantic option needs an index and none is on disk",
	CodeSemanticIndexUnreadable: "the semantic index exists but could not be read",
	CodeSourceNotFound:          "the source directory to import does not exist or is not a directory",
	CodeUnknownCheck:            "a check named on the command line or in the bundle's .okf file does not exist",
	CodeUnknownField:            "the search field given is not one okfctl searches",
	CodeUnknownFormat:           "the --format value is not one the command emits",
	CodeUsage:                   "the arguments or flag values are invalid or conflict",
}

// Codes returns the registry sorted by code, for docs and tests.
func Codes() []Entry {
	out := make([]Entry, 0, len(registry))
	for c, m := range registry {
		out = append(out, Entry{Code: c, Meaning: m})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Registered reports whether c is in the registry.
func Registered(c Code) bool {
	_, ok := registry[c]
	return ok
}
