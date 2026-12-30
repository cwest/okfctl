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
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// These are class checks: each one covers a kind of defect, not a single bug.
// They run commands the way a user does and check a property every output has
// to hold. The commands they run come from two tables, writerRuns and
// readerRuns. TestClassChecks_EveryCommandIsClassified walks the command tree
// and fails when a runnable command is not in commandClasses, or when a
// command classed "writes" or "reads" has no run in its table. So a new
// command fails the build until someone decides which check covers it.

// Values in commandClasses. Any other value is the reason a command is in
// neither table.
const (
	classWrites = "writes" // run by TestGeneratedFiles_AreValidUTF8
	classReads  = "reads"  // run by TestReadCommands_OutputIsDeterministic
)

// commandClasses classes every runnable command in the tree.
var commandClasses = map[string]string{
	"analyze":           classReads,
	"bundle import":     classWrites,
	"bundle info":       classReads,
	"bundle init":       classWrites,
	"completion":        classReads,
	"config get":        classReads,
	"config list":       classReads,
	"config set":        classWrites,
	"connect":           classWrites,
	"eval sample":       classReads,
	"eval transparency": classReads,
	"graph export":      classReads,
	"graph site":        classWrites,
	"index build":       classWrites,
	"index check":       classReads,
	"lint":              classReads,
	"log append":        classWrites,
	"log show":          classReads,
	"mcp serve":         "a stdio server that runs until its input closes; okf_graph, okf_lint, okf_node, and okf_search answer what graph export, lint, node show, and search print, which readerRuns covers, while okf_stats and okf_semantic_search return okfctl-api /api/v1 envelopes that no check here runs",
	"migrate":           classWrites,
	"node adopt":        classWrites,
	"node edit":         classWrites,
	"node list":         classReads,
	"node mv":           classWrites,
	"node new":          classWrites,
	"node promote":      classWrites,
	"node refresh":      classWrites,
	"node rm":           classWrites,
	"node show":         classReads,
	"node verify":       classWrites,
	"plugin install":    classWrites,
	"plugin list":       classReads,
	"registry add":      classWrites,
	"registry list":     classReads,
	"registry remove":   classWrites,
	"registry show":     classReads,
	"schema list":       classReads,
	"schema show":       classReads,
	"search":            classReads,
	"serve":             "an HTTP server that runs until stopped; its /graph.json is the bytes graph export prints, which readerRuns covers, while its page is cmd/assets/index.html sent unchanged, which no check here runs",
	"template list":     classReads,
	"template show":     classReads,
	"validate":          classReads,
	"version":           classReads,
}

// In writerRuns and readerRuns, {w} is the test's work directory and {kb} the
// bundle in it.

// writerRuns runs every command that writes, in order, on one bundle and the
// directories next to it. Each run has to exit 0.
var writerRuns = [][]string{
	{"node", "refresh", "{kb}"},
	{"node", "promote", "{kb}"},
	{"index", "build", "{kb}"},
	{"node", "new", "ünïcode/zeta", "--type", "Concept", "--title", "Zéta 🍷", "--bundle", "{kb}"},
	{"node", "edit", "ünïcode/zeta", "--set", "summary=Résumé 🍷", "--bundle", "{kb}"},
	{"node", "mv", "ünïcode/zeta", "ünïcode/zêta", "--bundle", "{kb}"},
	{"node", "verify", "ünïcode/zêta", "--by", "human:zoë", "--bundle", "{kb}"},
	{"node", "new", "küche/kaiserschmarrn", "--type", "Rezept", "--title", "Kaiserschmarrn", "--bundle", "{kb}"},
	{"node", "rm", "küche/kaiserschmarrn", "--bundle", "{kb}"},
	{"node", "adopt", "ünïcode/nötiz", "--set", "type=Notiz", "--bundle", "{kb}"},
	{"log", "append", "{kb}", "--message", "añadido über café 🍷"},
	{"migrate", "{kb}", "--plan", "{w}/plan.json", "--generated-by", "human:zoë"},
	{"migrate", "{kb}", "--apply", "--plan", "{w}/plan.json"},
	{"index", "build", "{kb}"},
	{"bundle", "init", "{w}/neu"},
	{"bundle", "import", "{w}/src", "{w}/importiert", "--default-type", "Concept", "--write"},
	{"graph", "site", "{kb}", "--out", "{w}/site"},
	{"connect", "{kb}", "{w}/klon"},
	{"config", "set", "model_path", "/models/pötion"},
	{"registry", "add", "wein", "https://example.com/wein.git"},
	{"registry", "add", "brot", "https://example.com/brot.git"},
	{"registry", "remove", "brot"},
	{"plugin", "install", "{w}/src-plugin/okfctl-grüß", "--dir", "{w}/plugins"},
}

// readerRuns runs every read-only command. Each is run several times and has
// to print the same bytes each time; a run may fail, as long as it fails the
// same way.
var readerRuns = [][]string{
	{"validate", "{kb}"},
	{"validate", "--templates", "{kb}"},
	{"index", "check", "{kb}"},
	{"lint", "{kb}"},
	{"lint", "--format", "json", "{kb}"},
	{"lint", "--format", "json", "--coverage-threshold", "2", "{kb}"},
	{"analyze", "{kb}"},
	{"analyze", "--format", "json", "{kb}"},
	{"analyze", "--format", "json", "--coverage-threshold", "2", "{kb}"},
	{"search", "ai slop", "{kb}"},
	{"search", "--format", "json", "tannin", "{kb}"},
	{"search", "--neighbors", "über/alpha.md", "--depth", "2", "{kb}"},
	{"graph", "export", "{kb}"},
	{"node", "list", "--bundle", "{kb}"},
	{"node", "show", "über/alpha", "--bundle", "{kb}"},
	{"eval", "transparency", "{kb}"},
	{"eval", "sample", "--sample", "3", "{kb}"},
	{"log", "show", "{kb}"},
	{"bundle", "info", "{kb}"},
	{"template", "list", "{kb}"},
	{"template", "show", "Rezept", "{kb}"},
	{"config", "get", "model_path"},
	{"config", "list"},
	{"registry", "list"},
	{"registry", "show", "wein"},
	{"plugin", "list", "--path", "{w}/plugins"},
	{"schema", "list"},
	{"schema", "show", "--all"},
	{"completion", "bash"},
	{"version"},
}

// classBundleFiles is a bundle shaped to reach the code paths past defects
// lived in: directory names that start with a multi-byte rune (an index
// heading is built from the first rune of the name), an alias three nodes
// declare in different case (the coverage-gap message picks one spelling),
// and a type template with a node that drifts from it.
func classBundleFiles() map[string]string {
	doc := func(title, alias, body string) string {
		return "---\ntype: Concept\ntitle: " + title + "\naliases: [" + alias + "]\ntags: [wine]\n---\n\n# " + title + "\n\n" + body + "\n"
	}
	return map[string]string{
		"index.md":            "# Index\n",
		"log.md":              "# Log\n",
		"über/alpha.md":       doc("Alpha", "ai slop", "Alpha links to [Beta](../🍷notes/beta.md). AI slop is a term."),
		"🍷notes/beta.md":      doc("Beta", "AI Slop", "Beta mentions ai slop and Tannin."),
		"café/gamma.md":       doc("Gamma", "AI SLOP", "Gamma mentions AI SLOP and links to [Alpha](../über/alpha.md)."),
		"ßtraße/delta.md":     doc("Delta", "Tannin", "Delta mentions ai slop."),
		"wine/red/epsil.md":   doc("Epsilon", "Acidity", "Epsilon mentions Tannin and ai slop."),
		"templates/rezept.md": "---\ntype: Type Template\ntitle: Rezept\ntarget_type: Rezept\nrequired_fields: [summary]\nbody_sections: [Zutaten]\n---\n\n# Rezept\n",
		"küche/strudel.md":    "---\ntype: Rezept\ntitle: Strudel\n---\n\n# Strudel\n",
		"ünïcode/nötiz.md":    "<!-- nötiz -->\n# Nötiz 🍷\n\nNo frontmatter yet.\n",
	}
}

// classWorkDir sets up the work directory both tests run in: the bundle at
// {w}/kb, a Markdown tree to import at {w}/src, a plugin to install, and an
// isolated okfctl config home. It returns {w}.
func classWorkDir(t *testing.T) string {
	t.Helper()
	t.Setenv("SOURCE_DATE_EPOCH", "1798000000") // pin "now" for dates and age-based output
	w := t.TempDir()
	t.Setenv("OKFCTL_CONFIG_HOME", filepath.Join(w, "cfg"))
	put := func(rel, content string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(w, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	for rel, content := range classBundleFiles() {
		put("kb/"+rel, content, 0o644)
	}
	put("src/wein/riesling.md", "# Riesling\n\nSee [Grüner](grüner.md).\n", 0o644)
	put("src/wein/grüner.md", "# Grüner\n", 0o644)
	put("src-plugin/okfctl-grüß", "#!/bin/sh\necho grüß\n", 0o755)
	return w
}

// expandRun fills {w} and {kb} in a run.
func expandRun(run []string, w string) []string {
	out := make([]string, len(run))
	for i, a := range run {
		a = strings.ReplaceAll(a, "{kb}", filepath.Join(w, "kb"))
		out[i] = strings.ReplaceAll(a, "{w}", w)
	}
	return out
}

// runCommand returns the command path a run invokes ("node new"), or "" when
// this build has no such command.
func runCommand(run []string) string {
	root := NewRootCmd()
	c, _, err := root.Find(run)
	if err != nil || c == root {
		return ""
	}
	return strings.TrimPrefix(c.CommandPath(), root.Name()+" ")
}

// runUnsupported names what a run uses that this build lacks (a command or a
// flag), or returns "" when the build has all of it. The class checks skip
// such a run, so they can be replayed on an older commit;
// TestClassChecks_EveryCommandIsClassified proves no run is skipped here.
func runUnsupported(run []string) string {
	root := NewRootCmd()
	c, _, err := root.Find(run)
	if err != nil || c == root {
		return "command " + strings.Join(run, " ")
	}
	for _, a := range run {
		name, ok := strings.CutPrefix(a, "--")
		if !ok {
			continue
		}
		name, _, _ = strings.Cut(name, "=")
		if c.Flags().Lookup(name) == nil && c.InheritedFlags().Lookup(name) == nil {
			return "flag --" + name + " on " + c.CommandPath()
		}
	}
	return ""
}

// runnableCommands returns the path of every runnable, visible command in the
// tree, e.g. "node new".
func runnableCommands(root *cobra.Command) []string {
	var out []string
	for _, p := range commandPaths(root) {
		if c, _, err := root.Find(p); err == nil && c.Runnable() {
			out = append(out, strings.Join(p, " "))
		}
	}
	return out
}

// classificationProblems lists what is wrong with classes and the two run
// tables against the commands in the tree. It is a function of its inputs so
// TestClassChecks_ClassificationBites can feed it a broken table.
func classificationProblems(tree []string, classes map[string]string, writers, readers [][]string) []string {
	var out []string
	inTree := map[string]bool{}
	for _, c := range tree {
		inTree[c] = true
		if _, ok := classes[c]; !ok {
			out = append(out, "command "+c+" is not in commandClasses; class it writes, reads, or give the reason it is in neither")
		}
	}
	for c := range classes {
		if !inTree[c] {
			out = append(out, "commandClasses lists "+c+", which is not a runnable command")
		}
	}
	covered := map[string]map[string]bool{classWrites: {}, classReads: {}}
	for class, runs := range map[string][][]string{classWrites: writers, classReads: readers} {
		for _, run := range runs {
			if why := runUnsupported(run); why != "" {
				out = append(out, "run "+strings.Join(run, " ")+" uses a missing "+why)
				continue
			}
			c := runCommand(run)
			covered[class][c] = true
			if classes[c] != class {
				out = append(out, "run "+strings.Join(run, " ")+" is in the "+class+" table, but "+c+" is classed "+classes[c])
			}
		}
	}
	for c, class := range classes {
		if (class == classWrites || class == classReads) && !covered[class][c] {
			out = append(out, c+" is classed "+class+" and has no run in that table")
		}
	}
	sort.Strings(out)
	return out
}

// TestClassChecks_EveryCommandIsClassified fails when a runnable command is
// not classed, when a classed command has no run, or when a run names a
// command or flag the tree does not have.
func TestClassChecks_EveryCommandIsClassified(t *testing.T) {
	tree := runnableCommands(NewRootCmd())
	if len(tree) < 20 {
		t.Fatalf("command tree has only %d runnable commands; the walk is broken", len(tree))
	}
	for _, p := range classificationProblems(tree, commandClasses, writerRuns, readerRuns) {
		t.Error(p)
	}
}

// TestClassChecks_ClassificationBites proves the coverage check catches an
// unclassed command, a classed command with no run, a run in the wrong table,
// and a run of a command that does not exist.
func TestClassChecks_ClassificationBites(t *testing.T) {
	tree := []string{"index build", "lint", "graph site"}
	classes := map[string]string{"index build": classWrites, "lint": classReads}
	got := classificationProblems(tree, classes, [][]string{{"lint", "{kb}"}, {"no-such", "x"}}, nil)
	want := []string{
		"command graph site is not in commandClasses",
		"index build is classed writes and has no run",
		"lint is classed reads and has no run",
		"run lint {kb} is in the writes table, but lint is classed reads",
		"run no-such x uses a missing command",
	}
	joined := strings.Join(got, "\n")
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Errorf("classificationProblems missed %q; got:\n%s", w, joined)
		}
	}
	if extra := classificationProblems([]string{"lint"}, map[string]string{"lint": classReads}, nil, [][]string{{"lint", "{kb}"}}); len(extra) != 0 {
		t.Errorf("a complete table reported problems: %q", extra)
	}
}

// TestGeneratedFiles_AreValidUTF8 runs every command in writerRuns, then
// asserts that each file under the work directory, and everything each
// command printed, is valid UTF-8. OKF Markdown files are UTF-8 (OKF v0.3
// §4), so a writer that splits a multi-byte rune produces a file validate
// rejects.
func TestGeneratedFiles_AreValidUTF8(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available (node refresh and connect need it)")
	}
	w := classWorkDir(t)
	kb := filepath.Join(w, "kb")
	// A sub-index with frontmatter for node promote, and a node whose
	// modified date predates its commit for node refresh.
	if err := os.MkdirAll(filepath.Join(kb, "grüner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kb, "grüner", "index.md"), []byte("---\ntype: Concept\ntitle: Grüner\n---\n\nGrüner Veltliner.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kb, "wine", "tannin.md"), []byte("---\ntype: Concept\ntitle: Tannin\ncreated: 2026-01-01T00:00:00Z\nmodified: 2026-07-01T00:00:00Z\n---\n\n# Tannin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git := func(env []string, args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = kb
		c.Env = append(os.Environ(), env...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git(nil, "init", "-q")
	git(nil, "config", "user.email", "t@example.com")
	git(nil, "config", "user.name", "T")
	git(nil, "config", "commit.gpgsign", "false")
	git(nil, "add", "-A")
	git([]string{"GIT_AUTHOR_DATE=2026-07-20T12:00:00Z", "GIT_COMMITTER_DATE=2026-07-20T12:00:00Z"}, "commit", "-q", "-m", "import")

	var printed []string
	for _, run := range writerRuns {
		args := expandRun(run, w)
		if why := runUnsupported(args); why != "" {
			t.Logf("skipped %s: this build has no %s", strings.Join(run, " "), why)
			continue
		}
		out, err := runOKF(t, args...)
		if err != nil {
			t.Fatalf("okfctl %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		printed = append(printed, strings.Join(run, " ")+"\x00"+out)
	}

	for _, rel := range nonUTF8Files(t, w) {
		t.Errorf("%s is not valid UTF-8", rel)
	}
	for _, p := range printed {
		args, out, _ := strings.Cut(p, "\x00")
		if !utf8.ValidString(out) {
			t.Errorf("okfctl %s printed invalid UTF-8:\n%q", args, out)
		}
	}
}

// nonUTF8Files returns, sorted, the slash paths relative to dir of files
// under dir whose bytes are not valid UTF-8. .git directories are skipped:
// git's object store is binary.
func nonUTF8Files(t *testing.T, dir string) []string {
	t.Helper()
	var bad []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !utf8.Valid(b) {
			rel, _ := filepath.Rel(dir, p)
			bad = append(bad, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bad
}

// TestGeneratedFiles_UTF8CheckBites proves the walk catches a split rune (the
// bytes a first-byte upper-case of "über" writes), passes multi-byte text,
// and skips .git.
func TestGeneratedFiles_UTF8CheckBites(t *testing.T) {
	split := strings.ToUpper("über"[:1]) + "über"[1:]
	dir := writeTree(t, map[string]string{
		"bad/index.md":   "# " + split + "\n",
		"good/index.md":  "# Über 🍷 café\n",
		".git/objects/x": "\xff\xfe",
	})
	if got := nonUTF8Files(t, dir); len(got) != 1 || got[0] != "bad/index.md" {
		t.Fatalf("nonUTF8Files = %q, want [bad/index.md]", got)
	}
}

// TestReadCommands_OutputIsDeterministic runs each command in readerRuns
// several times on one bundle and asserts every run prints the same bytes. Go
// randomizes map iteration order per range loop, so output built while
// ranging over a map changes between runs inside one process; a diff here is
// that defect. The bundle has an alias declared in three spellings, so a
// command that picks "the first one seen" from a map shows it.
func TestReadCommands_OutputIsDeterministic(t *testing.T) {
	w := classWorkDir(t)
	kb := filepath.Join(w, "kb")
	for _, setup := range [][]string{
		{"index", "build", kb},
		{"config", "set", "model_path", "/models/pötion"},
		{"registry", "add", "wein", "https://example.com/wein.git"},
		{"registry", "add", "brot", "https://example.com/brot.git"},
		{"plugin", "install", filepath.Join(w, "src-plugin", "okfctl-grüß"), "--dir", filepath.Join(w, "plugins")},
	} {
		if runUnsupported(setup) != "" {
			continue
		}
		if out, err := runOKF(t, setup...); err != nil {
			t.Fatalf("okfctl %s: %v\n%s", strings.Join(setup, " "), err, out)
		}
	}
	const runs = 20
	for _, run := range readerRuns {
		args := expandRun(run, w)
		t.Run(strings.Join(run, " "), func(t *testing.T) {
			if why := runUnsupported(args); why != "" {
				t.Skipf("this build has no %s", why)
			}
			first := runCapture(t, args...)
			for i := 1; i < runs; i++ {
				got := runCapture(t, args...)
				if got != first {
					t.Fatalf("run %d printed different output from run 0:\n--- run 0\n%s\n--- run %d\n%s", i, first, i, got)
				}
			}
		})
	}
}

// runCapture runs okfctl in-process and returns what it printed plus its
// error, so a run that fails differently also shows up as a diff.
func runCapture(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runOKF(t, args...)
	if err != nil {
		out += "\nerror: " + err.Error()
	}
	return out
}
