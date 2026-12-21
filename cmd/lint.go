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

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/cwest/okfctl/internal/search"
	"github.com/spf13/cobra"
)

// semanticIndexPath mirrors the plugin's index location. Core READS this index;
// only okfctl-search (which owns the embedding model) ever writes it.
func semanticIndexPath(bundleDir string) string {
	return filepath.Join(bundleDir, ".okfctl", "index.db")
}

// loadSemanticIndex reads the index the plugin built and adapts it into the
// neighbor-set shape the okf checks consume. Reading an index needs no embedder
// and no model — search.Related is cosine arithmetic over stored vectors — which
// is why the semantic checks can live in core without dragging a model runtime
// behind them.
func loadSemanticIndex(bundleDir string, b *okf.Bundle) (okf.SemanticIndex, error) {
	p := semanticIndexPath(bundleDir)
	if _, err := os.Stat(p); err != nil {
		return nil, envelope.WithCode(envelope.CodeSemanticIndexMissing, p,
			fmt.Errorf("no semantic index at %s: run 'okfctl-search index build %s' first", p, bundleDir))
	}
	s, err := search.Load(p)
	if err != nil {
		return nil, envelope.WithCode(envelope.CodeSemanticIndexUnreadable, p,
			fmt.Errorf("read semantic index %s: %w", p, err))
	}
	idx := make(okf.SemanticIndex, len(b.Nodes))
	k := len(b.Nodes) // every other node, so a check never misses a pair
	for path := range b.Nodes {
		res, err := search.Related(s, path, k)
		if errors.Is(err, search.ErrModelMismatch) {
			// Vectors of the wrong size cannot be scored at all (#299); calling
			// every node "absent from the index" would hide the real fault.
			return nil, envelope.WithCode(envelope.CodeSemanticIndexMismatch, p,
				fmt.Errorf("semantic index %s: %w", p, err))
		}
		if err != nil {
			continue // not in the index; reported as drift by the checks
		}
		neighbors := make([]okf.Neighbor, 0, len(res))
		for _, r := range res {
			neighbors = append(neighbors, okf.Neighbor{Path: r.Path, Score: r.Score})
		}
		idx[path] = neighbors
	}
	return idx, nil
}

func newLintCmd() *cobra.Command {
	var strict bool
	var outFlags *outputFlags
	var coverageThreshold int
	var semantic bool
	var similarityThreshold float64
	var isolationFloor float64
	var noIgnore *bool
	var checks []string
	var since string
	var minBacklinks int
	c := &cobra.Command{
		Use:   "lint [bundle-dir]",
		Short: "Report what a curator should look at: orphans, unlinked mentions, broken links, hygiene",
		Long: "lint reports what a careful curator would want a second look at. You can pass " +
			"validate with a node no other node links to, or with a node that names another and " +
			"doesn't link it. lint prints one line per finding, then a count. It exits 0 by " +
			"default. Run lint --strict in CI and it exits 1 on any finding.\n\n" +
			"It never edits a file. No finding makes a bundle fail the spec, so validate can " +
			"pass where lint doesn't. These are its checks:\n\n" +
			"    orphan                   nothing links to the node, not index.md or log.md either\n" +
			"    missing-xref             the body names another node's title but doesn't link it\n" +
			"    broken-link              a link or path field finds no node, but one with that\n" +
			"                             file name exists elsewhere\n" +
			"    coverage-gap             an alias some node declares, mentioned by at least\n" +
			"                             --coverage-threshold nodes, with no node of its own\n" +
			"    type-hygiene             type values that differ only by case or a plural s\n" +
			"    tag-hygiene              tags that fold to one spelling (case, separators, or a\n" +
			"                             plural of a tag already in use)\n" +
			"    status-lifecycle         a status the spec doesn't define, so the node isn't stable\n" +
			"    spec-version             a per-node okf_spec_version key (the version belongs\n" +
			"                             on the bundle-root index.md)\n" +
			"    source-missing-resource  a sources entry with no resource\n" +
			"    timestamp-form           a timestamp that's neither an RFC 3339 date-time\n" +
			"                             with an offset nor a plain date\n" +
			"    verified-event           a verified event missing by or at\n" +
			"    superseded-by            a superseded_by that finds no concept, or sits on a\n" +
			"                             node that isn't deprecated\n" +
			"    computation-runtime      an Attested Computation with no runtime\n" +
			"    computation-missing      an Attested Computation with no computation file and\n" +
			"                             no fenced block under a Computation heading, so it\n" +
			"                             isn't attestable\n" +
			"    computation-file-and-fence\n" +
			"                             an Attested Computation that gives its computation\n" +
			"                             both as a file and as a fenced block\n" +
			"    computation-path         a computation that isn't a path, or a path that\n" +
			"                             finds no file in the bundle\n" +
			"    computation-parameter    a parameters entry missing its name or type\n" +
			"    footnote-definition      a footnote label defined twice, or a definition with\n" +
			"                             no text\n" +
			"    footnote-ref-repeat      one footnote label twice in a run of adjacent\n" +
			"                             references, like [^2][^3][^3]\n\n" +
			"One check is off by default. Turn it on with --check, or list it under " +
			"lint_checks in the bundle's .okf file (lint_checks: one-way-link):\n\n" +
			"    one-way-link             a node links to another that doesn't link back;\n" +
			"                             one finding per pair, keyed on the linking node\n\n" +
			"A link to a file that exists nowhere isn't a finding. The spec treats it as " +
			"knowledge no one has written yet. analyze lists it under coverage. The two " +
			"hygiene checks group spellings that look alike, but two tags can look alike and " +
			"still mean different things. Read the finding first and rename later. An " +
			"unparseable stale_after gets a timestamp-form finding and never counts as " +
			"fresh.\n\n" +
			"--semantic adds two checks that read the index okfctl-search index build writes. " +
			"similar-unlinked flags two nodes that read alike with no link between them. " +
			"no-semantic-neighbors flags a node with nothing close to it. Nodes added since the " +
			"last build aren't in the index. lint can't check them and names them in one " +
			"stale-index finding. lint loads no model to do this. It reads the index. With no " +
			"index on disk, lint exits 1 and says to build one.\n\n" +
			"--since keeps only findings on nodes added or modified since a git ref, " +
			"counting changes not yet committed and new files git doesn't track yet. It applies " +
			"to every check, keyed on the node a finding names, so findings about the whole " +
			"bundle (type-hygiene, tag-hygiene, coverage-gap) drop out. A one-way-link finding " +
			"is kept when the changed node is the one that links without a link back. A ref git " +
			"can't resolve, or a bundle outside a git repository, exits 1 before any check runs. " +
			"--min-backlinks, with --since, flags each node added since the ref that fewer " +
			"other nodes link to than the number you give. Links from index.md and log.md " +
			"don't count.",
		Example: "  # Report findings for the bundle in the current directory (exits 0)\n" +
			"  okfctl lint\n\n" +
			"  # Fail CI on any finding\n" +
			"  okfctl lint --strict ./mykb\n\n" +
			"  # Print findings as JSON for another tool, in the versioned envelope\n" +
			"  okfctl lint --format json ./mykb\n\n" +
			"  # Add the similarity checks (needs okfctl-search index build ./mykb first)\n" +
			"  okfctl lint --semantic ./mykb\n\n" +
			"  # On a pull request, list missing backlinks from the nodes it changed\n" +
			"  okfctl lint --check one-way-link --since origin/main ./mykb\n\n" +
			"  # Also flag new nodes that fewer than two others link to\n" +
			"  okfctl lint --since origin/main --min-backlinks 2 ./mykb",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := outFlags.mode(cmd)
			if err != nil {
				return err
			}
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			b, err := loadBundleForCmd(cmd, dir, *noIgnore)
			if err != nil {
				return err
			}
			resolvedChecks, err := resolveLintChecks(checks, b.Root)
			if err != nil {
				return err
			}
			if minBacklinks < 0 {
				return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--min-backlinks must be 0 or more, got %d", minBacklinks))
			}
			if minBacklinks > 0 && since == "" {
				return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--min-backlinks checks nodes added since a ref, so it needs --since"))
			}
			// Resolve the scope before running any check: a bad ref or a
			// bundle outside git is an error, never a silent full run.
			var scope *sinceScope
			if since != "" {
				scope, err = lintSinceScope(dir, since, b)
				if err != nil {
					return err
				}
			}
			findings := okf.Lint(b, okf.LintOptions{CoverageThreshold: coverageThreshold, Checks: resolvedChecks})
			if semantic {
				// A missing index is an error rather than a quiet structural-only
				// pass: a CI job must never believe it ran semantic checks when it
				// did not.
				idx, err := loadSemanticIndex(dir, b)
				if err != nil {
					return err
				}
				findings = append(findings, okf.LintSemantic(b, idx, okf.SemanticOptions{
					SimilarityThreshold: similarityThreshold,
					IsolationFloor:      isolationFloor,
				})...)
			}
			if scope != nil {
				findings = okf.FilterLintFindings(findings, scope.changed)
				findings = append(findings, okf.LintMinBacklinks(b, scope.added, minBacklinks)...)
				okf.SortLintFindings(findings)
				if len(findings) == 0 {
					findings = nil
				}
			}
			if mode != modeText {
				// Machine path: the findings as a JSON array, preserving
				// Lint()'s (path, then check, then from/to) sort. A one-way-link
				// object also carries from and to. A clean bundle emits "[]"
				// (never null, never the human "OK" line) so a CI consumer can
				// always `jq length`. Under --strict the JSON is still the only
				// thing on stdout — the non-zero exit is signalled by the
				// returned error, never by a prose trailer mixed into the
				// stream. --json prints the bare array; --format json wraps the
				// same array in the envelope, each finding with its registered
				// rule_id (--json never carries rule_id). Mirrors analyze.
				if err := emit(cmd, mode, "findings", lintData(mode, findings)); err != nil {
					return err
				}
				if strict && len(findings) > 0 {
					return strictGate(fmt.Errorf("%d lint finding(s)", len(findings)))
				}
				return nil
			}
			if len(findings) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "OK: no lint findings")
				return nil
			}
			for _, f := range findings {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\n", f.Message)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%d lint finding(s)\n", len(findings))
			if strict {
				return fmt.Errorf("%d lint finding(s)", len(findings))
			}
			return nil
		},
	}
	c.Flags().BoolVar(&strict, "strict", false, "exit non-zero if there are any findings (default: advisory, exit 0)")
	outFlags = addOutputFlags(c, "legacy: print the findings as a bare JSON array (sorted path, then check); use --format json for the versioned envelope")
	c.Flags().IntVar(&coverageThreshold, "coverage-threshold", 0, "min distinct nodes that must mention a term to report a coverage gap (default 3)")
	c.Flags().BoolVar(&semantic, "semantic", false, "also run similarity checks against the index built by 'okfctl-search index build'")
	c.Flags().Float64Var(&similarityThreshold, "similarity-threshold", 0, "cosine score at/above which two unlinked nodes are reported (default 0.80; used only with --semantic)")
	c.Flags().Float64Var(&isolationFloor, "isolation-floor", 0, "score a node's best neighbor must reach to count as connected (default 0.20; used only with --semantic)")
	c.Flags().StringArrayVar(&checks, "check", nil, "also run an optional check: one-way-link (repeatable; adds to the .okf lint_checks key)")
	c.Flags().StringVar(&since, "since", "", "report only findings on nodes added or modified since this git ref (e.g. origin/main)")
	c.Flags().IntVar(&minBacklinks, "min-backlinks", 0, "with --since, flag each node added since the ref that fewer than N other nodes link to")
	noIgnore = addNoIgnoreFlag(c)
	return c
}
