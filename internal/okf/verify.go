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
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// ParseActor checks s against the actor convention (OKF v0.3 section 7): an
// agent or tool as <producer>/<version>, or any other actor as <scheme>:<id>.
// The spec defines the human:, team:, and process: schemes, and consumers MUST
// accept other schemes, so any scheme is accepted; only the shape is checked.
// Each part must be non-empty, and the actor may hold no whitespace at its
// ends and no control characters. The scheme (or producer) may hold no space,
// since a space there means the value is prose, not an actor. The id is an
// opaque string, so it may hold inner spaces.
//
// ParseActor never infers or rewrites an actor; it returns s unchanged.
func ParseActor(s string) (Actor, error) {
	bad := func(why string) (Actor, error) {
		return "", fmt.Errorf("%q is not an actor: %s; write <scheme>:<id>, such as human:alice or process:nightly, or <producer>/<version>, such as my_agent/1.0 (OKF spec, \"Actor convention\")", s, why)
	}
	if s == "" {
		return bad("it is empty")
	}
	if strings.TrimSpace(s) != s {
		return bad("it starts or ends with whitespace")
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return bad("it holds a control character")
		}
	}
	colon := strings.IndexByte(s, ':')
	slash := strings.IndexByte(s, '/')
	switch {
	case colon > 0 && (slash < 0 || colon < slash):
		if strings.ContainsAny(s[:colon], " ") {
			return bad("the scheme before the colon holds a space")
		}
		if colon == len(s)-1 {
			return bad("the id after the colon is empty")
		}
	case slash > 0:
		if strings.ContainsAny(s[:slash], " ") {
			return bad("the producer before the slash holds a space")
		}
		if slash == len(s)-1 {
			return bad("the version after the slash is empty")
		}
	case colon == 0:
		return bad("the scheme before the colon is empty")
	case slash == 0:
		return bad("the producer before the slash is empty")
	default:
		return bad("it has neither a scheme and colon nor a producer and slash")
	}
	return Actor(s), nil
}

// VerifyRecentWindow is how close to its last event an actor's new
// verification counts as a repeat: re-verifying by the same actor within this
// window is skipped unless forced.
const VerifyRecentWindow = 24 * time.Hour

// VerifyChange is one node's planned verification.
type VerifyChange struct {
	Path    string // bundle-relative slash path
	AbsPath string
	// Skip is set when the same actor already verified the node within
	// VerifyRecentWindow of the new event; LastAt is that event's at.
	Skip   bool
	LastAt time.Time
	// Content is the node's new bytes (the event appended), nil when Skip.
	Content []byte
}

// PlanVerify builds the change for each path (bundle-relative concept node
// keys of b): the node's bytes with one { by, at } event appended. Nothing is
// written. A node whose latest event by the same actor is less than
// VerifyRecentWindow before at is marked Skip unless force is set. Any node
// whose file cannot be read or appended to fails the whole plan, so an apply
// never stops half way for a reason the plan could have found.
func PlanVerify(b *Bundle, paths []string, by Actor, at time.Time, force bool) ([]VerifyChange, error) {
	out := make([]VerifyChange, 0, len(paths))
	for _, p := range paths {
		n, ok := b.Nodes[p]
		if !ok {
			return nil, fmt.Errorf("node not found: %s", p)
		}
		ch := VerifyChange{Path: p, AbsPath: filepath.Join(b.Root, filepath.FromSlash(p))}
		if last, ok := lastVerifiedBy(n, by); ok {
			ch.LastAt = last
			if !force && at.Sub(last) < VerifyRecentWindow {
				ch.Skip = true
				out = append(out, ch)
				continue
			}
		}
		// The node's own file, under the bundle root the user named.
		raw, err := os.ReadFile(ch.AbsPath) //nolint:gosec // G304: reading the user's own bundle node
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		content, err := AppendVerified(raw, by, at)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		ch.Content = content
		out = append(out, ch)
	}
	return out, nil
}

// lastVerifiedBy returns the latest at among n's verification events by actor.
// Only events with both by and at count (section 5.2: consumers ignore an
// event that lacks either).
func lastVerifiedBy(n *Node, by Actor) (time.Time, bool) {
	var last time.Time
	found := false
	for _, v := range n.Verified() {
		if v.By != by {
			continue
		}
		if !found || v.At.After(last) {
			last, found = v.At, true
		}
	}
	return last, found
}

// VerifyGuardMinNodes is the smallest write the rubber-stamp guard considers.
const VerifyGuardMinNodes = 10

// VerifyGuard reports whether a write that stamps planned nodes in a bundle
// of concepts concept nodes is a bulk rubber stamp: 10 or more nodes, and at
// least half of the bundle's concepts. It mirrors node refresh's
// single-commit guard (10 or more changes, half from one commit). A
// verification claims someone checked each node; stamping most of a bundle at
// once rarely means that, so the caller asks for --yes.
func VerifyGuard(planned, concepts int) bool {
	return planned >= VerifyGuardMinNodes && 2*planned >= concepts
}

// The actions a VerifyNode reports.
const (
	VerifyActionVerify = "verify" // the event is (or would be) appended
	VerifyActionSkip   = "skip"   // the same actor verified the node within 24 hours
)

// VerifyResult is what `node verify --format json` prints as data: the event
// that was (or would be) appended, whether it was written, and one entry per
// node named.
type VerifyResult struct {
	// By is the actor written as verified[].by (OKF v0.3 section 7).
	By string `json:"by"`
	// At is the timestamp written as verified[].at, the form created and
	// modified use.
	At string `json:"at"`
	// Written is true when the nodes were written, false for a plan.
	Written bool `json:"written"`
	// Verified counts the nodes whose action is verify.
	Verified int `json:"verified"`
	// Nodes holds one entry per node named, sorted by path.
	Nodes []VerifyNode `json:"nodes"`
}

// VerifyNode is one node in a VerifyResult.
type VerifyNode struct {
	Path string `json:"path"`
	// Action is "verify" (the event is or would be appended) or "skip" (the
	// same actor verified it less than 24 hours before).
	Action string `json:"action"`
	// LastAt is the skipping actor's latest event, on a skip only.
	LastAt string `json:"last_at,omitempty"`
}

// StampValue renders at the way okfctl writes every frontmatter timestamp:
// RFC 3339 in at's own location (see stampValue).
func StampValue(at time.Time) string { return stampValue(at) }
