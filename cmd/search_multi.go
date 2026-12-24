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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// searchResultData is one lexical hit as the --format json envelope carries
// it: the bundle it came from, then the legacy members in the legacy order.
// The legacy --json payload marshals okf.SearchResult directly and never
// gains bundle, so it stays byte-identical to v0.16.0 (ADR 0007).
type searchResultData struct {
	Bundle       string   `json:"bundle"`
	Path         string   `json:"path"`
	Title        string   `json:"title"`
	Type         string   `json:"type"`
	Neighborhood string   `json:"neighborhood"`
	MatchedOn    []string `json:"matched_on"`
}

// searchedBundle is one bundle a lexical search read, with the label its
// results are attributed to.
type searchedBundle struct {
	label   string
	abs     string
	results []okf.SearchResult
}

// labelInput is what bundleLabels needs to know about one bundle.
type labelInput struct {
	name string // okf.BundleName: the declared title, or the directory name
	abs  string // absolute, cleaned directory path
}

// bundleLabels attributes each bundle to its name. Names that more than one
// bundle share get the shortest run of trailing path elements that tells
// every bundle with that name apart, in parentheses: two bundles named "kb"
// at /x/team-a/kb and /x/team-b/kb become "kb (team-a/kb)" and
// "kb (team-b/kb)". The rule reads only the names and paths, never the
// argument order, so shuffled arguments get the same labels.
func bundleLabels(in []labelInput) []string {
	groups := map[string][]int{}
	for i, b := range in {
		groups[b.name] = append(groups[b.name], i)
	}
	out := make([]string, len(in))
	for name, idx := range groups {
		if len(idx) == 1 {
			out[idx[0]] = name
			continue
		}
		parts := make([][]string, len(idx))
		most := 0
		for j, i := range idx {
			parts[j] = strings.Split(strings.Trim(filepath.ToSlash(in[i].abs), "/"), "/")
			most = max(most, len(parts[j]))
		}
		for k := 1; k <= most; k++ {
			seen := map[string]bool{}
			tails := make([]string, len(idx))
			for j := range idx {
				p := parts[j]
				tails[j] = strings.Join(p[max(0, len(p)-k):], "/")
				seen[tails[j]] = true
			}
			if len(seen) == len(idx) || k == most {
				for j, i := range idx {
					out[i] = name + " (" + tails[j] + ")"
				}
				break
			}
		}
	}
	return out
}

// searchFailure is one input a multi-bundle search skipped.
type searchFailure struct {
	dir string
	err error
}

// runLexicalMulti searches several bundle directories with one query. Each
// directory is loaded on its own, so one that is missing, unreadable, or not
// a bundle is reported and skipped while the rest return. Results are ordered
// by bundle label, then by path inside each bundle (okf.Search's order):
// lexical search has no score to rank across bundles by.
func runLexicalMulti(cmd *cobra.Command, dirs []string, query string, sf okf.SearchField, limit int, mode outputMode, noIgnore bool) error {
	var (
		bundles  []searchedBundle
		inputs   []labelInput
		failures []searchFailure
		seen     = map[string]bool{}
	)
	for _, dir := range dirs {
		abs, err := filepath.Abs(dir)
		if err != nil {
			failures = append(failures, searchFailure{dir, envelope.WithCode(envelope.CodeBundleUnreadable, dir, err)})
			continue
		}
		abs = filepath.Clean(abs)
		if seen[abs] {
			continue // the same directory twice is searched once
		}
		seen[abs] = true
		b, err := loadSearchInput(cmd, dir, noIgnore)
		if err != nil {
			failures = append(failures, searchFailure{dir, err})
			continue
		}
		bundles = append(bundles, searchedBundle{abs: abs, results: okf.Search(b, query, sf)})
		inputs = append(inputs, labelInput{name: okf.BundleName(b), abs: abs})
	}
	sort.Slice(failures, func(i, j int) bool { return failures[i].dir < failures[j].dir })
	if len(bundles) == 0 {
		return allInputsFailed(failures)
	}
	for i, l := range bundleLabels(inputs) {
		bundles[i].label = l
	}
	sort.Slice(bundles, func(i, j int) bool {
		if bundles[i].label != bundles[j].label {
			return bundles[i].label < bundles[j].label
		}
		return bundles[i].abs < bundles[j].abs
	})

	if mode != modeText {
		data := []searchResultData{}
		for _, b := range bundles {
			data = append(data, attribute(b.label, b.results)...)
		}
		data, total := limitResults(data, limit)
		var warnings []envelope.Warning
		for _, f := range failures {
			code, _ := envelope.CodeOf(f.err)
			warnings = append(warnings, envelope.Warning{Code: code, Message: f.err.Error(), Path: f.dir})
		}
		return emitResult(cmd, mode, "results", data, total, warnings)
	}
	stderr := cmd.ErrOrStderr()
	for _, f := range failures {
		fmt.Fprintf(stderr, "warning: skipped %s: %v\n", f.dir, f.err)
	}
	width := 0
	for _, b := range bundles {
		width = max(width, len([]rune(b.label)))
	}
	// The cut runs over the merged list, in the order it prints.
	type line struct {
		label string
		r     okf.SearchResult
	}
	var lines []line
	for _, b := range bundles {
		for _, r := range b.results {
			lines = append(lines, line{b.label, r})
		}
	}
	lines, total := limitResults(lines, limit)
	noteLimit(cmd, len(lines), total)
	out := cmd.OutOrStdout()
	for _, l := range lines {
		fmt.Fprintf(out, "%-*s  %-40s %-12s [%s]\n", width, l.label, l.r.Path, l.r.Type, strings.Join(l.r.MatchedOn, ","))
	}
	return nil
}

// loadSearchInput loads one directory of a multi-bundle search. A path that
// is a file, or a directory with no Markdown file in it, is not a bundle (OKF
// v0.3 §3: a bundle is a directory tree of Markdown files).
func loadSearchInput(cmd *cobra.Command, dir string, noIgnore bool) (*okf.Bundle, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, loadError(dir, fmt.Errorf("load bundle: %w", err))
	}
	if !fi.IsDir() {
		return nil, envelope.WithCode(envelope.CodeNotABundle, dir, errors.New("not a directory, so not a bundle"))
	}
	b, err := loadBundleForCmd(cmd, dir, noIgnore)
	if err != nil {
		return nil, err
	}
	if len(b.Nodes)+len(b.NonConcepts)+len(b.Reserved) == 0 {
		return nil, envelope.WithCode(envelope.CodeNotABundle, dir, errors.New("holds no Markdown files, so not a bundle"))
	}
	return b, nil
}

// allInputsFailed is the error when no directory could be searched. Its
// message names every directory; its code is the first failure's, by path, so
// a caller branching on the code sees bundle_not_found when the first is
// missing, and so on.
func allInputsFailed(failures []searchFailure) error {
	msgs := make([]string, 0, len(failures))
	for _, f := range failures {
		msgs = append(msgs, f.dir+": "+f.err.Error())
	}
	return &noBundleSearched{msg: "no bundle could be searched: " + strings.Join(msgs, "; "), first: failures[0].err}
}

// noBundleSearched carries every failure in its message and the first
// failure (with its registered code) in its chain.
type noBundleSearched struct {
	msg   string
	first error
}

func (e *noBundleSearched) Error() string { return e.msg }
func (e *noBundleSearched) Unwrap() error { return e.first }

// attribute tags each result with the bundle it came from.
func attribute(label string, rs []okf.SearchResult) []searchResultData {
	out := make([]searchResultData, 0, len(rs))
	for _, r := range rs {
		out = append(out, searchResultData{Bundle: label, Path: r.Path, Title: r.Title, Type: r.Type,
			Neighborhood: r.Neighborhood, MatchedOn: r.MatchedOn})
	}
	return out
}
