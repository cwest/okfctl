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
	"fmt"
	"strings"

	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// warnTitleRules prints a warning on stderr for each .okf title rule the
// node's title breaks. It never fails: OKF v0.3 §4.1 sets no bound on title,
// so a long or subtitled title is the bundle's own policy, and the write has
// already happened. A .okf value okfctl can't read gets one warning too,
// rather than blocking the write the way it fails lint.
func warnTitleRules(cmd *cobra.Command, dir, rel string, content []byte) {
	r, err := okf.TitleRulesFromSidecar(dir)
	w := cmd.ErrOrStderr()
	if err != nil {
		fmt.Fprintf(w, "warning: %v\n", err)
		return
	}
	if r == (okf.TitleRules{}) {
		return
	}
	fm, _, ferr := okf.ParseFrontmatter(content)
	if ferr != nil {
		return
	}
	title, _ := fm["title"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return
	}
	for _, p := range okf.TitleProblems(title, r) {
		fmt.Fprintf(w, "warning: %s %s (.okf %s)\n", rel, p.Text, p.Key)
	}
}

// setsTitle reports whether the --set flags name the title key.
func setsTitle(sets []okf.FieldSet) bool {
	for _, s := range sets {
		if s.Key == "title" {
			return true
		}
	}
	return false
}
