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
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/cwest/okfctl/internal/clock"
	"github.com/cwest/okfctl/internal/okf"
	"github.com/spf13/cobra"
)

// readBodyFile reads the content a --body-file flag names: the file at path,
// or standard input when path is "-". It runs before anything is written, so
// a missing file stops the command with the bundle untouched.
func readBodyFile(cmd *cobra.Command, path string) ([]byte, error) {
	if path == "-" {
		b, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return nil, fmt.Errorf("--body-file -: read standard input: %w", err)
		}
		if err := refuseBodyFrontmatter(path, b); err != nil {
			return nil, err
		}
		return b, nil
	}
	// path is a file the user named on the command line to use as the body.
	b, err := os.ReadFile(path) //nolint:gosec // G304: reading the user's own --body-file is the flag's purpose
	if err != nil {
		return nil, fmt.Errorf("--body-file: %w", err)
	}
	if err := refuseBodyFrontmatter(path, b); err != nil {
		return nil, err
	}
	return b, nil
}

// refuseBodyFrontmatter rejects body content whose first line is a `---`
// fence. --body-file supplies only the body; the node's frontmatter is
// written separately, so a second fenced block would sit in the body where
// no reader parses it (OKF v0.3 §4: frontmatter is the block that opens the
// file). A `---` later in the body is a horizontal rule and passes.
func refuseBodyFrontmatter(path string, b []byte) error {
	first, _, _ := strings.Cut(string(b), "\n")
	if strings.TrimSuffix(first, "\r") != "---" {
		return nil
	}
	return fmt.Errorf("--body-file %s: the content starts with a --- frontmatter fence; pass only the body, and use --set for frontmatter fields", path)
}

// parseSets turns repeated --set key=value flags into FieldSets, one per key
// in first-given order, with each key's values in the order given. The value
// is everything after the first "=", so it may itself hold "=".
func parseSets(raw []string) ([]okf.FieldSet, error) {
	var sets []okf.FieldSet
	idx := map[string]int{}
	for _, kv := range raw {
		key, val, ok := strings.Cut(kv, "=")
		if !ok {
			return nil, fmt.Errorf("--set %q: want key=value", kv)
		}
		key = strings.TrimSpace(key)
		// A dot is not a path into a nested mapping: written as-is it would
		// become a literal top-level key that no reader looks at (OKF v0.3
		// §4), and the edit would still report the bundle valid.
		if strings.Contains(key, ".") {
			return nil, fmt.Errorf("--set %q: keys are top-level only, and a dot does not reach a nested field; edit nested fields in your editor", kv)
		}
		if i, seen := idx[key]; seen {
			sets[i].Values = append(sets[i].Values, val)
			continue
		}
		idx[key] = len(sets)
		sets = append(sets, okf.FieldSet{Key: key, Values: []string{val}})
	}
	return sets, nil
}

// parseSource turns one --source flag into a sources entry (§5.1). The flag
// is comma-separated key=value pairs, keys in the order given:
//
//	resource=https://example.com/a,id=1,title=Example
//
// A comma ends a value only when a key= follows it, so `title=Oak, a guide`
// keeps its comma. A value that must hold ",key=" itself is written in double
// quotes, with "" for a literal quote: title="Pick a, b=c".
func parseSource(raw string) (okf.SourceEntry, error) {
	var e okf.SourceEntry
	rest := raw
	for {
		key, after, ok := strings.Cut(rest, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || !sourceKeyRe.MatchString(key) {
			return nil, fmt.Errorf("--source %q: want key=value pairs separated by commas, such as resource=<url>,id=<id>,title=<title>", raw)
		}
		var val string
		if strings.HasPrefix(after, "\"") {
			v, tail, err := cutQuoted(after[1:])
			if err != nil {
				return nil, fmt.Errorf("--source %q: %w", raw, err)
			}
			val = v
			if tail != "" && !strings.HasPrefix(tail, ",") {
				return nil, fmt.Errorf("--source %q: text after the closing quote of %s", raw, key)
			}
			after = tail
			if after == "" {
				e = append(e, okf.SourceField{Key: key, Value: val})
				return e, nil
			}
			rest = after[1:]
			e = append(e, okf.SourceField{Key: key, Value: val})
			continue
		}
		loc := nextPairRe.FindStringIndex(after)
		if loc == nil {
			e = append(e, okf.SourceField{Key: key, Value: after})
			return e, nil
		}
		e = append(e, okf.SourceField{Key: key, Value: after[:loc[0]]})
		rest = after[loc[0]+1:]
	}
}

// sourceKeyRe is a sources entry key: the §5.1 names and x- extension keys
// alike.
var sourceKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// nextPairRe finds the comma that starts the next key=value pair.
var nextPairRe = regexp.MustCompile(`,\s*[A-Za-z_][A-Za-z0-9_-]*=`)

// cutQuoted reads a double-quoted value whose opening quote is already
// consumed; "" stands for one literal quote. It returns the value and the text
// after the closing quote.
func cutQuoted(s string) (string, string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '"' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 < len(s) && s[i+1] == '"' {
			b.WriteByte('"')
			i++
			continue
		}
		return b.String(), s[i+1:], nil
	}
	return "", "", fmt.Errorf("a quoted value has no closing quote")
}

// parseSources parses every --source flag and refuses a command that also
// gives --set sources: the two would each replace the same list.
func parseSources(raw []string, sets []okf.FieldSet) ([]okf.SourceEntry, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	for _, s := range sets {
		if s.Key == "sources" {
			return nil, fmt.Errorf("--source and --set sources both replace the sources list; use one")
		}
	}
	var out []okf.SourceEntry
	for _, r := range raw {
		e, err := parseSource(r)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// applyFrontmatterFlags writes the --set and --source values into a node's
// bytes.
func applyFrontmatterFlags(src []byte, sets []okf.FieldSet, sources []okf.SourceEntry) ([]byte, error) {
	out, err := okf.ApplyFieldSets(src, sets)
	if err != nil {
		return nil, err
	}
	return okf.ApplySources(out, sources)
}

// commitEdit is the post-edit pipeline both `node edit` paths share. It
// validates the whole bundle and, only if that passes with the node still a
// concept, sets modified to now (created is never touched), records "edited
// <p>" in log.md, and rebuilds each index.md.
//
// candidate nil is the editor path: the editor already wrote the file, so the
// bundle is judged as it is on disk, and a failure leaves the user's change in
// place to fix. A non-nil candidate is the non-interactive path: the bundle is
// judged as if candidate were the node's content (okf.Bundle.OverlayNode), and
// nothing is written unless it passes, so a failure leaves the node, log.md,
// and index.md byte-identical.
func commitEdit(cmd *cobra.Command, dir, p, abs string, candidate []byte, noIgnore bool) error {
	b, err := loadBundleForCmd(cmd, dir, noIgnore)
	if err != nil {
		return err
	}
	if candidate != nil {
		b.OverlayNode(p, candidate)
	}
	findings := okf.Validate(b)
	out := cmd.OutOrStdout()
	if len(findings) != 0 {
		for _, f := range findings {
			fmt.Fprintf(out, "%s: %s\n", f.Path, f.Message)
		}
		return fmt.Errorf("%d validation finding(s) after edit", len(findings))
	}
	// The bundle can still conform while the edited node has stopped
	// being a concept: an emptied or removed `type` makes it a §3.2
	// rule 2 non-concept that every consumer skips. An okfctl-mediated
	// edit must not silently drop a node out of the bundle, so refuse
	// to bless it (no timestamp refresh, no log entry, no index).
	if _, ok := b.NonConcepts[p]; ok {
		fmt.Fprintf(out, "%s: no longer a concept: it has no non-empty type, so every consumer skips it (OKF spec, \"Concepts, assets, and other files\")\n", p)
		return fmt.Errorf("%s is no longer a concept after edit", p)
	}
	// The edit went through okfctl and left a valid bundle: refresh the
	// node's modified timestamp (created is left untouched), record the
	// edit in log.md, and regenerate index.md. This is how modified stays
	// honest for the okfctl-mediated edit path — the $EDITOR-only path is
	// what the git drift check exists to catch.
	if candidate == nil {
		if err := okf.TouchModifiedFile(abs, clock.Now()); err != nil {
			return fmt.Errorf("refresh modified: %w", err)
		}
	} else {
		final, err := okf.TouchModified(candidate, clock.Now())
		if err != nil {
			return fmt.Errorf("refresh modified: %w", err)
		}
		if err := replaceFile(abs, final); err != nil {
			return err
		}
	}
	maintainOnEdit(cmd, dir, p, noIgnore)
	fmt.Fprintf(out, "%s edited; bundle valid\n", p)
	return nil
}

// replaceFile writes content over the file at abs in one step: it writes a
// temporary file beside it and renames it into place, so a reader never sees a
// half-written node. The file keeps its permission bits. The temporary name
// starts with "." so a concurrent bundle load never reads it (a dot-path is not
// part of a bundle).
func replaceFile(abs string, content []byte) error {
	fi, err := os.Stat(abs)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(abs), "."+filepath.Base(abs)+".okfctl-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(fi.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, abs)
}
