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
	"fmt"
	"path/filepath"
	"strings"
)

// BundleName is the name a consumer shows for the bundle: the `title` the
// bundle-root index.md declares (OKF v0.3 §8.1, "a display name for the
// bundle"), or, when it declares none, the base name of the bundle directory.
// Whitespace in a title collapses to single spaces so the name fits one line.
// A title that is not a scalar, or is blank, counts as no title. A nested
// index.md never names the bundle: §8.1 bundle metadata is bundle-root only.
func BundleName(b *Bundle) string {
	if t := declaredBundleTitle(b); t != "" {
		return t
	}
	root := b.Root
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	return filepath.Base(filepath.Clean(root))
}

func declaredBundleTitle(b *Bundle) string {
	idx, ok := b.Reserved["index.md"]
	if !ok || idx == nil || idx.Frontmatter == nil {
		return ""
	}
	var s string
	switch v := idx.Frontmatter["title"].(type) {
	case string:
		s = v
	case int, int64, uint64, float64, bool:
		s = fmt.Sprint(v)
	default:
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}
