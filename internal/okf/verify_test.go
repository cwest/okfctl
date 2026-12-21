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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

var verifyAt = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

const verifyEvent = `{by: "human:casey", at: "2026-12-01T10:00:00Z"}`

// §7: an actor is <producer>/<version> or <scheme>:<id>. Other schemes are
// accepted (consumers MUST accept them); an empty part is not an actor.
func TestParseActor_S7Forms(t *testing.T) {
	ok := []string{
		"human:casey",
		"team:finance-fpa",
		"process:finance-nightly",
		"reference_agent/gemini-2.5-pro",
		"bot:x",               // §7: producers MAY use other schemes
		"https://example.com", // a scheme with an opaque id
		"human:Casey West",    // the id is an opaque string
	}
	for _, s := range ok {
		if _, err := ParseActor(s); err != nil {
			t.Errorf("ParseActor(%q) = %v, want accepted", s, err)
		}
	}
	bad := []string{
		"", "casey", "human:", ":casey", "agent/", "/1.0",
		" human:casey", "human:casey ", "hu man:casey", "human:ca\nsey", "human:ca\tsey",
	}
	for _, s := range bad {
		if _, err := ParseActor(s); err == nil {
			t.Errorf("ParseActor(%q) accepted, want rejected", s)
		}
	}
}

// §5.2: verified absent -> a one-item list is appended after the existing keys;
// every other byte of the file is unchanged.
func TestAppendVerified_S52_Absent(t *testing.T) {
	src := "---\ntype: Concept\ncreated: 2026-01-01T00:00:00Z\nmodified: 2026-01-02T00:00:00Z\ngenerated: { by: \"human:casey\", at: \"2026-11-01T09:00:00Z\" }\n---\n\n# Tannin\n\nBody.\n"
	want := "---\ntype: Concept\ncreated: 2026-01-01T00:00:00Z\nmodified: 2026-01-02T00:00:00Z\ngenerated: { by: \"human:casey\", at: \"2026-11-01T09:00:00Z\" }\nverified:\n  - " + verifyEvent + "\n---\n\n# Tannin\n\nBody.\n"
	got, err := AppendVerified([]byte(src), "human:casey", verifyAt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// §5.2: an existing block list gains one item; prior events keep their bytes.
func TestAppendVerified_S52_List(t *testing.T) {
	src := "---\ntype: Concept\nverified:\n    - { by: \"human:ahormati\", at: \"2026-06-25T09:00:00Z\" }   # sign-off\n    - by: process:finance-nightly\n      at: 2026-06-26T02:00:00Z\ntitle: X\n---\nbody\n"
	want := "---\ntype: Concept\nverified:\n    - { by: \"human:ahormati\", at: \"2026-06-25T09:00:00Z\" }   # sign-off\n    - by: process:finance-nightly\n      at: 2026-06-26T02:00:00Z\n    - " + verifyEvent + "\ntitle: X\n---\nbody\n"
	got, err := AppendVerified([]byte(src), "human:casey", verifyAt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// §5.2: a one-line flow list gains one item before its closing bracket.
func TestAppendVerified_S52_FlowList(t *testing.T) {
	src := "---\ntype: Concept\nverified: [{ by: \"human:a\", at: \"2026-06-25\" }]\n---\nbody\n"
	want := "---\ntype: Concept\nverified: [{ by: \"human:a\", at: \"2026-06-25\" }, " + verifyEvent + "]\n---\nbody\n"
	got, err := AppendVerified([]byte(src), "human:casey", verifyAt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// §5.2: "A producer MAY write one verifier as one { by, at } mapping without
// the list dash." Appending turns it into a two-item list and keeps the
// original event's text.
func TestAppendVerified_S52_BareFlowMapping(t *testing.T) {
	src := "---\ntype: Concept\nverified: { by: \"human:ahormati\", at: \"2026-06-25T09:00:00Z\" }\nstatus: draft\n---\nbody\n"
	want := "---\ntype: Concept\nverified:\n  - { by: \"human:ahormati\", at: \"2026-06-25T09:00:00Z\" }\n  - " + verifyEvent + "\nstatus: draft\n---\nbody\n"
	got, err := AppendVerified([]byte(src), "human:casey", verifyAt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestAppendVerified_S52_BareBlockMapping(t *testing.T) {
	src := "---\ntype: Concept\nverified:\n  by: human:ahormati # who\n  at: 2026-06-25T09:00:00Z\n---\nbody\n"
	want := "---\ntype: Concept\nverified:\n  - by: human:ahormati # who\n    at: 2026-06-25T09:00:00Z\n  - " + verifyEvent + "\n---\nbody\n"
	got, err := AppendVerified([]byte(src), "human:casey", verifyAt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// §11.2 rule 1: a null or empty verified is absent, so the result is a
// one-item list.
func TestAppendVerified_S112_NullIsAbsent(t *testing.T) {
	for _, v := range []string{"verified:", "verified: ~", "verified: []"} {
		src := "---\ntype: Concept\n" + v + "\n---\nbody\n"
		got, err := AppendVerified([]byte(src), "human:casey", verifyAt)
		if err != nil {
			t.Fatal(err)
		}
		n := nodeFromSource(t, got)
		if ev := n.Verified(); len(ev) != 1 || ev[0].By != "human:casey" {
			t.Errorf("%q: events = %+v, want the one appended", v, ev)
		}
	}
}

// CRLF files stay CRLF.
func TestAppendVerified_CRLF(t *testing.T) {
	src := "---\r\ntype: Concept\r\nverified:\r\n  - { by: \"human:a\", at: \"2026-06-25\" }\r\n---\r\nbody\r\n"
	want := "---\r\ntype: Concept\r\nverified:\r\n  - { by: \"human:a\", at: \"2026-06-25\" }\r\n  - " + verifyEvent + "\r\n---\r\nbody\r\n"
	got, err := AppendVerified([]byte(src), "human:casey", verifyAt)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// The event's at is written in the clock's own frame, the form created and
// modified use (RFC 3339 with the instant's offset).
func TestAppendVerified_StampsInOwnOffset(t *testing.T) {
	loc := time.FixedZone("EST", -5*3600)
	got, err := AppendVerified([]byte("---\ntype: Concept\n---\n"), "human:casey", time.Date(2026, 12, 1, 22, 30, 0, 0, loc))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `at: "2026-12-01T22:30:00-05:00"`) {
		t.Fatalf("at not in the clock's offset:\n%s", got)
	}
}

func TestAppendVerified_NoFrontmatterIsAnError(t *testing.T) {
	if _, err := AppendVerified([]byte("# prose\n"), "human:casey", verifyAt); err == nil {
		t.Fatal("want an error for a file with no frontmatter block")
	}
}

// Writer agrees with reader (§5.2, §5.3): the appended event is read back as a
// verification, it counts toward the tier, and the tier follows the actor.
func TestAppendVerified_S53_ReaderAgrees(t *testing.T) {
	src := "---\ntype: Concept\ngenerated: { by: \"agent/1\", at: \"2026-11-01T09:00:00Z\" }\n---\nbody\n"
	cases := map[string]TrustTier{
		"human:x":   TrustHumanReviewed,
		"process:x": TrustMachineConfirmed,
		"team:x":    TrustMachineConfirmed,
		"agent/2.0": TrustMachineConfirmed,
		"bot:x":     TrustMachineConfirmed, // §7: other schemes are non-human
	}
	for by, want := range cases {
		got, err := AppendVerified([]byte(src), Actor(by), verifyAt)
		if err != nil {
			t.Fatal(err)
		}
		n := nodeFromSource(t, got)
		if tier := n.TrustTier(); tier != want {
			t.Errorf("%s: tier %s, want %s", by, tier, want)
		}
		if at, ok := latestVerifiedAt(n); !ok || !at.Equal(verifyAt) {
			t.Errorf("%s: latest verified at %v, want %v", by, at, verifyAt)
		}
	}
	// §5.3: a generated.at later than the event makes it not current.
	later := strings.Replace(src, "2026-11-01T09:00:00Z", "2026-12-05T00:00:00Z", 1)
	got, err := AppendVerified([]byte(later), "human:x", verifyAt)
	if err != nil {
		t.Fatal(err)
	}
	if tier := nodeFromSource(t, got).TrustTier(); tier != TrustUnverified {
		t.Errorf("event before generated.at: tier %s, want unverified", tier)
	}
}

func TestPlanVerify_SkipsSameActorWithin24h(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "---\ntype: Concept\nverified: { by: \"human:casey\", at: \"2026-12-01T00:00:01Z\" }\n---\n")
	write("b.md", "---\ntype: Concept\nverified: { by: \"human:casey\", at: \"2026-11-30T10:00:00Z\" }\n---\n") // exactly 24h
	write("c.md", "---\ntype: Concept\nverified: { by: \"human:other\", at: \"2026-12-01T09:00:00Z\" }\n---\n")
	write("d.md", "---\ntype: Concept\n---\n")
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanVerify(b, []string{"a.md", "b.md", "c.md", "d.md"}, "human:casey", verifyAt, false)
	if err != nil {
		t.Fatal(err)
	}
	skip := map[string]bool{}
	for _, ch := range plan {
		skip[ch.Path] = ch.Skip
		if ch.Skip && ch.Content != nil {
			t.Errorf("%s: a skipped change carries content", ch.Path)
		}
		if !ch.Skip && ch.Content == nil {
			t.Errorf("%s: a planned change has no content", ch.Path)
		}
	}
	want := map[string]bool{"a.md": true, "b.md": false, "c.md": false, "d.md": false}
	for p, w := range want {
		if skip[p] != w {
			t.Errorf("%s: skip=%v, want %v", p, skip[p], w)
		}
	}
	// --force verifies again.
	forced, err := PlanVerify(b, []string{"a.md"}, "human:casey", verifyAt, true)
	if err != nil {
		t.Fatal(err)
	}
	if forced[0].Skip {
		t.Error("force must not skip")
	}
}

func TestVerifyGuard_Threshold(t *testing.T) {
	cases := []struct {
		planned, concepts int
		want              bool
	}{
		{9, 9, false},   // under 10 nodes never trips
		{10, 20, true},  // 10 nodes and exactly half
		{10, 21, false}, // under half
		{10, 10, true},
		{12, 30, false},
		{15, 30, true},
	}
	for _, c := range cases {
		if got := VerifyGuard(c.planned, c.concepts); got != c.want {
			t.Errorf("VerifyGuard(%d, %d) = %v, want %v", c.planned, c.concepts, got, c.want)
		}
	}
}

func nodeFromSource(t *testing.T, src []byte) *Node {
	t.Helper()
	fm, _, err := ParseFrontmatter(src)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, src)
	}
	return &Node{Frontmatter: fm}
}

// A verified value okfctl cannot append to without re-rendering an existing
// event (a flow list over several lines) is refused, never re-encoded: the
// append-only contract is that prior events keep their bytes (§4: a producer
// SHOULD NOT re-serialize values it did not change).
func TestAppendVerified_S4_RefusesRewrite(t *testing.T) {
	src := "---\ntype: Concept\nverified: [\n  { by: \"human:a\", at: \"2026-06-25\" }\n]\n---\nbody\n"
	if _, err := AppendVerified([]byte(src), "human:casey", verifyAt); err == nil {
		t.Fatal("want a refusal for a multi-line flow list")
	}
}

// Negative control: the list-append splices are opt-in. A writer that did not
// ask for them (editFrontmatter) handles a bare-mapping-to-list edit the way it
// always has, re-rendering that one entry, so no existing writer's bytes move.
func TestEditFrontmatter_ListAppendIsOptIn(t *testing.T) {
	src := "---\ntype: Concept\nverified: { by: \"human:a\", at: \"2026-06-25\" }\n---\nbody\n"
	ev := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "by"}, {Kind: yaml.ScalarNode, Value: "x"},
	}}
	mutate := func(root *yaml.Node) { appendSequenceItem(root, "verified", ev) }
	plain, err := editFrontmatter([]byte(src), mutate)
	if err != nil {
		t.Fatal(err)
	}
	want := "---\ntype: Concept\nverified:\n  - {by: \"human:a\", at: \"2026-06-25\"}\n  - by: x\n---\nbody\n"
	if string(plain) != want {
		t.Fatalf("default writer output moved:\ngot  %q\nwant %q", plain, want)
	}
	opt, spliced, err := editFrontmatterSplice([]byte(src), spliceOpts{listAppend: true}, mutate)
	if err != nil || !spliced {
		t.Fatalf("listAppend: spliced=%v err=%v", spliced, err)
	}
	if !strings.Contains(string(opt), `  - { by: "human:a", at: "2026-06-25" }`) {
		t.Fatalf("listAppend must keep the original event's bytes:\n%s", opt)
	}
}
