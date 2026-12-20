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
	"io/fs"
	"strings"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// noIgnoreFlagUsage is the shared help text for the --no-ignore escape hatch, so
// every walking command documents it identically.
const noIgnoreFlagUsage = "walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle"

// addNoIgnoreFlag registers the shared --no-ignore flag on a command and returns
// the bound *bool. Every command that walks a bundle wires this the same way so
// the escape hatch is uniform across lint, analyze, validate, search, graph, and
// index.
func addNoIgnoreFlag(c *cobra.Command) *bool {
	var noIgnore bool
	c.Flags().BoolVar(&noIgnore, "no-ignore", false, noIgnoreFlagUsage)
	return &noIgnore
}

// loadBundleForCmd loads the bundle honoring --no-ignore and, when the default
// skip list pruned any directories, announces them on stderr. The skip is never
// silent: silently excluding authored content is worse than noisy findings
// (okfctl's over-conformance rule), so the operator always sees which subtrees
// were left out and how to get them back.
func loadBundleForCmd(cmd *cobra.Command, dir string, noIgnore bool) (*okf.Bundle, error) {
	b, err := okf.Load(dir, loadOptions(noIgnore)...)
	if err != nil {
		return nil, loadError(dir, fmt.Errorf("load bundle: %w", err))
	}
	if len(b.SkippedDirs) > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(),
			"note: skipped %d vendored/derived director%s (%s); pass --no-ignore to include them\n",
			len(b.SkippedDirs), plural(len(b.SkippedDirs), "y", "ies"),
			strings.Join(b.SkippedDirs, ", "))
	}
	// §3.2 rule 5 / §11.2: never drop an out-of-root symlink silently.
	if len(b.EscapedSymlinks) > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(),
			"note: did not read %d symlink%s that resolve%s outside the bundle root (%s)\n",
			len(b.EscapedSymlinks), plural(len(b.EscapedSymlinks), "", "s"),
			plural(len(b.EscapedSymlinks), "s", ""),
			strings.Join(b.EscapedSymlinks, ", "))
	}
	return b, nil
}

// loadError classifies a bundle load failure for the JSON envelope: a root
// that does not exist is bundle_not_found; anything else (permissions, I/O) is
// bundle_unreadable. The message is unchanged.
func loadError(dir string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return envelope.WithCode(envelope.CodeBundleNotFound, dir, err)
	}
	return envelope.WithCode(envelope.CodeBundleUnreadable, dir, err)
}

// loadOptions returns the okf.Load options for a --no-ignore value. A command
// that walks the bundle more than once passes the same options to every walk,
// so one invocation has one scope.
func loadOptions(noIgnore bool) []okf.LoadOption {
	if noIgnore {
		return []okf.LoadOption{okf.WithNoIgnore()}
	}
	return nil
}

// plural picks the singular or plural suffix for n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
