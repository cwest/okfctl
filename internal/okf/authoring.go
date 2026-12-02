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
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// NewNode creates a conformant concept node at relPath (bundle-relative) with a
// required non-empty type (PRD §7.2). It refuses an empty type and refuses to
// overwrite an existing file. Frontmatter is YAML-marshaled (never concatenated)
// so a type/title containing newlines or YAML metacharacters is safely quoted
// and cannot inject additional frontmatter keys. Returns the absolute path written.
//
// NewNode is the no-template path: it delegates to NewNodeFromTemplate with an
// empty template, so both paths share one containment/marshal/write mechanism.
func NewNode(root, relPath, typ, title string) (string, error) {
	return NewNodeFromTemplate(root, relPath, typ, title, Template{})
}

// NewNodeFromTemplate creates a node conformant to both the spec floor and a
// governing type template (PRD §9.3). Beyond the required type + title, it stubs
// the template's required fields (with a "TODO" placeholder so the node starts
// free of template drift) and recommended fields (empty), and lays down its
// body_sections as empty `## ` headings. An empty Template scaffolds nothing —
// that is the plain NewNode path. Existing-file, containment, and empty-type
// refusals apply. Returns the absolute path written.
func NewNodeFromTemplate(root, relPath, typ, title string, t Template) (string, error) {
	abs, content, err := RenderNewNode(root, relPath, typ, title, t, nil)
	if err != nil {
		return "", err
	}
	if err := WriteNewNode(abs, content); err != nil {
		return "", err
	}
	return abs, nil
}

// WriteNewNode writes the bytes RenderNewNode built, creating the node's
// directory. It never overwrites: O_EXCL makes the existence check and the
// create one step, so a file that appeared after RenderNewNode looked is kept.
func WriteNewNode(abs string, content []byte) error {
	// Bundle directories hold shareable knowledge documents committed to git and
	// read by others; 0o755 is the intended, conventional mode for content dirs.
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil { //nolint:gosec // G301: shareable bundle content dir
		return err
	}
	// A bundle node is a shareable knowledge document (committed to git, read by
	// others); 0o644 is the intended, conventional mode for content files.
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // G302/G304: shareable bundle content file at a contained path
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("node already exists: %s", abs)
		}
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// RenderNewNode builds the bytes NewNodeFromTemplate writes, without touching
// disk, and returns them with the absolute path they belong at. It applies the
// same refusals: an empty type, a dot-path, a path escaping the bundle root, an
// existing file. A nil body gives the default skeleton, a `# <title>` heading
// plus the template's body_sections. A non-nil body replaces that whole
// skeleton, heading included, verbatim; the template's frontmatter fields still
// apply. An empty body gives a node that is frontmatter only.
func RenderNewNode(root, relPath, typ, title string, t Template, body *string) (string, []byte, error) {
	if strings.TrimSpace(typ) == "" {
		return "", nil, fmt.Errorf("type is required and must be non-empty (OKF spec, \"Frontmatter\")")
	}
	if !strings.HasSuffix(relPath, ".md") {
		relPath += ".md"
	}
	if IsDotPath(filepath.ToSlash(filepath.Clean(relPath))) {
		return "", nil, fmt.Errorf("node path is not part of the bundle: %s (a file or directory name starting with \".\" is not part of a bundle)", relPath)
	}
	abs := filepath.Join(root, filepath.FromSlash(relPath))
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", nil, err
	}
	absAbs, err := filepath.Abs(abs)
	if err != nil {
		return "", nil, err
	}
	rel, err := filepath.Rel(rootAbs, absAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", nil, fmt.Errorf("node path escapes the bundle root: %s", relPath)
	}
	if _, err := os.Stat(abs); err == nil {
		return "", nil, fmt.Errorf("node already exists: %s", relPath)
	}

	fm := &yaml.Node{Kind: yaml.MappingNode}
	appendKV := func(key, val string) {
		fm.Content = append(fm.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: key},
			&yaml.Node{Kind: yaml.ScalarNode, Value: val},
		)
	}
	appendKV("type", typ)
	if strings.TrimSpace(title) != "" {
		appendKV("title", title)
	}
	// Stamp created + modified at birth (both equal), so a node authored through
	// okfctl starts life with an accurate, computed timestamp rather than a
	// hand-maintained one. created is immutable from here on; modified advances
	// on every subsequent okfctl write. Stamped in the author's LOCAL offset (via
	// stampValue) so the recorded calendar day matches git's author-local commit
	// day — see timestamps.go/nowUTC for why UTC here trips the drift check.
	birth := stampValue(nowUTC())
	appendKV("created", birth)
	appendKV("modified", birth)
	// Stub the template's fields. Required fields get a "TODO" placeholder so the
	// node starts life free of template drift (PRD §9.3: "conformant to both the spec
	// floor and the team's convention") while still signalling the author what to
	// fill in; recommended fields are stubbed empty (they are advisory, never
	// drift). Skip keys already written (type, title).
	required := map[string]bool{}
	for _, key := range t.RequiredFields {
		required[key] = true
	}
	fields, sections := TemplateScaffold(t)
	written := map[string]bool{"type": true, "title": true, "created": true, "modified": true}
	for _, key := range fields {
		if written[key] {
			continue
		}
		val := ""
		if required[key] {
			val = "TODO"
		}
		appendKV(key, val)
		written[key] = true
	}
	fmBytes, err := yaml.Marshal(fm)
	if err != nil {
		return "", nil, fmt.Errorf("marshal frontmatter: %w", err)
	}

	heading := title
	if strings.TrimSpace(heading) == "" {
		heading = strings.TrimSuffix(filepath.Base(relPath), ".md")
	}
	if i := strings.IndexByte(heading, '\n'); i >= 0 {
		heading = heading[:i]
	}

	var sb strings.Builder
	sb.WriteString("---\n")
	sb.Write(fmBytes)
	sb.WriteString("---\n")
	if body != nil {
		if *body != "" {
			sb.WriteString("\n" + *body)
		}
		return abs, []byte(sb.String()), nil
	}
	sb.WriteString("\n# " + heading + "\n")
	for _, section := range sections {
		sb.WriteString("\n## " + section + "\n")
	}
	return abs, []byte(sb.String()), nil
}
