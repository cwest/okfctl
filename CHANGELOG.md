# Changelog

All notable changes to `okfctl` are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Entries for tagged releases mirror the notes published on the
[GitHub releases page](https://github.com/cwest/okfctl/releases). On each new
tagged release, goreleaser generates the release notes from the commit log
(see `.goreleaser.yaml`).

## [Unreleased]

### Fixed

- `okfctl lint`'s `missing-xref` no longer reads a title quoted in the text of
  a link that goes to a node in the bundle. `[Foo, Bar, and Baz](other.md)`
  names the node it links to, not a node titled "Bar", so it no longer asks
  for a link to `bar.md` that `lint --fix missing-xref` can't add. Inline and
  reference-style links are both covered. The text of an external or broken
  link, and the same title anywhere else in the prose, still count.
  `lint --fix missing-xref` reads the same detector, so such a pair is no
  longer listed as skipped.

## [0.26.1] - 2026-12-31

### Fixed

- `okfctl lint --fix missing-xref` no longer links a title inside a
  `# Citations` section (#419). The section is a list of source records, so a
  body cross-link pass turned `[8] Tannin Project. …` into
  `[8] [Tannin](/wine/tannin.md) Project. …`. The fix now passes over every
  `# Citations` section in a body, from its heading to the next heading of the
  same or a higher level, group sub-headings like `## Tier 1` included, and
  links the next prose mention instead. A pair whose only mention is a
  citation entry is listed as skipped; plain `lint` still reports it. The
  section is the one okfctl's citation migration already recognizes;
  `## References` and `## Sources` are unchanged. (#420)

### Documentation

- The install page shows install runs recorded against the published
  v0.26.0. (#418)

## [0.26.0] - 2026-12-31

### Added

- `okfctl lint` gains two opt-in title checks, `title-length`
  (`okf/hygiene/title-length`) and `title-subtitle`
  (`okf/hygiene/title-subtitle`), for titles that grew into summaries (#410).
  A bundle turns them on in `.okf` with `title_max_chars: <n>` and
  `title_subtitle: forbid`, or for one run with `--check title-length` (limit
  60 with no key) and `--check title-subtitle`. Length counts characters, not
  bytes. A subtitle is text after ` — `, ` – `, `: `, or `; `, so `llm-d`,
  `10:30`, and `https://x` don't count. Both are notes, `--since` scopes them
  like every per-node check, and `--strict-rules 'okf/hygiene/title*'` makes
  them a gate. A `.okf` value okfctl can't read exits 1. `node new` and
  `node edit --set title=` print a warning, never a refusal, when the title
  breaks a key the bundle sets. OKF v0.3 §4.1 puts no bound on `title`, so
  these are lint advice and never a `validate` finding. A bundle without the
  keys gets the same lint findings as before. (#412)
- `okfctl lint --fix missing-xref` links each `missing-xref` finding instead of
  reporting it: in each node, the first mention of the other node's title
  becomes a Markdown link, with the text kept as written (#411). It links only
  a mention the check itself counts, and only in running prose: never inside
  code or raw HTML code elements (`<code>`, `<kbd>`, `<pre>` and the like), an
  HTML block, link text, a footnote definition, a URL or frontmatter. It
  passes over a mention joined into a longer name by `-`, `_` or `.`
  (`gke-labs`, `vllm-torchtpu`) for the next plain one. The destination takes
  the form most of the bundle's body links use (`/`-rooted or file-relative).
  A finding whose only mentions sit inside other link text or a URL is listed
  as skipped. `--dry-run` prints every planned link with its line before and
  after and writes nothing. Without it, each changed node goes through the
  `node edit` path: the bundle is validated with every new body before
  anything is written, then each node gets `modified` set and an
  `edited <path>` line in `log.md`, and `index.md` is rebuilt once. `--since`
  narrows the fix to changed nodes. (#413)
- An `xref_ignore` key in the bundle's `.okf` file lists titles that
  `missing-xref` never reports and `--fix` never links, for a title that is
  also a plain word (`xref_ignore: grain, baseline`). `LintOptions.XrefIgnore`
  carries the same list in the Go API. (#413)

### Documentation

- The install page shows install runs recorded against the published
  v0.25.0. (#409)

### Build

- `github.com/yuin/goldmark` was bumped from 1.8.4 to 1.8.8, and the site's
  `astro` (7.5.3) and `@astrojs/starlight` (0.43.4) were bumped. Of these,
  only the goldmark bump changes the `okfctl` binary. (#401, #402)
- `TestHandler_Deterministic` pins the response clock, so it no longer fails
  when its two requests straddle a second boundary, and five test files gain
  the Apache license header the rest of the repository carries. Neither
  changes the `okfctl` binary. (#414, #415)
- The last test file with a different copyright holder and the `AUTHORS`
  file now name Google LLC, like `LICENSE` and every other file. This doesn't
  change the `okfctl` binary. (#417)

## [0.25.0] - 2026-12-30

### Added

- `okfctl node adopt <path>...` turns existing Markdown files into concept
  nodes in place, so a repository of notes becomes a bundle without a second
  directory or a script (#406). A file with no frontmatter gets a new block
  holding the `--set` and `--source` fields, and the whole file becomes the
  body, byte for byte. A file that opens with an HTML comment and then a `---`
  YAML block has the block moved to line 1, its bytes unchanged, and the
  comment put after it as the start of the body. OKF v0.3 §4 says a concept
  file starts with a line that is exactly `---`, so okfctl's readers still
  treat such a file as having no frontmatter until it is adopted. adopt
  refuses, and writes nothing, when that YAML doesn't parse, when text sits
  between the comment and the `---`, when only blank lines follow the comment
  and the `---` line opens no closed YAML mapping (a horizontal rule, an
  unclosed `---`, or an empty block could be either), when a file would come
  out with no `type`, or when the bundle would fail `validate`. A file that already starts
  with `---` is edited exactly as `node edit --set` edits it. Several paths or
  `--all` adopt many files in one run, `--dry-run` prints a unified diff of
  each change, and `--format json` prints the result in the `okfctl.dev/v1`
  envelope (`okfctl schema show node-adopt`). Each adopted file gets
  `modified` set and an `adopted <path>` line in `log.md`, and `index.md` is
  rebuilt once. The `okf-authoring` and `using-okfctl` skills gain a recipe
  for turning an existing Markdown repo into a bundle. (#407)

## [0.24.0] - 2026-12-29

### Added

- Two new agent skills ship in `plugin.json`. `using-okfctl` tells an agent to
  do every OKF bundle read and write through okfctl or its MCP tools, never
  `cat`, `grep`, `sed`, or a script, and maps each task to its command and MCP
  tool. It also covers setup (install, finding bundles, one `okfctl mcp serve`
  per bundle, checking the installed version) and how to tell a bundle from
  any other directory, since `validate` passes on an empty one.
  `auditing-okfctl` is a read-only audit to run after each upgrade, with a
  script next to it. It lists the bundles and which have an MCP server, checks
  okfctl's skills match the installed release, and flags scripts and
  instructions that touch bundle files without okfctl or name a command or
  flag the installed okfctl doesn't have. A directory counts as a bundle only
  when it declares `okf_version`; an undeclared `index.md` with frontmatter is
  listed as a possible bundle, and `--exclude` skips a directory. The script
  audits an agent home of tens of thousands of files in seconds. CI runs
  every command and flag the two skills name against the latest release, and
  a test fails when a new command or MCP tool has no row in `using-okfctl`'s
  task table. (#403)

## [0.23.0] - 2026-12-29

### Changed

- `okfctl lint --semantic` now shows each node's five best `similar-unlinked`
  pairs, not every pair. A pair stays when it ranks in the top five of
  either node, and it's still reported once. One new bundle-level finding,
  `okf/semantic/similar-unlinked-capped`, counts the pairs left out, in
  text, JSON, and SARIF. Like every semantic rule it's a note. On the
  606-node knowledge bundle the check drops from 30,663 findings to 2,333.
  With `--since`, the capped finding stays and counts only the pairs left
  out on the changed nodes.
  The new `--max-similar-per-node` flag sets the number. To get the old
  output, pass `--max-similar-per-node 0`, which prints the same bytes as
  v0.22.0. (#396)
- `okfctl lint --semantic --since <ref>` now keeps the
  `okf/semantic/stale-index` finding when a changed node is missing from the
  semantic index, and names only the changed nodes that are missing. Before,
  `--since` dropped the finding because it names no node, so a node added
  since the last `okfctl-search index build` skipped the semantic checks
  silently, and the run read as clean. A missing node that didn't change stays
  out of scope. Without `--since` the output is unchanged. (#397)

## [0.22.0] - 2026-12-29

### Changed

- `okfctl analyze` now takes about as long as `okfctl lint`. It computes each
  node's prose body once and shares it between the coverage and freshness
  checks, spreads the per-node coverage, freshness, and coverage-gap work
  across CPUs, and runs the time-sensitive marker regex only on lines that
  hold a marker word. The prose seam that lint, analyze, and `eval sample` all
  read replaces four of its regex passes with linear scanners and skips any
  pass whose trigger text is absent. On the 608-node knowledge bundle,
  `analyze` dropped from a median 3.51 s on v0.21.0 to 0.38 s and `lint`
  from 0.88 s to 0.52 s. On a four-copy, 2,428-node bundle, `analyze` takes
  2.3 s, about what `lint` takes there, against 13 s or more before.
  `analyze`, `analyze --format json`, `lint --format json`, and
  `eval sample` print the same bytes as before on that bundle, the
  four-copy bundle, and every fixture, at default and non-default
  thresholds. `scripts/scale-bundle.go` writes the multi-copy bundle.
  (#391)
- `okfctl lint --semantic` now costs about what plain `lint` costs. The
  similar-unlinked check scanned both nodes' bodies for links once per
  candidate pair. It now scans each body once per run. Reading the semantic
  index ranks each node against every other across CPUs. Text output is
  buffered, and the semantic findings sort without reflection. On the
  606-node knowledge bundle, `lint --semantic` takes a median 0.39 s. It
  took 49.8 s on v0.21.0, and 18 s with only the `analyze` change above. On
  the four-copy, 2,424-node bundle it takes 2.4 s, against 33 minutes on
  v0.21.0 and about 12 minutes with only the `analyze` change.
  `lint --semantic` and `lint --semantic --format json` print the same
  bytes as before on both bundles and on every fixture. Plain `lint` is
  unchanged. (#392)

## [0.21.0] - 2026-12-27

### Changed

- `okfctl mcp serve` keeps one loaded bundle between tool calls. Each call
  checks the size and modification time of every file the bundle loader
  reads, and loads the bundle again only when one has changed, so an edit
  still shows up on the next call. On a 602-note bundle a warm `okf_stats`
  dropped from 591 ms to 4 ms, `okf_search` from 568 ms to 12 ms, `okf_node`
  from 515 ms to 12 ms, and a one-hop `okf_graph` from 575 ms to 8 ms. Every
  reply is byte for byte what it was. (#385)
- `okfctl-search index build` writes `.okfctl/index.db` in a compact binary
  form in place of indented JSON. On a 602-note bundle with 8,885 passages the
  file is 27,150,434 bytes against 95,860,058, and loading it takes a median
  33 ms against 412 ms, so a cold `okfctl-search --semantic` query takes 74 ms
  against 667 ms. Results and scores are unchanged. An index written by an
  older okfctl still loads, and the next build rewrites it. An older okfctl
  can't read the new file, so rebuild the index if you go back to one. (#386)
- `okfctl lint` on a 602-note bundle takes a median 0.75 s, down from 9.95 s,
  and `lint --format json`, which `okf_lint` runs, takes 0.60 s, down from
  9.89 s. Each body is scanned once for all titles instead of once per title,
  the checks run at the same time, and loading a bundle builds its links in
  parallel. Every output format prints the same findings in the same bytes,
  and `--strict` exits the same. (#387)

### Fixed

- `lint` spells a coverage-gap term the same way on every run. When two notes
  declare the same alias in different case, such as `PBAC` and `pbac`, the
  message used whichever spelling it met first, and that changed from run to
  run. It now uses the spelling from the first declaring note in path order.
  Which terms are reported, and their counts, are unchanged. (#388)

## [0.20.0] - 2026-12-27

### Added

- `okfctl serve` answers three new read-only routes. `/api/graph` is the graph
  in compact columns. Each linked pair of notes appears once, with a count of
  its links and each note's number of distinct neighbors. On a 598-note bundle
  with 12,378 links it is 191,856 bytes against `/graph.json`'s 1,771,801.
  `/api/node?path=` returns one note: its facts, its body as HTML with raw HTML
  dropped, and its links, resolved the way the graph draws its arrows.
  `/api/search?q=` returns the matches `okfctl search` finds. (#379)
- `okfctl graph site` also writes `api-graph.json`, the `/api/graph` bytes.
  (#379)
- `okfctl serve` keeps up with edits. At most once a second it checks the
  size and modification time of every file the bundle loader reads, and
  loads the bundle again only when one has changed. The page polls a new
  `/api/version` route once a second (a 304 while nothing changed) and
  redraws, keeping the selected note. On a 598-note bundle an edit reaches
  `/api/node` 1.0 s after the write. (#380)
- `/api/graph` carries the bundle's declared `okf_version` as `okf`, absent
  when the bundle declares none. (#381)

### Changed

- The `okfctl serve` page is a new explorer that works from a phone to a
  desktop. It draws one note at a time with its distinct neighbors on rings
  around it, and colors each line by link direction. It adds an optional
  2-hop halo, a trail you can walk back with the browser's back button, and a
  map of the whole bundle by folder. Labels never overlap. Beside the canvas
  (a bottom sheet on a phone) a reading pane shows the note's text and its
  outbound and inbound links with counts that reconcile. Before a note is
  open, the page shows an outline of folders and notes. Search covers titles
  and paths, filters dim without moving anything, and each note has its own
  address (`#/<path>`). It never draws the whole graph, so it stays fast at
  6,000 notes. `graph export --format html` and `graph site` carry the same
  explorer; with no server they show each note's facts and links but not its
  text. (#381)
- `/api/node` renders Markdown footnotes. A reference like `[^1]` or
  `[^3][^3-2]` becomes a numbered link to a footnote list at the end of the
  body, where it used to show as literal text. Footnote links stay inside the
  page, and a `[^x]` in code stays as written. (#381)
- `okfctl serve` builds the page, `/graph.json`, and `/api/graph` once at
  startup instead of on every request. It renders each note on its first
  request and keeps the result; a search runs per request. Every route now
  gzips for a client that accepts it and carries an `ETag`, so a reload with
  nothing new is a 304. `/graph.json` and `/` send the same bytes as before.
  Gzipped, `/graph.json` goes from 1,771,801 bytes on the wire to 126,124.
  (#379)
- `okfctl-api` keeps one loaded bundle and checks it against the disk at
  most once a second, the same way serve does, instead of loading it on
  every `/api/v1/stats` request. Warm `/api/v1/stats` on a 598-note bundle
  drops from a 570 ms median to 0.7 ms (4 ms when the once-a-second check
  runs), and `index_current` still flips within a second of an `index.md`
  edit. `/api/v1/graph` now comes from the same load as `/api/v1/stats`, so
  the two always agree, where it used to describe the bundle at startup.
  Both routes gzip and carry an `ETag`; `/api/v1/graph` goes from 1,787,349
  bytes to 126,392 gzipped. For an unchanged bundle both bodies are the same
  bytes as before. (#380)
- `graph export --format html` and the `graph site` page carry the compact
  graph, not the full graph JSON. The 598-note page drops from 1,783,171 bytes
  to 203,485. It still opens from disk with no network. (#379)

### Fixed

- The explorer cuts a long title in an outline row or a trail chip on a word
  boundary, as the canvas labels already did, and drops a trailing comma,
  semicolon, or colon before the ellipsis. It used to cut mid-word
  (`Least privilege & separatio…`). The full title stays the tooltip and the
  accessible name. Every neighbor label on the canvas now gets the same
  bordered pill, where a label clear of every line used to be bare text.
  (#382)

### Documentation

- The install page shows install runs recorded against the published
  v0.19.1. (#378)
- The graph guide's screenshot shows the explorer with every neighbor label
  in a pill.

## [0.19.1] - 2026-12-25

### Fixed

- `okfctl serve` keeps the graph on screen. On a bundle with a heavily linked
  note (590 nodes and 1,870 edges, one note with 1,097 links), the layout
  sped up without bound, threw all but about 20 nodes off the canvas within a
  few frames, and kept the tab busy redrawing them. The layout now scales each
  link's pull by the degree of its ends, sets a minimum distance for
  repulsion, caps how far a node moves in one frame, and cools to a stop
  in 300 frames, after which the page redraws only on a hover, a click, a
  resize, or a filter change. The view scales to fit every visible node, and
  the start is the same on every load. (#376)

## [0.19.0] - 2026-12-24

### Added

- `node show --format json` prints one concept node in the `okfctl.dev/v1`
  envelope: its path, its type, every frontmatter key, and its body. The
  schema is `node-show.schema.json`, and `okfctl schema list` names it. YAML
  timestamps print as the text they were written as, so a date stays a date.
  `node show` also takes `--no-ignore`, like the other node commands. The
  text on stdout is unchanged. (#358)
- `okfctl mcp serve` offers `okf_node`, which takes `path` and returns exactly
  what `node show --format json` prints, so an MCP client can read a node it
  found with `okf_search` without leaving MCP. Its output schema is the
  committed `node show` schema. (#358)
- `search --limit N` prints at most N results, the first N in the usual
  order, for a word search, a multi-bundle search, or `--neighbors`. With
  `--format json` the envelope gains `total`, how many results there were
  before the cut, beside `data`; in text a note on stderr says so when some
  were left out. `total` is an optional envelope member, present only with
  `--limit`, so the schema stays `okfctl.dev/v1`. There is no default limit:
  without the flag, output is byte-identical to v0.18.0. (#359)
- `graph export --node P [--depth N]` exports only the neighborhood of node P:
  P, every concept within N links of it (default 1, either direction, as
  `search --neighbors` counts them), and the links among them, in every
  format. Each node keeps its whole-graph orphan flag. Without `--node` the
  export is byte-identical to v0.18.0. (#359)
- `graph export --node P --limit N` keeps at most N nodes of that
  neighborhood: P first, then the nearest by depth and path, and the links
  among them. The JSON then carries `total_nodes`, `total_edges`, and
  `truncated`, the neighborhood's size before the cut and whether anything
  was dropped; the other formats print a note on stderr when it was. The
  three members appear only with `--limit`. There is no default limit. The
  `pkg/okf` `Graph` type gains the same three fields, `TotalNodes`,
  `TotalEdges`, and `Truncated`, which stay nil unless a limit cut the graph,
  so `BuildGraph` returns what it did. (#359)
- The MCP tools take bounded arguments, each the flag of the same name:
  `okf_search` takes `limit`, `neighbors`, and `depth`, and `okf_graph` takes
  `node`, `depth`, and `limit`. Measured as MCP reply lines on a 590-node
  corpus, where the whole graph is 3.3 MB: a depth-1 `okf_graph` reply with
  `node` alone has a median of 36 KB, a p90 of 99 KB, and a maximum of
  421 KB, and 59 nodes go over 100 KB. Adding `limit: 15` gives a median of
  32 KB, a p90 of 51 KB, and a maximum of 73 KB, with none over 100 KB. Calls
  without the new arguments answer as before. ADR 0009 records the
  amendment. (#359)
- `node show` takes `--limit N` and `--offset O` to print a large node's body a
  part at a time, and `okf_node` takes `limit` and `offset`, passed as those
  flags. The frontmatter always prints whole, and a cut never splits a UTF-8
  character. With either flag, `--format json` adds `body_bytes`, `truncated`,
  and, when more remains, `next_offset`; in text a note on stderr names the
  next offset. Neither has a default, so output without them is unchanged. On
  the real corpus, the 772,109-byte `ecosystem-watch/release-watch.md` returned
  a 1,584,467-byte `okf_node` reply. With `limit` 20000 it reads in 38 replies
  of at most 81,126 bytes, and the parts join back into the body byte for byte.
  `limit` bounds the body only: the reply still carries the whole frontmatter
  twice, which is 15,951 bytes of JSON on that node. (#373)

### Changed

- `okfctl validate` now prints `OK: bundle conforms to OKF v0.3` when a bundle
  passes, in place of `OK: bundle conforms to the OKF spec floor`. The OKF spec
  calls such a bundle conformant (OKF v0.3 §11.1); it never says "floor". The
  `--templates` line reads `OK: bundle conforms to OKF v0.3 and team templates`,
  and `bundle import` prints the same line after `validate: `. A script that
  matches the old text needs the new one. (#370)
- Three flags are renamed so that none says "floor". The old names still work,
  are hidden from `--help`, and print one deprecation line to stderr; stdout
  and the exit code are unchanged, so `--format json` output stays clean:
  - `okfctl eval transparency --grade-vocabulary-floor` is now
    `--min-grade-vocabulary`.
  - `okfctl lint --semantic --isolation-floor` is now `--min-neighbor-score`.
  - `okfctl-search --decay-floor` is now `--min-recency-weight`. (#370)
- `/api/v1/search` and `okf_semantic_search` take `min_recency_weight` in
  place of `decay_floor`. The old name still works and answers byte for byte
  what the new one does; when a request sends both, the new one wins. The
  range error now names `min_recency_weight`. `okf_semantic_search` prints a
  deprecation note to stderr when it gets `decay_floor`. Response bodies are
  unchanged, so the schema stays `okfctl.dev/v1`. (#370)
- Usage output shows every boolean flag as `--flag[=true|false]`, and a bad
  boolean value now fails with "must be true or false" in place of the
  `strconv.ParseBool` message. Both come from `spf13/pflag` 1.1.0, which adds,
  removes, and renames no flag and changes no default. (#366)
- `node show` now writes the same stderr notes as the other commands that
  load a bundle: the vendored or derived directories it skipped, and the
  symlinks that resolve outside the bundle root that it did not read. It
  used to write nothing to stderr on success. (#358)
- `node show` names a path outside the bundle root as such: an absolute path
  or one whose `..` climbs out of the root, before loading the bundle, and
  one through a symlink that leads out of it, after loading the bundle and
  without reading the file (OKF v0.3 §3.2 rule 5, §11.2). It exits 1 with
  the new error code `path_outside_bundle` and the message "path
  is outside the bundle root". Such a path was never read before either; it
  was reported as `node not found`, which is still the answer for a path in
  the bundle that isn't a concept node. (#358)

### Fixed

- `okf_stats` and `GET /api/v1/stats` no longer report `"index_healthy":
  false` for a bundle whose `index.md` is current. The field only checked
  whether `.okfctl/index.db`, the semantic index, existed. The stats body now
  adds `index_current` and `index_drift`, computed the way `okfctl index check`
  computes them, and `semantic_index_present` for the semantic index.
  `index_healthy` stays for one release, equal to `index_current`, and is
  deprecated. `GET /api/v1/stats` now reads the bundle on each request, as
  `okf_stats` already did, so a long-running `okfctl-api` agrees with
  `okfctl index check` after the bundle changes. (#360)

### Deprecated

Each of these still works in 0.19.0 and answers as its replacement does.

- The flags `--grade-vocabulary-floor` (`eval transparency`),
  `--isolation-floor` (`lint --semantic`), and `--decay-floor`
  (`okfctl-search`). Use `--min-grade-vocabulary`, `--min-neighbor-score`, and
  `--min-recency-weight`. Each old name is hidden from `--help` and prints a
  deprecation line to stderr. (#370)
- The `decay_floor` parameter of `/api/v1/search` and `okf_semantic_search`.
  Use `min_recency_weight`. (#370)
- The `index_healthy` field of `okf_stats` and `GET /api/v1/stats`. Read
  `index_current` for `index.md`, or `semantic_index_present` for the
  semantic index. It stays for one release. (#360)

### Documentation

- The README, guides, command reference, shipped skills, Go package docs,
  and okfctl.dev say "conformant" or "minimum" where they said "floor". The
  prose gate fails on the word in shipped copy, and now scans the skills too.
  (#370)
- The install page shows install runs recorded against the published
  v0.18.0. (#357)

### Build

- CI fails when a tracked text file holds a git conflict marker line: one that
  starts with `<<<<<<< ` or `>>>>>>> `, or is exactly `=======`. A rebase that
  leaves a marker behind now goes red in `build-test` instead of reaching
  review green. A marker indented or mentioned mid-line does not trip it.
  (#372)
- `spf13/pflag` was bumped from 1.0.9 to 1.1.0 (see Changed). CI's
  `golangci-lint-action` (10.0.0), `upload-pages-artifact` (5.0.1), and
  `codeql-action` (4.39.7) and the site's `astro` (7.5.2) were bumped, and the
  site pins `css-select` 7.0.0, `domutils` 4.1.2, `css-what` 8.1.0, and
  `postcss-selector-parser` 6.1.6 to clear 10 security alerts. Of these, only
  the pflag bump changes the `okfctl` binary. (#362, #363, #364, #365, #366,
  #367)

## [0.18.0] - 2026-12-21

### Added

- `graph export --format graphml` writes the link graph as GraphML 1.0, for
  Gephi, yEd, Cytoscape, and NetworkX. Each note is a `<node>` keyed by its
  path that carries every field the JSON form has (path, title, type,
  neighborhood, orphan), each declared as a `<key>`; each link is an `<edge>`
  with its own id, so duplicate links stay distinct. Output is sorted like the
  JSON and byte-identical across runs, and every value is XML-escaped. (#144)
- `graph export --format html` writes one self-contained page: the visualizer
  `serve` draws, with the graph JSON written inside it. It opens from disk or
  any host path, and it loads everything from itself. The JSON is the same
  bytes `graph export` prints, with `<`, `>`, and `&` escaped so a title can't
  break out of the page's script. (#144)
- `graph site [bundle-dir] --out <dir>` writes the `serve` view as a static
  site: `index.html` (the `--format html` page), `graph.json` (the bytes `serve`
  sends at `/graph.json`), and a `.okfctl-site` marker. It refuses an `--out`
  inside the bundle (symlinks resolved) and a non-empty directory without the
  marker; over an earlier export it rewrites its three files and leaves
  anything else alone. The link graph guide shows publishing it. (#145)
- The unknown-format error from `graph export` now lists all four formats.
  `serve`, `--format json`, and `--format dot` are byte-identical to v0.17.0.
- `okfctl mcp serve [bundle-dir]` runs a read-only Model Context Protocol
  server over stdio for one bundle, per ADR 0009. It offers `okf_graph`,
  `okf_lint`, `okf_search`, and `okf_stats`, plus `okf_semantic_search` when
  started with `--embedder`. Each tool answers exactly what `graph export
  --format json`, `lint --format json`, `search --format json`,
  `GET /api/v1/stats`, or `GET /api/v1/search` prints for the bundle at the
  time of the call; the first three declare their command's committed JSON
  Schema as the output schema, and a failure the command prints as an error
  envelope comes back as a tool error carrying it. It speaks MCP revision
  2026-07-28 and the earlier revisions a client negotiates with `initialize`.
  A line that isn't JSON gets a `-32700` error and the server keeps reading;
  closing stdin exits 0 after the last reply is written. The guide
  [Connecting an MCP client](docs/guides/mcp.md) shows a real session. Built
  on the official Go SDK, `github.com/modelcontextprotocol/go-sdk` v1.9.1.
  (#135)
- A Go API: `github.com/cwest/okfctl/pkg/okf` lets a Go program load a bundle
  and run `Validate`, `ValidateWarnings`, `Lint`, `Analyze`, `BuildGraph`,
  `Search`, and `Neighborhood` with the code the matching okfctl commands run,
  and get their results as Go values instead of parsing output. The package
  only reads; nothing in it writes to a bundle. The result types carry the
  JSON tags the commands print, so a marshaled `Graph` is the bytes
  `graph export --format json` writes. [ADR 0010](docs/adr/0010-public-go-api.md)
  sets what a release may change: a patch release changes nothing, a minor
  release may add, and a removal or change comes only after one release that
  marks it deprecated. `pkg/okf/api.txt` lists every exported name and field,
  and a test fails when the package and the file differ. The
  [Go guide](docs/guides/go-api.md) has a working example. CLI output doesn't
  change. (#137)

### Changed

- `okfctl-search`, `okfctl-api`, and `okfctl mcp serve` resolve `--embedder`
  through one shared function; behavior and messages are unchanged.
  `/api/v1/search` checks its parameters through code it now shares with
  `okf_semantic_search`; every response, status, and error message is
  byte-identical to v0.17.0.

### Fixed

- `bundle import` refuses a destination inside the source when the working
  directory is reached through a symlink, such as `/tmp` on macOS. Before,
  `okfctl bundle import notes notes/kb --write` run there wrote the bundle
  into the tree it read, because the source path was resolved before it was
  made absolute and so kept the unresolved working directory, while the
  destination was resolved in full. Both sides now compare in the same
  resolved form, whether the destination is missing or an empty directory.
  `graph site --out` already resolved both paths this way and is unchanged.
  (#355)

### Documentation

- ADR 0009 decides that okfctl ships a read-only MCP server over stdio,
  `okfctl mcp serve`, on the official Go SDK, with five tools that call the
  functions the CLI and `/api/v1` already call and return the v1 envelope.
  It targets MCP revision 2026-07-28 and records the alternatives it
  rejected. The server ships in this release as `okfctl mcp serve`, above.
  (#135)
- ADR 0010 sets what a release may change in the `pkg/okf` Go API: nothing
  in a patch release, additions in a minor one, and a removal only after a
  release that marks it deprecated. (#137)
- The install page shows install runs recorded against the published
  v0.17.0. (#349)

## [0.17.0] - 2026-12-21

### Added

- `search` takes more than one bundle directory: `okfctl search tannin mykb
  team-kb` searches both and names the bundle each hit came from. The name is
  the `title` the bundle-root `index.md` declares, or the directory name, and
  two bundles with the same name get the end of their paths added, as in
  `kb (team-a/kb)`. Results are sorted by bundle, then by path, whatever order
  the directories are given in. A directory that is missing, unreadable, or not
  a bundle is skipped with a warning (stderr in text, a `warnings` list in the
  `--format json` envelope, coded `bundle_not_found`, `bundle_unreadable`, or
  the new `not_a_bundle`), and the rest are searched; `search` exits 1 only
  when no bundle could be searched. With `--format json` every lexical result
  carries `bundle`, with one bundle too, and the schema stays `okfctl.dev/v1`.
  With one bundle, text output and `--json` don't change; `--json` and
  `--neighbors` refuse more than one bundle. Searching the bundles `connect`
  cloned by registry name is not part of this change. (#140)
- `okfctl node verify <path>... --by <actor>` records a check. It appends one
  `{by, at}` event to each node's `verified` list (OKF v0.3, "Trust:
  generated and verified"). `--by` is required and never inferred; it must be
  an actor in the spec's form, `<scheme>:<id>` or `<producer>/<version>`, and
  any scheme is accepted. Only `human:` gives the human-reviewed trust tier.
  `at` comes from okfctl's clock, so `SOURCE_DATE_EPOCH` pins it. Earlier
  events, `created`, `modified`, `generated`, other keys, and the body keep
  their bytes; a `verified` written as one mapping becomes a two-item list
  with the original event first. One path writes at once; two or more paths,
  or `--all`, print a plan until `--write`. A `--write` stamping 10 or more
  nodes and at least half the bundle refuses unless `--yes`, and a node the
  same actor verified in the last 24 hours is skipped unless `--force`. Each
  node written gets a `log.md` line. `--format json` prints the result in the
  `okfctl.dev/v1` envelope, and `okfctl schema show node verify` prints its
  shape. (#141)
- A new error code, `confirmation_required`, for a bulk write a guard refused
  as a likely mistake (today `node verify`'s rubber-stamp guard).
- `okfctl bundle import <source-dir> <dest-dir>` turns a plain Markdown tree
  into a bundle in a new directory. It is a dry run unless you pass `--write`:
  the dry run writes nothing, not even the destination, and prints a report
  with a count per type rule, the files no rule types, the files skipped and
  why, renamed reserved names, and the exact command that applies the plan.
  Types come only from a file's own frontmatter, an ordered `--type-map`
  (`pattern: Type` lines, first match wins), or `--default-type`. A file none
  of them covers is listed, not imported. Existing frontmatter keys are kept
  byte for byte; only `type`, `title` (the first `# ` heading, else the file
  name), `created`, and `modified` are added when missing. Bodies are copied
  byte for byte and links are not rewritten, so relative links keep resolving.
  A source `index.md` or `log.md` is imported as `index-imported.md` or
  `log-imported.md`. `--copy-assets` copies non-Markdown files. After
  `--write` it validates the new bundle and prints the result. The source is
  only read; a destination inside the source, or one that exists and is not
  empty, is refused. `--format json` prints the report in the v1 envelope,
  with the schema at okfctl.dev/schemas/v1/bundle-import.schema.json and
  three new error codes: `source_not_found`, `dest_not_empty`, and
  `dest_inside_source`. A new guide, "Adopting an existing Markdown tree",
  walks through it. (#136)

### Changed

- `node edit --set verified=...` still refuses, and the message now points at
  `okfctl node verify`.
- `okfctl log append --help` names `verify` among the node commands that
  write their own `log.md` line, so the list reads seven, not six.

### Documentation

- The install page shows install runs recorded against the published
  v0.16.0. (#345)

## [0.16.0] - 2026-12-20

### Added

- `analyze`, `lint`, `search`, and `eval transparency` take
  `--format text|json`. `--format json` prints one versioned JSON envelope:
  an `okfctl` block (`schema: okfctl.dev/v1`, the command, the build
  version), `status`, and `data`, the same value `--json` prints. A failure
  under `--format json` is a JSON document on stdout too, with an `error`
  object carrying a registered code (`bundle_not_found`, `unknown_format`,
  `usage`, and the rest), and exits 1. ADR 0007 records the contract and the
  schema's stability promise. (#139)
- `SOURCE_DATE_EPOCH` pins the clock for every timestamp okfctl writes: the
  `created` and `modified` dates from `node new`, `modified` from `node edit`,
  and the `log.md` date heading. Two runs under one value now write the same
  bytes, so regenerated fixtures and CI drift checks are reproducible. The
  instant is written in UTC (`Z`), the Reproducible Builds convention. It also
  sets the "now" that `analyze` ages, `okfctl-search` recency decay, and the
  `okfctl-api` stats `generated_at` are measured from. Unset, the output is
  unchanged. A malformed value makes `okfctl`, `okfctl-search`, and
  `okfctl-api` exit 1 before anything is written, with an error that names
  the variable. (#143)
- Every `lint` and `eval transparency` finding has a stable rule ID, such as
  `okf/link/broken` for `broken-link`. With `--format json`, each finding
  carries it as `rule_id` next to `check`. All 28 rules are listed, one anchor
  each, on a new rule reference page at okfctl.dev/reference/rules/, generated
  from the registry in the code. Rule IDs are a stability commitment: a rule
  is never renamed or removed outside a major release. `--json` output doesn't
  change and doesn't carry `rule_id`. ADR 0008 records the decision. (#138)
- `lint` checks the contract of each `Attested Computation` node, five rules
  under `okf/computation/`: a missing `runtime` (`computation-runtime`); a
  node that gives a consumer nothing to run, because it sets no `computation`
  file and its `Computation` section holds no fenced code block
  (`computation-missing`); both a file and a
  block (`computation-file-and-fence`); a `computation` that isn't a path or
  finds no file in the bundle (`computation-path`); and a `parameters` entry
  missing `name` or `type` (`computation-parameter`). The `Computation`
  heading counts at any level. Nodes of any other `type` are untouched, a
  missing `executor`, `attester`, or `parameters` is never a finding, and
  okfctl never reads or runs the computation. `validate` output doesn't
  change: the spec keeps such a bundle conformant. (#142)
- `okfctl schema list` names each command that prints JSON and the shape it
  prints. `okfctl schema show <command>` prints that command's JSON Schema
  (draft 2020-12), and `--all` prints one document holding every schema. The
  schemas are generated from the Go types each command prints, cover the ok
  and error envelopes and the `graph export` and `eval sample` files, and are
  published at `https://okfctl.dev/schemas/v1/<command>.schema.json`. CI fails
  when a committed schema falls behind the code. (#139)
- `lint --format sarif` prints a SARIF 2.1.0 log for GitHub code scanning and
  other review tools. The log declares every registered rule, each with its
  description and rule-reference link. Each finding is a result with its rule
  ID, level, and message, located at the node's path relative to the bundle.
  A finding about the whole bundle, like `type-hygiene`, gets no location
  rather than an invented one. Every result is a `note` unless
  `--strict-rules` matches its rule. CI validates the output against the
  published 2.1.0 schema, vendored under `testdata/sarif/`. okfctl uploads
  nothing; the machine-readable output guide shows a GitHub Actions workflow
  that does. (#138)
- `lint --strict-rules <glob>` exits 1 only when a finding's rule ID matches,
  so CI can fail on `okf/link/*` and leave the rest as advice. Matched
  findings are `error` in SARIF. `lint --ignore-rules <glob>` drops matching
  findings from the report, `--json`, `--format json`, and SARIF, and they
  can't fail a gate. Both repeat; `*` stays within one part of a rule ID and
  `**` crosses `/`. A glob that matches no registered rule is a usage error,
  so a typo can't switch a gate off. Without either flag, `lint` output and
  exit codes don't change. (#138)

### Changed

- `--json` on those four commands is hidden from `--help` and the command
  reference in favor of `--format json`. It still prints the same bare JSON,
  byte for byte, so scripts and the shipped agent skills that read it keep
  working. `--json` and `--format` together is a usage error. `graph export`
  and `eval sample` keep their own `--format` as a file format and never wrap
  their output. (#139)

### Documentation

- A new guide, Machine-readable output, shows the envelope, the error codes,
  and when to use `--json`. The curation health, search, trust evaluation, and
  link graph guides point at it. (#139)
- The command reference has an Environment section for `SOURCE_DATE_EPOCH`,
  and the index and freshness guide shows how to make the output
  reproducible and how to date a git commit so the `modified` check agrees.
  (#143)
- The Machine-readable output guide has a Rule IDs section, and the curation
  health and trust evaluation guides point at the new rule reference. (#138)
- The `okf-curation-health` skill's table of findings lists the five
  `computation-*` rules with their fixes, and its CI section names
  `--format json`, `rule_id`, `--strict-rules`, and `--format sarif`. The
  envelope example in the Machine-readable output guide shows the version the
  way a release build prints it (`0.16.0`, no leading `v`).
- The install page shows install runs recorded against the published
  v0.15.1. (#334)

### Build

- The release workflow's `cosign-installer` (4.1.4) and `download-syft`
  (0.24.4) actions, CI's `setup-node` (7.2.0) and `codeql-action` (4.39.6),
  and the site's `astro` (7.5.1), `@astrojs/starlight` (0.43.3), and `semver`
  (7.8.6) were bumped. The `okfctl` binary doesn't change. (#313, #314,
  #316, #325, #326, #335)

## [0.15.1] - 2026-12-14

### Fixed

- `node new`, `mv`, `rm`, `edit`, `refresh`, and `promote` take `--no-ignore`
  and use it for every walk they make: the template lookup, validation, `mv`'s
  inbound-link rewrite, and the index rebuild. Before, the rebuild always
  skipped directories like `build/` and `dist/`, so changing any node removed
  a `build/` entry and its description from the parent index. Without
  `--no-ignore`, a rebuild (a node command's or `index build`'s) now keeps an
  entry the index already lists for a skipped directory as it is, and still
  adds none for one it doesn't list (OKF v0.3 §8). (#330)

### Documentation

- The curation health and index guides say the node commands take
  `--no-ignore` and keep a skipped directory's index entry without it. (#330)
- The install page shows install runs recorded against the published
  v0.15.0. (#332)

## [0.15.0] - 2026-12-13

### Added

- `node new` takes `--set key=value` and `--source`, so one call writes a
  node's body and its frontmatter. The node is validated before it is
  written: a refused flag or a node that would fail leaves no file, and
  log.md and index.md stay as they were. `--set type` is refused; use
  `--type`. (#327)
- `--source resource=<r>,id=<id>,title=<t>` on `node new` and `node edit`
  writes one `sources` entry with those keys in the order given, and can be
  repeated; together they replace the list (OKF v0.3 §5.1). `resource` is
  required in each entry. A number-like `id` is quoted so it stays a string,
  `usage_count` must be a whole number, and any other key, `x-` keys
  included, is written as a string. A comma ends a value only when another
  `key=` follows it; a double-quoted value can hold `,key=`. `--source` can't
  be combined with `--set sources`. (#327)

### Changed

- `--set aliases=a,b` writes the list `[a, b]`, the same as `tags`, and
  repeating `--set aliases` adds to it. It used to write the string `"a,b"`,
  which `lint`'s missing-xref check, reading `aliases` as a list, ignored.
  (#327)

### Build

- The Go toolchain was bumped from 1.26.11 to 1.26.12 to pick up the patched
  `net/http` standard-library fix for GO-2026-7052 (excessive CPU in
  `ReverseProxy` when forwarding many trailers), clearing `govulncheck` in CI.
  (#328)

### Documentation

- The `okf-authoring` skill shows `node new` with `--set` and repeatable
  `--source`, so one call writes a node's aliases and sources. (#327)
- The install page shows install runs recorded against the published
  v0.14.0. (#324)

## [0.14.0] - 2026-12-02

### Added

- `lint --check one-way-link` reports each link from one node to another that
  doesn't link back, one finding per pair, with `from` and `to` in `--json`.
  It reads the same resolved graph `graph export` uses, so a backlink through
  a path field or another link form counts. The check is off by default; turn
  it on per run with `--check` or per bundle with `lint_checks: one-way-link`
  in `.okf`. (#317)
- `lint --since <ref>` keeps only findings on nodes added or modified since a
  git ref, including uncommitted and untracked files. It scopes every check.
  A ref git can't resolve, or a bundle outside git, exits 1. With it,
  `--min-backlinks N` flags each added node that fewer than `N` other nodes
  link to. (#317)
- `node new --body-file <file>` writes that file's content as the node body
  in place of the generated heading, and `--body-file -` reads it from
  standard input. The frontmatter is unchanged, and a type template's fields
  still apply; the body replaces the template's body headings. The node is
  validated before it is written, so a body that would fail leaves no file,
  and log.md and index.md stay as they were. (#318)
- `node edit --body-file <file|->` replaces a node's body, and repeatable
  `node edit --set key=value` sets frontmatter fields (`tags=a,b` sets a list,
  each `sources=<resource>` adds an entry, any other key takes one string
  value, and an empty value removes the key). No editor runs. Both use the
  same checks, `modified` bump, log line, and index rebuild as an editor edit,
  but the new content is judged before it is written: a failure prints the
  findings, exits 1, and leaves the node, log.md, and index.md byte for byte
  as they were. `--set` refuses `created`, `modified`, and keys whose value is
  a mapping. Other keys keep their place and their text (OKF v0.3 §4). (#318)

### Fixed

- `node edit --set` refuses a key with a dot in it, such as
  `provenance.author=x`. It used to write a literal top-level key that no
  reader looks at and still report `bundle valid`. Keys are top-level only;
  edit nested fields in your editor. (#321)
- `node new --body-file` and `node edit --body-file` refuse content whose
  first line is a `---` frontmatter fence. It used to land in the body as a
  second YAML block that readers don't parse (OKF v0.3 §4). Pass only the
  body, and use `--set` for fields. A `---` later in the body is still a
  horizontal rule. Both refusals exit 1 and leave the bundle byte for byte as
  it was. (#321)

### Documentation

- The `okf-authoring` skill shows `node edit --body-file` and `--set` for an
  agent shell with no terminal, in place of hand-editing the file, and lists
  the editor variables in the order okfctl reads them.
- The install page shows install runs recorded against the published
  v0.13.1. (#312)

## [0.13.1] - 2026-12-01

### Fixed

- `validate` now flags a legacy `- YYYY-MM-DD — msg` log bullet that sits
  under a `## YYYY-MM-DD` heading, not only one before the first heading
  (§9), and `okfctl log append` regroups it under its own date. (#235)

## [0.13.0] - 2026-12-01

`lint` can report new findings on a bundle that declares `okf_version` 0.2
or earlier, or no version at all. A body link that worked only from the
bundle root is now a `broken-link`, and since it no longer counts as a link
the same file can also draw `missing-xref` and `orphan` findings. A legacy
bundle that passed `lint --strict` on 0.12.1 can fail on this release.
`validate` results don't change, and bundles that declare 0.3 are
unaffected. Run `okfctl migrate` to rewrite those links with a leading `/`.
The Fixed entry for #308 has the details.

### Added

- A language-neutral OKF conformance suite in `conformance/`. Each case is a
  small bundle plus the result a reader must produce, written as JSON and
  cited to the OKF v0.3 clause that settles it: link and path resolution (§6),
  wikilinks (§6.1), reserved files (§3.1), broken links, unknown types and
  keys, scalar `tags` (§11.2), the §12.1 path-field fallback for 0.3, 0.2 and
  undeclared bundles, and non-conformant bundles (§11.1). Every rule has a
  control that must pass. `conformance/README.md` defines the adapter contract,
  so a reader in any language can run the cases; a small Python reader under
  `conformance/adapters/python/` passes them all. `go test ./...` runs every
  case through okfctl. (#306)

### Fixed

- okfctl resolved a bare body link from the bundle root when it did not
  resolve from its file, in a bundle that declares `okf_version` 0.2 or
  earlier, or no version. OKF v0.3 §12.1 allows that bundle-root fallback for
  path fields only. A body link now resolves from its file's directory (§6),
  and if no file is there the link is broken, under every declared version.
  For a legacy bundle this removes the graph edges such links made: `lint`
  reports them as `broken-link` with a `/`-rooted suggestion, `node mv` and
  `node promote` no longer rewrite them, and `validate` still passes (a broken
  link does not make a bundle non-conformant, §6.1). Path fields keep the
  fallback. `migrate` still finds such links and rewrites them to the
  `/`-rooted form, so migrating a legacy bundle to v0.3 restores the edges.
  Bundles that declare 0.3 are unchanged. (#308)

- `okfctl-search` told models apart by name only, so two models with the same
  name but different vector sizes (two model directories both called `model`,
  say) were treated as one. A query then compared vectors of different sizes,
  ranking on a truncated vector or panicking, and a rebuild kept the old
  model's vectors under the new header. `index build` now re-embeds any stored
  vector whose size doesn't match the active model. `--semantic`, `related`,
  `lint --semantic` and `okfctl-api` now reject such an index with the
  existing rebuild message, including one an earlier rebuild already left with
  mixed sizes; `okfctl-api` answers 503 instead of dropping the request.
  (#303)
- `index build` wrote invalid UTF-8 into `index.md` for a directory whose
  name starts with a character longer than one byte, such as `über/` or
  `🍷notes/`. It upper-cased the first byte of the name instead of the first
  character, which broke the directory's heading and its entry in the parent
  index, and `index check` still called the index current. Such names now
  render correctly. ASCII names are unchanged, and link targets were never
  affected. (#297)
- `validate` passed a bundle whose concept files, `index.md` or `log.md` held
  bytes that are not valid UTF-8, though the OKF spec defines a concept as a
  UTF-8 Markdown file. It now fails such a file and names it with the byte
  offset of the first bad sequence. Files that aren't concepts are not
  checked, since they don't affect conformance. (#301)
- `okfctl help <command>` and shell tab completion failed with "unknown
  command" in 0.12.1, because the plugin lookup ran before the help command
  and completion handlers were registered. Both work again, and plugin
  dispatch is unchanged. (#302)
- A `node mv` whose rename failed left every inbound link already rewritten
  to a path with no file behind it, and a failure partway through the
  rewrites left an arbitrary subset changed. `node promote` had the same gap.
  Both now undo their changes on any failure, so a failed move or promote
  leaves the bundle byte-identical and can be rerun. If the undo itself
  fails, the error names each file left changed. (#304)

## [0.12.1] - 2026-11-28

### Changed

- `okfctl plugin --help` now says its plugins are not the Agent Plugins
  package that gives okfctl's skills to an AI agent, and points to the agent
  skills guide. `--help` for `graph export`, `serve`, `eval` and `template`
  says the formats, the web view, the grades and checks, and templates are
  okfctl's own, not part of the OKF spec, and links the matching guide on
  okfctl.dev. `node show`, `list`, `refresh` and `promote` link the inspect
  and repair guide. Only help text changes. (#286, #287, #288, #289, #290)

### Fixed

- `eval sample --changed-since` sampled nothing when the bundle path went
  through a symbolic link, such as anything under `/tmp` on a Mac, and still
  exited 0. git reports the repo root with symlinks resolved; okfctl now
  resolves the bundle path the same way, so a logical path and the real path
  give identical output. (#291)
- `node promote --help` said a rebuild deletes a hand-written subdirectory
  `index.md`. It doesn't: `index build` and the node commands that change the
  bundle keep the file and warn about it, and only `index build
  --overwrite-hand-written` replaces it. The help now says so. (#287)

### Documentation

- New guides on okfctl.dev: type templates, inspecting and repairing nodes,
  agent skills, trust evaluation, and the link graph (`serve` and
  `graph export`). The README links the agent skills guide. (#286, #287,
  #288, #289, #290)
- The concepts page and the authoring and index-and-freshness guides are
  rewritten for a first-time reader, and each walkthrough builds its bundle
  from the commands shown. How okfctl reads a bundle's OKF version moves to
  its own guide. (#284)
- The okfctl.dev sidebar order now comes from each page's position in the
  page list, so two pages can no longer claim the same place. (#292)
- The install page shows install runs recorded against the published
  v0.12.0. (#285)

## [0.12.0] - 2026-11-28

`lint` gains a check, so a bundle that passed `lint --strict` on 0.11.0 can
fail on this release. On the knowledge base at `929273e` the new check
reports 14 runs in 11 nodes. Each one names a source twice; earlier
`migrate` runs wrote them.

### Added

- `lint` has a `footnote-ref-repeat` check. It reports a run of
  adjacent footnote references that names one label twice, like `[^5][^5]`
  or `[^2][^3][^3]`, and gives the file line. Labels match
  case-insensitively. The same label in two runs split by text is fine.
  `lint --strict` fails on it; `validate` doesn't, since the spec allows it.
  (#278)
- `okfctl-search`, the search plugin that ships with okfctl, has a command
  reference, generated from its own command tree like okfctl's:
  `docs/commands/okfctl-search.md`, published at
  https://okfctl.dev/reference/okfctl-search/. The plugins guide lists it
  under "Bundled plugins". (#280)

### Changed

- Messages from `validate`, `lint`, `analyze`, `migrate`, and the other
  commands no longer cite a bare spec section number such as `(§6.2)`. Each
  one either drops the citation, when the text already states the rule, or
  names the spec heading in words, like `(OKF spec, "Path fields")`. Only
  the wording changes: finding names (`footnote-definition:`,
  `broken-link:`, and the rest) and finding counts are the same, so a script
  that matches on a finding name keeps working. On the knowledge base,
  `validate --strict` reports 0 and `lint --strict` reports 14, before and
  after. (#282)

### Fixed

- `migrate` repeated a footnote when a range, list, or run of references
  named two entries that share a source. With entry `[2]` naming its own
  page and `[3]`'s, `[1]–[3]` became `[^1][^2][^3][^3]`. Now each source's
  footnote appears once, in first-occurrence order: `[^1][^2][^3]`. The same
  goes for a run like `[2][3]`, and for a reference next to a footnote
  already in place (`[^1][4]`). A bare `[2]` still becomes `[^2][^3]`. On the
  knowledge base at `929273e` the plan doesn't change. On
  `topic/prose-citations-casey` at `b294001`, the one edit, `[1]–[6]` in the
  skilltree decision node, now plans as `[^1][^2][^3][^4][^5][^6]`. (#278)
- The command reference page dropped each `<placeholder>` in help prose, so
  "mv takes the node at `<old>` to `<new>`" read "mv takes the node at to".
  Bare flags came out with an en dash (`–strict`), which fails when pasted
  into a terminal. The page now sets placeholders, flags, and quoted
  environment assignments in inline code; `--help` still prints them raw.
  Help text no longer cites the PRD or bare spec section numbers, and says
  each rule in words. Three help claims now match the binary: `index build`
  also keeps the root H1 and a subdirectory link's description; the list of
  nodes `node rm` reports orphaned differs from `lint`'s orphan check, because
  `index.md` still lists them; `--similarity-threshold` and
  `--isolation-floor` apply only with `--semantic`. (#277)

## [0.11.0] - 2026-11-28

`lint` gains a check, so a bundle that passed `lint --strict` on 0.10.1 can
fail on this release. The counts below come from one copy of the knowledge
base at `79b4af6`, planned and linted first with 0.10.1, then with the build
on main.

### Added

- `lint` has a `footnote-definition` check (§4.2). It reports a footnote
  label defined twice in one node (labels match case-insensitively), and a
  definition with no text. `lint --strict` fails on either. A definition
  whose text starts on the next line, indented four spaces or a tab, has
  text. Lines in a fenced code block aren't definitions. On the knowledge
  base it reports nothing. (#275)

### Fixed

- `migrate` used to turn a body `[k]` at the start of a line, right before a
  colon, into `[^k]:`. GFM reads that as a footnote definition. The node got
  a second, empty definition for `k`. The next plan listed the entry as a
  prose citation again. Now the reference stays put, after a block quote or
  list marker too, and the plan lists it as `citation-ref-unclear`. (#275)

On the knowledge base, `citation-ref-unclear` goes from 412 to 413. The new
item is `[24]:` in `ecosystem-watch/google-kubernetes-gke-cncf-landscape-baseline.md`.
`prose-citation` stays at 395 and no other count moves. With that node's `[24]`
entry resolved and applied by each build, 0.10.1 wrote two `[^24]`
definitions, one empty. Planning again brought back the prose citation (395)
plus a `source-id-collision`. The build on main wrote one definition, and
planning again gave 0 edits and 394 prose citations. The new check flags both
of the definitions 0.10.1 wrote and finds nothing in the tree main wrote.

## [0.10.1] - 2026-11-28

Three `migrate` fixes read more of a `# Citations` list. The counts below come
from planning one copy of the knowledge base at `df6f324`, first with 0.10.0,
then with the build on main.

### Fixed

- `migrate` no longer reads a wrapped line that opens with `#` as a heading
  (§5.1, Appendix B). A line such as `#4765 suspend/resume ...`, `#a855f7`,
  or `#team-eng` in the middle of a `# Citations` entry ended the whole
  section, because `#4765` looked like a level-1 heading. The entry was cut
  there, its URL was never read, and every entry after it was dropped. Now
  only 1 to 6 `#` followed by a space, a tab, or the end of the line make a
  heading, as in CommonMark. On the knowledge base, 5 nodes now read their
  lists in full. For example, openshell entry [8] keeps its issue URL, and
  entries [9]–[25] are read for the first time. (#273)
- `migrate` splits a multi-resource `# Citations` entry whose resource a link
  reference definition (`[t]: https://...`) also names (§5.1). The definition
  is the target of a `[text][t]` link, not a citation, and it gets no id. It
  used to own the resource anyway. The entry then stayed a `prose-citation`
  item, and resolving it gave one source for all of its resources. A
  single-resource entry listed after such a definition used to be a
  `citation-unattached` item, and it now takes the id. (#273)
- `migrate` leaves an entry alone when an earlier run already converted it
  (§12), even when the entry now names another resource. That happens
  whenever the two fixes above read more of an entry than before. One case is
  an entry that was cut at a `#` line and resolved by hand, whose URL is now
  visible. The other is a multi-resource entry resolved to one resource while
  a link reference definition owned the rest, which would now split. The
  entry counts as converted when the footnote `[^k]` of the source with
  `id: k` holds its text, or holds the part of it an earlier run read, up to a
  word boundary. Without this check, the plan converted it a second time, and
  the second source's id collided with the first, so the whole node was
  refused as a `source-id-collision`. (#273)

Edits went from 0 files to 4 (101 edits: 26 sources with ids, 26 footnote
definitions, 49 body references). `prose-citation` rose from 476 to 484,
`source-title-unnamed` from 1829 to 1840, and `citation-ref-unclear` from 405
to 412, because entries that were never read are now reported. One
`prose-citation` entry converts, and 9 appear for the first time.
`source-id-collision` stays at 0. The apply loses no URL from the 4 files, and
planning again after it gives 0 edits.

## [0.10.0] - 2026-11-28

You can now hand `migrate` the resource for a `prose-citation` entry: write
it in the plan file. Three fixes also get more `# Citations` entries read
right. The counts below come from planning one copy of the knowledge base at
`8d75433`, first with 0.9.0, then with each build on main in the order they
merged.

### Added

- `migrate --resolve <plan>` converts a `prose-citation` entry with a resource
  you supply (§5.1). Write `resource` (an absolute URL, a bundle path, or a
  plain-words scope descriptor) and optionally `title` on the item in the plan
  file, then plan again with `--resolve` naming that file. The entry gets a
  source, an id, its full text as the footnote, and its body `[k]` rewritten
  to `[^id]`, as a URL entry does. A resolution whose path and context match
  no `prose-citation` item fails the plan, and `--apply` refuses a plan whose
  items carry a resource no plan has made into edits. After the apply, a later
  plan reads an entry with no resource as converted when the footnote of a
  source with an id holds its text, so the entry is not reported again even
  while its `# Citations` list stays. On the knowledge base, resolving
  four entries (one to a URL, three to descriptors) took `prose-citation`
  from 601 to 597. After the apply, a fresh plan had 0 edits and the same
  counts. (#271)

### Fixed

- `migrate` used to refuse a node with `source-id-collision` when a body
  footnote label was the id of a source already in `sources` (§4.2, §5.1).
  That happens with a source whose resource is a scope in plain words. Its
  text lives in footnote `[^k]`, with no `# Citations` entry. A re-plan
  counted only list entries as owners of a label, so `[^k]` looked taken. Now
  a label that matches an id in `sources` (ignoring case) is just that
  source's footnote. A label with no matching id still refuses the node. On
  the knowledge base, `source-id-collision` dropped from 14 to 0. Those 14
  nodes now show their other items too, so `citation-ref-unclear` went from
  387 to 405 and `citation-unattached` from 42 to 46. (#268)
- `migrate` no longer reads a wrapped line in `# Citations` that opens with
  a bracket key range, such as `[3]–[5].` at the end of a prose note, as a
  citation entry (§5.1, Appendix B). The line became a `prose-citation`
  item, which held the version, and the key it opened with (`[3]`) kept
  that node's body `[3]` references from being rewritten to their existing
  footnote. A bracket line right after a non-blank line now starts an entry
  only when its key is followed by a space, a colon, or the end of the line.
  On the knowledge base, `prose-citation` fell from 608 to 606 and 7
  body references in one node became footnotes. (#270)
- `migrate` converts a `# Citations` entry whose only resources are full URLs
  written in code spans (`` `https://a.example/docs` and `https://a.example/api` ``).
  Two or more such spans used to leave the entry a `prose-citation` item; now
  each becomes its own source, as an autolink would (§5.1). A bare host, a
  command, or a template with a placeholder (`…`, `{id}`, `<term>`) in a code
  span still names no source. On the knowledge base, 5 entries in 4
  nodes became 9 sources and `prose-citation` fell from 606 to 601. (#269)

## [0.9.0] - 2026-11-27

`migrate` turns more `# Citations` entries into sources. It reads the
entries under a sub-heading in the list, splits one that shares a link with
another, and holds back fewer `[k]` references.

### Fixed

- `migrate` no longer skips entries under a sub-heading in `# Citations`
  (§4.2, §5.1, §12.1, Appendix B). Any `#` line used to end the list, so in
  one grouped as `## Tier 1`, `## Tier 2` the grouped entries got no source
  and no `prose-citation` item, and a bundle could lose its §12.1 fallback
  with no warning. Now only a heading at the Citations heading's level or
  above ends the list. A deeper one is a group label: the list stays, flagged
  `citations-kept`. On a real knowledge base that 0.8.0 had already
  migrated, 70 more entries became sources, where 0.8.0 found none, and
  `prose-citation` rose from 693 to 720 as the skipped entries turned
  up. (#264)

### Changed

- `migrate` now splits a `# Citations` entry when one of its resources is
  also named by another entry (§5.1, §6.2). That resource stays one source
  with one id. The first entry that names it alone owns it, or else the
  first entry that splits. Every other entry's body `[k]` also cites that
  source's id. The entry gets sources only for the parts it owns, and its
  first owned part holds its full text as the footnote. The shared resource
  can be a bundle-path link, an `<a> · <b>` autolink list, or a DOI. An entry
  whose every resource is owned by another entry names no work of its own and
  stays a `prose-citation` item. On a real knowledge base, `prose-citation`
  fell from 720 to 669 and 110 more sources were added (180, up from 70).
  Nothing was lost: no source removed, every URL, link, and entry text still
  in its node. A re-plan makes 0 edits. (#266)
- `migrate` holds back fewer body `[k]` references as `citation-ref-unclear`
  (§4.2, §5.1). The words that may point at another document's list
  ("brief", "citation", "node", or a link) now count only in the reference's
  own paragraph, list item, or table row, so a heading or the next paragraph
  after `[1]` no longer blocks it. They also match only as whole words, so
  "inode", "node2vec", "briefing", and "elicitation" no longer do. On a real
  knowledge base this rewrote 141 more references to footnotes and
  removed 7 more `# Citations` lists, with nothing lost: `citation-ref-unclear`
  went from 567 to 396 and `citations-kept` from 324 to 317. (#265)

## [0.8.0] - 2026-11-27

`migrate` now deletes a node's body `# Citations` list (§4.2) when the
sources and footnotes it wrote hold everything in it. A list it can't prove
safe to delete stays put and gets reported. A source title someone annotated
by hand doesn't lose its extra text anymore.

### Added

- `migrate` deletes a node's body `# Citations` list (§4.2, Appendix B) if
  four things hold: each entry's text, with whitespace collapsed, is the
  footnote definition of its first source; each URL or bundle path the entry
  names is the `resource` of some source; the section holds nothing but
  entries; no body `[k]` still points at it. The check looks at what the
  other planned edits produce. At apply time it looks again at the bytes on
  disk, where a list edited since planning gets caught. If any check fails the
  list is kept, with a new `citations-kept` judgment item that names each
  entry and what deleting it would lose. Bytes outside the section
  don't change. A `citation lists: removed N, kept M` line joins the
  summary. (#262)
- `migrate` also moves a hand-annotated source `title` (one that opens with
  its entry's `[key]` but says more than the entry, like `[S8] iCIMS, AI
  recruiting software page (fetched 2026-11-27). VENDOR-DOC. VERIFIED.`)
  into the footnote definition it writes for that entry, then cuts the
  title to the work's name or removes and reports it. A footnote the author
  wrote is never edited. In that case the title is kept and reported
  (`source-title-unpreserved`). A bracketed name like `[Beta] Auto Routing`
  isn't touched. A footnote holding its entry's text followed by a
  moved annotation still counts as holding the entry. The node's
  `# Citations` list can still be removed. (#261)

## [0.7.0] - 2026-11-27

`migrate` now splits a `# Citations` entry that names several resources into
one source per resource, and cuts a source title that holds its whole entry
down to the work's name. This release also fixes a v0.6.0 bug: a source title
could be a quoted excerpt instead of the work's name. To clean a bundle
migrated with 0.6.0, see Fixed.

### Added

- `migrate` splits a `# Citations` entry that names two or more resources
  into one §5.1 source per resource, in the order the entry names them, with
  ids `<id>`, `<id>-2`, `<id>-3`. The first part's footnote definition holds
  the full entry text; a later part's holds its link text, or its resource
  when it has none. Each part's `title` is a name only: the name the entry
  marks for the first, link text for a later part named by a link. Every body
  `[k]` that cites the entry becomes `[^id][^id-2]…`. A URL inside a code span
  is not a resource. An entry with a resource that another entry of the node
  also names stays a `prose-citation` item. `analyze` no longer counts a split
  entry on top of the sources it became. (#259)
- `migrate` cuts a source `title` that holds its whole `# Citations` entry
  (as an earlier run wrote it) to the work's name, once the footnote
  definition `[^id]` holds the entry's text (§5.1: title is a label for
  humans). When the entry names no work the title is removed and reported
  (`source-title-unnamed`). A title whose text no footnote holds is kept and
  reported (`source-title-unpreserved`), so the text is never lost. A title
  that is already a name, and the source's other keys, are left alone. The
  plan summary gains a `titles:` line. (#258)

### Fixed

- `migrate` no longer takes a quoted excerpt as a source's name. In 0.6.0 the
  name picker could title a source with the text after `Description:`,
  `Verbatim:`, or a backticked ref and `: "`, or with a quoted sentence, for
  example `Reauthentication failed. cannot prompt during non-interactive
  execution`. Such a source now has no `title` and is reported as
  `source-title-unnamed`. The fix also covers the parts of a split entry.
  (#258)

  If you migrated a bundle with 0.6.0, run 0.7.0's plan and apply on it. A
  title that holds its whole entry is cut to the work's name or removed, which
  clears most excerpt titles. If no footnote holds a title's text, the title
  is kept and reported as `source-title-unpreserved`. A re-run leaves alone a
  title that is the excerpt by itself. Reverting the 0.6.0 migration commit
  and migrating fresh gives the cleanest result. If you re-run instead, check
  any `title` that reads like a description, an error message, or a sentence.
- The okfctl.dev link-preview image URL now changes when the card changes, so
  a stale cached card is no longer shown. (#256)

## [0.6.0] - 2026-11-27

This release fixes a data-loss bug: `index build` and the node verbs no longer
delete or overwrite an `index.md` that a person wrote. `migrate` now gives the
sources it converts ids, footnote definitions, and footnote references, and
builds links from DOI, arXiv, PubMed, and ISBN identifiers.

### Added

- `migrate` gives each source it converts from a `# Citations` entry a §5.1
  `id`, writes the entry's full text as the footnote definition `[^id]: …`
  just above `# Citations`, and rewrites the body's `[k]` references to
  `[^id]` (§4.2), expanding `[3]–[5]` and `[1, 2]`. The id is the entry key
  when it is a plain slug unique after case folding, else the ordered-list
  number, else `cite-<n>`; a number-looking id is quoted. A node whose ids
  would collide is refused (`source-id-collision`), a `[k]` near "brief",
  "citation", "node", or a link is left for review (`citation-ref-unclear`),
  and a second entry for one resource gets no footnote
  (`citation-unattached`). The plan summary gains an `attribution:` line.
- `migrate` builds a source's `resource` from a DOI, arXiv id, PubMed id, or
  ISBN when a v0.1 `# Citations` entry names no URL: `doi.org`, `arxiv.org`,
  `pubmed.ncbi.nlm.nih.gov`, or Open Library for books. It works offline from a
  fixed pattern and fetches nothing. An ISBN must pass its check digit, an
  entry with two identifiers stays a judgment item, and a DOI that the node's
  `sources` already hold (in any letter case, or under `dx.doi.org`) is not
  added again.

### Changed

- `migrate` titles a source made from a `# Citations` entry with the cited
  work's name only (§5.1 "a label for humans"), never the entry's full text.
  An entry that marks no name leaves the title unset and reports
  `source-title-unnamed`. This applies to sources built from an identifier
  too. When the entry's resource is already in `sources` (a DOI matched in any
  spelling), an untitled source gets the name, and a source with a different
  title keeps it and reports `source-title-conflict`.
- Every command's `--help` now opens with a real run, and the corrections
  it makes are checked against the binary (for example, `node rm` no longer
  claims `lint` reports links to the removed node). The generated command
  reference, `docs/commands/README.md`, carries the same examples, and CI
  replays them. (#243, #246, #251)
- The README, install guide, concepts page, guides, shipped skills, plugin
  description, and `llms.txt` are rewritten to show a real run before they
  explain it. CI replays every `$ okfctl` transcript in `README.md` and
  `docs/` against the built binary, so shown output can't drift. (#236, #237,
  #241, #242, #244, #245, #249)

### Fixed

- `index build`, and every node verb that rebuilds the index, no longer
  rewrites or deletes a hand-written `index.md`. Before, a curator's text in an
  `index.md` was destroyed with exit 0 and no message. okfctl now rewrites or
  prunes an `index.md` only when every line is one okfctl writes (§8), and
  keeps anything else byte for byte. `index build` names each kept file on
  stderr and exits 1; `--overwrite-hand-written` replaces them and still keeps
  the bundle-root frontmatter and H1 (§8.1). The node verbs keep the file,
  print the same warning, and still succeed. `index check` notes when the file
  it reports is hand-written. (#253)
- A bare CR before a line ending in frontmatter (`0: 0\r\r\n 0`) now counts as
  its own line break. The frontmatter splitter fused the CR and the CRLF into
  one break, so the value read as `"0 0"`; YAML 1.2 §5.4 counts two breaks,
  which makes it `"0\n0"`. Parsing and the frontmatter editor now agree on
  such a file. (#254)
- okfctl.dev publishes the install page, which returned 404, and the
  link-preview card no longer claims okfctl is a single binary. (#247, #250)
- `migrate` and `analyze` no longer split a `# Citations` entry at a
  hard-wrapped line that begins with a back-reference (`[9]: C4 provides …`,
  `[4]).`, `[21].`) or a bracket tag. The split wrote a fragment as a §5.1
  `title` and a bogus judgment item. Inside an open entry, an unbulleted
  `[key]` line now starts a new entry only when its key is the next citation
  key in sequence (`[2]` after `[1]`, `[1b]` after `[1a]`), so tight lists
  and lettered sub-entries still split. A run of link reference definitions
  (`[label]: url`) still yields one entry each.

## [0.5.0] - 2026-11-27

okfctl now targets **OKF v0.3**. New bundles declare `okf_version: "0.3"` on
the bundle-root `index.md`, `migrate` brings v0.1 and v0.2 bundles forward, and
a bundle that declares 0.2 or earlier, or nothing, keeps the §12.1 fallbacks, so
existing bundles read the same as before.

### Added

- Links and path fields resolve the way OKF v0.3 §6 says. A value with a URI
  scheme is a URL, a leading `/` resolves from the bundle root, and anything
  else resolves from the directory of the file that holds it. A value that
  climbs above the root is external and is never read. One resolver serves
  every command: the link graph, orphan counts, `lint broken-link`, `analyze`
  dangling links, `eval` citations, and the `node mv`/`node promote` rewrites.
  The §6.2 path fields (`sources[].resource`, `superseded_by`, and the rest)
  now get `broken-link` and dangling-link checks too, and a path field that
  points at a concept is a graph edge (§6.4). In a bundle that declares 0.2 or
  earlier, or no version, a bare value that doesn't resolve from its file
  falls back to the bundle root (§12.1). `okf_version` is read from the
  bundle-root `index.md` (§8.1), then from a legacy `.okf` sidecar; `bundle
  info` names where it came from, and `validate` warns when the two disagree.
- `migrate --apply` prints a hint after an apply that edits files: list the
  commit that lands it in `.okf-drift-ignore-revs`, so `validate --strict`
  doesn't report drift on every mechanically edited file.
- `lint` reports `tag-hygiene` beside `type-hygiene`: two or more `tags`
  spellings that fold to one form (case, separators, and a plural that folds
  only onto a singular the bundle already uses), listed with per-node counts,
  most common first. `analyze` clusters tags with the same fold.
- `index build` adds a shape suffix to each subdirectory entry: the child's
  concept count, its types, its shared tags, and a subtree total when it nests
  deeper, so a reader can pick a branch without opening it. Tune it with
  `--shape-tag-min` and `--shape-tag-max`, or turn it off with `--no-shape`.
  (#163)
- The okfctl.dev homepage theme control cycles system, light, and dark, and
  shares its setting with the docs pages.
- `migrate` upgrades a v0.2 bundle (or one that declares no version) to OKF
  v0.3. A bare link or path field that resolves only from the bundle root (the
  §12.1 fallback) is rewritten with a leading `/` so it resolves to the same
  file under v0.3 (§6). A §5 timestamp that carries an offset but is not
  RFC 3339 (`2026-06-20 10:00:00Z`) is respelled with the offset kept. A
  date-time with no offset names no instant, so it becomes a new
  `timestamp-no-offset` judgment item and is never guessed. The v0.1 renames
  still apply in the same run, and a second run plans nothing.
- `migrate` converts a v0.1 `# Citations` entry that names exactly one
  follow-able resource (an absolute URL or a bundle path, anywhere in the entry,
  across wrapped lines) into a §5.1 `sources` entry, with the entry text as its
  `title`. An entry with no resource, or with two different ones, stays a
  `prose-citation` judgment item. On the 356-node reference corpus this turns
  2,506 of 3,796 citation entries into sources (2,411 external URLs); before, a
  URL had to lead the entry, so 2,405 cited URLs stayed prose.
- `migrate --force-declare` declares v0.3 even while `prose-citation` or
  `missing-actor` items remain; the plan records `"force_declare": true`.
- `migrate --apply --dry-run` prints the unified diff the real apply would
  write, and both phases print a summary of edit and judgment counts by kind.

- `lint` applies the OKF v0.3 §5 frontmatter semantics through three new
  advisory checks. `timestamp-form` reports a §5 timestamp key that is not an
  RFC 3339 date-time with an offset or a full-date. That includes a date-time
  without an offset, quoted or YAML-native. `verified-event` reports a
  `verified` event missing `by` or `at`. `superseded-by` reports a
  `superseded_by` that resolves to no concept, or that is set on a concept that
  is not `deprecated`. It resolves through the shared §6 resolver; a stale path
  that `broken-link` already reports is not reported twice. None of them fails
  `validate`: v0.3 §11 keeps such a bundle conformant.
- `analyze` reports a §5.4 lifecycle section: the raw `status` distribution, and
  the concepts that a filter to current knowledge excludes (any status that is
  not stable, an unknown value included).
- A knowledge bundle can now reference a separate type-template bundle instead of
  vendoring one. Declare it with a `templates: <path>` key in the bundle's `.okf`
  sidecar (resolved relative to the bundle root), or pass `--templates-from <dir>`
  to `validate`, `node new`, `template list`, and `template show` (the flag
  overrides the sidecar key). Referenced templates are folded in and local `Type
  Template` nodes overlay them (local wins per `target_type`); `template list` and
  `template show` report each template's `source`, and `template list` flags a
  local entry that shadows a referenced one. The referenced bundle is never part
  of the consumer's node set and is never written, so `validate`, `lint`, `index
  build`, and `index check` are byte-identical with or without the key; a
  reference that cannot be loaded is a hard error naming the path (plain
  `validate` without `--templates` never consults the key). (#182)

### Changed

- okfctl targets OKF v0.3 (`SpecVersion` is `0.3`). `bundle init` declares
  `okf_version: "0.3"` in the bundle-root `index.md` frontmatter (§8.1) and no
  longer writes a `.okf` sidecar. A bundle that declares no version keeps the
  §12.1 fallbacks, which key on the declared version, and `bundle info` reports
  it as `okf_version: undeclared (v0.2 fallbacks apply, §12.1)`.
- `migrate --apply` declares the target version on the bundle-root `index.md`
  even when the index had no `okf_version` (§8.1: producers SHOULD put one in
  each bundle); before, it only rewrote an existing marker. An existing block
  keeps every other byte. A legacy `.okf` sidecar is bumped with the value
  quoted (§4).
- `migrate` holds the v0.3 declaration while the plan leaves a `prose-citation`
  or `missing-actor` item. Those items are readable only through the v0.1
  fallbacks (Appendix B), which §12.1 grants only to a bundle that declares 0.2
  or earlier, or nothing; declaring 0.3 first would make a v0.3 consumer drop
  them. The plan carries `"version_action": "hold"`, the summary says why, and
  apply writes the content edits but leaves the version markers alone.
- `migrate` never rewrites a bundle that declares a later version, or one
  okfctl does not recognize: the plan carries `"version_action": "keep"` and
  no edits (§12: consume best-effort, never refuse, never downgrade). The plan
  file gains `declared_version` and `version_action`; a plan without
  `version_action` is read as a bump.
- The trust tier counts only *current* verification events: an event whose
  `at` is equal to or later than `generated.at`, or any event when `generated`
  is absent (OKF v0.3 §5.3, a breaking change from v0.2). A human sign-off made
  before the last content change no longer makes a concept `human-reviewed`.
  The tier can only go down, which is the safe direction.
- A `verified` event without both `by` and `at` is ignored (v0.3 §5.2).
- `status-lifecycle` states the v0.3 §5.4 meaning of an unknown status (not
  stable, excluded from current knowledge) and no longer calls the value a
  defect.
- The docs, the okfctl.dev site, and `llms.txt` cite the OKF spec at its new
  home, [`open-knowledge-format/open-knowledge-format`](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md).
  The `GoogleCloudPlatform/open-knowledge-format` repo and the
  `knowledge-catalog` copy are frozen at v0.2.
- okfctl stamps `created` and `modified` in the author's local offset
  (`2026-10-09T22:30:00-04:00`) instead of UTC, and the drift check reads
  `modified` in its own offset. A node written in the evening no longer
  records tomorrow's UTC date and then fails its own `validate --strict`.

### Deprecated

- `analyze --json` keys `freshness.stale` and `summary.stale_threshold_days`
  still carry the age-heuristic values under their old names for one release;
  read `freshness.aging` and `summary.aging_threshold_days` instead. The
  `--stale-days` flag is a deprecated alias of `--aging-days`.

### Fixed

- Re-applying a `migrate` plan file to a tree it already migrated no longer
  appends every `sources` entry a second time. Each frontmatter edit now
  re-checks the current file first: a resource already listed is not added
  again, and a `timestamp` already renamed to `generated` is left alone, so the
  second apply changes nothing.
- `node refresh`, `node edit`, and `migrate --apply` now splice the frontmatter
  entry they change instead of re-encoding the whole block (OKF v0.3 §4: a
  producer SHOULD NOT re-serialize values it did not change). A one-field
  refresh is a one-line diff: alignment padding, blank-line grouping, list
  indentation, comments, quoting, CRLF line endings, and unknown or `x-` keys
  (§4.1) all keep their bytes. A newly added key is appended as one line, and a
  quoted value keeps its quotes. A frontmatter shape the splicer does not model
  falls back to the previous re-encoding writer, so no edit that worked before
  can break. (#146)

- `analyze` now reports staleness only from `stale_after` (OKF v0.3 §5.5,
  §11.2). A new "Stale" section and `freshness.stale_after` JSON list name each
  concept whose `stale_after` has passed, plus each concept whose `stale_after`
  does not parse, flagged `malformed` (an unparseable value is never fresh). The
  old age-based list no longer claims staleness: it is now the "Aging" advisory
  (`freshness.aging`, `summary.aging_threshold_days`, `--aging-days`).
  `Node.IsStale` now reports an unparseable `stale_after` as not fresh, and a
  null or empty value as absent.
- `validate` now accepts OKF v0.3 §8.1 bundle metadata on the bundle-root
  `index.md`: `title`, `description`, `license`, and extension keys (§4.1) next
  to `okf_version`. Every key is optional, so a root block without
  `okf_version` (or an empty one) also passes. A concept key the spec defines,
  such as `type` or `tags`, is still flagged there, and a non-root `index.md`
  still carries no frontmatter (§8). `index build` now keeps an existing root
  frontmatter block byte-for-byte instead of rewriting it to `okf_version` only
  (§8.1 MUST keep; §4 no re-serialization).
- Concept frontmatter now follows the OKF v0.3 §11.2 consumer rules for empty
  and single-item values, applied once at load so every command agrees. A null,
  empty-string, or empty-list value reads as an absent key, so `status:` with no
  value means `stable` instead of a `status-lifecycle` finding on `"<nil>"`. A
  single item in a list field (`tags`, `sources`, `verified`, `parameters`)
  reads as a one-item list, so `sources: { resource: ... }` now counts as a
  citation instead of leaving the node uncited. `migrate` extends a null or
  single-mapping `sources` in place rather than writing a duplicate key.
- `lint` reports a new `source-missing-resource` finding for each `sources`
  entry with no `resource`. The entry is still ignored as provenance, but no
  longer silently (§11.2 rule 3). Like every lint finding it fails only under
  `--strict`; `validate` is unaffected.
- okfctl now finds concepts the way OKF v0.3 §3.2 says. A `.md` file with no
  frontmatter or no `type` (a `README.md`, an `AGENTS.md`) is not a concept: it
  no longer fails `validate`, which prints a warning for it and exits 0, and it is
  no longer a graph, lint, index, or search subject. Links and `sources` that
  point at such a file still resolve, and `node mv` keeps their links working.
  Files and directories whose names start with `.` (`.draft.md`, `.hidden/`) are
  not part of the bundle: they are never read, with or without `--no-ignore`, and
  `node new`/`node mv` refuse to write a concept there. A frontmatter block that
  does not parse still fails `validate` (§11.1). `node edit` refuses an edit that
  leaves the node without a `type`, because the node would silently stop being a
  concept.
- `validate` now enforces OKF v0.2 §9 on every reserved `log.md` at any depth:
  each `## ` date heading must be a valid ISO-8601 `YYYY-MM-DD` (rejecting
  impossible dates like `2025-13-45` and non-dates like `last Tuesday`),
  consecutive headings must be newest-first, a log with entries must carry at
  least one date heading, a log must open with a `# ` title (a frontmatter block
  is rejected), and legacy inline-dated bullets are flagged for regrouping. An
  empty log, a title-only log, and the `bundle init` scaffold stay conformant.
  Also closes a §8 gap where a non-root `index.md` with an empty frontmatter
  block (`---` immediately followed by `---`) slipped through. (#176)
- `log append` now writes §9 date-grouped entries — `## <today>` headings with
  `* <message>` items, newest-first — instead of inline-dated bullets, and
  preserves any existing `# ` title rather than stacking a second `# Change Log`
  header over it. On write it regroups pre-existing legacy `- YYYY-MM-DD — msg`
  bullets under their date headings (merging into an existing group, idempotent
  and lossless). Every node-mutation command that records to the log inherits the
  §9 shape. Together with the `validate` change this holds the invariant that
  `okfctl validate` never rejects a log okfctl wrote. (#177)
- okfctl refuses to read a symlink that resolves outside the bundle root (OKF
  v0.3 §3.2, §11.2). Before, `Load` followed a symlinked `.md` file, so a
  bundle, including one fetched with `connect`, could pull any local file into
  the graph, the search index, `serve`, and `okfctl-api`. `validate` prints a
  warning for each skipped path and still exits 0. The commands that open one
  bundle file directly (`log`, `index`, the `migrate` version bumps, the
  drift-ignore file) refuse an escaping symlink too.
- The broken-link "did you mean" hint writes each candidate in a form that
  resolves from the linking file (`/`-rooted, else relative), so in a v0.3
  bundle it no longer suggests the bare value that just failed to resolve.
- `analyze` counts body `# Citations` entries alongside `sources` in a bundle
  that declares 0.2 or earlier, or no version (§12.1), skipping entries that a
  `sources` entry already covers. A node that `migrate` left half converted no
  longer reads as single-citation. A v0.3 bundle counts `sources` only.
- `analyze` counts label-style citation markers (`- **[VERIFIED — cloned]**`)
  as citations, not only bare keys like `[1]`, and skips a line-start Markdown
  link in `# Citations`, which is navigation rather than a source.
- `migrate` keeps a hard-wrapped `# Citations` entry whole. A continuation line
  that happened to start with `2025.` or a bracket tag split one entry into a
  bogus source and a bogus judgment item.
- The v0.1 `timestamp` → `generated.at` rename keeps the time of day and the
  offset of an unquoted timestamp. It used to cut it to a bare date. (#171)
- `index build` keeps a hand-written subdirectory description
  (`* [Sub](sub/) - text`) across builds, and `index check` no longer reports
  such an index as out of date. (#173)
- `index build` and `index check` on a subdirectory keep that directory's
  existing H1 instead of stamping `# Knowledge Base` over it, which also made a
  correct sub-scope index read as stale.
- `index` and `log` handle a CRLF `index.md` or `log.md` (Windows with
  `core.autocrlf=true`): they normalize line endings on read and keep CRLF on
  write. A CRLF index no longer reads as stale, `index build` no longer doubles
  a shape suffix or rewrites every line, and `log append` no longer leaves a
  mixed-ending file. (#185)
- `connect` fast-forwards only a destination that's itself a checkout of the
  same source. Before, any directory inside any repo passed, so it could run
  `git pull --ff-only` on an unrelated enclosing repo. It also accepts Windows
  drive-letter and UNC paths as sources. (#193)
- `install.sh` reads the latest tag from the `github.com/cwest/okfctl/releases/latest`
  redirect instead of the GitHub API, so shared CI runners and NAT'd networks
  no longer hit the unauthenticated rate limit and fail with "could not
  determine the latest version". It falls back to the API (with
  `GITHUB_TOKEN` when set) only when the redirect names no tag.

### Performance

- The `validate` drift check reads git history once per run instead of running
  `git log` per node: one `git log` for the commit graph and one
  `git diff-tree --stdin` for the changed paths, replayed with the same history
  simplification `git log -- <path>` uses. On the 356-node reference corpus,
  `validate --strict` went from 33 s to under 1 s with identical output. It
  falls back to the per-path answer when git config sets `log.follow` or
  `log.showSignature`, for a pathspec-magic path, or when the batched read
  fails.

### Build

- The Go toolchain was bumped from 1.26.10 to 1.26.11 to pick up the patched
  `net/http` standard-library fix for GO-2026-6859 (an HTTP/1 server crash from a
  `MaxBytesReader` header race), clearing `govulncheck` in CI.
- The Go toolchain was bumped from 1.26.6 to 1.26.10 to pick up patched
  standard-library fixes for disclosed vulnerabilities (GO-2026-6603, -6607,
  -6608, -6611, -6612, -6613, -6617, and the crypto/x509 certificate-verification
  fix GO-2026-6809), clearing `govulncheck` in CI.

## [0.4.0] - 2026-08-19

### Added

- Agent Plugins 1.0.0 packaging: a root `plugin.json` that lets a compatible
  agent client install okfctl's shareable skills as one unit. The manifest is
  spec-only plus `AGENTS.md`, pins the `$schema` to the Agent Plugins 1.0.0
  schema URL, and keeps okfctl-specific config under `extensions."dev.okfctl"`.
  CI validates it against the pinned schema, rejects a deliberately malformed
  fixture, and runs the skill-leak gate over the packaged payload.
- A skill-command contract check that installs the released binary from the
  public install path and runs every command the shipped skills document, so a
  skill drifting out of sync with the CLI fails CI even when the manifest stays
  byte-identical.

### Changed

- User-facing prose across the README, the hand-written docs, and the command
  help text was rewritten in a plainer voice, and the README now leads with the
  problem okfctl solves rather than a command list.
- House prose style is the closed-up Chicago em dash (`word—word`); the shipped
  Markdown surfaces were converted to it.

### Fixed

- Homepage inline-boundary spacing and the brand wordmark render correctly.
- The retired Go Report Card badge was dropped from the README.

### Build

- A CI prose gate scans the shipped Markdown surfaces and the built site for a
  negative-listing slop cadence and for spaced em dashes, failing the build on
  either. The gate rides one detector set across both an HTML and a Markdown
  front end, and both of its controls are proven in CI.
- The release path now refuses to publish a tag whose version has no matching,
  dated, non-empty `## [X.Y.Z]` section in this changelog. The check runs before
  goreleaser, so an empty release can never ship.

## [0.3.1] - 2026-08-13

### Fixed

- The published documentation site rebuilds from `main` after a release, so the
  live docs no longer lag a freshly tagged version.

### Build

- The Go toolchain was bumped to 1.26.6 to pick up patched standard-library
  fixes.

## [0.3.0] - 2026-08-13

### Added

- **Installable, verifiable distribution.** A one-line installer served at
  `https://okfctl.dev/install.sh` detects OS/arch, downloads the matching
  release archive, verifies it against the published `checksums.txt`, and
  installs both `okfctl` and `okfctl-search`, refusing to install on a checksum
  mismatch. A Homebrew cask (`brew install cwest/tap/okfctl`) is published to
  `cwest/homebrew-tap`. Releases now include Windows builds (amd64 and arm64) as
  `.zip` archives and Linux system packages (`.deb` and `.rpm`) via nfpm.
- **Supply-chain provenance.** Every archive ships a Software Bill of Materials
  generated with syft, and release artifacts are signed keyless with cosign
  (Sigstore/Fulcio) using the release workflow's OIDC identity, verifiable with
  `cosign verify-blob`.
- **`GET /api/v1/search`**—the `okfctl-api` plugin serves search off a resident
  index, with the lexical gate exposed as a query parameter, unknown parameters
  rejected, and the recency-decay floor applied. The API is v0.2-aware,
  surfacing `status`, `epistemic`, and `generated.at`.
- **Query scoping for search**—repeatable, negatable `--path` / `--type` /
  `--tag` (and `--not-*`) filters, a `--lexical-gate` that preserves lexical
  recall alongside semantic ranking, and bounded recency decay with a
  configurable relevance floor and half-life.
- **The okfctl.dev site**—a bespoke Astro site and its GitHub Pages pipeline,
  serving the documentation at clean URLs, with a social card, favicon,
  `robots.txt`, `llms.txt`, and a 404 page, shipped through the theming seam.
- **Generated command reference**—the command reference is generated from the
  cobra tree with a CI drift gate, and every command gained a long description
  and a runnable example.
- A TACA-style trustworthiness evaluation pass for knowledge-base nodes.
- Fuzz targets for the untrusted-input parsers.

### Changed

- **`validate`, `lint`, and `analyze` are OKF v0.2-aware**—they read the v0.2
  provenance families and resolve nested provenance in template
  `required_fields`, while keeping the v0.1 fallbacks.
- `okfctl version` from a `go install github.com/cwest/okfctl@latest` build now
  reports the installed module version instead of `dev`, via a
  `debug.ReadBuildInfo()` fallback. Release builds still report the injected tag,
  and a plain checkout build without usable module metadata still reports `dev`.
- `analyze` prefers `verified[].at` as the freshness basis.
- The README was rewritten as an on-ramp rather than a command dump, and the
  homepage copy had its AI-slop tells removed.
- CI pins its actions to commit SHAs, attests build provenance, runs the site
  test suite rather than only the site build, and re-enables `gosec` and
  `errcheck` with per-site triage.

### Fixed

- Release signing publishes correctly by using cosign's bundle format.
- Search orders the preserved lexical tail by score, and rejects an
  out-of-range `--decay-floor` or a negative `--half-life`.
- The documentation site publishes at clean URLs instead of `/_generated/`, and
  the 404 page and `llms.txt` point at the clean doc URLs.
- A v0.1 flat-string `sources` list is accepted for template `required_fields`.

## [0.2.0] - 2026-08-02

`okfctl` targets **OKF v0.2**. New bundles are created at `okf_version: 0.2`, and
v0.1 bundles remain readable—v0.2's two breaking renames (`timestamp` →
`generated.at`, body `# Citations` → frontmatter `sources`) are read with a v0.1
fallback, per spec §12's best-effort consumption rule.

### Added

- **`okf migrate`**—a two-phase v0.1 → v0.2 upgrade path: a mechanical pass plus
  a judgment queue for calls a tool should not make alone. Ships with the
  `okf-migrate-plan` skill.
- **`okfctl-api`**—an HTTP API plugin over a bundle, serving `/stats` and
  `/graph` (walking skeleton; ships with an ADR describing its shape).
- **Passage-level search indexing**—sub-node passages are indexed and returned
  as snippets, so a hit points at the paragraph rather than the file. Retrieval
  quality on the real corpus improved 0.545 → 0.909 (~12x index size).
- **Query scoping**—filter semantic queries by path, type, and tag, with
  optional recency decay.
- **`lint --json`**—machine-readable findings for CI and downstream tooling.
- **Bulk index promotion**—promote directory-as-concept `index.md` nodes in
  bulk.

### Changed

- **Provenance** reads the v0.2 `generated` / `verified` / `sources` families,
  falling back to the v0.1 forms when a bundle declares the older version.
- **Freshness** resolves through `generated.at` rather than filesystem
  `modified` / `created`, so a regenerated node reports its real age.
- **Prose-only scanning**—cross-reference and time-marker detection no longer
  reads link URLs as prose, eliminating a class of false `missing-xref` and
  time-sensitive findings (both inline and reference-style links excluded).
- **Title-as-home-node**—a node whose title leads with a term is credited as
  that term's home, closing a coverage-gap false positive.
- A model2vec directory containing `tokenizer.json` is now accepted for search.
- Section citations corrected throughout for the v0.1 (11 sections) → v0.2 (13
  sections) numbering shift.

### Fixed

- Broken internal links are gated as defects when they look like defects.
- Vendored and derived directories are skipped during the bundle walk.
- A bulk mechanical commit can declare itself as such and skip the git-drift
  check.

## [0.1.0] - 2026-07-27

Initial release: the `okfctl` command-line tool for authoring and maintaining
Open Knowledge Format (OKF) bundles, targeting OKF v0.1.

### Added

- **Bundle lifecycle**—`bundle init`, node authoring, and `validate` (the
  walking skeleton).
- **Reserved-file lifecycle**—generation and maintenance of the reserved
  `index.md` and `log.md` files, with nested per-directory indexes and
  dir-relative links (§6).
- **Node mutation verbs**—`node edit`, `node mv`, `node rm`, and `node refresh`
  (bulk-fix of stale timestamps).
- **Derived-artifact maintenance**—`created` / `modified` metadata, `log.md`,
  and `index.md` maintained by default, with git-drift findings.
- **Lint**—structural checks and semantic curation checks (`lint --semantic`);
  precision hardened on the real corpus (2,438 findings → 21).
- **Analyze**—`okfctl analyze`, a proactive curation report covering freshness
  and clusters.
- **Graph**—link-graph export and serve; DOT-pipe as the sanctioned SVG path.
- **Search**—core lexical + graph-structural search, plus the `okfctl-search`
  semantic plugin (Model2Vec safetensors loader, WordPiece tokenizer).
- **Plugins**—`okfctl-<name>` plugin dispatch over `PATH`, with `plugin
  install`.
- **Remote sources**—`registry` / `connect` for git-backed remote bundle
  sources.
- **Release mechanics**—goreleaser, version injection via ldflags, and
  installable binaries.
- **Documentation & conformance**—the PRD, ADRs, ship-with-the-tool skills
  (`okf-authoring`, `okf-curation-health`, `okf-semantic-search`), and a
  spec-conformance suite proving okfctl's output validates clean.

[Unreleased]: https://github.com/cwest/okfctl/compare/v0.26.1...HEAD
[0.26.1]: https://github.com/cwest/okfctl/compare/v0.26.0...v0.26.1
[0.26.0]: https://github.com/cwest/okfctl/compare/v0.25.0...v0.26.0
[0.25.0]: https://github.com/cwest/okfctl/compare/v0.24.0...v0.25.0
[0.24.0]: https://github.com/cwest/okfctl/compare/v0.23.0...v0.24.0
[0.23.0]: https://github.com/cwest/okfctl/compare/v0.22.0...v0.23.0
[0.22.0]: https://github.com/cwest/okfctl/compare/v0.21.0...v0.22.0
[0.21.0]: https://github.com/cwest/okfctl/compare/v0.20.0...v0.21.0
[0.20.0]: https://github.com/cwest/okfctl/compare/v0.19.1...v0.20.0
[0.19.1]: https://github.com/cwest/okfctl/compare/v0.19.0...v0.19.1
[0.19.0]: https://github.com/cwest/okfctl/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/cwest/okfctl/compare/v0.17.0...v0.18.0
[0.17.0]: https://github.com/cwest/okfctl/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/cwest/okfctl/compare/v0.15.1...v0.16.0
[0.15.1]: https://github.com/cwest/okfctl/compare/v0.15.0...v0.15.1
[0.15.0]: https://github.com/cwest/okfctl/compare/v0.14.0...v0.15.0
[0.14.0]: https://github.com/cwest/okfctl/compare/v0.13.1...v0.14.0
[0.13.1]: https://github.com/cwest/okfctl/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/cwest/okfctl/compare/v0.12.1...v0.13.0
[0.12.1]: https://github.com/cwest/okfctl/compare/v0.12.0...v0.12.1
[0.12.0]: https://github.com/cwest/okfctl/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/cwest/okfctl/compare/v0.10.1...v0.11.0
[0.10.1]: https://github.com/cwest/okfctl/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/cwest/okfctl/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/cwest/okfctl/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/cwest/okfctl/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/cwest/okfctl/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/cwest/okfctl/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/cwest/okfctl/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/cwest/okfctl/releases/tag/v0.4.0
[0.3.1]: https://github.com/cwest/okfctl/releases/tag/v0.3.1
[0.3.0]: https://github.com/cwest/okfctl/releases/tag/v0.3.0
[0.2.0]: https://github.com/cwest/okfctl/releases/tag/v0.2.0
[0.1.0]: https://github.com/cwest/okfctl/releases/tag/v0.1.0
