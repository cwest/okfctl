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

// Package cmd implements the okfctl command tree.
package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/flagalias"
	"github.com/cwest/okfctl/internal/plugin"
	"github.com/spf13/cobra"
)

// NewRootCmd builds the okfctl root command with its subcommand tree.
func NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "okfctl",
		Short:         "Manage Open Knowledge Format (OKF) bundles",
		SilenceUsage:  true,
		SilenceErrors: true,
		// Wire --version to the same build metadata as the `version`
		// subcommand, so both report the ldflags-injected value.
		Version: versionString(),
		// A malformed SOURCE_DATE_EPOCH fails every subcommand before it
		// runs, so nothing is written with a timestamp the user did not ask
		// for. No subcommand defines its own PersistentPreRun, so this one
		// always runs. It is a caller input error, so --format json reports
		// it with the usage code.
		PersistentPreRunE: func(c *cobra.Command, _ []string) error {
			flagalias.Warn(c)
			return envelope.WithCode(envelope.CodeUsage, "", clock.Check())
		},
	}
	// Print just the version string for --version, matching `version`.
	root.SetVersionTemplate("{{.Version}}\n")
	// A flag cobra cannot parse is a usage error; the message is cobra's own,
	// so human mode reads exactly as before. Subcommands inherit this.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return envelope.WithCode(envelope.CodeUsage, "", err)
	})
	root.AddCommand(newValidateCmd())
	root.AddCommand(newBundleCmd())
	root.AddCommand(newNodeCmd())
	root.AddCommand(newMigrateCmd())
	root.AddCommand(newConfigCmd())
	root.AddCommand(newCompletionCmd(root))
	root.AddCommand(newIndexCmd())
	root.AddCommand(newLogCmd())
	root.AddCommand(newLintCmd())
	root.AddCommand(newMCPCmd())
	root.AddCommand(newEvalCmd())
	root.AddCommand(newAnalyzeCmd())
	root.AddCommand(newGraphCmd())
	root.AddCommand(newSearchCmd())
	root.AddCommand(newSchemaCmd())
	root.AddCommand(newServeCmd())
	root.AddCommand(newTemplateCmd())
	root.AddCommand(newPluginCmd())
	root.AddCommand(newRegistryCmd())
	root.AddCommand(newConnectCmd())
	root.AddCommand(newVersionCmd())
	return root
}

// Execute runs the root command; main() calls this.
//
// Before delegating to cobra, it checks whether the first non-flag argument
// names a built-in subcommand. If it does not, but an okfctl-<name> plugin
// exists on PATH, it dispatches to that plugin (git/kubectl style) and exits
// with the plugin's exit code. If it names neither a built-in nor a plugin, it
// prints an "unknown command" error whose did-you-mean suggestions are drawn
// from built-ins AND discovered plugins, then exits non-zero. Otherwise cobra
// runs normally.
func Execute() error {
	root := NewRootCmd()
	pathenv := os.Getenv("PATH")
	if name, rest, ok := unknownSubcommand(root, os.Args[1:]); ok {
		if _, found := plugin.Lookup(name, pathenv); found {
			code, err := dispatch(name, rest, pathenv)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
			os.Exit(code)
		}
		// Unknown to both built-ins and plugins: emit a plugin-aware
		// did-you-mean rather than cobra's built-in-only suggestion.
		if err := unknownCommandError(root, os.Args[1:], pathenv); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	return runRoot(root, os.Args[1:])
}

// unknownSubcommand reports the first non-flag arg when it matches no built-in
// subcommand of root (so it is a candidate for plugin dispatch). It returns the
// candidate name, the remaining args after it, and ok=false when the first arg
// is a flag, is empty, or names a real built-in (including Cobra's `help` and
// shell-completion request commands).
func unknownSubcommand(root *cobra.Command, args []string) (name string, rest []string, ok bool) {
	// Only the first positional arg can name a subcommand; inspect it alone.
	if len(args) == 0 {
		return "", nil, false
	}
	a := args[0]
	if strings.HasPrefix(a, "-") {
		return "", nil, false // a leading flag (e.g. --help) is cobra's
	}
	// Cobra adds `help` and the hidden shell-completion request commands only
	// inside ExecuteC, so root.Commands() does not list them yet here.
	switch a {
	case "help", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
		return "", nil, false
	}
	for _, c := range root.Commands() {
		if c.Name() == a || c.HasAlias(a) {
			return "", nil, false // built-in wins
		}
	}
	return a, args[1:], true
}
