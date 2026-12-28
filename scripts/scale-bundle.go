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

//go:build ignore

// scale-bundle writes N copies of an OKF bundle under <dst>/c1 .. <dst>/cN so
// commands can be timed on a corpus N times the size of a real one, with every
// link still resolving.
//
// Each copy keeps the source tree as is, except:
//
//   - an absolute body link `](/x` becomes `](/cN/x`;
//   - an absolute path-field value (`resource`, `superseded_by`, `related`,
//     `path`, in block, list-item, or `{id: ..., resource: ...}` flow form,
//     quoted or not) `/x` becomes `/cN/x`;
//   - the frontmatter of cN/index.md is removed, so the copies read as plain
//     subdirectories of one bundle rooted at <dst>.
//
// Relative links need no rewrite: the tree under each cN is unchanged. The
// .okfctl/ cache directory is not copied.
//
// Usage:
//
//	go run scripts/scale-bundle.go -src ~/src/knowledge-base/bundles/knowledge -dst /tmp/kb4x -n 4
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	bodyLinkRe  = regexp.MustCompile(`\]\(/([^/])`)
	pathFieldRe = regexp.MustCompile(`(?m)((?:^\s*(?:- )?|[{,][ 	]*)(?:resource|superseded_by|related|path):[ 	]*["']?)/([^/])`)
)

func main() {
	src := flag.String("src", "", "source bundle root")
	dst := flag.String("dst", "", "destination root (must not exist)")
	n := flag.Int("n", 4, "number of copies")
	flag.Parse()
	if *src == "" || *dst == "" || *n < 1 {
		flag.Usage()
		os.Exit(2)
	}
	if _, err := os.Stat(*dst); err == nil {
		fmt.Fprintf(os.Stderr, "scale-bundle: %s already exists\n", *dst)
		os.Exit(1)
	}
	files := 0
	for i := 1; i <= *n; i++ {
		c, err := copyTree(*src, filepath.Join(*dst, fmt.Sprintf("c%d", i)), fmt.Sprintf("c%d", i))
		if err != nil {
			fmt.Fprintln(os.Stderr, "scale-bundle:", err)
			os.Exit(1)
		}
		files += c
	}
	fmt.Printf("wrote %d files in %d copies under %s\n", files, *n, *dst)
}

func copyTree(src, dst, prefix string) (int, error) {
	count := 0
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".okfctl" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(p, ".md") {
			data = rewrite(data, prefix)
			if rel == "index.md" {
				data = stripFrontmatter(data)
			}
		}
		count++
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	return count, err
}

func rewrite(data []byte, prefix string) []byte {
	data = bodyLinkRe.ReplaceAll(data, []byte("](/"+prefix+"/$1"))
	return pathFieldRe.ReplaceAll(data, []byte("${1}/"+prefix+"/$2"))
}

func stripFrontmatter(data []byte) []byte {
	if !bytes.HasPrefix(data, []byte("---\n")) {
		return data
	}
	end := bytes.Index(data[4:], []byte("\n---\n"))
	if end < 0 {
		return data
	}
	return bytes.TrimLeft(data[4+end+5:], "\n")
}
