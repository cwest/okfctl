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

import { stripTranscriptDirectives, rewriteDocLinks, pages, slugFor } from "../scripts/prepare-content.mjs";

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
