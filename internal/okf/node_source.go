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
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// This file holds the in-memory forms of the node writers, so a caller can
// build a node's new bytes, validate the bundle as if they were on disk
// (Bundle.OverlayNode), and only then write. That is what lets the
// non-interactive `node new --body-file` and `node edit --body-file/--set`
// paths leave the bundle byte-identical when the result would not validate.

// ReplaceBody returns raw with its Markdown body replaced by body. The
// frontmatter block, both fences included, is kept byte for byte (OKF v0.3 §4:
// a producer that modifies a file SHOULD NOT re-serialize values it did not
// change). A non-empty body is separated from the closing fence by one blank
// line, the layout okfctl writes for a new node; the frontmatter parser strips
// exactly that line, so the parsed body equals body. An empty body leaves the
// file as the frontmatter block alone. raw must have a frontmatter block.
func ReplaceBody(raw, body []byte) ([]byte, error) {
	_, rawAfter, ok := splitFrontmatterRaw(raw)
	if !ok {
		return nil, errNoFrontmatterBlock
	}
	head := raw[:len(raw)-len(rawAfter)]
	var out bytes.Buffer
	out.Grow(len(head) + 2 + len(body))
	out.Write(head)
	if len(body) > 0 {
		if bytes.HasSuffix(head, []byte("\r\n")) {
			out.WriteString("\r\n")
		} else {
			out.WriteString("\n")
		}
		out.Write(body)
	}
	return out.Bytes(), nil
}

// TouchModified is the in-memory form of TouchModifiedFile: it returns raw
// with the frontmatter `modified` field set to at, keeping every other byte.
func TouchModified(raw []byte, at time.Time) ([]byte, error) {
	stamp := stampValue(at)
	if _, _, ok := splitFrontmatterRaw(raw); !ok {
		var out bytes.Buffer
		out.WriteString("---\nmodified: " + stamp + "\n---\n")
		out.Write(raw)
		return out.Bytes(), nil
	}
	out, err := editFrontmatter(raw, func(root *yaml.Node) { setScalar(root, "modified", stamp) })
	if errors.Is(err, errFrontmatterNotMapping) {
		return nil, errFrontmatterNotMapping
	}
	return out, err
}

// FieldSet is one frontmatter key to set and the values given for it, in the
// order they were given. Values holds one entry per `--set key=value`.
type FieldSet struct {
	Key    string
	Values []string
}

// listKeys are the keys a FieldSet writes as a list of strings. tags is the
// §4.1 list; aliases is not an OKF key, but lint's missing-xref check reads it
// as a list of the node's other names, so writing it as one string would leave
// those names unread.
var listKeys = map[string]bool{"tags": true, "aliases": true}

// fieldSetRefused names the top-level keys a FieldSet may not write, and why.
// created is the immutable birth marker and modified is stamped by okfctl on
// every write. The rest are OKF-defined families whose values are mappings or
// lists of mappings (§5.1 usage_window, §5.2, §10.2), which a key=value pair
// cannot express without inventing a syntax; edit those in an editor.
var fieldSetRefused = map[string]string{
	"created":      "created records when the node was made and never changes",
	"modified":     "okfctl sets modified itself on every edit",
	"generated":    "generated is a mapping (OKF spec, \"Trust: generated and verified\"); edit it in your editor",
	"verified":     "verified is a list of mappings (OKF spec, \"Trust: generated and verified\"); add an event with `okfctl node verify`, or edit it in your editor",
	"usage_window": "usage_window is a mapping (OKF spec, \"Provenance: sources\"); edit it in your editor",
	"parameters":   "parameters is a list of mappings (OKF spec, \"Contract fields\"); edit it in your editor",
	"executor":     "executor is a mapping (OKF spec, \"Contract fields\"); edit it in your editor",
	"attester":     "attester is a mapping (OKF spec, \"Contract fields\"); edit it in your editor",
}

// ApplyFieldSets returns raw with each FieldSet written into its frontmatter.
// Keys keep their place; a new key is appended after the existing ones, and
// every key not named keeps its bytes (§4, §4.1). The value forms:
//
//   - tags and aliases: a list of strings. Each value is split at commas and
//     trimmed, so `tags=a,b` and `tags=a --set tags=b` both give [a, b]. An
//     existing block-style list stays block style; otherwise it is written
//     [a, b]. tags is §4.1; aliases is the extension key lint reads as a node's
//     other names (§4.1 Extensions: producers MAY add keys).
//   - sources: a list of entries, one per value, each `{resource: value}`
//     (§5.1). A value is never split at commas: a resource may be a scope
//     descriptor with commas in it. The list is replaced, not extended.
//   - any other key: one string. A number- or boolean-looking value is quoted
//     so it stays a string (§4). Giving such a key twice is an error.
//
// An empty value removes the key (§11.2 rule 1: empty is the same as absent).
// The keys in fieldSetRefused are refused, and so is a key whose current value
// is a mapping or a list this function does not write. Values are not checked
// against any vocabulary: `type` and `status` are open (§4.1, §5.4).
func ApplyFieldSets(raw []byte, sets []FieldSet) ([]byte, error) {
	if len(sets) == 0 {
		return raw, nil
	}
	if err := checkFieldSets(sets); err != nil {
		return nil, err
	}
	var refuse error
	out, err := editFrontmatter(raw, func(root *yaml.Node) {
		for _, s := range sets {
			if refuse != nil {
				return
			}
			refuse = applyFieldSet(root, s)
		}
	})
	if refuse != nil {
		return nil, refuse
	}
	if errors.Is(err, errFrontmatterNotMapping) {
		return nil, errFrontmatterNotMapping
	}
	return out, err
}

// checkFieldSets refuses a FieldSet ApplyFieldSets never writes, before any
// file is read: a key that is not a plain name, a key in fieldSetRefused, and
// a single-value key given more than once.
func checkFieldSets(sets []FieldSet) error {
	for _, s := range sets {
		if strings.TrimSpace(s.Key) == "" || strings.ContainsAny(s.Key, " \t\r\n:") {
			return fmt.Errorf("--set %q: the key must be a plain frontmatter key name", s.Key)
		}
		if why, ok := fieldSetRefused[s.Key]; ok {
			return fmt.Errorf("--set %s: refused: %s", s.Key, why)
		}
		if len(s.Values) > 1 && !listKeys[s.Key] && s.Key != "sources" {
			return fmt.Errorf("--set %s given %d times; only tags, aliases, and sources take more than one value", s.Key, len(s.Values))
		}
	}
	return nil
}

// applyFieldSet writes one FieldSet into a frontmatter mapping node.
func applyFieldSet(root *yaml.Node, s FieldSet) error {
	cur := mappingValue(root, s.Key)
	switch {
	case listKeys[s.Key]:
		var tags []string
		for _, v := range s.Values {
			for _, t := range strings.Split(v, ",") {
				if t = strings.TrimSpace(t); t != "" {
					tags = append(tags, t)
				}
			}
		}
		if len(tags) == 0 {
			removeKey(root, s.Key)
			return nil
		}
		if cur != nil && cur.Kind == yaml.MappingNode {
			return fmt.Errorf("--set %s: the current value is a mapping, not a list; edit it in your editor", s.Key)
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
		if cur != nil && cur.Kind == yaml.SequenceNode && cur.Style&yaml.FlowStyle == 0 {
			seq.Style = 0
		}
		for _, t := range tags {
			seq.Content = append(seq.Content, listItemScalar(t))
		}
		setValue(root, s.Key, seq)
		return nil
	case s.Key == "sources":
		var resources []string
		for _, v := range s.Values {
			if v = strings.TrimSpace(v); v != "" {
				resources = append(resources, v)
			}
		}
		if len(resources) == 0 {
			removeKey(root, s.Key)
			return nil
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, r := range resources {
			seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Value: "resource"},
				stringScalar(r),
			}})
		}
		setValue(root, s.Key, seq)
		return nil
	}
	v := s.Values[0]
	if cur != nil && cur.Kind != yaml.ScalarNode {
		return fmt.Errorf("--set %s: the current value is not a single value; edit it in your editor", s.Key)
	}
	if v == "" {
		removeKey(root, s.Key)
		return nil
	}
	setValue(root, s.Key, stringScalar(v))
	return nil
}

// stringScalar builds a scalar that always reads back as the string v: the
// explicit !!str tag makes the encoder quote a value that would otherwise
// resolve to a number, boolean, null, or timestamp (§4), and leaves any other
// value plain.
func stringScalar(v string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Value: v}
	if n.ShortTag() != "!!str" {
		n.Style = yaml.DoubleQuotedStyle
	}
	n.Tag = "!!str"
	return n
}

// setValue replaces the value of key in place, or appends key after the
// existing keys.
func setValue(mapping *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1] = v
			return
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
}

// SourceField is one key=value pair of a sources entry, as given.
type SourceField struct {
	Key   string
	Value string
}

// SourceEntry is one `sources` entry (§5.1): its fields in the order given.
type SourceEntry []SourceField

// sourceFieldRefused names the entry keys ApplySources will not write from a
// key=value pair. usage_window is a { from, to } mapping (§5.1); a pair cannot
// express it without inventing a syntax.
var sourceFieldRefused = map[string]string{
	"usage_window": "usage_window is a mapping (OKF spec, \"Provenance: sources\"); edit it in your editor",
}

// ApplySources returns raw with its frontmatter `sources` list replaced by
// entries, one mapping per entry, each entry's keys in the order given (§5.1).
// Every other key keeps its bytes (§4). The value forms:
//
//   - resource is REQUIRED in each entry (§5.1). A bundle path (§6.2, a
//     leading "/") is written plain when it can be; a URL or a scope
//     descriptor is double-quoted, since it so often holds ":" or ",".
//   - title is a label for humans, always double-quoted.
//   - id is quoted only when it would not read back as a string, so a
//     number-like id ("1") stays a string and a plain one (E2) stays plain.
//   - usage_count is a count (§5.1) and must be a non-negative integer.
//   - any other key, author, last_modified, and extension keys included (§4.1:
//     producers MAY add keys inside a sources entry), is one string.
//
// An empty value leaves that key out of its entry. An entry with no resource,
// a key given twice in one entry, and usage_window are refused. No entries
// leaves raw as it is.
func ApplySources(raw []byte, entries []SourceEntry) ([]byte, error) {
	if len(entries) == 0 {
		return raw, nil
	}
	seq, err := sourceEntriesSequence(entries)
	if err != nil {
		return nil, err
	}
	var refuse error
	out, err := editFrontmatter(raw, func(root *yaml.Node) {
		if cur := mappingValue(root, "sources"); cur != nil && cur.Kind == yaml.MappingNode {
			refuse = fmt.Errorf("--source: the current sources value is a mapping, not a list; edit it in your editor")
			return
		}
		setValue(root, "sources", seq)
	})
	if refuse != nil {
		return nil, refuse
	}
	if errors.Is(err, errFrontmatterNotMapping) {
		return nil, errFrontmatterNotMapping
	}
	return out, err
}

// sourceEntriesSequence builds the `sources` list node for entries, one
// mapping per entry (§5.1).
func sourceEntriesSequence(entries []SourceEntry) (*yaml.Node, error) {
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for i, e := range entries {
		item, err := sourceEntryNode(e)
		if err != nil {
			return nil, fmt.Errorf("--source #%d: %w", i+1, err)
		}
		seq.Content = append(seq.Content, item)
	}
	return seq, nil
}

// resourceScalar writes a sources resource: plain for a bundle path that
// needs no quoting, double-quoted otherwise.
func resourceScalar(v string) *yaml.Node {
	if strings.HasPrefix(v, "/") {
		if n := stringScalar(v); n.Style == 0 && !needsQuote(v) {
			return n
		}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v, Style: yaml.DoubleQuotedStyle}
}

// listItemScalar is stringScalar for an item of a flow list: a value that the
// encoder would have to quote is double-quoted, not single-quoted, so
// `9:16 video` reads "9:16 video".
func listItemScalar(v string) *yaml.Node {
	n := stringScalar(v)
	if n.Style != 0 {
		return n
	}
	probe := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle, Content: []*yaml.Node{n}}
	if b, err := yaml.Marshal(probe); err != nil || string(b) != "["+v+"]\n" {
		n.Style = yaml.DoubleQuotedStyle
	}
	return n
}

// sourceEntryNode builds the mapping node for one sources entry.
func sourceEntryNode(e SourceEntry) (*yaml.Node, error) {
	item := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	seen := map[string]bool{}
	hasResource := false
	for _, f := range e {
		k := strings.TrimSpace(f.Key)
		if k == "" || strings.ContainsAny(k, " \t\r\n:") {
			return nil, fmt.Errorf("%q: the key must be a plain key name", f.Key)
		}
		if seen[k] {
			return nil, fmt.Errorf("%s given twice in one entry", k)
		}
		seen[k] = true
		if why, ok := sourceFieldRefused[k]; ok {
			return nil, fmt.Errorf("%s: refused: %s", k, why)
		}
		v := strings.TrimSpace(f.Value)
		if v == "" {
			continue
		}
		var n *yaml.Node
		switch k {
		case "resource":
			n = resourceScalar(v)
			hasResource = true
		case "title":
			n = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v, Style: yaml.DoubleQuotedStyle}
		case "id":
			n = idScalar(v)
		case "usage_count":
			if _, err := strconv.ParseUint(v, 10, 63); err != nil {
				return nil, fmt.Errorf("usage_count=%s: a usage count is a non-negative whole number (OKF spec, \"Provenance: sources\")", v)
			}
			n = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: v}
		default:
			n = stringScalar(v)
		}
		item.Content = append(item.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, n)
	}
	if !hasResource {
		return nil, fmt.Errorf("every sources entry needs a resource (OKF spec, \"Provenance: sources\")")
	}
	return item, nil
}

// ValidateNewNode reports the Validate findings src would have at rel if it
// were written into the bundle at root, without writing it. Only findings on
// rel are returned: a new node is judged on its own bytes, so a bundle that
// already has unrelated findings does not block it (plain `node new` never
// validated at all). A root that does not exist yet is an empty bundle, since
// `node new` creates it.
func ValidateNewNode(root, rel string, src []byte, opts ...LoadOption) ([]Finding, error) {
	b, err := Load(root, opts...)
	if err != nil {
		if _, serr := os.Stat(root); !errors.Is(serr, fs.ErrNotExist) {
			return nil, err
		}
		b = &Bundle{Root: root, Nodes: map[string]*Node{}, NonConcepts: map[string]*Node{}, Reserved: map[string]*Node{},
			edges: map[string][]string{}, files: map[string]bool{}, dirs: map[string]bool{}}
	}
	b.OverlayNode(rel, src)
	var out []Finding
	for _, f := range Validate(b) {
		if f.Path == rel {
			out = append(out, f)
		}
	}
	return out, nil
}

// OverlayNode replaces the bundle's view of the Markdown file at rel (a
// bundle-relative slash path) with src, classified exactly as Load would
// classify it (§3.2), without touching disk. Validate then judges the bundle
// as if src had been written. The link graph is rebuilt so every reader sees
// the same bundle.
func (b *Bundle) OverlayNode(rel string, src []byte) {
	delete(b.Nodes, rel)
	delete(b.NonConcepts, rel)
	c := ClassifyMarkdown(src)
	if c.Frontmatter != nil {
		normalizeConsumerValues(c.Frontmatter)
	}
	n := markEncoding(&Node{Path: rel, Frontmatter: c.Frontmatter, Body: c.Body, HasFrontmatterBlock: c.HasBlock, BodyLine: bodyLine(src, c.Body)}, src)
	if c.Kind == KindNonConcept {
		b.NonConcepts[rel] = n
	} else {
		b.Nodes[rel] = n
	}
	b.edges = map[string][]string{}
	b.buildEdges()
	b.resetMemo()
}
