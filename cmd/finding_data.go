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

import "github.com/cwest/okfctl/internal/okf"

// lintFindingData is one lint finding as the --format json envelope carries
// it: the legacy members, in the legacy order, plus rule_id after check. The
// legacy --json payload marshals okf.LintFinding directly and never gains
// rule_id, so it stays byte-identical (ADR 0008).
type lintFindingData struct {
	Check   string `json:"check"`
	RuleID  string `json:"rule_id"`
	Path    string `json:"path"`
	Message string `json:"message"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
}

// evalFindingData is one eval transparency finding as the envelope carries it.
type evalFindingData struct {
	Check   string `json:"check"`
	RuleID  string `json:"rule_id"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// lintData returns what a lint command emits in mode m: the findings as they
// are for --json, or with rule IDs for the envelope. Never nil, so a clean
// bundle prints [] either way.
func lintData(m outputMode, fs []okf.LintFinding) any {
	if m != modeEnvelope {
		if fs == nil {
			return []okf.LintFinding{}
		}
		return fs
	}
	out := make([]lintFindingData, 0, len(fs))
	for _, f := range fs {
		out = append(out, lintFindingData{Check: f.Check, RuleID: f.RuleID, Path: f.Path,
			Message: f.Message, From: f.From, To: f.To})
	}
	return out
}

// evalData is lintData for eval transparency findings.
func evalData(m outputMode, fs []okf.EvalFinding) any {
	if m != modeEnvelope {
		if fs == nil {
			return []okf.EvalFinding{}
		}
		return fs
	}
	out := make([]evalFindingData, 0, len(fs))
	for _, f := range fs {
		out = append(out, evalFindingData{Check: f.Check, RuleID: f.RuleID, Path: f.Path, Message: f.Message})
	}
	return out
}
