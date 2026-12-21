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

package okf

import (
	"strings"
	"testing"
)

// acDoc builds an Attested Computation concept (OKF v0.3 §10) with the given
// extra frontmatter lines and body.
func acDoc(extra, body string) string {
	return "---\ntype: Attested Computation\ntitle: Revenue\n" + extra + "---\n\n" + body + "\n"
}

const acFence = "```sql\nSELECT SUM(amount) FROM t WHERE y = @year\n```\n"

// computationChecks are the five checks this file covers.
var computationChecks = []string{
	CheckComputationRuntime, CheckComputationMissing, CheckComputationFileAndFence,
	CheckComputationPath, CheckComputationParameter,
}

// computationFindings lints a bundle and keeps only the computation checks.
func computationFindings(t *testing.T, files map[string]string) []LintFinding {
	t.Helper()
	var out []LintFinding
	for _, f := range Lint(mkLintBundle(t, files), LintOptions{}) {
		for _, c := range computationChecks {
			if f.Check == c {
				out = append(out, f)
			}
		}
	}
	return out
}

func wantOne(t *testing.T, fs []LintFinding, check, path string, msgHas ...string) LintFinding {
	t.Helper()
	if len(fs) != 1 || fs[0].Check != check || fs[0].Path != path {
		t.Fatalf("want exactly one %s on %s, got %+v", check, path, fs)
	}
	for _, s := range msgHas {
		if !strings.Contains(fs[0].Message, s) {
			t.Errorf("message %q lacks %q", fs[0].Message, s)
		}
	}
	return fs[0]
}

func wantNone(t *testing.T, fs []LintFinding) {
	t.Helper()
	if len(fs) != 0 {
		t.Fatalf("want no computation findings, got %+v", fs)
	}
}

// --- positive controls: one per finding ---

// §10.2: runtime is REQUIRED for type Attested Computation. §11.2 rule 1:
// null, "" and [] are the same as absent.
func TestComputationConformance_Section10_2_RuntimeRequired(t *testing.T) {
	for name, extra := range map[string]string{
		"absent":     "",
		"null":       "runtime: null\n",
		"empty":      "runtime: \"\"\n",
		"empty-list": "runtime: []\n",
	} {
		t.Run(name, func(t *testing.T) {
			fs := computationFindings(t, map[string]string{
				"c.md": acDoc(extra, "# Computation\n\n"+acFence),
			})
			wantOne(t, fs, CheckComputationRuntime, "c.md", "c.md", "runtime", "attested")
		})
	}
}

// §10.3 rule 3: no computation file and no fenced block in the Computation
// section means the concept is not attestable.
func TestComputationConformance_Section10_3_MissingIsNotAttestable(t *testing.T) {
	for name, body := range map[string]string{
		"no-section":       "# Revenue\n\nPlain prose.",
		"section-no-fence": "# Computation\n\nSum the amounts.",
		"indented-code":    "# Computation\n\n    SELECT 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			fs := computationFindings(t, map[string]string{
				"c.md": acDoc("runtime: bigquery\n", body),
			})
			wantOne(t, fs, CheckComputationMissing, "c.md", "not attestable")
		})
	}
}

// §10.3: producers give the computation one way. A computation path plus a
// fenced block in the Computation section is a distinct finding.
func TestComputationConformance_Section10_3_BothFileAndFence(t *testing.T) {
	fs := computationFindings(t, map[string]string{
		"c.md":         acDoc("runtime: bigquery\ncomputation: revenue.sql\n", "# Computation\n\n"+acFence),
		"revenue.sql":  "SELECT 1\n",
		"another.md":   lintDoc("Concept", "Other", "x"),
		"unrelated.md": lintDoc("Concept", "Unrelated", "y"),
	})
	wantOne(t, fs, CheckComputationFileAndFence, "c.md", "revenue.sql", "fenced code block")
}

// §10.3 rules 1 and 3 with the §6 resolver: a computation path that finds no
// file is named, and the concept is not attestable. This is the reproduction
// from the issue: no runtime, a missing .sql file.
func TestComputationConformance_Section10_3_PathDoesNotResolve(t *testing.T) {
	fs := computationFindings(t, map[string]string{
		"c.md": acDoc("runtime: bigquery\ncomputation: computations/gone.sql\n", "Prose."),
	})
	wantOne(t, fs, CheckComputationPath, "c.md", `"computations/gone.sql"`, "not attestable")

	// The issue's exact node: both runtime and the file are missing.
	fs = computationFindings(t, map[string]string{
		"c.md": acDoc("computation: computations/gone.sql\n", "Prose."),
	})
	if len(fs) != 2 || fs[0].Check != CheckComputationPath || fs[1].Check != CheckComputationRuntime {
		t.Fatalf("want computation-path + computation-runtime, got %+v", fs)
	}
}

// A computation value that is not a path at all (a list, or a value with
// whitespace) gives a consumer nothing to find.
func TestComputationConformance_Section10_3_PathNotAPath(t *testing.T) {
	for name, extra := range map[string]string{
		"list":       "computation: [a.sql, b.sql]\n",
		"descriptor": "computation: the revenue query\n",
	} {
		t.Run(name, func(t *testing.T) {
			fs := computationFindings(t, map[string]string{
				"c.md": acDoc("runtime: bigquery\n"+extra, "Prose."),
			})
			wantOne(t, fs, CheckComputationPath, "c.md", "not a path")
		})
	}
}

// A computation path that names a directory is not a file (§10.3 rule 1: "the
// computation is the file that it refers to").
func TestComputationConformance_Section10_3_PathIsADirectory(t *testing.T) {
	fs := computationFindings(t, map[string]string{
		"c.md":         acDoc("runtime: bigquery\ncomputation: lib\n", "Prose."),
		"lib/q.sql":    "SELECT 1\n",
		"lib/other.md": lintDoc("Concept", "Other", "x"),
	})
	wantOne(t, fs, CheckComputationPath, "c.md", "directory")
}

// §10.2: name and type are REQUIRED in a parameters entry; §11.2 rule 3 says
// consumers ignore the entry and SHOULD warn. §11.2 rule 2: one mapping is a
// one-item list.
func TestComputationConformance_Section10_2_ParameterNameAndType(t *testing.T) {
	cases := map[string]struct{ params, want string }{
		"no-name":         {"parameters:\n  - { type: integer }\n", "name"},
		"no-type":         {"parameters:\n  - { name: year }\n", "type"},
		"neither":         {"parameters:\n  - { required: true }\n", "name or type"},
		"null-name":       {"parameters:\n  - { name: null, type: integer }\n", "name"},
		"single-mapping":  {"parameters: { name: year }\n", "parameters[0]"},
		"scalar-entry":    {"parameters: year\n", "name or type"},
		"second-of-two":   {"parameters:\n  - { name: year, type: integer }\n  - { name: region }\n", "parameters[1]"},
		"empty-string-ty": {"parameters:\n  - { name: year, type: \"\" }\n", "type"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fs := computationFindings(t, map[string]string{
				"c.md": acDoc("runtime: bigquery\n"+tc.params, "# Computation\n\n"+acFence),
			})
			wantOne(t, fs, CheckComputationParameter, "c.md", tc.want)
		})
	}
}

// --- negative controls: look-alikes stay silent ---

// A conformant inline-fence node: the spec's own §10.2 example shape.
func TestComputationConformance_Negative_InlineFence(t *testing.T) {
	wantNone(t, computationFindings(t, map[string]string{
		"c.md": acDoc("runtime: bigquery\nparameters:\n  - { name: year, type: integer, required: true }\n"+
			"executor:\n  resource: /references/skills/run-on-bq.md\n  receipt: [job_id, executed_sql, result]\n"+
			"attester:\n  resource: /references/attesters/sql-equality.py\n",
			"# Computation\n\n"+acFence+"\nRecognized revenue."),
	}))
}

// A conformant file-path node, in both §6 forms (file-relative and
// bundle-root), with no fence in the body.
func TestComputationConformance_Negative_FilePath(t *testing.T) {
	for name, val := range map[string]string{
		"file-relative": "../references/computations/lib/revenue.sql",
		"root-absolute": "/references/computations/lib/revenue.sql",
	} {
		t.Run(name, func(t *testing.T) {
			wantNone(t, computationFindings(t, map[string]string{
				"computations/c.md":                       acDoc("runtime: bigquery\ncomputation: "+val+"\n", "# Computation\n\nSee the file."),
				"references/computations/lib/revenue.sql": "SELECT 1\n",
			}))
		})
	}
}

// Only type exactly "Attested Computation" is checked. A node of another type
// with no runtime, no computation, and a malformed parameters list is silent,
// and so is a near-miss spelling (the spec leaves type open, §4.1).
func TestComputationConformance_Negative_OtherTypeIsInert(t *testing.T) {
	for _, typ := range []string{"Metric", "attested computation", "Attested Computations"} {
		t.Run(typ, func(t *testing.T) {
			wantNone(t, computationFindings(t, map[string]string{
				"m.md": "---\ntype: " + typ + "\ntitle: M\ncomputation: gone.sql\nparameters:\n  - { required: true }\n---\n\n# Computation\n\n" + acFence,
			}))
		})
	}
}

// §10.3 rule 2: the Computation heading counts at any ATX level, and deeper
// headings inside the section do not end it.
func TestComputationConformance_Negative_AnyHeadingLevel(t *testing.T) {
	for name, body := range map[string]string{
		"level-2":         "# Revenue\n\n## Computation\n\n" + acFence,
		"level-6":         "###### Computation\n\n" + acFence,
		"closing-hashes":  "## Computation ##\n\n" + acFence,
		"deeper-subhead":  "## Computation\n\n### BigQuery\n\n" + acFence,
		"tilde-fence":     "# Computation\n\n~~~\nSELECT 1\n~~~\n",
		"indented-header": "  # Computation\n\n" + acFence,
	} {
		t.Run(name, func(t *testing.T) {
			wantNone(t, computationFindings(t, map[string]string{
				"c.md": acDoc("runtime: bigquery\n", body),
			}))
		})
	}
}

// §10.3 rule 2: the section ends at the next heading of the same or a higher
// level, so a fence under a later, unrelated heading does not count. Neither
// does a fence above the Computation heading, a heading inside a code block,
// or a heading that only starts with the word.
func TestComputationConformance_Section10_3_FenceOutsideSectionDoesNotCount(t *testing.T) {
	for name, body := range map[string]string{
		"later-same-level":  "## Computation\n\nProse only.\n\n## Notes\n\n" + acFence,
		"later-higher":      "## Computation\n\nProse only.\n\n# Appendix\n\n" + acFence,
		"fence-before":      acFence + "\n# Computation\n\nProse only.",
		"heading-in-fence":  "```md\n# Computation\n```\n\nProse.",
		"word-prefix":       "# Computations\n\n" + acFence,
		"no-space-after":    "#Computation\n\n" + acFence,
		"different-heading": "# Query\n\n" + acFence,
	} {
		t.Run(name, func(t *testing.T) {
			fs := computationFindings(t, map[string]string{
				"c.md": acDoc("runtime: bigquery\n", body),
			})
			wantOne(t, fs, CheckComputationMissing, "c.md")
		})
	}
}

// §11.2 / §5.3: a missing optional family is never rejected. executor,
// attester, and parameters are all optional (§10.2), and required defaults to
// false in a parameters entry.
func TestComputationConformance_Negative_OptionalFamiliesSilent(t *testing.T) {
	wantNone(t, computationFindings(t, map[string]string{
		"a.md": acDoc("runtime: bigquery\n", "# Computation\n\n"+acFence),
		"b.md": acDoc("runtime: bigquery\nparameters:\n  - { name: year, type: integer }\n", "# Computation\n\n"+acFence),
		"c.md": acDoc("runtime: bigquery\nexecutor: null\nattester: \"\"\nparameters: []\n", "# Computation\n\n"+acFence),
	}))
}

// §6: a URL or a path outside the bundle root is external; consumers MUST NOT
// read it from the local file system, so lint does not check it.
func TestComputationConformance_Negative_ExternalPathNotChecked(t *testing.T) {
	for name, val := range map[string]string{
		"url":      "https://example.com/revenue.sql",
		"escaping": "../../outside.sql",
	} {
		t.Run(name, func(t *testing.T) {
			wantNone(t, computationFindings(t, map[string]string{
				"c.md": acDoc("runtime: bigquery\ncomputation: "+val+"\n", "Prose."),
			}))
		})
	}
}

// §6.2 / §12.1: in a bundle that declares no okf_version (or 0.2 and
// earlier), a bare computation path that does not resolve from its file MAY
// resolve from the bundle root. A 0.3 bundle gets no fallback.
func TestComputationConformance_Section6_2_LegacyRootFallback(t *testing.T) {
	files := func(idx string) map[string]string {
		return map[string]string{
			"index.md":          idx,
			"computations/c.md": acDoc("runtime: bigquery\ncomputation: lib/revenue.sql\n", "Prose."),
			"lib/revenue.sql":   "SELECT 1\n",
		}
	}
	wantNone(t, computationFindings(t, files("# Index\n\n* [C](computations/c.md)\n")))
	fs := computationFindings(t, files("---\nokf_version: \"0.3\"\n---\n\n# Index\n\n* [C](computations/c.md)\n"))
	wantOne(t, fs, CheckComputationPath, "computations/c.md", "lib/revenue.sql")
}

// One defect, one finding: a dangling .md computation target whose basename
// names a node elsewhere is broken-link's stale-path finding, so
// computation-path stays silent on it.
func TestComputationConformance_BrokenLinkOwnsStaleMdPath(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"c.md":            acDoc("runtime: bigquery\ncomputation: old/revenue.md\n", "Prose."),
		"lib/revenue.md":  lintDoc("Concept", "Revenue SQL", "x"),
		"lib/unrelate.md": lintDoc("Concept", "U", "y"),
	})
	fs := Lint(b, LintOptions{})
	if got := findingsFor(fs, CheckBrokenLink); len(got) != 1 {
		t.Fatalf("want one broken-link, got %+v", got)
	}
	if got := findingsFor(fs, CheckComputationPath); len(got) != 0 {
		t.Fatalf("computation-path duplicated broken-link: %+v", got)
	}
}

// validate is untouched: §11.1 and §11.2 keep a bundle with any of these
// defects conformant.
func TestComputationConformance_ValidateStaysClean(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"index.md": "# Index\n\n* [C](c.md)\n",
		"c.md":     acDoc("computation: computations/gone.sql\nparameters:\n  - { required: true }\n", "# Computation\n\n"+acFence),
	})
	if fs := Validate(b); len(fs) != 0 {
		t.Fatalf("validate reported %+v; computation defects are lint, never validate", fs)
	}
}

// Nothing named by computation, executor, or attester is read: the check
// works from the walked file names alone. A computation file whose bytes
// cannot be read still counts as present.
func TestComputationConformance_NeverReadsTheComputation(t *testing.T) {
	b := mkLintBundle(t, map[string]string{
		"c.md":        acDoc("runtime: bigquery\ncomputation: revenue.sql\n", "Prose."),
		"revenue.sql": "SELECT 1\n",
	})
	// Point the bundle at a root that no longer holds the file. A detector
	// that opened it would now fail to find it.
	b.Root = t.TempDir()
	for _, f := range Lint(b, LintOptions{}) {
		for _, c := range computationChecks {
			if f.Check == c {
				t.Fatalf("computation check read the disk: %+v", f)
			}
		}
	}
}
