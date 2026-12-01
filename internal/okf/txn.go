// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package okf

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Filesystem seams for the multi-file writers (ApplyMove, PromoteApply), so a
// test can inject a failure at any step and prove the rollback.
var (
	fsWriteFile = os.WriteFile
	fsRemove    = os.Remove
	fsRename    = os.Rename
)

type changeKind int

const (
	changeModified   changeKind = iota // file existed; orig holds its bytes
	changeCreated                      // file did not exist before
	changeRemoved                      // file existed and was removed
	changeCreatedDir                   // directory did not exist before
)

type change struct {
	rel  string // bundle-relative, slash-separated
	kind changeKind
	orig []byte
	mode fs.FileMode
}

// journal records every on-disk change a multi-file operation makes, so a
// failure part-way through can put the bundle back the way it was.
type journal struct {
	root    string
	changes []change
}

func (j *journal) abs(rel string) string {
	return filepath.Join(j.root, filepath.FromSlash(rel))
}

// write replaces (or creates) rel with data, snapshotting the original first.
func (j *journal) write(rel string, data []byte) error {
	abs := j.abs(rel)
	c := change{rel: rel, kind: changeCreated, mode: 0o644}
	if fi, err := os.Stat(abs); err == nil {
		orig, err := os.ReadFile(abs) //nolint:gosec // G304: a node in the user's own bundle
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		c = change{rel: rel, kind: changeModified, orig: orig, mode: fi.Mode().Perm()}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat %s: %w", rel, err)
	}
	j.changes = append(j.changes, c)
	if err := fsWriteFile(abs, data, 0o644); err != nil {
		// Keep the entry only if the failed write actually changed the file
		// (e.g. truncated it), so the rollback restores it.
		if j.unchanged(c) {
			j.changes = j.changes[:len(j.changes)-1]
		}
		return fmt.Errorf("write %s: %w", rel, err)
	}
	return nil
}

// unchanged reports whether c's file is still in its pre-change state.
func (j *journal) unchanged(c change) bool {
	cur, err := os.ReadFile(j.abs(c.rel)) //nolint:gosec // G304: a node in the user's own bundle
	if c.kind == changeCreated {
		return os.IsNotExist(err)
	}
	return err == nil && bytes.Equal(cur, c.orig)
}

// remove deletes rel, snapshotting its bytes and mode first.
func (j *journal) remove(rel string) error {
	abs := j.abs(rel)
	fi, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("stat %s: %w", rel, err)
	}
	orig, err := os.ReadFile(abs) //nolint:gosec // G304: a node in the user's own bundle
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	if err := fsRemove(abs); err != nil {
		return fmt.Errorf("remove %s: %w", rel, err)
	}
	j.changes = append(j.changes, change{rel: rel, kind: changeRemoved, orig: orig, mode: fi.Mode().Perm()})
	return nil
}

// mkdirAll creates relDir and any missing parents, recording each directory it
// creates so a rollback can remove them again.
func (j *journal) mkdirAll(relDir string) error {
	var missing []string
	for d := relDir; d != "." && d != "/" && d != ""; d = filepath.ToSlash(filepath.Dir(d)) {
		if _, err := os.Stat(j.abs(d)); err == nil {
			break
		}
		missing = append(missing, d)
	}
	// Bundle directories hold shareable knowledge documents; 0o755 is intended.
	if err := os.MkdirAll(j.abs(relDir), 0o755); err != nil { //nolint:gosec // G301: shareable bundle content dir
		return fmt.Errorf("mkdir for %s: %w", relDir, err)
	}
	for i := len(missing) - 1; i >= 0; i-- { // shallowest first; rollback reverses
		j.changes = append(j.changes, change{rel: missing[i], kind: changeCreatedDir})
	}
	return nil
}

// rollback undoes every recorded change, newest first, and returns cause. If
// any undo fails, the returned error also names every path left changed,
// each with the error that stopped its restore.
func (j *journal) rollback(cause error) error {
	var left []string
	for i := len(j.changes) - 1; i >= 0; i-- {
		c := j.changes[i]
		abs := j.abs(c.rel)
		var err error
		switch c.kind {
		case changeModified, changeRemoved:
			err = fsWriteFile(abs, c.orig, c.mode)
		case changeCreated, changeCreatedDir:
			if err = fsRemove(abs); os.IsNotExist(err) {
				err = nil
			}
		}
		if err != nil {
			left = append(left, fmt.Sprintf("%s (%v)", c.rel, err))
		}
	}
	j.changes = nil
	if len(left) == 0 {
		return cause
	}
	sort.Strings(left)
	return fmt.Errorf("%w; rollback incomplete, left changed: %s", cause, strings.Join(left, ", "))
}

// sortedEditKeys returns m's keys in sorted order, so a multi-file write touches
// files in a deterministic order (and a failure leaves a predictable subset).
func sortedEditKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
