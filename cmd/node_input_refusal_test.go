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
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bundleSums maps every file under dir to its SHA-256, so a test can prove a
// refused command left the whole bundle byte-identical, not just the node.
func bundleSums(t *testing.T, dir string) map[string]string {
	t.Helper()
	sums := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		h := sha256.Sum256(b)
		sums[p] = hex.EncodeToString(h[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return sums
}

func assertSameSums(t *testing.T, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("file count changed: %d -> %d", len(before), len(after))
	}
	for p, s := range before {
		if after[p] != s {
			t.Fatalf("%s changed", p)
		}
	}
}

// #321: a dotted --set key is not a nested path. Written as-is it becomes a
// literal top-level key no reader looks at (OKF v0.3 §4), so it is refused
// with the cause, and the bundle stays byte-identical.
func TestNodeEdit_SetDottedKeyRefused(t *testing.T) {
	for _, set := range []string{"provenance.author=x", "generated.at=2026-01-01T00:00:00Z", ".x=y", "x.=y"} {
		t.Run(set, func(t *testing.T) {
			dir, _ := editFixture(t)
			before := bundleSums(t, dir)
			out, err := runOKF(t, "node", "edit", "oak", "--set", set, "--bundle", dir)
			if err == nil {
				t.Fatalf("--set %s should be refused; out=%s", set, out)
			}
			msg := err.Error()
			if !strings.Contains(msg, "top-level") || !strings.Contains(msg, "editor") {
				t.Fatalf("refusal does not name the cause: %q", msg)
			}
			assertSameSums(t, before, bundleSums(t, dir))
		})
	}
}

// bodyWithFence is a --body-file whose first line opens its own frontmatter.
// Embedded in the body it would be a second YAML block that readers never
// parse (only the leading block is frontmatter, OKF v0.3 §4).
var bodyWithFence = map[string]string{
	"LF":        "---\ntitle: Oak\n---\n\n# Oak\n\nbody\n",
	"CRLF":      "---\r\ntitle: Oak\r\n---\r\n\r\n# Oak\r\n",
	"fenceOnly": "---",
}

func assertFenceRefusal(t *testing.T, err error, out string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected a refusal; out=%s", out)
	}
	msg := err.Error()
	if !strings.Contains(msg, "frontmatter") || !strings.Contains(msg, "--set") {
		t.Fatalf("refusal does not name the cause: %q", msg)
	}
}

func TestNodeEdit_BodyFileWithFrontmatterRefused(t *testing.T) {
	for name, body := range bodyWithFence {
		for _, viaStdin := range []bool{true, false} {
			t.Run(name+map[bool]string{true: "/stdin", false: "/file"}[viaStdin], func(t *testing.T) {
				dir, _ := editFixture(t)
				marker := failingEditor(t, t.TempDir())
				before := bundleSums(t, dir)
				arg := "-"
				if !viaStdin {
					arg = filepath.Join(t.TempDir(), "b.md")
					if err := os.WriteFile(arg, []byte(body), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				out, err := runOKFStdin(t, body, "node", "edit", "oak", "--body-file", arg, "--set", "status=draft", "--bundle", dir)
				assertFenceRefusal(t, err, out)
				assertSameSums(t, before, bundleSums(t, dir))
				mustNotExist(t, marker, "no editor may run")
			})
		}
	}
}

func TestNodeNew_BodyFileWithFrontmatterRefused(t *testing.T) {
	for name, body := range bodyWithFence {
		t.Run(name, func(t *testing.T) {
			dir := initBundle(t)
			before := bundleSums(t, dir)
			out, err := runOKFStdin(t, body, "node", "new", "wine/oak", "--type", "Concept", "--body-file", "-", "--bundle", dir)
			assertFenceRefusal(t, err, out)
			assertSameSums(t, before, bundleSums(t, dir))
			mustNotExist(t, filepath.Join(dir, "wine"), "a refused new must not create directories")
		})
	}
}

// Negative controls: a `---` horizontal rule after the first line, and a first
// line that only starts with `---`, are ordinary body text and still succeed.
func TestBodyFile_HorizontalRuleAfterFirstLineAllowed(t *testing.T) {
	for _, body := range []string{"# Oak\n\n---\n\nmore\n", "--- not a fence\n\nbody\n", "\n---\n\nbody\n"} {
		t.Run(strings.ReplaceAll(body, "\n", `\n`), func(t *testing.T) {
			dir, node := editFixture(t)
			if out, err := runOKFStdin(t, body, "node", "edit", "oak", "--body-file", "-", "--bundle", dir); err != nil {
				t.Fatalf("edit: %v\n%s", err, out)
			}
			if _, got := parsedNode(t, node); got != body {
				t.Fatalf("body = %q, want %q", got, body)
			}
			if out, err := runOKFStdin(t, body, "node", "new", "elm", "--type", "Concept", "--body-file", "-", "--bundle", dir); err != nil {
				t.Fatalf("new: %v\n%s", err, out)
			}
			assertBundleHealthy(t, dir)
		})
	}
}

// Controls named in #321: plain top-level --set keys still go through.
func TestNodeEdit_SetTopLevelControlsStillSucceed(t *testing.T) {
	dir, node := editFixture(t)
	if out, err := runOKF(t, "node", "edit", "oak", "--set", "status=draft", "--set", "tags=a,b", "--set", "sources=https://example.com/oak", "--bundle", dir); err != nil {
		t.Fatalf("controls: %v\n%s", err, out)
	}
	fm, _ := parsedNode(t, node)
	if fm["status"] != "draft" {
		t.Fatalf("frontmatter = %#v", fm)
	}
	assertBundleHealthy(t, dir)
}
