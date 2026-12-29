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
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"sort"

	"gopkg.in/yaml.v3"
)

// skillMeta is the part of a SKILL.md frontmatter this check reads:
// metadata.okfctl.version, the okfctl release the skill documents.
type skillMeta struct {
	Metadata struct {
		OKFctl struct {
			Version string `yaml:"version"`
		} `yaml:"okfctl"`
	} `yaml:"metadata"`
}

// splitFrontmatter returns a SKILL.md's frontmatter, the body, and the line
// number the body starts on. A file with no frontmatter returns nil.
func splitFrontmatter(data []byte) (fm []byte, body []byte, bodyLine int) {
	if !bytes.HasPrefix(data, []byte("---\n")) {
		return nil, data, 1
	}
	rest := data[4:]
	end := bytes.Index(rest, []byte("\n---\n"))
	if end < 0 {
		return nil, data, 1
	}
	fm = rest[:end+1]
	body = rest[end+5:]
	return fm, body, bytes.Count(data[:4+end+5], []byte("\n")) + 1
}

// skillsDeclaringVersion maps each skills/*/SKILL.md that declares
// metadata.okfctl.version to the version it declares.
func skillsDeclaringVersion(fsys fs.FS) (map[string]string, error) {
	paths, err := fs.Glob(fsys, "skills/*/SKILL.md")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, p := range paths {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		fm, _, _ := splitFrontmatter(data)
		if fm == nil {
			continue
		}
		var m skillMeta
		if err := yaml.Unmarshal(fm, &m); err != nil {
			return nil, fmt.Errorf("%s: frontmatter: %w", p, err)
		}
		if m.Metadata.OKFctl.Version != "" {
			out[p] = m.Metadata.OKFctl.Version
		}
	}
	return out, nil
}

// SkillVersionDrift checks the skills that say which okfctl release they
// document (metadata.okfctl.version). The using-okfctl skill tells an agent to
// compare that version with `okfctl version`, and the auditing-okfctl skill
// compares installed skills with the copies at the release's tag, so a skill
// still naming the last release after a new one sends both astray. Each such
// skill's declared version, and every okfctl version in its body, must be one
// of current (see CurrentVersions). Release prep moves them with the
// CHANGELOG.
func SkillVersionDrift(fsys fs.FS, current []string) ([]string, error) {
	declared, err := skillsDeclaringVersion(fsys)
	if err != nil {
		return nil, err
	}
	ok := map[string]bool{}
	for _, v := range current {
		ok[v] = true
	}
	paths := make([]string, 0, len(declared))
	for p := range declared {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out []string
	for _, p := range paths {
		if v := declared[p]; !ok[v] {
			out = append(out, fmt.Sprintf("%s: metadata.okfctl.version %q is not the current release (%s)", p, v, current[0]))
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		_, body, line := splitFrontmatter(data)
		sc := bufio.NewScanner(bytes.NewReader(body))
		for n := line; sc.Scan(); n++ {
			for _, m := range VersionStrings(sc.Text()) {
				if !ok[m.Version] {
					out = append(out, fmt.Sprintf("%s:%d: okfctl version %s is not the current release (%s)", p, n, m.Version, current[0]))
				}
			}
		}
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
	}
	return out, nil
}
