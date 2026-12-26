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
	"io/fs"
	"path/filepath"
)

// walkEvent says what walkBundle decided about one path under the root.
type walkEvent int

const (
	// walkMarkdown is a .md file Load reads: a reserved file (§3.1) or a
	// candidate concept (§3.2 rules 1-2).
	walkMarkdown walkEvent = iota
	// walkAsset is a non-.md file (§3.2 rule 3): never read, but a possible
	// link or path-field target, so its existence matters.
	walkAsset
	// walkDir is a directory the walk descends.
	walkDir
	// walkSkippedDir is a directory pruned by DefaultSkipDirs.
	walkSkippedDir
	// walkEscaped is a symlink that resolves outside the root (§3.2 rule 5,
	// §11.2): a .md file or a directory, not read.
	walkEscaped
)

// walkEntry is one path walkBundle reports.
type walkEntry struct {
	event walkEvent
	rel   string // bundle-relative slash path
	path  string // the path as walked (root joined with rel)
	kind  FileKind
	d     fs.DirEntry
}

// walkBundle is the one bundle walk: it applies every scope rule Load applies
// (§3.2 classification, dot-path exclusion, DefaultSkipDirs, symlinks out of
// the root) and reports each path it keeps or deliberately drops. Load builds
// the bundle from it and Fingerprint hashes it, so the two can never disagree
// about which files make up the bundle.
func walkBundle(root, realRoot string, cfg loadConfig, visit func(walkEntry) error) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			// The bundle root is never a dot-path or skip candidate, even if its
			// own base name matches: rules apply to names under the root.
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		kind := ClassifyPath(rel)
		if kind == KindExcluded {
			// §3.2 rule 4: a dot-path is not part of the bundle.
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		e := walkEntry{rel: rel, path: p, kind: kind, d: d}
		// WalkDir never descends a symlinked directory, so a symlink entry is
		// the only way a walked path can leave the root. Resolve it and skip
		// it when it lands outside. Only entries Load would otherwise act on
		// are recorded: .md files and directories (assets are never read).
		if d.Type()&fs.ModeSymlink != 0 {
			if out, isDir := symlinkEscapes(realRoot, p); out && (isDir || kind != KindAsset) {
				e.event = walkEscaped
				return visit(e)
			}
		}
		if d.IsDir() {
			// Prune vendored/derived subtrees before descending.
			if !cfg.noIgnore && DefaultSkipDirs[d.Name()] {
				e.event = walkSkippedDir
				if err := visit(e); err != nil {
					return err
				}
				return fs.SkipDir
			}
			e.event = walkDir
			return visit(e)
		}
		if kind == KindAsset {
			e.event = walkAsset
			return visit(e)
		}
		e.event = walkMarkdown
		return visit(e)
	})
}

// sidecarEscapes reports whether the bundle-root .okf sidecar is a symlink out
// of the root, the one file Load reads outside the walk.
func sidecarEscapes(root, realRoot string) bool {
	out, _ := symlinkEscapes(realRoot, filepath.Join(root, ".okf"))
	return out
}
