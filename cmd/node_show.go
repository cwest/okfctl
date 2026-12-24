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
	"math"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/cwest/okfctl/internal/envelope"
	"github.com/cwest/okfctl/internal/okf"
)

// nodeShowData is what `node show --format json` prints as data: one concept
// node's path, type, frontmatter, and body.
type nodeShowData struct {
	// Path is the node's bundle-relative path, with the .md suffix.
	Path string `json:"path"`
	// Type is the frontmatter type value.
	Type string `json:"type"`
	// Frontmatter is every frontmatter key as okfctl reads it, after the
	// consumer rules for absent, empty, and single-item values.
	Frontmatter map[string]any `json:"frontmatter"`
	// Body is the Markdown after the frontmatter block, exactly as written.
	Body string `json:"body"`
}

// nodeShowPayload builds the data member for one loaded node.
func nodeShowPayload(n *okf.Node) nodeShowData {
	return nodeShowData{Path: n.Path, Type: n.Type(), Frontmatter: frontmatterJSON(n.Frontmatter), Body: n.Body}
}

// resolveNodeArg turns a node argument into a bundle-relative key, or refuses
// it before anything is read. OKF v0.3 section 3.2 rule 5 and section 11.2:
// a consumer reads only files under the bundle root, so an absolute path and
// one that climbs out of the root are refused here. A path that reaches out
// through a symlink is refused after the load, by outsideThroughSymlink.
func resolveNodeArg(arg string) (string, error) {
	slashed := filepath.ToSlash(arg)
	if filepath.IsAbs(arg) || strings.HasPrefix(slashed, "/") || filepath.VolumeName(arg) != "" {
		return "", outsideBundle(arg)
	}
	clean := path.Clean(slashed)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", outsideBundle(arg)
	}
	if clean == "." {
		// The root itself names no node; key on the argument as written so
		// the not-found message reads ".md", not "..md".
		return withMD(slashed), nil
	}
	return withMD(clean), nil
}

// outsideThroughSymlink reports whether key is, or lies under, a symlink the
// loader found leading out of the bundle root and did not read.
func outsideThroughSymlink(b *okf.Bundle, key string) bool {
	for _, s := range b.EscapedSymlinks {
		if key == s || strings.HasPrefix(key, s+"/") {
			return true
		}
	}
	return false
}

func outsideBundle(arg string) error {
	return envelope.WithCode(envelope.CodePathOutsideBundle, arg,
		fmt.Errorf("path is outside the bundle root, so okfctl does not read it: %s", arg))
}

// frontmatterJSON copies decoded YAML frontmatter into values encoding/json
// writes without error or loss of meaning. It never returns nil, so a node
// with no frontmatter keys prints {}.
//
//   - A YAML timestamp becomes the text YAML reads it from: a date
//     (2027-02-28, which YAML reads as midnight UTC) stays a date, and any
//     other instant is RFC 3339 in the offset it was written with. A value
//     written as midnight UTC in full (2027-02-28T00:00:00Z) is the same
//     instant as the date and prints as the date.
//   - .nan, .inf, and -.inf, which JSON can't spell, keep their YAML text.
//   - A mapping key YAML read as a number or a boolean becomes its text.
func frontmatterJSON(fm map[string]any) map[string]any {
	out := make(map[string]any, len(fm))
	for k, v := range fm {
		out[k] = yamlValueJSON(v)
	}
	return out
}

func yamlValueJSON(v any) any {
	switch t := v.(type) {
	case time.Time:
		if t.Location() == time.UTC && t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0 {
			return t.Format(time.DateOnly)
		}
		return t.Format(time.RFC3339Nano)
	case float64:
		switch {
		case math.IsNaN(t):
			return ".nan"
		case math.IsInf(t, 1):
			return ".inf"
		case math.IsInf(t, -1):
			return "-.inf"
		}
		return t
	case map[string]any:
		return frontmatterJSON(t)
	case map[any]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[fmt.Sprint(k)] = yamlValueJSON(e)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = yamlValueJSON(e)
		}
		return out
	}
	return v
}
