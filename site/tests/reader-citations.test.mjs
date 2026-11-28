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

// reader-citations.test.mjs guards two defects a reader of okfctl.dev hits:
//
//   1. A bare section sign. "(OKF §11.1)" means nothing to someone who has
//      never opened the spec. Prose says the rule in plain words; where the
//      source helps, it links the section BY NAME, so the link text alone says
//      what it is: <a href="…SPEC.md#111-bundle-conformance">the spec's
//      conformance rules</a>. A section sign is allowed only inside link text
//      that also names the section in words.
//   2. A flag rendered with an en dash. The site's typographer turns a bare
//      "--strict" in prose into "–strict", which fails when pasted into a
//      terminal. Flags in prose belong in inline code, where the typographer
//      does not reach.
//
// Both checks read the BUILT output in dist/, the bytes GitHub Pages serves.
// Code blocks and inline code are excluded: terminal output there is the
// binary's own text, quoted exactly.
//
// SECTION_SIGN_ALLOWLIST holds the pages that still carry a bare section sign
// while their prose is rewritten. It may only shrink: an entry whose page has
// no bare section sign left fails the test, so the fix and the allowlist edit
// land together.

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile, readdir } from "node:fs/promises";
import { existsSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const dist = join(here, "..", "dist");

export const SECTION_SIGN_ALLOWLIST = new Set([
  "index.html",
  "concepts/index.html",
  "guides/authoring/index.html",
  "guides/curation-health/index.html",
  "guides/index-and-freshness/index.html",
  "guides/migrating/index.html",
]);

// readerText reduces a page to the prose a reader sees: no scripts, styles,
// comments, code blocks, or inline code. A link whose text names its section
// in words (a section sign plus at least one word of three or more letters
// that isn't "OKF" or "spec") is dropped, since that link is the sanctioned
// form. Every other tag is removed and its text kept.
export function readerText(html) {
  return html
    .replace(/<script\b[\s\S]*?<\/script>/gi, " ")
    .replace(/<style\b[\s\S]*?<\/style>/gi, " ")
    .replace(/<!--[\s\S]*?-->/g, " ")
    .replace(/<pre\b[\s\S]*?<\/pre>/gi, " ")
    .replace(/<code\b[\s\S]*?<\/code>/gi, " ")
    .replace(/<a\b[^>]*>([\s\S]*?)<\/a>/gi, (whole, inner) =>
      namesItsSection(inner) ? " " : inner,
    )
    .replace(/<[^>]+>/g, " ");
}

function namesItsSection(linkHTML) {
  const text = linkHTML.replace(/<[^>]+>/g, " ");
  if (!text.includes("§")) return false;
  const words = text.match(/[A-Za-z]{3,}/g) ?? [];
  return words.some((w) => !/^(okf|spec)$/i.test(w));
}

// bareSectionSigns returns each section sign a reader sees outside a named
// link, with context.
export function bareSectionSigns(html) {
  const text = readerText(html).replace(/\s+/g, " ");
  const out = [];
  let i = text.indexOf("§");
  while (i !== -1) {
    out.push(text.slice(Math.max(0, i - 30), i + 20));
    i = text.indexOf("§", i + 1);
  }
  return out;
}

// enDashedFlags returns each place an en dash sits where a "--flag" was
// written: at the start of a word and directly before a lowercase letter.
// A range like "2026–2027" or a spaced dash between words stays silent.
export function enDashedFlags(html) {
  const text = readerText(html).replace(/\s+/g, " ");
  const out = [];
  const re = /(^|[\s(“"'])–[a-z][a-z0-9-]*/g;
  let m;
  while ((m = re.exec(text)) !== null) {
    out.push(text.slice(Math.max(0, m.index - 25), m.index + m[0].length + 10));
  }
  return out;
}

async function walk(dir) {
  const out = [];
  for (const ent of await readdir(dir, { withFileTypes: true })) {
    const p = join(dir, ent.name);
    if (ent.isDirectory()) out.push(...(await walk(p)));
    else out.push(p);
  }
  return out;
}

async function builtPages() {
  const pages = [];
  for (const f of (await walk(dist)).filter((f) => f.endsWith(".html"))) {
    const html = await readFile(f, "utf8");
    if (/http-equiv=["']?refresh/i.test(html)) continue; // redirect stubs
    pages.push({ rel: relative(dist, f).split("\\").join("/"), html });
  }
  return pages;
}

test("dist/ exists (build ran first)", () => {
  assert.ok(existsSync(dist), "dist/ not found: run `npm run build` before the test suite");
});

test("no published page shows a bare section sign outside the allowlist", async () => {
  const offenders = [];
  for (const { rel, html } of await builtPages()) {
    if (SECTION_SIGN_ALLOWLIST.has(rel)) continue;
    for (const ctx of bareSectionSigns(html)) offenders.push(`${rel}: …${ctx}…`);
  }
  assert.deepEqual(
    offenders,
    [],
    "these pages show a bare section sign. Say the rule in plain words, or link " +
      "the section by name (link text that says what the section is):\n  " +
      offenders.join("\n  "),
  );
});

test("every allowlisted page still has a bare section sign (the allowlist only shrinks)", async () => {
  const pages = new Map((await builtPages()).map((p) => [p.rel, p.html]));
  const stale = [...SECTION_SIGN_ALLOWLIST].filter(
    (rel) => !pages.has(rel) || bareSectionSigns(pages.get(rel)).length === 0,
  );
  assert.deepEqual(
    stale,
    [],
    "remove these from SECTION_SIGN_ALLOWLIST; they have no bare section sign left:\n  " +
      stale.join("\n  "),
  );
});

test("no published page renders a flag with an en dash", async () => {
  const offenders = [];
  for (const { rel, html } of await builtPages()) {
    for (const ctx of enDashedFlags(html)) offenders.push(`${rel}: …${ctx}…`);
  }
  assert.deepEqual(
    offenders,
    [],
    "these pages render a --flag as an en dash, which fails when pasted into a " +
      "terminal. Put the flag in inline code:\n  " +
      offenders.join("\n  "),
  );
});

// POSITIVE CONTROLS: the detectors must bite.
test("positive control: a bare section sign is caught", () => {
  for (const html of [
    `<p>validate fails only on what the spec calls nonconformant (OKF §11.1).</p>`,
    `<p>v0.3 has two breaking changes (§13.1).</p>`,
    `<p>See <a href="https://example.com/SPEC.md#111-bundle-conformance">§11.1</a>.</p>`,
    `<p>See <a href="https://example.com/SPEC.md">OKF §11.1</a>.</p>`,
  ]) {
    assert.ok(bareSectionSigns(html).length > 0, `missed a bare section sign: ${html}`);
  }
});

test("positive control: an en-dashed flag is caught", () => {
  for (const html of [
    `<p>lint –strict is the gate for CI.</p>`,
    `<p>Pass –dry-run first.</p>`,
    `<p>OKFCTL_EDITOR=“code –wait” fails.</p>`,
  ]) {
    assert.ok(enDashedFlags(html).length > 0, `missed an en-dashed flag: ${html}`);
  }
});

// NEGATIVE CONTROLS: the load-bearing half. Each is something the site may ship.
test("negative control: a link that names its section, and code, pass", () => {
  for (const html of [
    `<p>See <a href="https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#111-bundle-conformance">the spec's conformance rules</a>.</p>`,
    `<p>See <a href="https://example.com/SPEC.md#111-bundle-conformance">§11.1 Bundle conformance</a>.</p>`,
    `<pre><code>FAIL x.md: (§8)</code></pre>`,
    `<p>Run <code>grep §</code> to find them.</p>`,
    `<script>const s = "§1";</script><p>No sign here.</p>`,
  ]) {
    assert.deepEqual(bareSectionSigns(html), [], `false positive: ${html}`);
  }
});

test("negative control: code flags, ranges, and spaced dashes pass", () => {
  for (const html of [
    `<p>Run lint <code>--strict</code> in CI.</p>`,
    `<p>Releases 2026–2027 shipped.</p>`,
    `<p>Pages 3–5 cover it.</p>`,
    `<p>one thing – another thing</p>`,
    `<pre><code>okfctl lint --strict</code></pre>`,
  ]) {
    assert.deepEqual(enDashedFlags(html), [], `false positive: ${html}`);
  }
});
