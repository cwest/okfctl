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
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

const skillCurrent = `---
name: using-okfctl
version: 1.0.0
metadata:
  okfctl:
    version: "0.11.0"
---

# Using okfctl

This skill documents okfctl 0.11.0. Copy skills from the v0.11.0 tag.
`

// A skill that names the current release, in its metadata and its body,
// passes. The skill's own version (1.0.0) is not an okfctl version.
func TestSkillVersionDrift_CurrentPasses(t *testing.T) {
	fsys := fstest.MapFS{"skills/using-okfctl/SKILL.md": {Data: []byte(skillCurrent)}}
	got, err := SkillVersionDrift(fsys, []string{"0.11.0"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("SkillVersionDrift = %v, want none", got)
	}
}

// After a release, a skill still naming the last one fails, in the metadata
// key and in the body, so release prep has to move both.
func TestSkillVersionDrift_OldReleaseFails(t *testing.T) {
	fsys := fstest.MapFS{"skills/using-okfctl/SKILL.md": {Data: []byte(skillCurrent)}}
	got, err := SkillVersionDrift(fsys, []string{"0.12.0"})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		`skills/using-okfctl/SKILL.md: metadata.okfctl.version "0.11.0" is not the current release (0.12.0)`,
		"skills/using-okfctl/SKILL.md:11: okfctl version 0.11.0 is not the current release (0.12.0)",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("SkillVersionDrift = %v, want it to contain %q", got, want)
		}
	}
}

// A skill with no metadata.okfctl.version is not checked: only the skills
// that say which release they document are held to it.
func TestSkillVersionDrift_UndeclaredIsSkipped(t *testing.T) {
	fsys := fstest.MapFS{"skills/okf-authoring/SKILL.md": {Data: []byte("---\nname: okf-authoring\nversion: 2.0.0\n---\n\nokfctl 0.1.0 did this.\n")}}
	got, err := SkillVersionDrift(fsys, []string{"0.12.0"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("SkillVersionDrift = %v, want none", got)
	}
}

// The shipped skills that declare a release name the current one.
func TestSkillVersionDrift_RealRepo(t *testing.T) {
	cl, err := os.ReadFile(repoRoot + "/CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	current, err := CurrentVersions(cl, repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	got, err := SkillVersionDrift(os.DirFS(repoRoot), current)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got {
		t.Error(f)
	}
	// The router skills declare a release; if none is found the check is
	// reading nothing.
	declared, err := skillsDeclaringVersion(os.DirFS(repoRoot))
	if err != nil {
		t.Fatal(err)
	}
	if len(declared) < 2 {
		t.Fatalf("skills declaring metadata.okfctl.version = %v, want at least using-okfctl and auditing-okfctl", declared)
	}
}
