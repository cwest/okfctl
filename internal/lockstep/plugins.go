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

package lockstep

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"github.com/cwest/okfctl/internal/refdocs"
)

const (
	pluginsGuide   = "docs/guides/plugins.md"
	prepareContent = "site/scripts/prepare-content.mjs"
	bundledHeading = "## Bundled plugins"
)

// MissingPluginDocs returns one finding per gap between the binaries a release
// ships (read from the goreleaser config) and what okfctl.dev documents. Every
// shipped binary other than okfctl is a bundled plugin and needs all three:
//
//   - a generated reference page at docs/commands/<binary>.md,
//   - that page published by the site (an entry in prepare-content.mjs), and
//   - an entry under "## Bundled plugins" in docs/guides/plugins.md that links
//     to the reference page.
//
// fsys is rooted at the repository. A nil, empty result means the site
// documents every bundled plugin.
func MissingPluginDocs(goreleaserYAML []byte, fsys fs.FS) ([]string, error) {
	bins, err := refdocs.ShippedBinaries(goreleaserYAML)
	if err != nil {
		return nil, err
	}
	prep, _ := fs.ReadFile(fsys, prepareContent)
	guide, _ := fs.ReadFile(fsys, pluginsGuide)
	section := bundledSection(string(guide))

	var out []string
	for _, bin := range bins {
		if bin == refdocs.Core {
			continue
		}
		ref := refdocs.Path(bin)
		if _, err := fs.Stat(fsys, ref); err != nil {
			out = append(out, fmt.Sprintf("%s: no reference page at %s (run: go run ./cmd/gendocs)", bin, ref))
		}
		srcRe := regexp.MustCompile(`src:\s*"` + regexp.QuoteMeta(strings.TrimPrefix(ref, "docs/")) + `"`)
		if !srcRe.Match(prep) {
			out = append(out, fmt.Sprintf("%s: reference page %s is not published by %s", bin, ref, prepareContent))
		}
		link := "../commands/" + bin + ".md"
		if !strings.Contains(section, "]("+link+")") && !strings.Contains(section, "]("+link+"#") {
			out = append(out, fmt.Sprintf("%s: no entry under %q in %s linking %s", bin, bundledHeading, pluginsGuide, link))
		}
	}
	return out, nil
}

// bundledSection returns the body of the "## Bundled plugins" section: the
// lines after that heading up to the next level-2 (or higher) heading.
func bundledSection(md string) string {
	lines := strings.Split(md, "\n")
	var b strings.Builder
	in := false
	for _, ln := range lines {
		if strings.HasPrefix(ln, "# ") || strings.HasPrefix(ln, "## ") {
			in = strings.TrimSpace(ln) == bundledHeading
			continue
		}
		if in {
			b.WriteString(ln)
			b.WriteString("\n")
		}
	}
	return b.String()
}
