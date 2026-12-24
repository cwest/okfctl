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

// Package flagalias keeps a renamed flag's old name working. The old name is
// a hidden flag that writes to the new flag's value, so scripts that pass it
// get the same result, and Warn prints a one-line deprecation notice to
// stderr when it is used.
//
// pflag's own MarkDeprecated is not used: cobra prints its notice with
// Command.Print, which goes to the command's stdout writer when one is set,
// and that would put prose in front of a --format json document.
package flagalias

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// annotation marks an alias flag; its value is the new flag's name.
const annotation = "okfctl_deprecated_alias_of"

// Add registers old as a hidden alias of the flag target already defined on
// fs. Both names share one value, so the last one given wins. Add panics when
// target is not defined: a typo would otherwise ship a dead alias.
func Add(fs *pflag.FlagSet, old, target string) {
	t := fs.Lookup(target)
	if t == nil {
		panic(fmt.Sprintf("flagalias: --%s aliases undefined flag --%s", old, target))
	}
	f := fs.VarPF(t.Value, old, "", "deprecated: use --"+target)
	f.DefValue = t.DefValue
	f.Hidden = true
	f.Annotations = map[string][]string{annotation: {target}}
}

// Warn prints one notice line to c's stderr for each alias the invocation
// set. Call it after flag parsing, from a PersistentPreRun(E).
func Warn(c *cobra.Command) {
	c.Flags().Visit(func(f *pflag.Flag) {
		if to := f.Annotations[annotation]; len(to) == 1 {
			fmt.Fprintf(c.ErrOrStderr(), "%s: --%s is deprecated; use --%s instead\n", c.Root().Name(), f.Name, to[0])
		}
	})
}
