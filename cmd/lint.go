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
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/flagalias"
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
	paths := make([]string, 0, len(b.Nodes))
	for path := range b.Nodes {
		paths = append(paths, path)
	}
	// Ranking a node scores it against every other, so the whole pass is
	// quadratic in node count; each node's ranking is independent and reads
	// the store only, so the nodes are ranked across CPUs.
	neighbors := make([][]okf.Neighbor, len(paths))
	errs := make([]error, len(paths))
	okf.ForEachIndex(len(paths), func(i int) {
		res, err := search.Related(s, paths[i], k)
		if err != nil {
			errs[i] = err
			return
		}
		nbs := make([]okf.Neighbor, 0, len(res))
		for _, r := range res {
			nbs = append(nbs, okf.Neighbor{Path: r.Path, Score: r.Score})
		}
		neighbors[i] = nbs
	})
	for i, path := range paths {
		if errors.Is(errs[i], search.ErrModelMismatch) {
			// Vectors of the wrong size cannot be scored at all (#299); calling
			// every node "absent from the index" would hide the real fault.
			// The mismatch is a property of the store, not of the node, so
			// every node reports the same error.
			return nil, envelope.WithCode(envelope.CodeSemanticIndexMismatch, p,
				fmt.Errorf("semantic index %s: %w", p, errs[i]))
		}
		if errs[i] != nil {
			continue // not in the index; reported as drift by the checks
		}
		idx[path] = neighbors[i]
	}
	return idx, nil
}

func newLintCmd() *cobra.Command {
	var strict bool
	var outFlags *outputFlags
	var coverageThreshold int
	var semantic bool
	var similarityThreshold float64
	var minNeighborScore float64
	var maxSimilarPerNode int
	var noIgnore *bool
	var checks []string
	var since string
	var minBacklinks int
	var strictRulePatterns, ignoreRulePatterns []string
	var fix string
	var dryRun bool
	c := &cobra.Command{
		Use:   "lint [bundle-dir]",
		Short: "Report what a curator should look at: orphans, unlinked mentions, broken links, hygiene",
		Long: "lint reports what a careful curator would want a second look at. You can pass " +
			"validate with a node no other node links to, or with a node that names another and " +
			"doesn't link it. lint prints one line per finding, then a count. It exits 0 by " +
			"default. Run lint --strict in CI and it exits 1 on any finding.\n\n" +
			"It never edits a file unless you pass --fix. No finding makes a bundle fail the spec, so validate can " +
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
			"Two title checks are off by default too. Turn each on with --check, or with " +
			"its own key in the bundle's .okf file:\n\n" +
			"    title-length             a title longer than title_max_chars, counted in\n" +
			"                             characters, not bytes (--check alone uses 60)\n" +
			"    title-subtitle           a title with a subtitle after \" — \", \" – \", \": \",\n" +
			"                             or \"; \" (.okf: title_subtitle: forbid)\n\n" +
			"A node with no title is never a title finding. A .okf value okfctl can't read, " +
			"such as title_max_chars: sixty, exits 1 before any check runs.\n\n" +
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
			"similar-unlinked shows each node's five best pairs by default. A pair stays when it " +
			"is in the top five of either node, and is still reported once. One " +
			"similar-unlinked-capped finding counts the pairs left out, so a capped run never " +
			"looks cleaner than it is. Under --since it counts only the pairs left out on the " +
			"changed nodes. --max-similar-per-node sets the number, and 0 shows " +
			"every pair.\n\n" +
			"--since keeps only findings on nodes added or modified since a git ref, " +
			"counting changes not yet committed and new files git doesn't track yet. It applies " +
			"to every check, keyed on the node a finding names, so findings about the whole " +
			"bundle (type-hygiene, tag-hygiene, coverage-gap) drop out. Two semantic findings " +
			"are the exception and stay, scoped to the changed nodes: similar-unlinked-capped " +
			"counts only the changed nodes' pairs, and stale-index names only the changed nodes " +
			"missing from the index. A one-way-link finding " +
			"is kept when the changed node is the one that links without a link back. A ref git " +
			"can't resolve, or a bundle outside a git repository, exits 1 before any check runs. " +
			"--min-backlinks, with --since, flags each node added since the ref that fewer " +
			"other nodes link to than the number you give. Links from index.md and log.md " +
			"don't count.\n\n" +
			"Every finding has a rule ID, such as okf/link/broken; the rule reference lists " +
			"them. --strict-rules takes a glob over rule IDs and exits 1 only when a finding's " +
			"rule matches, so CI can fail on broken links and leave the rest as advice. " +
			"--ignore-rules drops matching findings from every output. In a glob, * stays " +
			"within one part of the ID and ** crosses the slashes. Both flags repeat. A glob " +
			"that matches no rule is an error, so a typo can't switch a gate off.\n\n" +
			"--format sarif prints a SARIF 2.1.0 log for code scanning. It declares every " +
			"rule and gives each finding the path of the node it's about, relative to the " +
			"bundle. A finding about the whole bundle has no location. Every rule is a note " +
			"unless --strict-rules matches it, and then it's an error. okfctl writes the file " +
			"and uploads nothing.\n\n" +
			"--fix missing-xref edits nodes instead of reporting. In each node it links the " +
			"first mention of each title missing-xref found, keeping the text as written. It " +
			"links only a mention the check counts, and only in running prose: never inside " +
			"code or raw HTML code elements (<code>, <kbd>, <pre> and the like), an HTML " +
			"block, link text, a footnote definition, a # Citations entry, a URL or frontmatter. It passes over a mention joined into " +
			"a longer name by -, _ or . (gke-labs) for the next one. The destination takes " +
			"the form most of the bundle's links use, /-rooted or relative to the file. A " +
			"finding with no mention a link can go on (only inside other link text, say) is " +
			"listed as skipped. --dry-run prints each planned link with its line before and " +
			"after and writes nothing. Without it, each changed node goes through node edit's " +
			"steps: the bundle is validated with every new body first and nothing is written " +
			"if that fails, then each node gets modified set to now and an \"edited <path>\" " +
			"line in log.md, and index.md is rebuilt once. --since narrows the fix to nodes " +
			"changed since the ref. A title listed under xref_ignore in the bundle's .okf file " +
			"(xref_ignore: grain, baseline) is never reported or linked, for a title that is " +
			"also a plain word.",
		Example: "  # Report findings for the bundle in the current directory (exits 0)\n" +
			"  okfctl lint\n\n" +
			"  # Fail CI on any finding\n" +
			"  okfctl lint --strict ./mykb\n\n" +
			"  # Print findings as JSON for another tool, in the versioned envelope\n" +
			"  okfctl lint --format json ./mykb\n\n" +
			"  # Add the similarity checks (needs okfctl-search index build ./mykb first)\n" +
			"  okfctl lint --semantic ./mykb\n\n" +
			"  # Show every similar-unlinked pair, not just each node's top five\n" +
			"  okfctl lint --semantic --max-similar-per-node 0 ./mykb\n\n" +
			"  # On a pull request, list missing backlinks from the nodes it changed\n" +
			"  okfctl lint --check one-way-link --since origin/main ./mykb\n\n" +
			"  # Gate titles on the nodes a pull request changed (.okf: title_max_chars: 60)\n" +
			"  okfctl lint --strict-rules 'okf/hygiene/title*' --since origin/main ./mykb\n\n" +
			"  # Also flag new nodes that fewer than two others link to\n" +
			"  okfctl lint --since origin/main --min-backlinks 2 ./mykb\n\n" +
			"  # Fail CI on link findings only, and leave the semantic checks out\n" +
			"  okfctl lint --strict-rules 'okf/link/*' --ignore-rules 'okf/semantic/*' ./mykb\n\n" +
			"  # Write a SARIF log for a code-scanning upload\n" +
			"  okfctl lint --format sarif ./mykb > okfctl.sarif\n\n" +
			"  # Preview the links --fix would add for missing-xref, then add them\n" +
			"  okfctl lint --fix missing-xref --dry-run ./mykb\n" +
			"  okfctl lint --fix missing-xref ./mykb",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := outFlags.mode(cmd)
			if err != nil {
				return err
			}
			// Patterns are checked before the bundle loads: a pattern that
			// selects no rule is a typo, and CI must hear about it rather
			// than run with a gate that can never fire.
			strictRules, err := compileRuleFlag("--strict-rules", strictRulePatterns)
			if err != nil {
				return err
			}
			ignoreRules, err := compileRuleFlag("--ignore-rules", ignoreRulePatterns)
			if err != nil {
				return err
			}
			if maxSimilarPerNode < 0 {
				return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--max-similar-per-node must be 0 or more, got %d", maxSimilarPerNode))
			}
			if err := checkFixFlags(cmd, fix, dryRun, mode); err != nil {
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
			resolvedChecks, titleMaxChars, err := resolveTitleChecks(resolvedChecks, b.Root)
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
			if fix != "" {
				return runLintFixXref(cmd, dir, b, scope, dryRun, *noIgnore)
			}
			findings := okf.Lint(b, okf.LintOptions{
				CoverageThreshold: coverageThreshold,
				Checks:            resolvedChecks,
				TitleMaxChars:     titleMaxChars,
				XrefIgnore:        okf.XrefIgnoreFromSidecar(b.Root),
			})
			// similar-unlinked-capped and stale-index name no node, so the
			// --since filter would drop them. Under --since each is scoped to
			// the changed nodes, held back, and added after the filter: the
			// capped finding counts only the changed nodes' dropped pairs, and
			// stale-index lists only the changed nodes missing from the index,
			// so a new node lint never checked never reads as clean.
			var scoped []okf.LintFinding
			if semantic {
				// A missing index is an error rather than a quiet structural-only
				// pass: a CI job must never believe it ran semantic checks when it
				// did not.
				idx, err := loadSemanticIndex(dir, b)
				if err != nil {
					return err
				}
				opts := okf.SemanticOptions{
					SimilarityThreshold: similarityThreshold,
					MinNeighborScore:    minNeighborScore,
					MaxSimilarPerNode:   maxSimilarPerNode,
				}
				if scope != nil {
					opts.Scope = scope.changed
				}
				for _, f := range okf.LintSemantic(b, idx, opts) {
					if scope != nil && f.Check == okf.CheckSimilarUnlinkedCapped {
						scoped = append(scoped, f)
						continue
					}
					findings = append(findings, f)
				}
				if scope != nil {
					scoped = append(scoped, okf.StaleIndexFindings(b, idx, scope.changed)...)
				}
			}
			if scope != nil {
				findings = okf.FilterLintFindings(findings, scope.changed)
				findings = append(findings, scoped...)
				findings = append(findings, okf.LintMinBacklinks(b, scope.added, minBacklinks)...)
				okf.SortLintFindings(findings)
				if len(findings) == 0 {
					findings = nil
				}
			}
			// --ignore-rules drops findings from every output, so a clean
			// remainder prints exactly what a clean bundle prints.
			if !ignoreRules.Empty() {
				findings = okf.DropLintFindings(findings, ignoreRules)
				if len(findings) == 0 {
					findings = nil
				}
			}
			if mode == modeSARIF {
				// SARIF: one log on stdout, nothing else, so a CI step can
				// redirect it straight to a file for upload. A clean bundle
				// is a log with an empty results list.
				if err := emitSARIF(cmd, buildSARIF(buildVersion(), findings, strictRules, ignoreRules)); err != nil {
					return err
				}
				if err := lintGate(findings, strict, strictRules); err != nil {
					return strictGate(err)
				}
				return nil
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
				if err := lintGate(findings, strict, strictRules); err != nil {
					return strictGate(err)
				}
				return nil
			}
			if len(findings) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "OK: no lint findings")
				return nil
			}
			// One write per finding is one syscall per finding; a large
			// --semantic run emits hundreds of thousands of lines.
			w := bufio.NewWriter(cmd.OutOrStdout())
			for _, f := range findings {
				fmt.Fprintf(w, "%s\n", f.Message)
			}
			fmt.Fprintf(w, "%d lint finding(s)\n", len(findings))
			if err := w.Flush(); err != nil {
				return err
			}
			return lintGate(findings, strict, strictRules)
		},
	}
	c.Flags().BoolVar(&strict, "strict", false, "exit non-zero if there are any findings (default: advisory, exit 0)")
	c.Flags().StringArrayVar(&strictRulePatterns, "strict-rules", nil, "exit non-zero if any finding's rule ID matches this glob, such as okf/link/* (repeatable; * stays within one segment, ** crosses /)")
	c.Flags().StringArrayVar(&ignoreRulePatterns, "ignore-rules", nil, "drop findings whose rule ID matches this glob from every output format (repeatable; same glob syntax as --strict-rules)")
	outFlags = addOutputFlagsWithSARIF(c, "legacy: print the findings as a bare JSON array (sorted path, then check); use --format json for the versioned envelope")
	c.Flags().IntVar(&coverageThreshold, "coverage-threshold", 0, "min distinct nodes that must mention a term to report a coverage gap (default 3)")
	c.Flags().BoolVar(&semantic, "semantic", false, "also run similarity checks against the index built by 'okfctl-search index build'")
	c.Flags().Float64Var(&similarityThreshold, "similarity-threshold", 0, "cosine score at/above which two unlinked nodes are reported (default 0.80; used only with --semantic)")
	c.Flags().Float64Var(&minNeighborScore, "min-neighbor-score", 0, "score a node's best neighbor must reach to count as connected (default 0.20; used only with --semantic)")
	flagalias.Add(c.Flags(), "isolation-floor", "min-neighbor-score")
	c.Flags().IntVar(&maxSimilarPerNode, "max-similar-per-node", 5, "show each node's top N similar-unlinked pairs and count the rest in one finding; 0 shows all (used only with --semantic)")
	c.Flags().StringArrayVar(&checks, "check", nil, "also run an optional check: one-way-link, title-length, title-subtitle (repeatable; adds to the .okf lint_checks, title_max_chars, and title_subtitle keys)")
	c.Flags().StringVar(&since, "since", "", "report only findings on nodes added or modified since this git ref (e.g. origin/main)")
	c.Flags().IntVar(&minBacklinks, "min-backlinks", 0, "with --since, flag each node added since the ref that fewer than N other nodes link to")
	c.Flags().StringVar(&fix, "fix", "", "edit nodes to fix one check's findings instead of reporting them: missing-xref links each title's first mention")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "with --fix: print each planned edit and write nothing")
	noIgnore = addNoIgnoreFlag(c)
	return c
}

// compileRuleFlag compiles one rule-glob flag's patterns, as a usage error
// that names the flag.
func compileRuleFlag(flag string, patterns []string) (okf.RuleMatcher, error) {
	m, err := okf.CompileRulePatterns(patterns)
	if err != nil {
		return okf.RuleMatcher{}, envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("%s: %w", flag, err))
	}
	return m, nil
}

// lintGate is the exit decision. --strict fails on any finding; --strict-rules
// fails only on findings whose rule matches. With neither, lint is advice and
// exits 0: a lint finding is curation guidance, never a conformance failure
// (OKF v0.3 §11.2 tells consumers not to reject a bundle over a broken link),
// so failing a build on one is always the caller's opt-in. The returned error
// carries the count for main to print.
func lintGate(fs []okf.LintFinding, strict bool, strictRules okf.RuleMatcher) error {
	if strict && len(fs) > 0 {
		return fmt.Errorf("%d lint finding(s)", len(fs))
	}
	if strictRules.Empty() {
		return nil
	}
	n := 0
	for _, f := range fs {
		if strictRules.Match(f.RuleID) {
			n++
		}
	}
	if n > 0 {
		return fmt.Errorf("%d lint finding(s) from a --strict-rules rule", n)
	}
	return nil
}
