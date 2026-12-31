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
	"bufio"
	"fmt"
	"path/filepath"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// fixableChecks names the lint checks --fix can repair.
var fixableChecks = []string{okf.CheckMissingXref}

// lintFixConflicts names the lint flags that report or gate findings rather
// than choose which nodes to fix, so they make no sense with --fix.
var lintFixConflicts = []string{
	"strict", "strict-rules", "ignore-rules", "semantic", "similarity-threshold",
	"min-neighbor-score", "max-similar-per-node", "check", "min-backlinks",
	"coverage-threshold",
}

// checkFixFlags rejects a --fix or --dry-run combination lint can't honor,
// before the bundle loads.
func checkFixFlags(cmd *cobra.Command, fix string, dry bool, mode outputMode) error {
	if fix == "" {
		if dry {
			return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--dry-run previews a fix, so it needs --fix"))
		}
		return nil
	}
	known := false
	for _, c := range fixableChecks {
		if fix == c {
			known = true
		}
	}
	if !known {
		return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--fix %q: lint can fix only %v", fix, fixableChecks))
	}
	for _, name := range lintFixConflicts {
		if cmd.Flags().Changed(name) {
			return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--fix edits nodes and reports no findings, so it can't be used with --%s", name))
		}
	}
	if mode != modeText {
		return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--fix prints text only; drop --json or --format"))
	}
	return nil
}

// runLintFixXref plans and, unless dry, applies the missing-xref fix. Each
// changed node takes the non-interactive `node edit` path: the whole bundle
// is validated with every new body in place before anything is written, then
// each node gets modified set to now and an "edited <path>" line in log.md,
// and index.md is rebuilt once at the end.
func runLintFixXref(cmd *cobra.Command, dir string, b *okf.Bundle, scope *sinceScope, dry, noIgnore bool) error {
	opts := okf.XrefFixOptions{Ignore: okf.XrefIgnoreFromSidecar(b.Root)}
	if scope != nil {
		opts.Sources = scope.changed
	}
	plan, err := okf.PlanXrefFix(b, opts)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(cmd.OutOrStdout())
	defer func() { _ = w.Flush() }()
	if len(plan.Links) == 0 && len(plan.Skipped) == 0 {
		fmt.Fprintln(w, "No missing-xref findings to fix.")
		return nil
	}
	verb := "linked"
	if dry {
		verb = "would link"
	}
	for _, l := range plan.Links {
		fmt.Fprintf(w, "%s %s:%d %q -> %s\n", verb, l.Source, l.Line, l.Text, l.Target)
		fmt.Fprintf(w, "  - %s\n  + %s\n", l.Before, l.After)
	}
	for _, s := range plan.Skipped {
		fmt.Fprintf(w, "skip %s: no linkable mention of %q (%s)\n", s.Source, s.Title, s.Target)
	}
	sources := plan.Sources()
	if dry {
		fmt.Fprintf(w, "%d link(s) in %d node(s) would be added (dry run; nothing written)\n", len(plan.Links), len(sources))
		printSkipped(w, plan)
		return nil
	}
	if len(sources) == 0 {
		printSkipped(w, plan)
		return nil
	}
	// Judge the bundle as if every new body were written; write nothing
	// unless it passes, as node edit --body-file does.
	for _, src := range sources {
		b.OverlayNode(src, plan.Content[src])
	}
	if findings := okf.Validate(b); len(findings) != 0 {
		for _, f := range findings {
			fmt.Fprintf(w, "%s: %s\n", f.Path, f.Message)
		}
		return fmt.Errorf("%d validation finding(s) with the fix applied; nothing written", len(findings))
	}
	now := clock.Now()
	for _, src := range sources {
		final, err := okf.TouchModified(plan.Content[src], now)
		if err != nil {
			return fmt.Errorf("%s: refresh modified: %w", src, err)
		}
		if err := replaceFile(filepath.Join(dir, filepath.FromSlash(src)), final); err != nil {
			return err
		}
		if err := okf.AppendLog(dir, "edited "+src); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
		}
	}
	maintainIndex(cmd, dir, noIgnore)
	fmt.Fprintf(w, "%d link(s) added in %d node(s); bundle valid\n", len(plan.Links), len(sources))
	printSkipped(w, plan)
	return nil
}

func printSkipped(w *bufio.Writer, plan *okf.XrefFixPlan) {
	if n := len(plan.Skipped); n > 0 {
		fmt.Fprintf(w, "%d finding(s) skipped: every mention is where a link can't go\n", n)
	}
}
