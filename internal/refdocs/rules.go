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

package refdocs

import (
	"fmt"
	"strings"

	"github.com/cwest/okfctl/internal/okf"
)

// RulesPath is the repo-relative path of the generated rule reference. The
// site publishes it at okf.RulesReferenceURL, so each rule's help URI lands on
// its entry.
const RulesPath = "docs/commands/rules.md"

// specURL is the upstream spec the rule entries cite.
const specURL = "https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md"

// RulesReference renders the rule reference from the registry in
// internal/okf. Each rule gets an explicit anchor equal to Rule.Anchor(),
// because the site's heading slugs would drop the slashes in a rule ID.
func RulesReference() string {
	var b strings.Builder
	b.WriteString("# Rule reference\n\n")
	b.WriteString("Every finding `okfctl lint` and `okfctl eval transparency` report belongs to\n" +
		"one rule on this page. With `--format json`, each finding carries its rule's ID\n" +
		"as `rule_id`, next to the older `check` name. A CI job that waives or counts\n" +
		"findings should key on `rule_id`.\n\n")
	b.WriteString("Rule IDs are stable. A release can add a rule, but renaming or removing one\n" +
		"is a breaking change that ships only in a major release, with release notes\n" +
		"that say so. Every rule is a `note`: lint and eval transparency give curation\n" +
		"advice, and only `--strict` turns a finding into a failed build. `validate`\n" +
		"checks the spec itself and has no rule IDs.\n\n")
	b.WriteString("This page is generated from the rule registry in the okfctl source\n" +
		"(`internal/okf/rules.go`), and a test fails when the two disagree.\n\n")

	b.WriteString("| Rule ID | Check | Run by | What it flags |\n|---|---|---|---|\n")
	for _, r := range okf.Rules() {
		fmt.Fprintf(&b, "| [`%s`](#%s) | `%s` | `%s` | %s |\n", r.ID, r.Anchor(), r.Check, r.Command, r.Description)
	}
	b.WriteString("\n")

	for _, r := range okf.Rules() {
		fmt.Fprintf(&b, "<a id=\"%s\"></a>\n\n## `%s`\n\n", r.Anchor(), r.ID)
		fmt.Fprintf(&b, "%s.\n\n", sentence(r.Description))
		fmt.Fprintf(&b, "- Check: `%s`\n", r.Check)
		fmt.Fprintf(&b, "- Name: `%s`\n", r.Name)
		fmt.Fprintf(&b, "- Level: `%s`\n", r.Level)
		fmt.Fprintf(&b, "- Run by: `%s`\n", r.Command)
		if len(r.Spec) == 0 {
			b.WriteString("- Spec: okfctl's own curation check, not a rule the OKF spec states\n")
		} else {
			fmt.Fprintf(&b, "- Spec: [OKF v0.3](%s), %s\n", specURL, strings.Join(r.Spec, "; "))
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// sentence capitalizes a rule description's first letter for the page.
func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
