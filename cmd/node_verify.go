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
	"path"
	"path/filepath"
	"sort"
	"time"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// newNodeVerifyCmd builds `node verify`, the writer for OKF v0.3 section 5.2
// verification events. It appends one { by, at } event to each named node's
// verified list and never replaces one. by is the --by actor (section 7),
// required and never inferred; at is the okfctl clock, so SOURCE_DATE_EPOCH
// pins it. modified is not touched: a verification confirms content, it does
// not change it, and section 5.3 judges an event current against
// generated.at.
func newNodeVerifyCmd() *cobra.Command {
	var bundle, by string
	var all, write, yes, force, noIgnore bool
	var output *outputFlags
	c := &cobra.Command{
		Use:   "verify <path>... --by <actor>",
		Short: "Record that someone checked a node: append a verified event",
		Long: "verify records a check. It appends one event, by and at, to the verified list of each node " +
			"you name in the bundle --bundle names (the current directory by default). The .md suffix is " +
			"optional. Earlier events stay as they were; verify only appends. A verified written as one " +
			"mapping with no list dash, which the spec allows, becomes a list with the original event first.\n\n" +
			"--by is required, and okfctl never fills it in from git or the environment. It is the actor " +
			"who checked the content: <scheme>:<id>, such as human:alice, team:docs or process:nightly, " +
			"or <producer>/<version> for a tool, such as my_agent/1.0. Other schemes are accepted. Only " +
			"a human: actor makes a node human-reviewed. team:, process: and every other actor make it " +
			"machine-confirmed, because they don't name the person who checked (OKF spec, \"Actor " +
			"convention\" and \"Trust tiers\").\n\n" +
			"at is the current time in your local offset. Set SOURCE_DATE_EPOCH to a Unix time and it is " +
			"that instant in UTC instead, the same as created and modified from node new.\n\n" +
			"verify doesn't change modified, created, generated, or the body. A check doesn't change the " +
			"content. A check counts toward the trust tier only while it is at or after generated.at, so " +
			"rewriting a node after it was verified drops its tier until someone verifies it again.\n\n" +
			"One path writes at once. Two or more paths, or --all for every concept node, print the plan " +
			"and write nothing until you add --write. A node the same actor verified less than 24 hours " +
			"before is skipped and listed; --force verifies it again. --write refuses a run that would " +
			"stamp 10 or more nodes and at least half the bundle's nodes: it exits 1 and says why, since " +
			"one person rarely checks most of a bundle at once. Add --yes if they did.\n\n" +
			"Each node written gets a \"verified <path> by <actor>\" line in log.md. index.md doesn't list " +
			"verified, so it isn't rebuilt. A path that isn't a concept node, index.md and log.md " +
			"included, exits 1 before anything is written.\n\n" +
			"The guide at https://okfctl.dev/guides/trust-evaluation/ shows the trust tier before and after a check.",
		Annotations: map[string]string{
			transcriptAnnotation: "<!-- transcript: exit 1 okfctl node verify tannin --bundle bench -->",
		},
		Example: "  $ okfctl bundle init bench\n" +
			"  Initialized OKF bundle in bench\n" +
			"  $ okfctl node new tannin --type Concept --bundle bench\n" +
			"  Created bench/tannin.md\n" +
			"  $ okfctl node new oak --type Concept --bundle bench\n" +
			"  Created bench/oak.md\n" +
			"  $ okfctl node verify tannin --bundle bench\n" +
			"  okfctl: --by is required: name who checked the content, such as --by human:alice (okfctl never guesses it)\n" +
			"  $ okfctl node verify tannin --by human:alice --bundle bench\n" +
			"  verified tannin.md\n" +
			"  1 node(s) verified by human:alice at <TIMESTAMP>\n" +
			"  $ grep -A1 '^verified:' bench/tannin.md\n" +
			"  verified:\n" +
			"    - {by: \"human:alice\", at: \"<TIMESTAMP>\"}\n" +
			"  $ okfctl node verify --all --by human:alice --bundle bench\n" +
			"  would verify oak.md\n" +
			"  skip tannin.md: human:alice verified it at <TIMESTAMP>, less than 24 hours ago (--force verifies it again)\n" +
			"  1 node(s) would be verified by human:alice at <TIMESTAMP> (plan; nothing written, add --write to write it)",
		Args: usageArgs(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			mode, err := output.mode(cmd)
			if err != nil {
				return err
			}
			// Every input is checked before the bundle is read, so a refused
			// call leaves the bundle exactly as it was.
			if by == "" {
				return envelope.WithCode(envelope.CodeUsage, "", errors.New(
					"--by is required: name who checked the content, such as --by human:alice (okfctl never guesses it)"))
			}
			actor, err := okf.ParseActor(by)
			if err != nil {
				return envelope.WithCode(envelope.CodeUsage, "", fmt.Errorf("--by: %w", err))
			}
			if all && len(args) > 0 {
				return envelope.WithCode(envelope.CodeUsage, "", errors.New("give node paths or --all, not both"))
			}
			if !all && len(args) == 0 {
				return envelope.WithCode(envelope.CodeUsage, "", errors.New("name at least one node path, or pass --all"))
			}

			b, err := loadBundleForCmd(cmd, bundle, noIgnore)
			if err != nil {
				return err
			}
			paths, err := verifyTargets(b, args, all)
			if err != nil {
				return err
			}
			// One instant for the whole run, from the one okfctl clock.
			at := clock.Now()
			plan, err := okf.PlanVerify(b, paths, actor, at, force)
			if err != nil {
				return err
			}
			planned := 0
			for _, ch := range plan {
				if !ch.Skip {
					planned++
				}
			}
			// One explicit path is a deliberate act and writes at once; a
			// multi-node run is a plan until --write.
			doWrite := write || (!all && len(paths) == 1)
			if doWrite && !yes && okf.VerifyGuard(planned, len(b.Nodes)) {
				return envelope.WithCode(envelope.CodeConfirmationRequired, "", fmt.Errorf(
					"refusing: this would record %s as having checked %d of the bundle's %d nodes in one run. "+
						"A verified event says someone read each node against its sources, and that rarely "+
						"happens for most of a bundle at once. Verify the nodes you checked by name, or re-run "+
						"with --yes if %s really checked all %d", actor, planned, len(b.Nodes), actor, planned))
			}
			if doWrite {
				for _, ch := range plan {
					if ch.Skip {
						continue
					}
					if err := replaceFile(ch.AbsPath, ch.Content); err != nil {
						return fmt.Errorf("write %s: %w", ch.Path, err)
					}
					if err := okf.AppendLog(bundle, "verified "+ch.Path+" by "+string(actor)); err != nil {
						fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
					}
				}
			}
			result := verifyResult(plan, actor, at, doWrite)
			if mode != modeText {
				return emit(cmd, mode, "verify result", result)
			}
			printVerifyText(cmd, result)
			return nil
		},
	}
	c.Flags().StringVar(&bundle, "bundle", ".", "bundle directory to operate on")
	c.Flags().StringVar(&by, "by", "", "actor who checked the content, such as human:alice (required; human: gives human-reviewed, any other actor machine-confirmed)")
	c.Flags().BoolVar(&all, "all", false, "verify every concept node in the bundle (prints a plan unless --write)")
	c.Flags().BoolVar(&write, "write", false, "write a multi-node run; without it two or more nodes only print the plan")
	c.Flags().BoolVar(&yes, "yes", false, "write even when the run stamps 10 or more nodes and at least half the bundle")
	c.Flags().BoolVar(&force, "force", false, "verify again a node the same actor verified less than 24 hours ago")
	c.Flags().BoolVar(&noIgnore, "no-ignore", false, noIgnoreFlagUsage)
	output = addOutputFlags(c, "print the bare JSON result with no envelope (legacy; use --format json)")
	return c
}

// verifyTargets resolves the node keys to verify: every concept node under
// --all, else each path given (the .md suffix optional), de-duplicated and
// sorted. A path that is not a concept node (a reserved file, a non-concept,
// a missing file) fails before anything is planned.
func verifyTargets(b *okf.Bundle, args []string, all bool) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	if all {
		for p := range b.Nodes {
			out = append(out, p)
		}
		sort.Strings(out)
		return out, nil
	}
	for _, a := range args {
		p := path.Clean(filepath.ToSlash(withMD(a)))
		if _, ok := b.Nodes[p]; !ok {
			return nil, envelope.WithCode(envelope.CodeNodeNotFound, p, fmt.Errorf("node not found: %s", p))
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, nil
}

func verifyResult(plan []okf.VerifyChange, by okf.Actor, at time.Time, written bool) okf.VerifyResult {
	r := okf.VerifyResult{By: string(by), At: okf.StampValue(at), Written: written, Nodes: []okf.VerifyNode{}}
	for _, ch := range plan {
		n := okf.VerifyNode{Path: ch.Path, Action: okf.VerifyActionVerify}
		if ch.Skip {
			n.Action = okf.VerifyActionSkip
			n.LastAt = okf.StampValue(ch.LastAt.In(at.Location()))
		} else {
			r.Verified++
		}
		r.Nodes = append(r.Nodes, n)
	}
	return r
}

func printVerifyText(cmd *cobra.Command, r okf.VerifyResult) {
	out := cmd.OutOrStdout()
	for _, n := range r.Nodes {
		switch {
		case n.Action == okf.VerifyActionSkip:
			fmt.Fprintf(out, "skip %s: %s verified it at %s, less than 24 hours ago (--force verifies it again)\n", n.Path, r.By, n.LastAt)
		case r.Written:
			fmt.Fprintf(out, "verified %s\n", n.Path)
		default:
			fmt.Fprintf(out, "would verify %s\n", n.Path)
		}
	}
	if r.Written {
		fmt.Fprintf(out, "%d node(s) verified by %s at %s\n", r.Verified, r.By, r.At)
		return
	}
	fmt.Fprintf(out, "%d node(s) would be verified by %s at %s (plan; nothing written, add --write to write it)\n", r.Verified, r.By, r.At)
}
