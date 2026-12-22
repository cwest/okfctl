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

// prepare-content.test.mjs proves the two reader-only adjustments prepare-content
// makes to a doc: the replay test's directives never reach a built page, and a
// relative link to another published doc lands on that page's route.

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  stripTranscriptDirectives,
  rewriteDocLinks,
  pages,
  slugFor,
  sidebarSections,
  assertUniqueSidebarOrders,
  sidebar,
} from "../scripts/prepare-content.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const dist = join(here, "..", "dist");

test("a one-line transcript directive is dropped", () => {
  const md = "Text.\n\n<!-- transcript: exit 1 okfctl lint --strict mykb -->\n```text\n$ okfctl lint --strict mykb\n```\n";
  assert.equal(stripTranscriptDirectives(md), "Text.\n\n```text\n$ okfctl lint --strict mykb\n```\n");
});

test("a multi-line setup directive is dropped whole", () => {
  const md = 'A\n<!-- transcript: setup\n$ cp -R "$TRANSCRIPT_FIXTURES/x" x\n-->\nB\n';
  assert.equal(stripTranscriptDirectives(md), "A\nB\n");
});

test("other comments and directive text inside a code fence stay", () => {
  const md = "<!-- a note -->\n```text\n<!-- transcript: skip shown as an example -->\n```\n";
  assert.equal(stripTranscriptDirectives(md), md);
});

test("a relative link to a published doc points at its route", () => {
  const md = "See the [index guide](index-and-freshness.md#drift) and [install](../install.md).";
  assert.equal(
    rewriteDocLinks(md, "guides/curation-health.md"),
    "See the [index guide](/guides/index-and-freshness/#drift) and [install](/install/).",
  );
});

test("external links, unpublished docs, code spans and fences are untouched", () => {
  const md = [
    "[spec](https://example.com/SPEC.md) [prd](../PRD.md) `[x](search.md)`",
    "```markdown",
    "[tannin](search.md)",
    "```",
  ].join("\n");
  assert.equal(rewriteDocLinks(md, "guides/plugins.md"), md);
});

// Pages whose visible commands this change rewrote. A shown command naming the
// fixture variable is a page bug, not a directive, so it's checked per page as
// each page drops it; directives are checked on every page.
const FIXTURE_FREE = ["guides/curation-health", "guides/migrating", "guides/search", "guides/remote-sources", "guides/plugins"];

test("no built docs page carries a transcript directive or a fixture variable", async (t) => {
  if (!existsSync(dist)) {
    t.skip("site not built");
    return;
  }
  for (const p of pages) {
    const route = slugFor(p.out);
    const file = join(dist, route, "index.html");
    const html = await readFile(file, "utf8");
    assert.ok(!html.includes("transcript:"), `${file} still holds a transcript directive`);
    if (FIXTURE_FREE.includes(route)) {
      assert.ok(!html.includes("TRANSCRIPT_FIXTURES"), `${file} still names the fixture variable`);
    }
  }
});

// The sidebar order a page gets comes from where it sits in `pages`, counted
// within its section. Hand-typed numbers let two parallel guide PRs each add a
// page, renumber the ones after it, and merge cleanly into two pages with the
// same number. A position can't be shared.

// Today's live sidebar, group by group. A change that reorders it must update
// this list on purpose.
const LIVE_SIDEBAR = {
  "Start here": ["install", "concepts"],
  Guides: [
    "guides/authoring",
    "guides/importing",
    "guides/templates",
    "guides/index-and-freshness",
    "guides/inspect-and-repair",
    "guides/curation-health",
    "guides/trust-evaluation",
    "guides/search",
    "guides/graph",
    "guides/machine-output",
    "guides/go-api",
    "guides/migrating",
    "guides/versions",
    "guides/remote-sources",
    "guides/plugins",
    "guides/agent-skills",
    "guides/mcp",
  ],
  Reference: ["reference/commands", "reference/okfctl-search", "reference/rules"],
};

test("no page carries a hand-typed sidebarOrder", () => {
  const typed = pages.filter((p) => "sidebarOrder" in p).map((p) => p.src);
  assert.deepEqual(typed, []);
});

test("every page names a sidebar section", () => {
  const missing = pages.filter((p) => !p.section).map((p) => p.src);
  assert.deepEqual(missing, []);
});

test("sidebar order follows list position within each section", () => {
  const sections = sidebarSections([
    { src: "a.md", out: "a.md", section: "One" },
    { src: "b.md", out: "b.md", section: "Two" },
    { src: "c.md", out: "c.md", section: "One" },
  ]);
  assert.deepEqual(
    sections.map((s) => [s.label, s.pages.map((p) => [p.src, p.sidebarOrder])]),
    [
      ["One", [["a.md", 1], ["c.md", 2]]],
      ["Two", [["b.md", 1]]],
    ],
  );
});

test("a hand-typed sidebarOrder is refused rather than trusted", () => {
  assert.throws(
    () => sidebarSections([{ src: "a.md", out: "a.md", section: "One", sidebarOrder: 3 }]),
    /a\.md.*sidebarOrder/,
  );
});

test("two pages forced to the same order in one section fail (positive control)", () => {
  assert.throws(
    () =>
      assertUniqueSidebarOrders([
        {
          label: "Guides",
          pages: [
            { src: "guides/agent-skills.md", sidebarOrder: 10 },
            { src: "guides/plugins.md", sidebarOrder: 10 },
          ],
        },
      ]),
    /Guides.*order 10.*guides\/agent-skills\.md.*guides\/plugins\.md/,
  );
});

test("the same order in different sections is fine (negative control)", () => {
  assert.doesNotThrow(() =>
    assertUniqueSidebarOrders([
      { label: "Start here", pages: [{ src: "concepts.md", sidebarOrder: 1 }] },
      { label: "Guides", pages: [{ src: "guides/authoring.md", sidebarOrder: 1 }] },
    ]),
  );
});

test("the real page list passes and matches today's live sidebar (negative control)", () => {
  const sections = sidebarSections(pages);
  assert.doesNotThrow(() => assertUniqueSidebarOrders(sections));
  const derived = Object.fromEntries(
    sections.map((s) => [
      s.label,
      [...s.pages].sort((a, b) => a.sidebarOrder - b.sidebarOrder).map((p) => slugFor(p.out)),
    ]),
  );
  assert.deepEqual(derived, LIVE_SIDEBAR);
});

test("the Starlight sidebar is built from the same list", () => {
  assert.deepEqual(
    sidebar.map((g) => [g.label, g.items.map((i) => i.slug)]),
    Object.entries(LIVE_SIDEBAR),
  );
  const labels = new Map(pages.map((p) => [slugFor(p.out), p.sidebarLabel]));
  for (const g of sidebar) {
    for (const i of g.items) assert.equal(i.label, labels.get(i.slug), i.slug);
  }
});
