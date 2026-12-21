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
	"fmt"
	"net/url"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// SARIF 2.1.0 output for lint (issue #138). The log has one run whose driver
// declares every registered rule (less any --ignore-rules drops), so a
// code-scanning view knows each rule's description and help link even when it
// did not fire. Each finding is a result; a finding about a node gets one
// file-level location, and a finding about the whole bundle (empty path) gets
// none, never an invented one.

// sarifSchemaURI is the published SARIF 2.1.0 schema, the file vendored at
// testdata/sarif/sarif-schema-2.1.0.json.
const sarifSchemaURI = "https://docs.oasis-open.org/sarif/sarif/v2.1.0/errata01/os/schemas/sarif-schema-2.1.0.json"

// sarifBundleRoot is the uriBaseId every location is relative to: the bundle
// directory lint read. SARIF 2.1.0 (3.4.4) asks a relative uri to name the
// base it resolves against; the log leaves the base's absolute location out
// (3.14.14 allows that) so the output does not depend on where it ran.
const sarifBundleRoot = "BUNDLEROOT"

const okfctlInformationURI = "https://okfctl.dev/"

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string           `json:"name"`
	Version        string           `json:"version,omitempty"`
	InformationURI string           `json:"informationUri"`
	Rules          []sarifRuleEntry `json:"rules"`
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifRuleEntry struct {
	ID                   string         `json:"id"`
	Name                 string         `json:"name"`
	ShortDescription     sarifText      `json:"shortDescription"`
	HelpURI              string         `json:"helpUri"`
	DefaultConfiguration sarifRuleLevel `json:"defaultConfiguration"`
}

type sarifRuleLevel struct {
	Level string `json:"level"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	RuleIndex int             `json:"ruleIndex"`
	Level     string          `json:"level"`
	Message   sarifText       `json:"message"`
	Locations []sarifLocation `json:"locations,omitempty"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysical `json:"physicalLocation"`
}

type sarifPhysical struct {
	ArtifactLocation sarifArtifact `json:"artifactLocation"`
}

type sarifArtifact struct {
	URI       string `json:"uri"`
	URIBaseID string `json:"uriBaseId"`
}

// sarifLevelError is the level a result gets when its rule is strict.
const sarifLevelError = "error"

// buildSARIF turns lint findings into a SARIF log. ignore drops rules from the
// driver (the findings were already dropped); a finding whose rule strict
// matches is an error, every other finding keeps its rule's default level.
func buildSARIF(version string, fs []okf.LintFinding, strict, ignore okf.RuleMatcher) sarifLog {
	// Non-nil so ignoring every rule marshals "rules": [], not null; the
	// SARIF 2.1.0 schema types toolComponent.rules as an array.
	entries := make([]sarifRuleEntry, 0, len(okf.Rules()))
	index := map[string]int{}
	for _, r := range okf.Rules() {
		if ignore.Match(r.ID) {
			continue
		}
		index[r.ID] = len(entries)
		entries = append(entries, sarifRuleEntry{
			ID:                   r.ID,
			Name:                 r.Name,
			ShortDescription:     sarifText{Text: r.Description},
			HelpURI:              r.HelpURI,
			DefaultConfiguration: sarifRuleLevel{Level: string(r.Level)},
		})
	}
	results := make([]sarifResult, 0, len(fs))
	for _, f := range fs {
		i, ok := index[f.RuleID]
		if !ok {
			// The registry tests keep every emitted check registered, so
			// this is unreachable; a result naming no declared rule would be
			// worse than a dropped one.
			continue
		}
		level := entries[i].DefaultConfiguration.Level
		if strict.Match(f.RuleID) {
			level = sarifLevelError
		}
		res := sarifResult{RuleID: f.RuleID, RuleIndex: i, Level: level, Message: sarifText{Text: f.Message}}
		if f.Path != "" {
			res.Locations = []sarifLocation{{PhysicalLocation: sarifPhysical{
				ArtifactLocation: sarifArtifact{URI: sarifURI(f.Path), URIBaseID: sarifBundleRoot},
			}}}
		}
		results = append(results, res)
	}
	return sarifLog{
		Schema:  sarifSchemaURI,
		Version: "2.1.0",
		Runs: []sarifRun{{
			Tool: sarifTool{Driver: sarifDriver{
				Name: "okfctl", Version: version, InformationURI: okfctlInformationURI, Rules: entries,
			}},
			Results: results,
		}},
	}
}

// sarifURI writes a bundle-relative node path as a relative URI reference:
// each segment percent-encoded, and a first segment holding a colon prefixed
// with ./ so it can't read as a scheme.
func sarifURI(path string) string {
	return (&url.URL{Path: path}).String()
}

// emitSARIF prints the log the way emit prints JSON: two-space indent and a
// trailing newline.
func emitSARIF(c *cobra.Command, log sarifLog) error {
	enc, err := json.MarshalIndent(log, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal SARIF: %w", err)
	}
	fmt.Fprintln(c.OutOrStdout(), string(enc))
	return nil
}
