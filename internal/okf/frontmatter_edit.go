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
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// TouchModifiedFile refreshes the frontmatter `modified` field of the node at
// abs to `at`, writing the file back in place. It is order- and body-preserving:
// the frontmatter block is round-tripped through a yaml.Node so existing keys
// keep their order and the Markdown body is preserved verbatim. `created` is
// never rewritten (only modified is touched); a node without a `modified` key
// gains one appended to the end of its frontmatter, and one without frontmatter
// at all gains a minimal block. It never fabricates created.
//
// `at` is stamped in its OWN location (via stampValue, RFC3339) — NOT forced to
// UTC — so an okfctl-mediated edit records the author's local calendar day and
// agrees with git's author-local commit day (drift.go §5). Forcing UTC here was
// the evening false-positive class (timestamps.go/nowUTC).
//
// This is the single, order-preserving writer for a timestamp refresh — it edits
// the frontmatter block only, so it cannot drop the body the way rewriting a
// parsed sub-region over the whole file would.
func TouchModifiedFile(abs string, at time.Time) error {
	// abs is the user's node file being refreshed; reading it is intended.
	raw, err := os.ReadFile(abs) //nolint:gosec // G304: reading the user's own bundle node
	if err != nil {
		return fmt.Errorf("read %s: %w", abs, err)
	}
	// With no frontmatter block, TouchModified prepends a minimal one carrying
	// just modified. (Validate will still flag a missing type — that is the
	// conformance check's job, not this refresh's.)
	out, err := TouchModified(raw, at)
	if errors.Is(err, errFrontmatterNotMapping) {
		return fmt.Errorf("frontmatter of %s is not a mapping", abs)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", abs, err)
	}
	if bytes.Equal(out, raw) {
		return nil
	}
	// A bundle node is a shareable knowledge document; 0o644 is intended.
	return os.WriteFile(abs, out, 0o644) //nolint:gosec // G306: shareable bundle content file
}

// frontmatterMapping unwraps a decoded yaml document to its top-level mapping
// node, or nil when the document is empty or not a mapping.
func frontmatterMapping(doc *yaml.Node) *yaml.Node {
	if doc.Kind == yaml.DocumentNode {
		if len(doc.Content) == 0 {
			return nil
		}
		doc = doc.Content[0]
	}
	if doc.Kind != yaml.MappingNode {
		return nil
	}
	return doc
}

// setScalar updates the scalar value of key in a mapping node in place,
// preserving key order; if the key is absent it is appended, keeping the
// original keys ahead of it.
func setScalar(mapping *yaml.Node, key, val string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			v := mapping.Content[i+1]
			v.Kind = yaml.ScalarNode
			v.Tag = ""
			v.Style = 0
			v.Value = val
			return
		}
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Value: val},
	)
}

// AppendVerified returns raw with one verification event { by, at } appended
// to its frontmatter `verified` list (OKF v0.3 section 5.2). It appends and
// never replaces:
//
//   - verified absent, null, or an empty list (section 11.2 rule 1: the same
//     as absent): a one-item block list is added after the existing keys.
//   - verified a list: the event is added after the last item. A block list
//     keeps its items' bytes and indentation; a one-line flow list gains the
//     event before its closing bracket.
//   - verified a bare mapping (section 5.2: "A producer MAY write one verifier
//     as one { by, at } mapping without the list dash"): it becomes a two-item
//     block list, the original event first, its text unchanged.
//
// Every other key (created, modified, generated, unknown keys) and the body
// keep their bytes. That is a hard contract here: when the edit cannot be
// written as a verified splice of just the verified entry, AppendVerified
// returns an error rather than re-encoding the whole block.
//
// at is stamped with stampValue, the form created and modified use (RFC 3339
// in at's own location). by and at are written double-quoted, as the spec's
// examples are, so a `human:` actor stays a string.
//
// modified is not touched. A verification confirms the content; it does not
// change it (section 5.2 keeps generated and verified apart, and section 5.3
// judges an event current against generated.at, never modified).
func AppendVerified(raw []byte, by Actor, at time.Time) ([]byte, error) {
	if _, _, ok := splitFrontmatterRaw(raw); !ok {
		return nil, errNoFrontmatterBlock
	}
	event := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: yaml.FlowStyle, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "by"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: string(by), Style: yaml.DoubleQuotedStyle},
		{Kind: yaml.ScalarNode, Value: "at"},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: stampValue(at), Style: yaml.DoubleQuotedStyle},
	}}
	out, spliced, err := editFrontmatterSplice(raw, spliceOpts{listAppend: true}, func(root *yaml.Node) {
		appendSequenceItem(root, "verified", event)
	})
	if err != nil {
		return nil, err
	}
	if !spliced {
		return nil, errors.New("verified is written in a form okfctl cannot append to without rewriting other frontmatter; add the event in your editor")
	}
	return out, nil
}

// appendSequenceItem appends item to the list under key, preserving key order.
// An absent key is added at the end. A null or empty value is absent (section
// 11.2 rule 1) and becomes a one-item list; any other single value becomes the
// first item of a two-item list (section 11.2 rule 2), so nothing is dropped.
func appendSequenceItem(mapping *yaml.Node, key string, item *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}
		v := mapping.Content[i+1]
		if v.Kind == yaml.SequenceNode && len(v.Content) > 0 {
			v.Content = append(v.Content, item)
			return
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		nullish := v.Kind == yaml.SequenceNode ||
			(v.Kind == yaml.ScalarNode && (v.Tag == "!!null" || v.Value == ""))
		if !nullish {
			seq.Content = []*yaml.Node{v}
		}
		seq.Content = append(seq.Content, item)
		mapping.Content[i+1] = seq
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: key},
		&yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: []*yaml.Node{item}},
	)
}
