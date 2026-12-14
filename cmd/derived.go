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
	"path/filepath"
	"time"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// nowUTCcmd is the cmd-layer clock. It exists as a var so timestamp-dependent
// command behavior stays consistent with the model's clock seam (okf.nowUTC) and
// so tests can pin it. The name is historical: it returns real LOCAL wall time
// (time.Now()), NOT a UTC-normalized instant. The local offset is load-bearing —
// `node edit` passes this to okf.TouchModifiedFile, which stamps modified in the
// author's local offset so the recorded calendar day matches git's author-local
// commit day (see internal/okf/timestamps.go/nowUTC for why UTC trips drift).
var nowUTCcmd = func() time.Time { return time.Now() }

// bundleRel converts an absolute node path (as returned by okf.NewNode) into a
// bundle-relative slash path rooted at dir.
func bundleRel(dir, abs string) (string, error) {
	rel, err := filepath.Rel(dir, abs)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

// maintainOnCreate records a node creation in the derived artifacts. Failures
// are reported to stderr but never fatal: the node is already written, and a
// derived-artifact hiccup must not make the create look like it failed.
func maintainOnCreate(cmd *cobra.Command, dir, rel string, noIgnore bool) {
	if err := okf.AppendLog(dir, "created "+rel); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
	}
	maintainIndex(cmd, dir, noIgnore)
}

// maintainOnEdit records a node edit in the derived artifacts (see
// maintainOnCreate for the best-effort contract).
func maintainOnEdit(cmd *cobra.Command, dir, rel string, noIgnore bool) {
	if err := okf.AppendLog(dir, "edited "+rel); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
	}
	maintainIndex(cmd, dir, noIgnore)
}

// maintainOnDelete records a node removal in the derived artifacts.
func maintainOnDelete(cmd *cobra.Command, dir, rel string, noIgnore bool) {
	if err := okf.AppendLog(dir, "removed "+rel); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
	}
	maintainIndex(cmd, dir, noIgnore)
}

// maintainOnMove records a node move in the derived artifacts.
func maintainOnMove(cmd *cobra.Command, dir, oldRel, newRel string, noIgnore bool) {
	if err := okf.AppendLog(dir, "moved "+oldRel+" -> "+newRel); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
	}
	maintainIndex(cmd, dir, noIgnore)
}

// logOnRefresh records a single node's timestamp refresh in log.md. Unlike the
// maintainOn* helpers it does NOT regenerate index.md — a bulk refresh appends
// one log line per node and regenerates the index once at the end, so the index
// is not rebuilt N times. Best-effort: reported, never fatal.
func logOnRefresh(cmd *cobra.Command, dir, rel string) {
	if err := okf.AppendLog(dir, "refreshed "+rel); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
	}
}

// logOnPromote records a single directory-concept promotion in log.md. Like
// logOnRefresh it does NOT regenerate index.md — a bulk promote appends one log
// line per node and regenerates the index once at the end. Best-effort:
// reported, never fatal.
func logOnPromote(cmd *cobra.Command, dir, oldRel, newRel string) {
	if err := okf.AppendLog(dir, "promoted "+oldRel+" -> "+newRel); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not update log.md: %v\n", err)
	}
}

// maintainIndex regenerates index.md from the current bundle so it never
// silently drifts after a node create/edit/delete/rename. A build step a human
// must remember is a build step that drifts; okfctl maintains it automatically.
// Best-effort: reported, never fatal.
//
// noIgnore is the verb's own --no-ignore, so the rebuild walks the same scope
// the verb loaded: with it, a directory skipped by default (build/, dist/, ...)
// is rendered like any other; without it, an entry the index already carries
// for such a directory is kept as it is rather than dropped (issue #330; see
// okf.keptSkippedEntries). The verb's own load already announced any skip, so
// this reload stays quiet.
func maintainIndex(cmd *cobra.Command, dir string, noIgnore bool) {
	b, err := okf.Load(dir, loadOptions(noIgnore)...)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not reload bundle to refresh index.md: %v\n", err)
		return
	}
	if err := okf.WriteIndex(b); err != nil {
		var hw *okf.HandWrittenIndexError
		if errors.As(err, &hw) {
			warnHandWritten(cmd, hw.Paths, "okfctl index build --overwrite-hand-written")
			return
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not refresh index.md: %v\n", err)
	}
}

// warnHandWritten tells the user which index.md files a rebuild left alone
// because okfctl did not generate them (OKF v0.3 §8: a producer MAY generate
// index.md; okfctl does not discard what a person wrote).
func warnHandWritten(cmd *cobra.Command, paths []string, overwriteHint string) {
	for _, p := range paths {
		fmt.Fprintf(cmd.ErrOrStderr(),
			"warning: kept hand-written %s: okfctl did not generate it, so it was not rewritten or removed\n", p)
	}
	fmt.Fprintf(cmd.ErrOrStderr(),
		"hint: edit the file(s) by hand, or run `%s` to replace them with the generated index\n", overwriteHint)
}
