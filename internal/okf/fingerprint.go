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
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// fingerprintEntry is one line of the fingerprint: a kind byte, the
// bundle-relative path, and for a file Load reads, its size and mtime.
type fingerprintEntry struct {
	kind  byte // 'm' Markdown read, 'a' asset, 'd' dir, 's' skipped dir, 'x' escaped, 'o' sidecar
	rel   string
	size  int64
	mtime int64
}

// Fingerprint is a cheap summary of a bundle as Load would see it on disk
// now: the same walk Load makes (walkBundle, so the same §3.2 scope, the same
// DefaultSkipDirs, the same symlink rule), recording every path's kind, and
// for each file Load reads (the .md files and the .okf sidecar) its size and
// modification time. It stats files and reads none.
//
// Two calls return the same string when nothing Load depends on has changed,
// and a different one when a read file's size or mtime moves or any path
// appears or disappears (assets and directories included, since the §6
// resolver consults them). An asset's bytes are never read, so editing one in
// place does not change the fingerprint; neither does anything under a
// dot-path or a skipped directory. opts must be the options the caller passes
// to Load.
func Fingerprint(root string, opts ...LoadOption) (string, error) {
	entries, err := fingerprintEntries(root, opts...)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	buf := make([]byte, 0, 256)
	for _, e := range entries {
		buf = buf[:0]
		buf = append(buf, e.kind, ' ')
		buf = append(buf, e.rel...)
		buf = append(buf, 0)
		buf = strconv.AppendInt(buf, e.size, 10)
		buf = append(buf, ' ')
		buf = strconv.AppendInt(buf, e.mtime, 10)
		buf = append(buf, '\n')
		h.Write(buf)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// fingerprintEntries lists the fingerprint's inputs in walk order (WalkDir is
// lexical, so the order is deterministic).
func fingerprintEntries(root string, opts ...LoadOption) ([]fingerprintEntry, error) {
	cfg := loadConfig{}
	for _, o := range opts {
		o(&cfg)
	}
	realRoot, err := resolvedRoot(root)
	if err != nil {
		return nil, err
	}
	var out []fingerprintEntry
	err = walkBundle(root, realRoot, cfg, func(e walkEntry) error {
		switch e.event {
		case walkMarkdown:
			fi, err := e.d.Info()
			if err != nil {
				return err
			}
			if e.d.Type()&fs.ModeSymlink != 0 {
				// An in-root symlink: Load reads the target, so watch it.
				if fi, err = os.Stat(e.path); err != nil {
					return err
				}
			}
			out = append(out, fingerprintEntry{kind: 'm', rel: e.rel, size: fi.Size(), mtime: fi.ModTime().UnixNano()})
		case walkAsset:
			out = append(out, fingerprintEntry{kind: 'a', rel: e.rel})
		case walkDir:
			out = append(out, fingerprintEntry{kind: 'd', rel: e.rel})
		case walkSkippedDir:
			out = append(out, fingerprintEntry{kind: 's', rel: e.rel})
		case walkEscaped:
			out = append(out, fingerprintEntry{kind: 'x', rel: e.rel})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The .okf sidecar is a dot-path the walk drops, but Load reads it for the
	// declared version (§12), so it is an input too.
	sidecar := filepath.Join(root, ".okf")
	if sidecarEscapes(root, realRoot) {
		out = append(out, fingerprintEntry{kind: 'x', rel: ".okf"})
	} else if fi, err := os.Stat(sidecar); err == nil {
		out = append(out, fingerprintEntry{kind: 'o', rel: ".okf", size: fi.Size(), mtime: fi.ModTime().UnixNano()})
	}
	return out, nil
}
