# Migrating a bundle to OKF v0.3

Got a bundle written to OKF v0.1 or v0.2, or one that never said which version
it follows? `okfctl migrate` moves it to v0.3. You plan, preview, apply, and
then settle by hand whatever it couldn't do. Nothing on disk changes until you
apply. The plan is a JSON file you can read ahead of
time, and one bundle always gets one plan.

Two things changed between versions, and they're what `migrate` fixes:

- v0.1 kept a node's date in `timestamp` and its sources in a `# Citations`
  list at the bottom of the body. v0.3 puts the two in frontmatter, as
  `generated.at` and `sources`, and cites each source with a footnote.
- v0.2 read a link like `wine/acidity.md` from the bundle root. v0.3 reads it
  from the directory of the file it's in, and uses a leading `/` for a link
  from the root.

## A migration, start to finish

The example bundle has two nodes. Older bundles declared their version in a
`.okf` file, and this one's says `okf_version: 0.1`.

```text
mykb/.okf
mykb/index.md         links to both nodes
mykb/log.md
mykb/wine/acidity.md
mykb/wine/tannin.md
```

`wine/acidity.md` has a `timestamp` and a `# Citations` list:

```markdown
---
type: Reference
title: Acidity
timestamp: 2026-06-02T09:15:00Z
---

# Acidity

Acidity makes a wine taste fresh.

# Citations
- https://en.wikipedia.org/wiki/Acids_in_wine
```

`wine/tannin.md` has the same two, plus a link written from the bundle root and a
citation that's only a sentence:

```markdown
---
type: Reference
title: Tannin
timestamp: 2026-05-28T22:53:05Z
---

# Tannin

Tannin is the drying grip in red wine. It balances against
[acidity](wine/acidity.md).

# Citations
- https://en.wikipedia.org/wiki/Tannin
- Tasting notes from the 2025 Montalcino trip, no link.
```

### 1. Plan

<!-- transcript: setup
$ cp -R "$TRANSCRIPT_FIXTURES/migrating/mykb" mykb
-->
```text
$ okfctl migrate mykb --plan migrate-plan.json --generated-by human:casey
Wrote migrate-plan.json: 2 file(s) with deterministic edits (8 edit(s)), 2 judgment item(s).
version: 0.1 -> hold (1 prose-citation/missing-actor item(s) still rely on the §12.1 fallback that declaring v0.3 turns off; resolve them and re-plan, or re-plan with --force-declare)
edits: 2 file(s); timestamp->generated 2, citations->sources 2, citation titles->sources 0, root-relative links->/ 1, root-relative path fields->/ 0, timestamps->RFC 3339 0
attribution: source ids 2, footnote definitions 2, body references->footnotes 0
citation lists: removed 1, kept 1
judgment: 2 item(s); citations-kept 1, prose-citation 1
2 item(s) need a decision before they can migrate; see the plan file.
```

Nothing in the bundle changed. The plan went to `migrate-plan.json` and nowhere else.
The `edits:` line is the summary of what will change: two timestamps renamed,
two web citations turned into sources, one link given a leading `/`. Under it,
`judgment:` counts the two calls `migrate` leaves to you.

About `--generated-by`: OKF records who wrote a node next to the date it was
written, and `migrate` won't rename `timestamp` until it knows who that was.
Give it a person or process, written as an actor like `human:casey`. Leave it
off and each rename waits as a `missing-actor` item.

The two judgment items trace back to the Montalcino line. There's nothing in it a
reader could open, and `migrate` won't make up a source for it. With nowhere
else for the line to live, `tannin.md` hangs on to its `# Citations` list. Here
are the two items in the plan file:

```json
"judgment": [
  {
    "path": "wine/tannin.md",
    "kind": "prose-citation",
    "context": "- Tasting notes from the 2025 Montalcino trip, no link."
  },
  {
    "path": "wine/tannin.md",
    "kind": "citations-kept",
    "context": "entry 2: names no resource, so no source holds it"
  }
]
```

The `version:` line says `hold`. For now the bundle goes on declaring v0.1, and
[step 4](#4-settle-the-judgment-item-and-declare-v03) explains why and how to
finish.

### 2. Preview

`--dry-run` prints the changes the apply step would make, and writes nothing:

```text
$ okfctl migrate mykb --apply --plan migrate-plan.json --dry-run
--- a/wine/acidity.md
+++ b/wine/acidity.md
@@ -1,12 +1,14 @@
 ---
 type: Reference
 title: Acidity
-timestamp: 2026-06-02T09:15:00Z
+generated: {by: "human:casey", at: "2026-06-02T09:15:00Z"}
+sources:
+  - id: cite-1
+    resource: "https://en.wikipedia.org/wiki/Acids_in_wine"
 ---

 # Acidity

 Acidity makes a wine taste fresh.

-# Citations
-- https://en.wikipedia.org/wiki/Acids_in_wine
+[^cite-1]: https://en.wikipedia.org/wiki/Acids_in_wine
--- a/wine/tannin.md
+++ b/wine/tannin.md
@@ -1,13 +1,18 @@
 ---
 type: Reference
 title: Tannin
-timestamp: 2026-05-28T22:53:05Z
+generated: {by: "human:casey", at: "2026-05-28T22:53:05Z"}
+sources:
+  - id: cite-1
+    resource: "https://en.wikipedia.org/wiki/Tannin"
 ---

 # Tannin

 Tannin is the drying grip in red wine. It balances against
-[acidity](wine/acidity.md).
+[acidity](/wine/acidity.md).
+
+[^cite-1]: https://en.wikipedia.org/wiki/Tannin

 # Citations
 - https://en.wikipedia.org/wiki/Tannin
version: 0.1 -> hold (1 prose-citation/missing-actor item(s) still rely on the §12.1 fallback that declaring v0.3 turns off; resolve them and re-plan, or re-plan with --force-declare)
edits: 2 file(s); timestamp->generated 2, citations->sources 2, citation titles->sources 0, root-relative links->/ 1, root-relative path fields->/ 0, timestamps->RFC 3339 0
attribution: source ids 2, footnote definitions 2, body references->footnotes 0
citation lists: removed 1, kept 1
judgment: 2 item(s); citations-kept 1, prose-citation 1
2 file(s) would change (dry run; nothing written).
```

Each web citation became a `sources` entry with an `id`, and its text
became a footnote with the same label, `[^cite-1]`. OKF links a claim to its
source through that label. These entries came with no label of their own, and
each id is `cite-` plus the entry's place in the list.

Now check the bottom of each file. `acidity.md` loses its `# Citations` list,
since each line in it now lives in a source and a footnote. `tannin.md` holds on to
its list because the Montalcino line has no other home. `migrate` deletes a
list only when nothing in it would be lost.

### 3. Apply

```text
$ okfctl migrate mykb --apply --plan migrate-plan.json
migrated wine/acidity.md
migrated wine/tannin.md
2 file(s) migrated; okf_version declaration held: bundle still declares v0.1 (v0.2 fallbacks apply, §12.1).
hint: after committing, list that commit's SHA in .okf-drift-ignore-revs so strict drift skips the mechanical edits (like git blame --ignore-revs-file).
bundle valid
note: 2 judgment item(s) were not applied (they need a decision; see the plan file).
```

The content edits are on disk and the bundle still validates. It stays at v0.1
until you settle the judgment item.

Take the hint. Commit the result and add that commit's SHA to
`.okf-drift-ignore-revs`. If you skip it, `validate --strict` reports each file
the migration touched as changed in git with no matching date change. The
[index and freshness guide](index-and-freshness.md) explains that file.

### 4. Settle the judgment item and declare v0.3

Why does the version wait? Tools may still read the old `# Citations` list and
the old `timestamp` key in a v0.1 or v0.2 bundle
([the spec's rules for older bundles](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#121-bundles-from-earlier-versions)).
In a v0.3 bundle they won't. Declare v0.3 now and the Montalcino citation
vanishes for anyone reading the bundle as v0.3.

Give the citation something to point at. Open `wine/tannin.md` and turn the
Montalcino line to a link:

```markdown
- [Tasting notes, 2025 Montalcino trip](https://example.com/montalcino-2025)
```

Then plan and apply again:

<!-- transcript: setup
$ grep -v Montalcino mykb/wine/tannin.md > tannin.tmp
$ echo '- [Tasting notes, 2025 Montalcino trip](https://example.com/montalcino-2025)' >> tannin.tmp
$ mv tannin.tmp mykb/wine/tannin.md
-->
```text
$ okfctl migrate mykb --plan migrate-plan.json --generated-by human:casey
Wrote migrate-plan.json: 1 file(s) with deterministic edits (3 edit(s)), 0 judgment item(s).
version: 0.1 -> declare v0.3
edits: 1 file(s); timestamp->generated 0, citations->sources 1, citation titles->sources 0, root-relative links->/ 0, root-relative path fields->/ 0, timestamps->RFC 3339 0
attribution: source ids 1, footnote definitions 1, body references->footnotes 0
citation lists: removed 1, kept 0
judgment: 0 item(s); none
$ okfctl migrate mykb --apply --plan migrate-plan.json
migrated wine/tannin.md
1 file(s) migrated; bundle declares v0.3.
hint: after committing, list that commit's SHA in .okf-drift-ignore-revs so strict drift skips the mechanical edits (like git blame --ignore-revs-file).
bundle valid as v0.3
$ okfctl bundle info mykb
nodes: 2
reserved: 2
okf_version: 0.3 (declared in index.md)
```

The `version:` line now says `declare v0.3`, and `bundle info` agrees. The new
link became a second source, `cite-2`, with the link text as its `title`, and
because each entry in `tannin.md`'s `# Citations` list now has a source and a
footnote, the list itself is gone. The root `index.md` starts with
`okf_version: "0.3"`. `migrate` bumped the old `.okf` file to match.

You can also skip settling an item: plan with `--force-declare` and the bundle
declares v0.3 anyway, with the plan recording that you chose to and the summary
counting the citations or dates a v0.3 reader will lose.

Running `migrate` again on a migrated bundle changes nothing:

```text
$ okfctl migrate mykb --plan again.json
Wrote again.json: 0 file(s) with deterministic edits (0 edit(s)), 0 judgment item(s).
version: 0.3 -> keep (already v0.3)
edits: 0 file(s); timestamp->generated 0, citations->sources 0, citation titles->sources 0, root-relative links->/ 0, root-relative path fields->/ 0, timestamps->RFC 3339 0
judgment: 0 item(s); none
```

With each count at zero, it's safe to run in CI.

## When a citation has nothing to link to

Some sources can't be opened by a reader, like your own notes and test runs and
private tools. OKF still lets them be sources, and a source's `resource` can hold a
short description in words in place of a link
([how the spec defines sources](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#51-provenance-sources)).
`migrate` never writes that description for you. You add it to the plan file,
and `--resolve` makes it a source.

This example uses a second copy of the bundle, `notes-kb`, as it stood after
step 3, with the Montalcino line still plain text and a fresh plan in
`migrate-plan.json`. Edit the plan and add a `resource` to the `prose-citation`
item (a `title` is optional):

```json
{
  "path": "wine/tannin.md",
  "kind": "prose-citation",
  "context": "- Tasting notes from the 2025 Montalcino trip, no link.",
  "resource": "tasting notes kept by the author, 2025 Montalcino trip (not published)"
}
```

Then plan again with `--resolve`, and apply:

<!-- transcript: setup
$ cp -R "$TRANSCRIPT_FIXTURES/migrating/mykb" notes-kb
$ okfctl migrate notes-kb --plan migrate-plan.json --generated-by human:casey
$ okfctl migrate notes-kb --apply --plan migrate-plan.json
$ okfctl migrate notes-kb --plan migrate-plan.json --generated-by human:casey
$ sed 's|"context": "- Tasting notes from the 2025 Montalcino trip, no link."|&, "resource": "tasting notes kept by the author, 2025 Montalcino trip (not published)"|' migrate-plan.json > plan.tmp
$ mv plan.tmp migrate-plan.json
-->
<!-- transcript: exit 1 okfctl migrate notes-kb --apply --plan migrate-plan.json --dry-run -->
```text
$ okfctl migrate notes-kb --apply --plan migrate-plan.json --dry-run
okfctl: migrate-plan.json: 1 judgment item(s) carry a resource that is not planned yet; plan them first: okfctl migrate notes-kb --plan migrate-plan.json --resolve migrate-plan.json
$ okfctl migrate notes-kb --plan migrate-plan.json --resolve migrate-plan.json --generated-by human:casey
Wrote migrate-plan.json: 1 file(s) with deterministic edits (3 edit(s)), 1 judgment item(s).
resolved: 1 prose-citation item(s) from --resolve, planned as sources.
version: 0.1 -> declare v0.3
edits: 1 file(s); timestamp->generated 0, citations->sources 1, citation titles->sources 0, root-relative links->/ 0, root-relative path fields->/ 0, timestamps->RFC 3339 0
attribution: source ids 1, footnote definitions 1, body references->footnotes 0
citation lists: removed 1, kept 0
judgment: 1 item(s); source-title-unnamed 1
1 item(s) need a decision before they can migrate; see the plan file.
$ okfctl migrate notes-kb --apply --plan migrate-plan.json
migrated wine/tannin.md
1 file(s) migrated; bundle declares v0.3.
hint: after committing, list that commit's SHA in .okf-drift-ignore-revs so strict drift skips the mechanical edits (like git blame --ignore-revs-file).
bundle valid as v0.3
note: 1 judgment item(s) were not applied (they need a decision; see the plan file).
```

The first command hit a guard. Apply won't run a plan with a `resource` that
hasn't been planned, and your edit to the plan file can't get skipped by
accident. After `--resolve` the bundle declares v0.3, and `wine/tannin.md` lists
the description as source `cite-2`:

```markdown
sources:
  - id: cite-1
    resource: "https://en.wikipedia.org/wiki/Tannin"
  - id: cite-2
    resource: "tasting notes kept by the author, 2025 Montalcino trip (not published)"
...
[^cite-2]: Tasting notes from the 2025 Montalcino trip, no link.
```

That leaves `source-title-unnamed`. It wants the name of the work. Put a
`title` on the source in frontmatter (or on the resolution ahead of the plan).
This one doesn't hold back the version.

`--resolve` can read the plan file itself, as here, and also an older plan. Edit the
citation's text after writing the resolution and the plan fails, leaving the
plan file untouched. Run the same `--resolve` twice and nothing changes the
second time.

## Reference: what `migrate` changes

### From v0.1

| Before | After |
|---|---|
| `timestamp: <date>` | `generated: {by: <actor>, at: <date>}` |
| a `# Citations` entry naming one URL or bundle path | a `sources` entry with that `resource`, an `id`, and the entry's text as a footnote |
| a `# Citations` entry with one DOI, arXiv id, PubMed id, or ISBN and no URL | a source whose `resource` is built from it, like `https://doi.org/<doi>`, with no network call |
| a `# Citations` entry naming several URLs | one source per URL, each with its own footnote |
| `[3]` in the body, pointing at entry 3 | `[^3]` |
| a `# Citations` list whose entries all became sources | removed |

How the id is picked: an entry that starts with a plain label, like `[3]` or
`[oak-book]`, uses that. In a numbered list the number is the id. Anything else
gets `cite-1`, `cite-2`, and so on. Case doesn't count when labels are compared,
and `[S1]` and `[s1]` would collide. `migrate` refuses that node and doesn't
renumber it.

`migrate` sets a source's `title` only when the entry marks the work's name as
link text, in quotes or italics, or as the page name after a leading URL.
Authors, years, and URLs never go into `title`. If a source's `title` holds the
whole citation, `migrate` makes sure a footnote holds it, then trims the `title`
to the work's name. With no name to trim to, it deletes the `title`.
The summary's `titles:` line counts both kinds.

The footnote holds the whole entry on one line, minus the leading label that
became the id. Body references like `[1, 2]` or `[3]–[5]` turn into one footnote
each. When entries in a range, list, or run like `[2][3]` share a source, that
footnote appears once. Code, links, and existing footnotes stay as they are.

An entry with two URLs turns into two sources. Given this list and a body that
cites `[3]`:

```markdown
# Citations
[3] VERIFIED, *Oak and Wine*, https://a.example/oak; mirror https://b.example/oak
```

`migrate` writes two sources, `id: "3"` with `title: Oak and Wine` and
`id: 3-2`, rewrites the reference to `[^3][^3-2]`, and defines `[^3]` as the
whole entry and `[^3-2]` as the mirror URL.

### From v0.2

| Before | After |
|---|---|
| a link or path field that works only from the bundle root, like `wine/acidity.md` | the same path with a leading `/`, `/wine/acidity.md` |
| a timestamp with a time zone but the wrong format, like `2026-06-20 10:00:00Z` | `"2026-06-20T10:00:00Z"`, same moment |

A link that works from its own file now stays as written. So do links that
start with `/`, URLs, and broken links.

### Last, the version

The root `index.md` gets `okf_version: "0.3"` in its frontmatter. Everything
else in that frontmatter stays as it was. If the bundle has an old `.okf` file,
it's updated too.

## Reference: judgment items

`migrate` writes each of these to the plan and leaves the file as it is. Only
the first two hold back the version.

| Kind | What it means | What to do |
|---|---|---|
| `prose-citation` | a citation with nothing to open | add a link, or a `resource` through `--resolve` |
| `missing-actor` | a `timestamp` to rename with no author | rerun the plan with `--generated-by` |
| `timestamp-no-offset` | a date-time with no time zone; only the author knows which one was meant | add the time zone by hand |
| `timestamp-invalid` | a timestamp that isn't a date | fix or remove it |
| `source-title-unnamed` | a source whose citation doesn't name the work | add a `title` |
| `source-title-conflict` | a citation that names a different work than its source's `title` | pick one |
| `source-title-unpreserved` | a `title` holding a whole citation that no footnote holds | add the footnote, then plan again |
| `citation-ref-unclear` | a `[k]` that may point at another document's list, because it sits near the word "brief", "citation", or "node", or near a link | rewrite it as `[^k]` by hand if it's yours |
| `citation-unattached` | a second citation for a source another entry already holds | merge the two entries |
| `source-id-collision` | two ids in one node that differ only in case | rename one |
| `citations-kept` | a `# Citations` list that can't go without losing something; the item names what | fix the entry it names |

## Bundles `migrate` leaves alone

If a bundle declares v0.3 now, it gets content edits only, and its version
line doesn't move. One that declares a later version (or one okfctl doesn't know) gets
an empty plan and no writes. OKF asks tools to read such a bundle as best they
can and never reject it. Rewriting it to v0.3 would be a downgrade.

`okfctl migrate --help` lists all the flags.
