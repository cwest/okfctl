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

// prepare-content.mjs is the build-time TEMPLATING step for the site. It takes
// the repository's already-authored, user-facing Markdown under ../docs and
// copies it into src/content/docs/, prepending Starlight frontmatter (title,
// sidebar) so Starlight can render each page.
//
// This is deliberately NOT a generator. It imports no cobra, runs no okfctl,
// and invents no fact. The command reference in particular is consumed verbatim
// from ../docs/commands/README.md — the file that refdocs.TestCommandReference_NoDrift
// already proves is byte-for-byte in sync with the live command tree. A second
// doc generator here could drift from that first one; this script exists so that
// cannot happen. The site's only job is to render a file CI has already proven
// fresh.
//
// Every page written here is derived from an existing source file with a
// frontmatter header added and two reader-only adjustments: the replay test's
// `<!-- transcript: ... -->` directives are dropped, and relative links to other
// published docs point at their site routes. No prose changes. INTERNAL docs (docs/PRD.md, docs/plans/, docs/specs/,
// docs/adr/) are never touched — only user-facing content is published.

import { readFile, writeFile, mkdir, rm, cp } from "node:fs/promises";
import { existsSync } from "node:fs";
import { dirname, join, posix } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const siteRoot = join(here, "..");
const repoRoot = join(siteRoot, "..");
const docsRoot = join(repoRoot, "docs");
const outRoot = join(siteRoot, "src", "content", "docs");
const genRoot = join(outRoot, "_generated");

// YAML-escape a scalar we control (titles are ours, not user input), but stay
// safe against colons and quotes so the emitted frontmatter always parses.
function yamlString(s) {
  return JSON.stringify(String(s));
}

// Build a Starlight frontmatter block. `body` is appended verbatim — no fact is
// added, only the header Starlight needs to render the page.
//
// `slug` sets the page's PUBLISHED route, decoupling it from the on-disk path.
// Starlight uses the frontmatter `slug` as the canonical URL, so a file written
// under _generated/concepts.md publishes at /concepts/ — the build-artifact
// prefix never reaches the public URL space.
function withFrontmatter({ title, slug, sidebarLabel, sidebarOrder, description }, body) {
  const lines = ["---", `title: ${yamlString(title)}`];
  if (slug) lines.push(`slug: ${yamlString(slug)}`);
  if (description) lines.push(`description: ${yamlString(description)}`);
  if (sidebarLabel || sidebarOrder !== undefined) {
    lines.push("sidebar:");
    if (sidebarLabel) lines.push(`  label: ${yamlString(sidebarLabel)}`);
    if (sidebarOrder !== undefined) lines.push(`  order: ${sidebarOrder}`);
  }
  lines.push("---", "");
  // Body starts with a top-level "# Heading"; Starlight renders `title` as the
  // page H1, so drop the source's leading H1 to avoid a duplicate heading.
  const trimmed = body.replace(/^\uFEFF?#[^\n]*\n+/, "");
  return lines.join("\n") + trimmed;
}

// stripTranscriptDirectives removes the `<!-- transcript: ... -->` comments the
// doc replay test reads. They tell the test how to set up and check a block;
// a reader has no use for them, and Markdown passes HTML comments straight
// into the page source. Lines inside fenced code blocks are left alone.
export function stripTranscriptDirectives(markdown) {
  const out = [];
  let fence = null;
  let inDirective = false;
  for (const line of markdown.split("\n")) {
    const trimmed = line.trim();
    if (inDirective) {
      if (trimmed.endsWith("-->")) inDirective = false;
      continue;
    }
    const f = trimmed.match(/^(```|~~~)/);
    if (f) {
      if (fence === null) fence = f[1];
      else if (trimmed.startsWith(fence)) fence = null;
      out.push(line);
      continue;
    }
    if (fence === null && trimmed.startsWith("<!-- transcript:")) {
      if (!trimmed.endsWith("-->")) inDirective = true;
      continue;
    }
    out.push(line);
  }
  return out.join("\n");
}

// rewriteDocLinks turns a relative link to another published doc
// (`[guide](index-and-freshness.md#anchor)`) into that page's clean route
// (`/guides/index-and-freshness/#anchor`). On GitHub the .md link works; on
// the site the same href would resolve under the current page's route and
// 404. Links inside fenced code blocks and inline code are left alone, and so
// is any link whose target isn't a published doc.
export function rewriteDocLinks(markdown, fromSrc, pageList = pages) {
  const routes = new Map(pageList.map((p) => [p.src, `/${slugFor(p.out)}/`]));
  const fromDir = posix.dirname(fromSrc);
  const rewrite = (text) =>
    text.replace(/\]\(([^)\s#]+\.md)(#[^)\s]*)?\)/g, (m, target, frag = "") => {
      if (/^[a-z][a-z0-9+.-]*:/i.test(target) || target.startsWith("/")) return m;
      const route = routes.get(posix.normalize(posix.join(fromDir, target)));
      return route ? `](${route}${frag})` : m;
    });
  const out = [];
  let fence = null;
  for (const line of markdown.split("\n")) {
    const f = line.trim().match(/^(```|~~~)/);
    if (f) {
      if (fence === null) fence = f[1];
      else if (line.trim().startsWith(fence)) fence = null;
      out.push(line);
      continue;
    }
    if (fence !== null) {
      out.push(line);
      continue;
    }
    // Rewrite only outside inline code spans.
    out.push(line.split(/(`[^`]*`)/).map((part, i) => (i % 2 ? part : rewrite(part))).join(""));
  }
  return out.join("\n");
}

// Each entry maps ONE user-facing source doc to ONE published page. The source
// must exist; a missing source is a hard error (better a red build than a
// silently missing page). No entry points at docs/PRD.md, docs/plans/,
// docs/specs/, or docs/adr/ — those are internal and stay unpublished.
//
// `out` is where the page is WRITTEN on disk — under the private _generated/
// staging dir (gitignored). `slug` is where the page is PUBLISHED — the clean,
// permanent URL. The two are decoupled on purpose: keep the templated files out
// of the tracked tree, but never leak the _generated/ build-artifact prefix into
// a public URL. The slug is derived from `out` (drop the ".md") so the two
// cannot drift; a bespoke slug can still be set explicitly if ever needed.
//
// `title` replaces the source doc's H1 on the published page, so it must match
// that H1 (inline-code backticks dropped). tests/page-titles.test.mjs enforces
// this and holds the short, commented list of deliberate exceptions.
//
// `section` is the sidebar group the page sits in. The page's place in that
// group is its position in this list among pages of the same section; there is
// no hand-typed order number (see sidebarSections). To add a guide, insert its
// entry where it should appear.
export const pages = [
  {
    // The start page: docs/README.md sends new readers here first.
    src: "install.md",
    section: "Start here",
    out: "install.md",
    title: "Install",
    sidebarLabel: "Install",
    description: "Install okfctl and its search plugin with the install script, Homebrew, a Windows or macOS or Linux archive, a Debian or RPM package, or go install.",
  },
  {
    src: "concepts.md",
    section: "Start here",
    out: "concepts.md",
    title: "Concepts",
    sidebarLabel: "Concepts",
    description: "The core OKF ideas okfctl works with: bundles, nodes, the link graph, and the reserved files.",
  },
  {
    src: "guides/authoring.md",
    section: "Guides",
    out: "guides/authoring.md",
    title: "Starting and authoring a bundle",
    sidebarLabel: "Authoring a bundle",
  },
  {
    src: "guides/importing.md",
    section: "Guides",
    out: "guides/importing.md",
    title: "Adopting an existing Markdown tree",
    sidebarLabel: "Importing a Markdown tree",
    description: "Turn a folder of Markdown notes into an OKF bundle with okfctl bundle import: plan it as a dry run, give each note a type with ordered rules, and write it with every body byte unchanged. Or convert the files in place with node adopt.",
  },
  {
    src: "guides/templates.md",
    section: "Guides",
    out: "guides/templates.md",
    title: "Type templates",
    sidebarLabel: "Type templates",
    description: "Write down your team's rules for one type of note as an okfctl type template, start new notes from it, and check every note against it in CI.",
  },
  {
    src: "guides/index-and-freshness.md",
    section: "Guides",
    out: "guides/index-and-freshness.md",
    title: "Keeping index.md current and fixing freshness drift",
    sidebarLabel: "Index & freshness",
  },
  {
    src: "guides/inspect-and-repair.md",
    section: "Guides",
    out: "guides/inspect-and-repair.md",
    title: "Inspecting and repairing nodes",
    sidebarLabel: "Inspect & repair nodes",
    description: "List and read the nodes in an OKF bundle, fix modified dates that disagree with git, and turn a folder's index.md note into a node other OKF tools can see.",
  },
  {
    src: "guides/curation-health.md",
    section: "Guides",
    out: "guides/curation-health.md",
    title: "Curation health: lint, analyze, and --strict in CI",
    sidebarLabel: "Curation health",
  },
  {
    src: "guides/trust-evaluation.md",
    section: "Guides",
    out: "guides/trust-evaluation.md",
    title: "Trust evaluation",
    sidebarLabel: "Trust evaluation",
    description: "Check that every node carries a grade and a source a reader can follow, fail CI when one doesn't, record who checked a node with node verify, and write a worksheet for checking the claims against their sources.",
  },
  {
    src: "guides/search.md",
    section: "Guides",
    out: "guides/search.md",
    title: "Search: core lexical/graph and the semantic plugin",
    sidebarLabel: "Search",
  },
  {
    src: "guides/graph.md",
    section: "Guides",
    out: "guides/graph.md",
    title: "Seeing the link graph",
    sidebarLabel: "Link graph",
    description: "Draw a bundle's link graph in your browser with okfctl serve, or export it as JSON or Graphviz DOT with okfctl graph export, and spot orphan notes in both.",
  },
  {
    src: "guides/machine-output.md",
    section: "Guides",
    out: "guides/machine-output.md",
    title: "Machine-readable output: --format json",
    sidebarLabel: "Machine-readable output",
    description: "Read okfctl's lint, analyze, search, eval transparency, node verify, and bundle import results from a script as one versioned JSON envelope, with error codes to branch on when a command fails.",
  },
  {
    src: "guides/go-api.md",
    section: "Guides",
    out: "guides/go-api.md",
    title: "Using okfctl from Go",
    sidebarLabel: "Go API",
    description: "Import github.com/cwest/okfctl/pkg/okf to load, validate, lint, analyze, graph, and search an OKF bundle from a Go program with the code okfctl runs, and see what each release may change.",
  },
  {
    src: "guides/migrating.md",
    section: "Guides",
    out: "guides/migrating.md",
    title: "Migrating a bundle to OKF v0.3",
    sidebarLabel: "Migrating",
  },
  {
    src: "guides/versions.md",
    section: "Guides",
    out: "guides/versions.md",
    title: "How okfctl reads a bundle's OKF version",
    sidebarLabel: "OKF versions",
    description: "How okfctl finds the OKF version a bundle declares, how paths and trust tiers read under v0.3, and what happens with an older or unknown version.",
  },
  {
    src: "guides/remote-sources.md",
    section: "Guides",
    out: "guides/remote-sources.md",
    title: "Remote sources: registry and connect",
    sidebarLabel: "Remote sources",
  },
  {
    src: "guides/plugins.md",
    section: "Guides",
    out: "guides/plugins.md",
    title: "Extending okfctl with plugins",
    sidebarLabel: "Plugins",
  },
  {
    src: "guides/agent-skills.md",
    section: "Guides",
    out: "guides/agent-skills.md",
    title: "Using okfctl from an AI agent",
    sidebarLabel: "Agent skills",
    description: "Install okfctl's six agent skills in any Agent Plugins client so an AI agent does every OKF bundle read and write through okfctl, checks its setup after each upgrade, and authors, checks, migrates, and searches bundles with the right commands.",
  },
  {
    src: "guides/mcp.md",
    section: "Guides",
    out: "guides/mcp.md",
    title: "Connecting an MCP client",
    sidebarLabel: "MCP server",
    description: "Run okfctl mcp serve so an MCP client can search an OKF bundle, read its link graph, see lint findings, and get stats, each answer exactly what the okfctl command prints.",
  },
  {
    // THE anti-drift page. Consumed verbatim from the CI-proven generated file.
    src: "commands/README.md",
    section: "Reference",
    out: "reference/commands.md",
    title: "Command reference",
    sidebarLabel: "Command reference",
    description: "Every okfctl command: what it does, its flags, and an example you can run.",
  },
  {
    // The bundled plugin's reference, generated by cmd/gendocs from the plugin's
    // own command tree. internal/lockstep fails when a binary in
    // .goreleaser.yaml has no entry here.
    src: "commands/okfctl-search.md",
    section: "Reference",
    out: "reference/okfctl-search.md",
    title: "okfctl-search command reference",
    sidebarLabel: "okfctl-search reference",
    description: "Every okfctl-search command and flag: semantic search, the index build, and related-node lookup.",
  },
  {
    // The lint rule reference, generated by cmd/gendocs from the registry in
    // internal/okf/rules.go. Each rule's help URI points at an anchor here, so
    // this page's route (/reference/rules/) is part of the rule-ID contract.
    src: "commands/rules.md",
    section: "Reference",
    out: "reference/rules.md",
    title: "Rule reference",
    sidebarLabel: "Rule reference",
    description: "Every rule okfctl lint and eval transparency report, with its stable rule ID, the check name, and the command that runs it.",
  },
];

// sidebarSections groups the pages by `section`, in the order each section
// first appears, and numbers each page by its position within its section
// (1, 2, 3, …). The list order IS the sidebar order: adding a guide is one entry
// in the right place, and no other page's number changes. A hand-typed
// `sidebarOrder` is refused, because two open PRs that each renumber the pages
// after their new one merge cleanly into two pages with the same number.
export function sidebarSections(pageList = pages) {
  const sections = new Map();
  for (const page of pageList) {
    if ("sidebarOrder" in page) {
      throw new Error(
        `prepare-content: ${page.src} sets sidebarOrder; the order comes from its position in the pages list.`,
      );
    }
    if (!page.section) throw new Error(`prepare-content: ${page.src} has no sidebar section.`);
    if (!sections.has(page.section)) sections.set(page.section, []);
    const list = sections.get(page.section);
    list.push({ ...page, sidebarOrder: list.length + 1 });
  }
  const out = [...sections].map(([label, list]) => ({ label, pages: list }));
  assertUniqueSidebarOrders(out);
  return out;
}

// assertUniqueSidebarOrders fails when two pages in one section share an order;
// the sidebar order between them would be undefined. Positions can't collide,
// so this guards the derivation itself.
export function assertUniqueSidebarOrders(sections) {
  for (const { label, pages: list } of sections) {
    const seen = new Map();
    for (const page of list) {
      const prior = seen.get(page.sidebarOrder);
      if (prior) {
        throw new Error(
          `prepare-content: section "${label}" has order ${page.sidebarOrder} on both ${prior.src} and ${page.src}.`,
        );
      }
      seen.set(page.sidebarOrder, page);
    }
  }
}

// sidebar is the Starlight sidebar config, built from the same list so the
// rendered order and the frontmatter order cannot disagree. Entries name the
// PUBLISHED slug: `autogenerate` keys off the on-disk _generated/ directory and
// would fight the slug override.
export const sidebar = sidebarSections().map(({ label, pages: list }) => ({
  label,
  items: list.map((p) => ({ label: p.sidebarLabel, slug: slugFor(p.out) })),
}));

// slugFor derives the clean, published route from the on-disk `out` path by
// dropping the trailing ".md". This is the single source of truth for a page's
// URL: prepare-content stamps it into frontmatter, and astro.config imports the
// same mapping to build the legacy-path redirects, so the two cannot drift.
export function slugFor(out) {
  return out.replace(/\.md$/, "");
}

// LEGACY_TO_CLEAN maps each old _generated/* route (paths people may already
// have shared) to its clean replacement. Consumed by astro.config.mjs to emit
// redirect stubs so a shared /_generated/... link never 404s.
export const LEGACY_TO_CLEAN = Object.fromEntries(
  pages.map((p) => {
    const clean = slugFor(p.out);
    return [`/_generated/${clean}`, `/${clean}`];
  }),
);

async function main() {
  // Start clean so a removed/renamed source cannot leave a stale page behind.
  await rm(genRoot, { recursive: true, force: true });
  await mkdir(genRoot, { recursive: true });

  for (const page of sidebarSections().flatMap((s) => s.pages)) {
    const srcPath = join(docsRoot, page.src);
    if (!existsSync(srcPath)) {
      throw new Error(
        `prepare-content: source doc not found: ${srcPath}. ` +
          `This step only copies existing docs; it never invents content.`,
      );
    }
    const body = await readFile(srcPath, "utf8");
    const outPath = join(genRoot, page.out);
    await mkdir(dirname(outPath), { recursive: true });
    // Publish at the clean slug derived from `out`; the file stays under the
    // private _generated/ staging dir but its URL drops that prefix.
    const slug = slugFor(page.out);
    const published = rewriteDocLinks(stripTranscriptDirectives(body), page.src);
    await writeFile(outPath, withFrontmatter({ ...page, slug }, published), "utf8");
    console.log(`prepared ${page.src} -> _generated/${page.out} (published at /${slug}/)`);
  }

  // Images a page shows (`![...](../assets/x.png)`) live in docs/assets/. The
  // pages are written under _generated/ with the same layout as docs/, so a
  // copy of docs/assets/ beside them keeps each relative image path working.
  await cp(join(docsRoot, "assets"), join(genRoot, "assets"), { recursive: true });

  console.log(`prepare-content: wrote ${pages.length} pages to ${genRoot}`);
}

// Only run the copy step when invoked directly (`node prepare-content.mjs`).
// astro.config.mjs imports this module for LEGACY_TO_CLEAN and must not trigger
// a rebuild as a side effect of the import.
if (import.meta.url === `file://${process.argv[1]}`) {
  main().catch((err) => {
    console.error(err);
    process.exit(1);
  });
}
