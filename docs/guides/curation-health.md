# Curation health: `lint`, `analyze`, and `--strict` in CI

If your bundle lives in git, CI can flag the things a reader trips over, like a
link to a file that moved, a note that mentions a topic and never links to it,
and a node with no source behind it. `validate`
won't flag any of that (a bundle with a broken link is still valid OKF), but
three other commands will. `lint` checks links and frontmatter. `eval
transparency` checks that each node says where its facts came from. `analyze`
lists what the bundle is missing. By the end you'll know which of them belong in
CI and which one is a to-do list.

## One bundle, three checks

The examples all use one bundle, `mykb`, with four nodes. Each node has
something wrong with it:

```text
mykb/index.md
mykb/log.md
mykb/notes/body.md      epistemic: verifed (a typo), no sources
mykb/wine/acidity.md    type: reference (lowercase), status: retired
mykb/wine/legs.md       links to body.md, which isn't in wine/; timestamp has no time zone
mykb/wine/oak.md        mentions acidity without linking to it
```

Each directory also has an `index.md` that lists its nodes. Start with
`validate`, then `lint`:

<!-- transcript: setup
$ cp -R "$TRANSCRIPT_FIXTURES/curation-health/mykb" mykb
-->
```text
$ okfctl validate mykb
OK: bundle conforms to OKF v0.3
$ okfctl lint mykb
type-hygiene: near-duplicate type values likely refer to one type: Reference, reference
status-lifecycle: wine/acidity.md has status "retired", which the OKF spec does not define (draft|stable|deprecated), so the concept is not stable and filters to current knowledge exclude it. If this is an epistemic grade, move it to `epistemic`
broken-link: wine/legs.md links to body.md which resolves to no node; did you mean /notes/body.md?
missing-xref: wine/legs.md mentions "Body" but does not link to notes/body.md
timestamp-form: wine/legs.md generated.at = "2026-06-20 10:00:00" is not an OKF timestamp (an RFC 3339 date-time with an offset, e.g. "2026-06-30T14:00:00Z", or a full-date, e.g. "2026-06-30"); a date-time without an offset is not valid
missing-xref: wine/oak.md mentions "Acidity" but does not link to wine/acidity.md
6 lint finding(s)
```

Notice that `validate` passed. To the OKF spec a bundle is valid as long as its
frontmatter parses and its `index.md` and `log.md` files follow the format. The
spec also tells tools never to reject a bundle over a broken link or an unknown
`status` value
([the spec's conformance rules](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#111-bundle-conformance)).
Each of the six things `lint` reported is a curation problem.

Plain `lint` still exits 0 and won't fail a build. Add `--strict` and the same
findings exit 1. Here the findings go to `/dev/null` to leave just the exit
status to look at:

```text
$ okfctl lint --strict mykb > /dev/null; echo "exit status: $?"
okfctl: 6 lint finding(s)
exit status: 1
```

Put `lint --strict` in CI. Neither form ever changes a file; only `--fix`,
below, does.

## Reading the `lint` findings

Start with `broken-link`. `legs.md` lives in `wine/` and links to `body.md`.
okfctl reads a link with no leading `/` from the directory its file is in, and
this one points at `wine/body.md`, and there's no such file. (A leading `/`
means the bundle root.) The hint offers a version of the link that works from
where it sits, `/notes/body.md`. Path fields in frontmatter get the same check,
for example `sources[].resource` and `superseded_by`.

`lint` calls a link broken only if a node with that file name lives somewhere
else in the bundle, most likely after a move or typo. Links to nodes no one
has written are things to fill in later. `lint` says nothing about them, and
`analyze` lists them (you'll see one below).

OKF 0.2 read a bare link from the bundle root. okfctl reads every link from
its own folder, whatever version the bundle declares, so in an older bundle a
link that works only from the root shows up here as broken.
[`okfctl migrate`](migrating.md) adds the leading `/` to each one. Path fields
keep the old reading: for a bundle that declares 0.2 or older, or no version
at all, `lint` still accepts a path field that works only from the root.

The two `missing-xref` lines are simpler. `oak.md` says "acidity" and `legs.md`
says "body", and neither one links to the node with that title. Add the links.

`lint --fix missing-xref` adds them for you. In each node it finds the first
mention of the other node's title and turns it into a link, with the text kept
as written. Try it with `--dry-run` first. That prints each link it would add,
the line before and after, and writes nothing:

```text
$ okfctl lint --fix missing-xref --dry-run mykb
would link wine/oak.md:11 "acidity" -> wine/acidity.md
  - Oak barrels add tannin to red wine and soften its acidity.
  + Oak barrels add tannin to red wine and soften its [acidity](/wine/acidity.md).
skip wine/legs.md: no linkable mention of "Body" (notes/body.md)
1 link(s) in 1 node(s) would be added (dry run; nothing written)
1 finding(s) skipped: every mention is where a link can't go
```

`legs.md` is skipped because its only "body" is the text of the broken link,
and a link can't go inside another link. Fix the broken link and that finding
goes away too. The fix links only a mention `missing-xref` itself counts, and
only in running prose: never inside code or raw HTML code elements (`<code>`,
`<kbd>`, `<pre>` and the like), an HTML block, link text, a footnote
definition, an entry under a `# Citations` heading, a URL or frontmatter. A
title named only in a citation entry is skipped and stays reported, so the
citation text is never rewritten.
It also passes over a mention that's part of a longer name joined by `-`, `_`
or `.` (`gke-labs`, `vllm-torchtpu`) and links the next one. A node that
already links the target is left alone, and the link goes in the form most of
the bundle's links use: `/`-rooted, or relative to the file.

The text of a link that goes to a node in the bundle isn't a mention. It names
the node the link goes to, so `[Oak, acidity, and tannin](/wine/structure.md)`
draws no `missing-xref` to `acidity.md`. The text of an external or broken link
still counts, which is why `legs.md` gets its finding.

Without `--dry-run`, each changed node goes through the same steps as
`okfctl node edit`: the whole bundle is validated with the new text first, and
nothing is written if that fails. Then each node gets `modified` set to now and
an `edited` line in `log.md`, and `index.md` is rebuilt once. `--since <ref>`
fixes only the nodes changed since that ref. A second run finds nothing left
to link.

A short title can also be a plain word. A node titled `Grain` matches "against
the grain", and the dry run is where you see it. List such titles under
`xref_ignore` in the bundle's `.okf` file and `lint` neither reports nor links
them:

```text
xref_ignore: grain, baseline
```

`type-hygiene` caught `Reference` and `reference`, two spellings that probably
mean one type. OKF lets you name types however you like. `lint` won't guess
which one you meant and only tells you there are two. Its sibling `tag-hygiene`
does the same for `tags`, counting `run-book`, `run_book`, and `runbook` as one
tag, and a plural as its singular if the singular is also a tag in the bundle.
They're guesses. You decide.

`status-lifecycle` is about `acidity.md`. There are three values for `status` in
the spec (`draft`, `stable`, and `deprecated`), and anything else means the node
isn't stable. Tools that show only current knowledge leave it out. If "retired"
was meant as a confidence grade, like "verified", it goes in `epistemic`.

`timestamp-form` caught `2026-06-20 10:00:00`. It has no time zone, and ten in
the morning in Tokyo and in Chicago are hours apart. Write
`2026-06-20T10:00:00Z` or just the date. `lint` reads each timestamp field the
spec defines this way, and a `stale_after` it can't parse makes the node count
as stale.

The [table at the end](#every-lint-check) lists the checks this bundle never
tripped.

## `eval transparency`: can a reader tell where this came from?

Where `lint` looks at structure, `eval transparency` looks at provenance. It
asks two things of each node: is there a grade (how sure the author is), and
does it cite at least one source?

<!-- transcript: exit 1 okfctl eval transparency --strict mykb -->
```text
$ okfctl eval transparency mykb
grade-vocabulary: notes/body.md has epistemic: "verifed", an off-vocabulary value carried by only 1 node(s) (likely a typo/drift)
uncited: notes/body.md carries no citations (no sources, no # Citations, no internal reference)
grade-missing: wine/legs.md carries no epistemic or authority grade (provenance is invisible)
uncited: wine/legs.md carries no citations (no sources, no # Citations, no internal reference)
4 transparency finding(s)
$ okfctl eval transparency --strict mykb
grade-vocabulary: notes/body.md has epistemic: "verifed", an off-vocabulary value carried by only 1 node(s) (likely a typo/drift)
uncited: notes/body.md carries no citations (no sources, no # Citations, no internal reference)
grade-missing: wine/legs.md carries no epistemic or authority grade (provenance is invisible)
uncited: wine/legs.md carries no citations (no sources, no # Citations, no internal reference)
4 transparency finding(s)
okfctl: 4 transparency finding(s)
```

Look at which nodes show up. Oak and acidity each have `epistemic: verified` and
a source, and they're not on the list. Legs has neither. Body cites nothing and
has its grade misspelled. Add `--strict` and the four lines stay the same, but
the command exits 1.

OKF has no fixed list of grades. okfctl makes one from your bundle out of any
value at least two nodes use (`--min-grade-vocabulary`, default 2). Two nodes
here say `verified`, and the lone `verifed` stands out as a likely typo. One
more check, `citation-unresolved`, fires if a node cites a node in the bundle
that doesn't exist.

`eval transparency` never opens a web link. It works offline. Add
`--format json` to feed the findings to a script
([machine-readable output](machine-output.md)).

### Checking whether the content is right

okfctl can't tell whether a claim matches its source. `eval sample` writes a
worksheet for a person, or a model you run yourself, to check that. The
[trust evaluation guide](trust-evaluation.md) covers both `eval` commands in
full: every check, the trust tier, and how to read and fill in the worksheet.

## `analyze`: where is the bundle thin?

`analyze` is the report to read when you sit down to improve a bundle. It never
fails a build. Most sections in this run say `✓ none`, and the ones with entries
are your to-do list.

```text
$ okfctl analyze mykb
# OKF Corpus Analysis

4 node(s), 0 internal link(s). Aging threshold: 180d.

## Coverage gaps — dangling forward-links (research opportunities)
  - wine/legs.md → missing: body.md

## Coverage gaps — thin nodes (need expansion)
  - notes/body.md (2 lines)
  - wine/acidity.md (2 lines)
  - wine/legs.md (2 lines)
  - wine/oak.md (2 lines)

## Coverage gaps — uncited nodes (need sourcing)
  - notes/body.md
  - wine/legs.md

## Coverage gaps — single-citation nodes (corroborate)
  - wine/acidity.md
  - wine/oak.md

## Coverage gaps — known terms with no node (delegated to lint)
  ✓ none

## Epistemic grade distribution (observational — not a gate)
  - verified: 2
  - verifed: 1
  (1 node(s) with no epistemic key)

## Lifecycle — status distribution (observational — not a gate)
  - stable: 3
  - retired: 1 (not a status the spec defines; not stable)
  (1 node(s) excluded from current knowledge: status not stable)
  - wine/acidity.md (status: retired)

## Stale — past stale_after or malformed stale_after
  ✓ none

## Aging — not reviewed in 180 days, or undated (advisory, not staleness)
  - notes/body.md (age: n/a, basis: (none))
  - wine/acidity.md (age: n/a, basis: (none))
  - wine/legs.md (age: n/a, basis: (none))
  - wine/oak.md (age: n/a, basis: (none))

## Time-sensitive — marked bodies aged past the gate (re-verify claims)
  ✓ none

## Connectivity — orphan nodes (wire into the graph)
  ✓ none

## Connectivity — weakly-linked nodes
  - notes/body.md (out:0 in:1)
  - wine/acidity.md (out:0 in:1)
  - wine/legs.md (out:0 in:1)
  - wine/oak.md (out:0 in:1)

## Clusters — synthesis-overview candidates
  ✓ none

## Structure — duplicate/near-duplicate titles (merge candidates)
  ✓ none

## Structure — near-duplicate slugs (rename/merge candidates)
  ✓ none

---
17 actionable signal(s) across all dimensions.
```

Some of this repeats what you've seen. The dangling link is the one `lint`
reported, and the uncited nodes are the ones `eval` found. The rest is new:

- All four nodes are under 15 lines (`--thin-lines`), and each is flagged thin.
- Acidity and oak each cite one source. Each could use a second source to back it up.
- No node records when anyone last checked it. All four show up under Aging
  as undated (`--aging-days`, default 180).
- The header says `0 internal link(s)` because no node links to another node.
  Each node still shows `in:1` all the same. The entry in its
  directory's `index.md` counts as a link, and that's also why no node is an orphan.

## Put it in CI

```sh
okfctl validate --strict ./mykb              # valid OKF, and dates agree with git
okfctl index check ./mykb                    # every index.md is current
okfctl lint --strict ./mykb                  # broken links, hygiene, frontmatter
okfctl eval transparency --strict ./mykb     # every node graded and cited
```

Each line exits 1 when it finds something. The
[index and freshness guide](index-and-freshness.md) explains the first two. For
a CI step that reads the findings too, add `--format json` to `lint` or
`eval transparency`: the [machine-readable output guide](machine-output.md)
shows the JSON and the error codes. Each finding there carries a stable
`rule_id`, listed in the [rule reference](../commands/rules.md), for a CI
config to key on.

To fail the build on some rules and keep the rest as advice, swap `--strict`
for `--strict-rules` with a glob over rule IDs:
`lint --strict-rules 'okf/link/*'` exits 1 on a broken link and 0 on an
orphan. `--ignore-rules` drops a rule from the output altogether. For
findings next to the files in a pull request, `lint --format sarif` writes a
SARIF log for GitHub code scanning. The
[machine-readable output guide](machine-output.md#sarif-for-code-scanning)
covers both, with a workflow that uploads the log.

## What every command skips

A bundle can sit in a directory with files that aren't knowledge, like a
`README.md` and a `node_modules` directory from a docs build. Add the two to a copy
of the bundle and run `validate`:

```text
$ cp -R mykb skipped
$ mkdir -p skipped/node_modules/pkg
$ cp skipped/wine/oak.md skipped/node_modules/pkg/oak.md
$ echo '# Scratch notes' > skipped/README.md
$ okfctl validate skipped
note: skipped 1 vendored/derived directory (node_modules); pass --no-ignore to include them
warning README.md: not a concept (no frontmatter); skipped, does not affect conformance (OKF spec, "Concepts, assets, and other files")
OK: bundle conforms to OKF v0.3
```

The two lines ahead of `OK` name what got left out. Each command that walks a
bundle (`validate`, `lint`, `analyze`, `eval`, `search`, [`graph export`](graph.md),
`index build`, `index check`, and the node commands that change a bundle) skips
the two kinds of file.

The spec leaves out two kinds of file
([what the spec counts as part of a bundle](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#32-concepts-assets-and-other-files)).
A file or directory whose name starts with `.` isn't part of the bundle, and
okfctl never reads `.git`, `.venv`, or `.drafts/`. Any `.md` file with no
frontmatter, or no `type`, isn't a node either. Most `README.md` and `AGENTS.md`
files fall in that group. They stay out of the link graph, lint, the index, and
search. `validate` warns about them and passes.

okfctl also skips some directories by name, at any depth. They tend to
hold Markdown that tools generated or downloaded: `node_modules`, `venv`, `env`,
`__pycache__`, `site-packages`, `vendor`, `target`, `dist`, and `build`. If you
really did write notes in a directory called `build`, pass `--no-ignore`. okfctl
then walks everything except dot directories. It doesn't read `.gitignore`, and
there's no config file for this list.

`node new`, `mv`, `rm`, `edit`, `refresh`, `promote`, and `adopt` take
`--no-ignore` too, and use it for every walk they make, the index rebuild
included. Without it,
a node command still leaves alone an index entry for a skipped directory, such
as `* [Build](build/) - Build tools.`, along with its description. It can't
read `build/`, so it doesn't rewrite links inside it either. `node mv
--no-ignore` rewrites those.

## Semantic lint (`lint --semantic`)

Plain `lint` asks if anything links to a node. `lint --semantic` asks which nodes
are about the same topic and still don't link to each other. To answer that it
reads a semantic index (a file the `okfctl-search` plugin builds) that places
each node by meaning. The [search guide](search.md) shows how to build one. With
no index, `--semantic` fails:

<!-- transcript: exit 1 okfctl lint --semantic mykb -->
```text
$ okfctl lint --semantic mykb
okfctl: no semantic index at mykb/.okfctl/index.db: run 'okfctl-search index build mykb' first
```

It exits 1 and doesn't fall back to the plain checks. CI can't pass while
the semantic checks never ran. Build the index with the plugin, then lint:

```sh
okfctl-search index build ./mykb
okfctl lint --semantic ./mykb
```

The semantic pass adds two checks:

| check | finding |
|---|---|
| `similar-unlinked` | two nodes scoring at or above `--similarity-threshold` (default `0.80`) with no link in either direction |
| `no-semantic-neighbors` | a node whose best neighbor scores below `--min-neighbor-score` (default `0.20`) |

Add nodes after the last `index build` and `lint --semantic` lists them in one
`stale-index` finding. With `--since`, the finding stays even though it has no
path, and names only the changed nodes missing from the index. So a node you
just added, before you rebuild the index, never passes as clean when lint
didn't check it. A missing node you didn't touch stays out of the scoped run.

On a large bundle `similar-unlinked` can flag thousands of pairs, more than
anyone can work through. So by default lint shows each node's five best pairs.
A node ranks every unlinked pair it's in by score (ties go to the other node's
path, in order), and a pair stays when it's in the top five of either node.
It's still reported once, on the path that sorts first. Then one
`similar-unlinked-capped` finding with no path says how many pairs it left
out, so a capped run never reads as fewer problems:

```text
28330 similar-unlinked pair(s) beyond the top 5 per node not shown; --max-similar-per-node 0 shows all
```

`--max-similar-per-node` sets the number. `0` shows every pair, which is the
output before the cap existed. The capped finding is a note like the other
semantic checks. `--ignore-rules okf/semantic/similar-unlinked-capped` drops
it, and `--strict-rules` can gate on it.

With `--since`, the cap still ranks every pair in the bundle, and the capped
finding stays in the output even though it has no path. It counts only the
pairs left out on the changed nodes, the ones `--since` would otherwise show.

The findings are only as good as the index. With the default `hash` embedder
the index compares words, and `similar-unlinked` means two nodes use the same
vocabulary. Build it with a language model (`--embedder model2vec`) and it
compares meaning. Use the model if you mean to act on the findings.

## Attested Computation contracts

An `Attested Computation` node holds a sanctioned way to compute a value
([the spec's attested computations](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#10-attested-computations)).
`lint` checks the contract on every node whose `type` is exactly
`Attested Computation`, and leaves every other node alone. Here are two with
mistakes:

<!-- transcript: setup
$ mkdir -p calc/computations
$ printf -- '# Calc\n\n* [Revenue](computations/revenue.md)\n* [Margin](computations/margin.md)\n' > calc/index.md
$ printf -- '---\ntype: Attested Computation\ntitle: Revenue\ncomputation: lib/revenue.sql\nparameters:\n  - { name: year }\n---\n\n# Revenue\n\nRecognized revenue for a fiscal year.\n' > calc/computations/revenue.md
$ printf -- '---\ntype: Attested Computation\ntitle: Margin\nruntime: bigquery\n---\n\n# Margin\n\nGross margin for a fiscal year.\n\n## Notes\n\n```sql\nSELECT 1\n```\n' > calc/computations/margin.md
-->
```text
$ okfctl validate calc
OK: bundle conforms to OKF v0.3
$ okfctl lint calc
computation-missing: computations/margin.md is an Attested Computation that gives a consumer nothing to run: it sets no computation path, and no section headed Computation holds a fenced code block, so consumers treat it as not attestable
computation-parameter: computations/revenue.md parameters[0] = { name: year } has no type; a parameters entry needs both name and type, so consumers ignore it
computation-path: computations/revenue.md computation = "lib/revenue.sql" resolves to computations/lib/revenue.sql, which is not a file in the bundle, so consumers treat the concept as not attestable
computation-runtime: computations/revenue.md is an Attested Computation with no runtime; runtime is required for this type, and consumers never show its value as attested without one
4 lint finding(s)
```

`validate` passes again. The spec keeps a bundle conformant when a contract
is incomplete, and tells tools to skip the broken part and warn, so these are
lint findings.

`revenue.md` has no `runtime`, which the type requires. Its `computation` path
is read from the node's own folder, like any path field, and finds no file.
Its one parameter has a `name` but no `type`. A parameter with no `required`
is fine, because `required` defaults to false.

`margin.md` has a fenced block, but it sits under `## Notes`. The computation
has to be the first fenced block in a section headed `Computation`, at any
heading level, and that section ends at the next heading of the same or a
higher level. Rename the heading, or move the query into a file and point
`computation` at it. A node with both a `computation` file and a block in its
`Computation` section gets a `computation-file-and-fence` finding, because the
spec asks for one or the other.

`lint` never opens, runs, or follows what `computation`, `executor`, or
`attester` name. It only asks whether the computation file is in the bundle.
A missing `executor`, `attester`, or `parameters` is never a finding: all
three are optional.

## Every lint check

| check | what it reports |
|---|---|
| `broken-link` | a link or path field that points at no node, when a node with that name exists elsewhere |
| `missing-xref` | a node that mentions another node's title without linking to it |
| `type-hygiene` | two `type` values that differ only in case or separators |
| `tag-hygiene` | two tags that differ only in case, separators, or plural |
| `status-lifecycle` | a `status` other than `draft`, `stable`, or `deprecated` |
| `timestamp-form` | a timestamp with no time zone, or one that won't parse |
| `orphan` | a node nothing links to; an entry in `index.md` or `log.md` counts as a link |
| `coverage-gap` | a term at least three nodes mention (`--coverage-threshold`) that has no node of its own |
| `verified-event` | a `verified` entry missing `by` or `at`; tools ignore it |
| `superseded-by` | a `superseded_by` that points at nothing, or sits on a node that isn't `deprecated` |
| `computation-runtime` | an `Attested Computation` with no `runtime` |
| `computation-missing` | an `Attested Computation` that gives a consumer nothing to run: its `Computation` section holds no fenced block, and it sets no `computation` file |
| `computation-file-and-fence` | an `Attested Computation` that gives its computation both as a file and as a fenced block |
| `computation-path` | a `computation` that isn't a path, or a path that finds no file in the bundle |
| `computation-parameter` | a `parameters` entry missing its `name` or `type` |
| `source-missing-resource` | a `sources` entry with no `resource`; tools skip it |
| `spec-version` | a node with its own `okf_spec_version`; the version belongs only on the root `index.md` |
| `footnote-definition` | a footnote label defined twice in one node, or a definition with no text |
| `footnote-ref-repeat` | one label twice in a run of adjacent footnote refs, like `[^2][^3][^3]`; labels match case-insensitively, and the same label in two runs with text between them is fine |

`okfctl lint --help` lists all the flags.

## Missing backlinks on a change (`--check one-way-link --since`)

One check is off by default:

| check | what it reports |
|---|---|
| `one-way-link` | a node links to another node that doesn't link back; one finding per pair, keyed on the node that links |

Turn it on for one run with `--check one-way-link`, or for every run on a
bundle by adding `lint_checks: one-way-link` to its `.okf` file. A backlink
counts in any form the graph counts: a `/`-rooted or relative link, a
reference-style link, or a path field such as `sources[].resource` or
`superseded_by`. A link to a node that doesn't exist, a link to the node
itself, and links from `index.md` and `log.md` never make a finding.

On a whole bundle the check is loud, since most links in a growing bundle point
one way. Scope it to a change with `--since`:

```sh
okfctl lint --check one-way-link --since origin/main ./mykb
```

`--since <ref>` keeps only findings on nodes added or modified since the ref,
counting edits not yet committed and new files git doesn't track yet. It
scopes every check, not just this one, so a node you didn't touch never shows
up. Findings about the whole bundle drop out, except two `--semantic` ones
described above: the `similar-unlinked-capped` count and the `stale-index`
list, each scoped to the changed nodes. A one-way-link finding is
kept when the changed node is the one that links without a link back. A ref
git can't resolve, or a bundle outside a git repository, exits 1 before any
check runs.

With `--format json`, each one-way-link object in `data` carries `from` and
`to`, so a script can list the backlinks to add (`to` should link to `from`).

`--min-backlinks N` goes with `--since`. It flags each node added since the
ref that fewer than `N` other nodes link to, as a `min-backlinks` finding. Links
from `index.md` and `log.md` don't count.

## Titles that grew into summaries (`title-length`, `title-subtitle`)

A title is a name. Over time a busy bundle's titles turn into one-line
summaries: `k7 — ecosystem-watch project page (Katakate/k7: microVM agent
sandboxes ...)` where the name is `k7` and the rest belongs in `description`.
The OKF spec makes `title` an optional display name and puts no bound on it
([the spec's frontmatter rules](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#41-frontmatter)),
so `validate` passes a bundle of long titles. Two lint checks, both off by
default, flag them:

| check | what it reports |
|---|---|
| `title-length` | a title longer than the limit, counted in characters, not bytes; the message gives the length and the limit |
| `title-subtitle` | a title with a subtitle after ` — `, ` – `, `: `, or `; ` |

A long title costs more than looks. `missing-xref` looks for each node's whole
title in other nodes' prose, and nobody writes a 139-character title out in a
sentence, so the check goes quiet for that node.

Turn them on for a bundle with two keys in its `.okf` file:

```yaml
title_max_chars: 60
title_subtitle: forbid
```

Either key works alone. `--check title-length` and `--check title-subtitle` turn
them on for one run; `--check title-length` with no `title_max_chars` uses 60. A
separator needs the space after it, so `llm-d`, `10:30`, `https://x`, and a
closed-up `word—word` aren't subtitles. A node with no `title` is never a
finding. A value okfctl can't read, such as `title_max_chars: sixty` or
`title_subtitle: forbidden`, exits 1 before any check runs, so a typo never
turns the check off without a word.

<!-- transcript: setup
$ okfctl bundle init titles > /dev/null
$ printf -- '---\ntype: Concept\ntitle: "k7 — ecosystem-watch project page"\n---\n\n# k7\n' > titles/k7.md
$ okfctl index build titles > /dev/null
-->
```text
$ printf 'title_max_chars: 20\ntitle_subtitle: forbid\n' > titles/.okf
$ okfctl lint titles
title-length: k7.md title is 33 characters, over the limit of 20
title-subtitle: k7.md title has a subtitle after " — "; the rest belongs in description
2 lint finding(s)
```

Both are notes, like every lint rule. To fail CI on them, and only on the
nodes a pull request touched while an older backlog gets cleared, pair
`--strict-rules` with `--since`:

```sh
okfctl lint --strict-rules 'okf/hygiene/title*' --since origin/main ./mykb
```

`okfctl node new` and `okfctl node edit --set title=` read the same keys. When
the title breaks one, they print a warning on standard error and write the node
anyway.
