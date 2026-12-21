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
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// normalizeEOL folds CRLF to LF so a CRLF-checked-out reserved file (Windows
// with core.autocrlf=true) parses and compares identically to its LF form. It
// is the "normalize on read" half of okfctl's index line-ending policy: an
// index.md is normalized before regex matching (preservedSubdirDescriptions) and
// before the staleness comparison (IndexInSync), so a line-ending-only
// difference is never mistaken for content drift (issue #185). A lone CR not
// part of a CRLF pair is left alone — only the \r\n pair is folded.
func normalizeEOL(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

// usesCRLF reports whether a reserved file is dominantly CRLF: true only when
// EVERY line break in it is CRLF (every \n is preceded by \r). It is the
// "preserve on write" half of the policy — WriteIndex writes its render back in
// the ending the on-disk file already used, so an up-to-date CRLF index stays
// CRLF (zero churn, issue #185) while a new file or a mixed-ending file is
// written LF. The choice depends only on that one file, so it is deterministic
// on any machine. A file with no line break at all is not CRLF.
func usesCRLF(s string) bool {
	nl := strings.Count(s, "\n")
	if nl == 0 {
		return false
	}
	return strings.Count(s, "\r\n") == nl
}

// neighborhood returns the top-level directory of a bundle-relative slash path,
// or "" for a root-level node (rendered under a "(root)" group).
func neighborhood(rel string) string {
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}

// nodeTitle returns the node's title frontmatter, falling back to the file's
// base name (without .md) when absent.
func nodeTitle(n *Node) string {
	if t, ok := n.Frontmatter["title"].(string); ok && strings.TrimSpace(t) != "" {
		return t
	}
	return strings.TrimSuffix(path.Base(n.Path), ".md")
}

// nodeDescription returns the node's description frontmatter (OKF §8: entries
// SHOULD carry the linked concept's description), or "" when absent, blank, or
// not a scalar string. A multi-line description is flattened to its first line
// so an index entry stays a single well-formed bullet.
func nodeDescription(n *Node) string {
	v, ok := n.Frontmatter["description"]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

// indexDir returns the bundle-relative directory of a slash path ("" for a
// root-level file), matching the coordinate space IndexDirs / RenderDirIndex use.
func indexDir(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}

// dirTitle derives a human title for a directory that has no index.md of its
// own: the base name, first rune upper-cased. e.g. "wine/red" -> "Red",
// "über" -> "Über". The first rune, not the first byte, is converted so a
// multi-byte initial stays valid UTF-8.
func dirTitle(dir string) string {
	base := path.Base(dir)
	if base == "" || base == "." {
		return dir
	}
	r, size := utf8.DecodeRuneInString(base)
	return string(unicode.ToUpper(r)) + base[size:]
}

// IndexDirs returns the sorted bundle-relative directories that should carry an
// index.md (OKF §8: an index MAY appear in any directory and enumerates that
// directory's contents). A directory qualifies when it directly holds a concept
// node OR is an ancestor of a directory that does — exactly the set a reader
// traverses for progressive disclosure. The bundle root ("") is always included
// when the bundle has any concept node. Empty directories, and directories whose
// entire subtree has no concept, are excluded. This is the single source of
// truth shared by WriteIndex (build) and IndexInSync (check).
func IndexDirs(b *Bundle) []string {
	// The bundle root always carries an index (progressive disclosure starts at
	// the front door), even for an empty bundle.
	set := map[string]bool{"": true}
	// A skipped directory whose entry the existing index keeps (see
	// keptSkippedEntries) still counts as content under its parent, so the
	// parent and its ancestors keep their indexes under the default walk.
	for s := range keptSkippedEntries(b) {
		for d := indexDir(s); ; d = indexDir(d) {
			set[d] = true
			if d == "" {
				break
			}
		}
	}
	for p := range b.Nodes {
		// Add the node's own directory and every ancestor up to the root.
		d := indexDir(p)
		for {
			set[d] = true
			if d == "" {
				break
			}
			d = indexDir(d)
		}
	}
	dirs := make([]string, 0, len(set))
	for d := range set {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	return dirs
}

// childDirIndexTitleDesc resolves the title and description to render for a
// content-bearing child directory. When the child directory has its own
// index.md node on disk with a title/description frontmatter, those are used;
// otherwise the title falls back to a Title-cased directory name and the
// description is omitted. (Nested indexes carry no frontmatter per §8, so in
// practice this falls back to the derived title — but reading an existing
// index's frontmatter keeps the door open for a curator-authored one.)
func childDirIndexTitleDesc(b *Bundle, childDir string) (string, string) {
	if n, ok := b.Reserved[childDir+"/index.md"]; ok && n.Frontmatter != nil {
		title := dirTitle(childDir)
		if t, ok := n.Frontmatter["title"].(string); ok && strings.TrimSpace(t) != "" {
			title = strings.TrimSpace(t)
		}
		return title, nodeDescription(n)
	}
	return dirTitle(childDir), ""
}

// bundleRootOkfVersion resolves the okf_version to emit on the bundle-ROOT
// index frontmatter, per the marker-compatibility contract (OKF §12):
//
//  1. If the on-disk bundle-root index.md already declares okf_version, that
//     value is PRESERVED exactly (a curator-committed version is never bumped or
//     invented over).
//  2. Otherwise, if a .okf sidecar exists at the bundle root, its okf_version is
//     emitted (so a scaffolded bundle carries the marker its .okf pins).
//  3. Otherwise no marker is emitted — a bundle with neither an index-declared
//     key nor a .okf sidecar keeps the pre-existing behavior (no key).
//
// okf_version on the bundle-root index is the sole marker the OKF corpus loader
// uses to discover bundle roots, so `index build` must not drop it; this keeps
// okfctl's generated index compatible with that in-index marker convention while
// the .okf sidecar remains okfctl's own pin.
//
// The returned bool reports whether any marker should be emitted at all.
func bundleRootOkfVersion(b *Bundle) (string, bool) {
	if idx, ok := b.Reserved["index.md"]; ok {
		if v, ok := idx.Frontmatter["okf_version"]; ok {
			if s := strings.TrimSpace(scalarString(v)); s != "" {
				return s, true
			}
		}
	}
	if _, err := os.Stat(filepath.Join(b.Root, ".okf")); err == nil {
		if s := strings.TrimSpace(b.OkfVersion); s != "" {
			return s, true
		}
	}
	return "", false
}

// scalarString renders a YAML-decoded scalar frontmatter value as a string
// without Go's default map/struct formatting artifacts. okf_version is decoded
// as a string when quoted ("0.1") and may decode as a float or int when bare;
// %v gives a stable textual form for all scalar cases.
func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprintf("%v", t)
	}
}

// rootFrontmatter emits the bundle-root index frontmatter block (OKF v0.3
// §8.1). A nested index carries none (§8).
//
//  1. If the on-disk bundle-root index.md already has a frontmatter block, that
//     block is returned BYTE-FOR-BYTE: §8.1 says a producer that regenerates
//     index.md MUST keep the existing root frontmatter, and §4 says it SHOULD
//     NOT re-serialize values it did not change. The block is not merged with
//     the .okf sidecar — injecting a key would modify frontmatter okfctl does
//     not own. A block that fails to parse is kept too: dropping it would
//     destroy curator content, and validate already reports it. Line endings
//     are normalized to LF here because the render is
//     LF; WriteIndex restores CRLF for a CRLF file, so a CRLF block still
//     round-trips verbatim. A block with no final newline (the file ends at
//     the closing `---`) gets one line terminator so a rebuild is stable.
//  2. Otherwise an okf_version-only block is emitted when the
//     marker-compatibility contract says the key should be present (see
//     bundleRootOkfVersion), and "" otherwise. The value is quoted so the
//     marker is an unambiguous YAML string (§4, §8.1).
//
// `type: Index` is never emitted.
func rootFrontmatter(b *Bundle) string {
	if idx, ok := b.Reserved["index.md"]; ok && idx != nil && idx.RawFrontmatter != "" {
		raw := normalizeEOL(idx.RawFrontmatter)
		// A file that ends right after the closing `---` yields a block with
		// no line terminator. Terminate it before the blank separator line so
		// the render is a fixed point: the rebuilt file reloads to the same
		// block plus "\n", and index check stays clean after index build.
		if !strings.HasSuffix(raw, "\n") {
			raw += "\n"
		}
		return raw + "\n"
	}
	if v, ok := bundleRootOkfVersion(b); ok {
		return fmt.Sprintf("---\nokf_version: %q\n---\n\n", v)
	}
	return ""
}

// dirHeading returns the top `# ` heading for a directory's index. The root
// index defaults to "Knowledge Base"; a nested index is titled after its own
// directory (Title-cased base name). For the bundle root this is only the
// FALLBACK — see rootHeading, which preserves a curator-authored on-disk title.
func dirHeading(dir string) string {
	if dir == "" {
		return "# Knowledge Base\n"
	}
	return "# " + dirTitle(dir) + "\n"
}

// h1Re matches the first ATX H1 line (`# Title`) of an index body, capturing the
// title text. Setext headings and deeper levels are not the bundle title.
var h1Re = regexp.MustCompile(`(?m)^# (.+?)\s*$`)

// rootHeading returns the top `# ` heading for the bundle-root index. The §8
// section heading text is a human-facing title the producer owns, not a literal
// the tool may mandate — so an on-disk root index.md's existing H1 is PRESERVED
// verbatim, and the generic `# Knowledge Base` default (dirHeading("")) is only
// the FALLBACK for a bundle with no root index yet.
//
// This is what makes `index build`/`index check` safe when a neighborhood
// sub-directory is passed as the bundle arg (it loads as the root ""): its own
// `# Domains` title survives instead of being silently rewritten to
// `# Knowledge Base`. A first build on a fresh bundle, and the real corpus whose
// root is already `# Knowledge Base`, both stay byte-identical.
func rootHeading(b *Bundle) string {
	if idx, ok := b.Reserved["index.md"]; ok && idx != nil {
		if m := h1Re.FindStringSubmatch(normalizeEOL(idx.Body)); m != nil {
			if title := strings.TrimSpace(m[1]); title != "" {
				return "# " + title + "\n"
			}
		}
	}
	return dirHeading("")
}

// childDirsOf returns the sorted immediate content-bearing child directories of
// dir, derived from IndexDirs (the single source of truth for which directories
// carry an index). A child is "immediate" when its parent directory is dir.
func childDirsOf(b *Bundle, dir string) []string {
	var kids []string
	for _, d := range IndexDirs(b) {
		if d == "" {
			continue
		}
		if indexDir(d) == dir {
			kids = append(kids, d)
		}
	}
	for s := range keptSkippedEntries(b) {
		if indexDir(s) == dir {
			kids = append(kids, s)
		}
	}
	sort.Strings(kids)
	return kids
}

// keptSkippedEntries returns, keyed by the bundle-relative path of a directory
// the walk skipped (Bundle.SkippedDirs), the index bullet the existing on-disk
// index of its parent already carries for it, verbatim (line ending removed).
//
// The default walk does not read a skipped directory, so it cannot render that
// directory's entry. It also must not remove one: the entry and its
// curator-owned description (OKF v0.3 §8) were written by a walk that did read
// it (`--no-ignore`), and a rebuild that drops them silently excludes
// authored content. So a render under the default walk leaves such an entry as
// it is. Only an entry the index already lists is kept; a skipped directory
// with no entry gains none, so vendored content never enters the index. A
// directory that no longer exists on disk is not skipped, so its entry goes.
// Under --no-ignore SkippedDirs is empty and this is a no-op.
func keptSkippedEntries(b *Bundle) map[string]string {
	if len(b.SkippedDirs) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, s := range b.SkippedDirs {
		parent := indexDir(s)
		idx, ok := b.Reserved[indexRelFor(parent)]
		if !ok || idx == nil {
			continue
		}
		target := path.Base(s) + "/"
		for _, line := range strings.Split(normalizeEOL(idx.Body), "\n") {
			if m := subdirBulletRE.FindStringSubmatch(line); m != nil && m[2] == target {
				out[s] = line
				break
			}
		}
	}
	return out
}

// conceptsIn returns the sorted bundle-relative paths of concept nodes that live
// DIRECTLY in dir (not in a subdirectory).
func conceptsIn(b *Bundle, dir string) []string {
	var paths []string
	for p := range b.Nodes {
		if indexDir(p) == dir {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths
}

// entry renders one OKF §8 index bullet: `* [Title](url) - description`, or
// `* [Title](url)` when description is empty. The url is dir-relative.
func entry(title, url, desc string) string {
	if desc == "" {
		return fmt.Sprintf("* [%s](%s)\n", title, url)
	}
	return fmt.Sprintf("* [%s](%s) - %s\n", title, url, desc)
}

// subdirEntry renders one §8 Subdirectories bullet: the standard
// `* [Title](url) - description` (or the bare form when description is empty),
// with the tool-owned shape suffix appended on the SAME line before the newline.
// shape is "" when the shape feature is disabled (--no-shape), in which case the
// bullet is byte-identical to the pre-feature output.
func subdirEntry(title, url, desc, shape string) string {
	line := fmt.Sprintf("* [%s](%s)", title, url)
	if desc != "" {
		line += " - " + desc
	}
	line += shape
	return line + "\n"
}

// subdirBulletRE matches one §8 Subdirectories bullet, capturing the link
// target (group 2) and the trailing text after `](url)` (group 3). The trailing
// text holds an optional ` - description` and/or the tool-owned shape suffix; we
// separate those deterministically in preservedSubdirDescriptions rather than
// with a greedy regex, so a description that itself ends in `(…)` survives.
var subdirBulletRE = regexp.MustCompile(`^\* \[([^\]]*)\]\(([^)]+/)\)(.*)$`)

// toolShapeSuffixRE matches a tool-owned shape suffix at the END of a bullet's
// trailing text, STRUCTURALLY (not by equality against a freshly recomputed
// dirShape). The suffix dirShape renders is always a parenthesised group that
// begins with the mandatory concept-count segment (`N concept` / `N concepts`,
// see dirShape) optionally followed by ` · <types/tags>`, then an OPTIONAL
// ` · N in subtree` total. Anchoring on that count-segment signature is what
// makes stripping idempotent across builds: when the child's subtree changes,
// the recomputed suffix differs from the one on disk, but both still match this
// shape, so the stale one is removed rather than captured into the description
// (OKF §8: the description is curator-owned/verbatim, the suffix is
// tool-owned/regenerated). A curator description ending in `(draft)` does NOT
// begin with a concept count, so it is never mistaken for the suffix.
var toolShapeSuffixRE = regexp.MustCompile(` \(\d+ concepts?(?: · [^)]*)?\)(?: · \d+ in subtree)?$`)

// stripKnownShapeSuffix removes the tool-owned shape suffix from the tail of a
// bullet's trailing text. When shape rendering is DISABLED (--no-shape) the tool
// emits no suffix, so nothing is stripped and a description that happens to end
// in `(…)` is left fully intact. When shape is enabled, the last structural
// shape group (see toolShapeSuffixRE) is removed — matched by its shape, not by
// string-equality against what dirShape would render NOW, so a stale on-disk
// suffix from a build where the child's subtree differed is still stripped (OKF
// §8: the suffix is tool-owned and regenerated every build; the description is
// curator-owned and preserved verbatim).
func stripKnownShapeSuffix(trailing string, opts IndexShapeOptions) string {
	if !opts.Enabled {
		return trailing
	}
	return toolShapeSuffixRE.ReplaceAllString(trailing, "")
}

// preservedSubdirDescriptions parses the EXISTING on-disk index.md for dir and
// returns the curator-owned subdirectory descriptions, keyed by dir-relative
// link target (e.g. "topics/"). It is the mechanism behind §8 description
// preservation across `index build`: the tool regenerates headings, order,
// titles, entries, and the shape suffix, but a hand-written subdirectory
// description is curator-owned and must survive verbatim.
//
// Keying is by LINK TARGET, never by title — the title is regenerated every
// build, so a renamed-title entry (or one whose folder was removed) must still
// resolve its description by the stable `child/` link. A description is the text
// after ` - ` with the tool-owned shape suffix removed; the suffix is separated
// STRUCTURALLY (the last parenthesised concept-count group plus its optional
// `· N in subtree` tail — see stripKnownShapeSuffix), so the split is idempotent
// even when the child's subtree changed since the index was last written, and a
// curator description ending in `(…)` is never mistaken for the suffix.
//
// An entry whose link target is no longer content-bearing is simply not looked
// up by the renderer (it iterates the live child set), so a stale description on
// a vanished folder is never resurrected onto a different one.
func preservedSubdirDescriptions(b *Bundle, dir string, opts IndexShapeOptions) map[string]string {
	out := map[string]string{}
	idxRel := "index.md"
	if dir != "" {
		idxRel = dir + "/index.md"
	}
	idx, ok := b.Reserved[idxRel]
	if !ok || idx == nil {
		return out
	}
	// Normalize line endings before splitting (OKF §8 parse path; issue #185):
	// a CRLF-checked-out index leaves a trailing \r on every line, which stops
	// the $-anchored subdirBulletRE / toolShapeSuffixRE from matching the
	// tool-owned shape suffix — the stale suffix would then be captured into the
	// curator description and doubled on the next build. Folding CRLF->LF here
	// (normalize on read) fixes that at the same seam that keeps the description
	// curator-owned/verbatim.
	for _, line := range strings.Split(normalizeEOL(idx.Body), "\n") {
		m := subdirBulletRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		linkTarget := m[2] // e.g. "topics/"
		trailing := m[3]   // e.g. " - Parts of speech. (1 concept · Concept)"
		// Strip the tool-owned shape suffix STRUCTURALLY (see stripKnownShapeSuffix
		// / toolShapeSuffixRE): the last parenthesised concept-count group plus its
		// optional `· N in subtree` tail. This is idempotent even when the child's
		// subtree changed since the on-disk index was written — the recomputed
		// suffix differs, but the stale one still matches the shape and is removed
		// rather than captured into the description. Under --no-shape nothing is
		// stripped, so a description ending in `(…)` survives intact.
		trailing = stripKnownShapeSuffix(trailing, opts)
		// What remains is either "" (bare entry) or " - description".
		desc := strings.TrimPrefix(trailing, " - ")
		if desc == trailing {
			// No " - " present: bare entry, no curator description.
			continue
		}
		desc = strings.TrimSpace(desc)
		if desc != "" {
			out[linkTarget] = desc
		}
	}
	return out
}

// RenderDirIndex produces the deterministic index.md body for one directory of
// the bundle (dir is bundle-relative slash form; "" is the bundle root), per OKF
// §8: it enumerates ONLY that directory's own immediate contents — its
// content-bearing child directories (linked dir-relatively as `child/`) under a
// "Subdirectories" section, and the concept nodes living directly in it (linked
// by base name) under a "Concepts" section, each carrying the linked concept's
// description from frontmatter. Links are relative to dir itself, never
// bundle-relative. Only the bundle-root index carries frontmatter (§8.1 bundle
// metadata, kept verbatim; see rootFrontmatter); every nested index carries
// none. Output is byte-stable
// (all ordering via sort) and passes Validate.
//
// Subdirectory entries additionally carry the tool-owned shape suffix (see
// dirShape / IndexShapeOptions) so a reader can decide which branch to open
// without opening it — the whole point of §8 progressive disclosure. This is the
// zero-arg form used by build, check, and the auto-maintenance path; it renders
// with DefaultShapeOptions so those three paths stay byte-identical.
func RenderDirIndex(b *Bundle, dir string) string {
	return RenderDirIndexWithOptions(b, dir, DefaultShapeOptions())
}

// RenderDirIndexWithOptions is RenderDirIndex with an explicit shape config. It
// exists for the CLI flags (--shape-tag-min/--shape-tag-max/--no-shape), which
// must be threaded identically through build and check; the zero-arg
// RenderDirIndex delegates here with DefaultShapeOptions.
func RenderDirIndexWithOptions(b *Bundle, dir string, opts IndexShapeOptions) string {
	var sb strings.Builder
	if dir == "" {
		sb.WriteString(rootFrontmatter(b))
		sb.WriteString(rootHeading(b))
	} else {
		sb.WriteString(dirHeading(dir))
	}

	kids := childDirsOf(b, dir)
	concepts := conceptsIn(b, dir)

	if len(kids) == 0 && len(concepts) == 0 {
		sb.WriteString("\n_No nodes yet._\n")
		return sb.String()
	}

	if len(kids) > 0 {
		sb.WriteString("\n## Subdirectories\n\n")
		// Curator-owned subdirectory descriptions preserved from the existing
		// on-disk index (OKF §8: the description is curator-owned; headings,
		// order, titles, entries, and the shape suffix are tool-owned). Keyed by
		// dir-relative link target so a regenerated title still resolves.
		preserved := preservedSubdirDescriptions(b, dir, opts)
		kept := keptSkippedEntries(b)
		for _, child := range kids {
			// A directory the walk skipped keeps the entry the index
			// already carries for it, byte for byte (see
			// keptSkippedEntries).
			if line, ok := kept[child]; ok {
				sb.WriteString(line + "\n")
				continue
			}
			title, desc := childDirIndexTitleDesc(b, child)
			// Precedence (§8): a preserved on-disk description wins; the child
			// index's frontmatter description is only the FALLBACK, so a first
			// build still honors it and every later build keeps the preserved
			// value even though nested indexes carry no frontmatter (§8).
			linkTarget := path.Base(child) + "/"
			if pd, ok := preserved[linkTarget]; ok {
				desc = pd
			}
			// Dir-relative link: the child's base name plus a trailing slash.
			// The shape suffix trails the §8 `[Title](url) - description`
			// grammar on the SAME bullet, so a consumer reading only that
			// grammar loses nothing.
			sb.WriteString(subdirEntry(title, linkTarget, desc, dirShape(b, child, opts)))
		}
	}
	if len(concepts) > 0 {
		sb.WriteString("\n## Concepts\n\n")
		for _, p := range concepts {
			n := b.Nodes[p]
			sb.WriteString(entry(nodeTitle(n), path.Base(p), nodeDescription(n)))
		}
	}
	return sb.String()
}

// RenderIndex renders the bundle-ROOT index. It is RenderDirIndex(b, "") — kept
// as a named helper so existing call sites and tests that mean "the root index"
// stay expressive.
func RenderIndex(b *Bundle) string {
	return RenderDirIndex(b, "")
}

// indexPathFor returns the on-disk absolute path of the index.md for a
// bundle-relative directory ("" -> <root>/index.md).
func indexPathFor(root, dir string) string {
	if dir == "" {
		return filepath.Join(root, "index.md")
	}
	return filepath.Join(root, filepath.FromSlash(dir), "index.md")
}

// WriteIndex regenerates one index.md per content-bearing directory (OKF §8),
// from the current bundle. It is the single writer for the reserved index (both
// `index build` and the automatic create/edit/delete/rename maintenance call it)
// so the two paths cannot diverge on how indexes are produced. Directories are
// created as needed; a directory that already holds concept files always exists,
// but IndexDirs may include an ancestor that is only implied by a deeper node.
//
// WriteIndex also self-heals the tree: an index.md left behind in a directory
// that is no longer content-bearing (e.g. after a node moved or was removed out
// of it) is pruned, so a subsequent `index check` is clean. This is the stale
// parent/sibling index class the pre-§8 flat model left behind.
func WriteIndex(b *Bundle) error {
	return WriteIndexWithOptions(b, DefaultShapeOptions())
}

// WriteIndexWithOptions is WriteIndex with an explicit shape config, for the CLI
// flags. The zero-arg WriteIndex delegates here with DefaultShapeOptions so the
// build/maintenance paths stay byte-identical to a default check.
//
// An index.md okfctl did not generate (see IsGeneratedIndex) is neither
// rewritten nor pruned. Every other index is still written, and the kept paths
// come back as a *HandWrittenIndexError so the caller can warn.
func WriteIndexWithOptions(b *Bundle, opts IndexShapeOptions) error {
	res, err := WriteIndexReport(b, opts, false)
	if err != nil {
		return err
	}
	if len(res.KeptHandWritten) > 0 {
		return &HandWrittenIndexError{Paths: res.KeptHandWritten}
	}
	return nil
}

// WriteIndexReport is the single index writer. It renders one index.md per
// content-bearing directory and prunes generated indexes from directories that
// no longer hold content. When overwrite is false, an existing index.md that
// okfctl did not generate is left byte for byte and listed in KeptHandWritten
// (OKF v0.3 §8 lets a producer generate index.md; it does not require
// discarding what a person wrote). When overwrite is true, such a file is
// replaced by the render (or pruned) like any other; the bundle-root
// frontmatter and H1 are still kept (§8.1).
func WriteIndexReport(b *Bundle, opts IndexShapeOptions, overwrite bool) (IndexWriteResult, error) {
	var res IndexWriteResult
	want := map[string]bool{}
	for _, dir := range IndexDirs(b) {
		want[dir] = true
		relIdx := indexRelFor(dir)
		if !overwrite && isHandWrittenIndex(b, relIdx) {
			res.KeptHandWritten = append(res.KeptHandWritten, relIdx)
			continue
		}
		p := indexPathFor(b.Root, dir)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // G301: shareable bundle content dir; 0o755 is intended
			return res, err
		}
		// §3.2 rule 5 / §11.2: never read or write through an index.md that
		// is a symlink out of the bundle root.
		if escapesBundleRoot(b.Root, p) {
			return res, fmt.Errorf("%s is a symlink that resolves outside the bundle root; not read", filepath.ToSlash(rel(b.Root, p)))
		}
		rendered := RenderDirIndexWithOptions(b, dir, opts)
		// Preserve on write (issue #185): the render is produced LF, but if the
		// index.md already on disk is dominantly CRLF (a Windows checkout), write
		// the render back in CRLF so an up-to-date index stays byte-identical and
		// git sees no whole-file line-ending churn. A new file, or one with mixed
		// endings, is written LF. The choice depends only on this one file, so it
		// is deterministic on any machine and leaves LF/Linux behavior unchanged.
		out := rendered
		if existing, rerr := os.ReadFile(p); rerr == nil && usesCRLF(string(existing)) { //nolint:gosec // G304: reading the tool's own generated index file
			out = strings.ReplaceAll(rendered, "\n", "\r\n")
		}
		if err := os.WriteFile(p, []byte(out), 0o644); err != nil { //nolint:gosec // G306: a bundle index file is shareable content; 0o644 is intended
			return res, err
		}
		res.Written = append(res.Written, relIdx)
	}
	// Prune orphaned generated indexes: any on-disk index.md whose directory is
	// not in the content-bearing set. A hand-written one stays (§8).
	for relPath := range b.Reserved {
		if path.Base(relPath) != "index.md" {
			continue
		}
		if want[indexDir(relPath)] {
			continue
		}
		if !overwrite && isHandWrittenIndex(b, relPath) {
			res.KeptHandWritten = append(res.KeptHandWritten, relPath)
			continue
		}
		if err := os.Remove(indexPathFor(b.Root, indexDir(relPath))); err != nil && !os.IsNotExist(err) {
			return res, err
		}
		res.Pruned = append(res.Pruned, relPath)
	}
	sort.Strings(res.Written)
	sort.Strings(res.Pruned)
	sort.Strings(res.KeptHandWritten)
	return res, nil
}

// indexRelFor returns the bundle-relative slash path of a directory's
// index.md ("" -> "index.md").
func indexRelFor(dir string) string {
	if dir == "" {
		return "index.md"
	}
	return dir + "/index.md"
}

// IndexInSync reports whether the on-disk nested index tree matches what
// WriteIndex would generate for the current bundle. It is in sync only when
// EVERY content-bearing directory has an index.md equal to its RenderDirIndex
// output AND no orphaned generated index.md exists in a directory that should
// carry none. A missing, stale, or orphaned index counts as out of sync, and
// the report names the first offending path.
func IndexInSync(b *Bundle) (bool, string) {
	return IndexInSyncWithOptions(b, DefaultShapeOptions())
}

// IndexInSyncWithOptions is IndexInSync with an explicit shape config, for the
// CLI flags. The zero-arg IndexInSync delegates here with DefaultShapeOptions.
// A build and a check MUST use the same options or the check reports drift — the
// CLI layer threads identical flags into both.
func IndexInSyncWithOptions(b *Bundle, opts IndexShapeOptions) (bool, string) {
	want := map[string]bool{}
	for _, dir := range IndexDirs(b) {
		want[dir] = true
		p := indexPathFor(b.Root, dir)
		if escapesBundleRoot(b.Root, p) {
			return false, fmt.Sprintf("%s is a symlink that resolves outside the bundle root; not read", filepath.ToSlash(rel(b.Root, p)))
		}
		onDisk, err := os.ReadFile(p) //nolint:gosec // G304: reading the tool's own generated index file
		if err != nil {
			return false, fmt.Sprintf("%s is missing or unreadable; run `okfctl index build`", filepath.ToSlash(rel(b.Root, p)))
		}
		// Compare CONTENT, not bytes (issue #185): a CRLF-checked-out index
		// (Windows, core.autocrlf=true) differs from the LF render only in line
		// endings. Normalize on read so a line-ending-only difference is not
		// reported as drift — any other difference is still drift, so genuine
		// staleness is still caught.
		if normalizeEOL(string(onDisk)) != RenderDirIndexWithOptions(b, dir, opts) {
			msg := fmt.Sprintf("%s is out of date; run `okfctl index build` to regenerate", filepath.ToSlash(rel(b.Root, p)))
			if isHandWrittenIndex(b, indexRelFor(dir)) {
				msg += handWrittenNote
			}
			return false, msg
		}
	}
	// An index.md that exists in a directory NOT expected to carry one is an
	// orphan left behind by a delete/rename — stale until rebuilt.
	for relPath := range b.Reserved {
		if path.Base(relPath) != "index.md" {
			continue
		}
		if !want[indexDir(relPath)] {
			msg := fmt.Sprintf("%s is an orphaned index (its directory has no content); run `okfctl index build`", relPath)
			if isHandWrittenIndex(b, relPath) {
				msg += handWrittenNote
			}
			return false, msg
		}
	}
	return true, ""
}

// rel returns the bundle-relative form of an absolute path, best-effort (the
// absolute path is used verbatim on failure, which only affects a report string).
func rel(root, abs string) string {
	if r, err := filepath.Rel(root, abs); err == nil {
		return r
	}
	return abs
}

// AppendLog records a change in log.md as an OKF v0.2 §9 date-grouped entry
// (newest-first), creating the file with a title when absent.
//
// §9 shape: a `# ` title, then `## YYYY-MM-DD` date headings each followed by
// `* <message>` entries, newest date first. AppendLog:
//   - keeps everything before the first `## ` heading verbatim (any H1 title),
//     writing logHeader only when creating a new file, and drops the scaffold
//     placeholder;
//   - regroups legacy `- YYYY-MM-DD — msg` bullets (the pre-fix inline-dated
//     form) into `* msg` entries under their date group, merging into an
//     existing `## date` group when present — so a log okfctl wrote before this
//     change converges to §9 the next time it is written (the invariant:
//     validate never rejects a log okfctl wrote);
//   - inserts the new entry as `* <message>` (no inline date): into today's
//     group when the newest heading is today, else under a new `## <today>`
//     heading inserted above the first heading.
//
// A multi-line message is flattened to its first line; an empty message is
// rejected.
func AppendLog(root, message string) error {
	message = strings.TrimSpace(message)
	if i := strings.IndexByte(message, '\n'); i >= 0 {
		message = message[:i]
	}
	if message == "" {
		return fmt.Errorf("log message must not be empty")
	}
	today := nowUTC().Format("2006-01-02")

	p := filepath.Join(root, "log.md")
	// §3.2 rule 5 / §11.2: never read (or write through) a log.md that is a
	// symlink out of the bundle root.
	if escapesBundleRoot(root, p) {
		return fmt.Errorf("%s is a symlink that resolves outside the bundle root; not read", "log.md")
	}
	existing, err := os.ReadFile(p) //nolint:gosec // G304: reading the user's own bundle log.md
	if err != nil {
		// Create a fresh §9 log with the default title. A new file is always LF.
		out := newLogContent(today, message)
		return os.WriteFile(p, []byte(out), 0o644) //nolint:gosec // G306: log.md is shareable bundle content; 0o644 is intended
	}

	// Normalize on read (issue #185, applied to log.md): a CRLF-checked-out log
	// (Windows, core.autocrlf=true) leaves a trailing \r on every line when
	// parseLog splits on "\n". That \r leaks into the verbatim preamble and
	// entries and defeats the $-anchored legacy-bullet regex, so a fold would
	// strand the bullet or capture the \r into its message. Folding CRLF->LF
	// before the parse keeps the log model purely LF, so the render below is
	// clean and the re-ending choice is the ONLY place endings are decided.
	rendered := func() string {
		lg := parseLog(normalizeEOL(string(existing)))
		lg.addEntry(today, message)
		return lg.render()
	}()
	// Preserve on write (issue #185): the render is LF, but if the log.md already
	// on disk is dominantly CRLF, write the whole file back in CRLF so a Windows
	// checkout sees no mixed-ending corruption and git sees no whole-file churn.
	// A new file (handled above) or a mixed-/lone-CR file stays LF. The choice
	// depends only on this one file, so it is deterministic on any machine and
	// leaves LF/Linux behavior unchanged.
	out := rendered
	if usesCRLF(string(existing)) {
		out = strings.ReplaceAll(rendered, "\n", "\r\n")
	}
	return os.WriteFile(p, []byte(out), 0o644) //nolint:gosec // G306: log.md is shareable bundle content; 0o644 is intended
}

// newLogContent is a new OKF v0.3 §9 log.md holding one entry under one
// date heading. It is the file AppendLog creates when there is none.
func newLogContent(today, message string) string {
	return logHeader + "## " + today + "\n* " + message + "\n"
}

// ReadLog returns the log.md body (empty string if the file is absent). A
// log.md that is a symlink resolving outside the bundle root is an error.
func ReadLog(root string) (string, error) {
	// §3.2 rule 5 / §11.2: a log.md symlinked out of the bundle root is not
	// read from the local file system.
	if escapesBundleRoot(root, filepath.Join(root, "log.md")) {
		return "", fmt.Errorf("log.md is a symlink that resolves outside the bundle root; not read")
	}
	data, err := os.ReadFile(filepath.Join(root, "log.md")) //nolint:gosec // G304: reading the user's own bundle log.md
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return string(data), nil
}
