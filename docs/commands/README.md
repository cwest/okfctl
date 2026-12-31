# Command reference

This page lists every okfctl command with what it does, an example, and its
flags. `okfctl <cmd> --help` prints the same entry in your terminal.

## Environment

`SOURCE_DATE_EPOCH` pins the clock. Set it to a Unix time (a whole number
of seconds, the output of `date +%s`) and every timestamp okfctl writes
is that instant: `created` and `modified` from `node new`, `modified`
from `node edit`, and the date heading in `log.md`. Two runs
under one value write the same bytes. The instant is written in UTC, with a
`Z` offset, so the machine's time zone doesn't change the output. The
ages `analyze` reports and the recency decay in `okfctl-search`
are measured from it too.

Unset or empty, okfctl reads the real clock and writes your local offset, as
it always has. A value that isn't a whole number from 0 to 253402300799
(9999-12-31T23:59:59Z) makes every command exit 1 before it writes anything.

## okfctl analyze

Report where a bundle is thin, stale, or poorly connected

analyze shows where a bundle is thin or stale or poorly connected, to help you pick what to write or check next. It prints a section for each question with the nodes that answer it, then a count of actionable signals.

Coverage lists links to nodes no one has written, plus nodes shorter than `--thin-lines` lines and nodes with zero citations or one. Freshness lists nodes past their stale_after date and nodes not checked in `--aging-days` days, plus time-sensitive nodes that have aged. Connectivity lists orphans and nodes with one link. Clusters lists any tag on `--cluster-min` or more nodes with no overview node. Structure lists titles and file names close enough to be one node. It also tallies the epistemic grades and status values it finds, for you to read.

It never edits a file. It exits 0 whenever the report completes, however many signals it finds. It has no `--strict` flag; lint `--strict` is the gate for CI.

For a script, `--format` json prints the same report in the versioned JSON envelope.

```
okfctl analyze [bundle-dir] [flags]
```

Example:

```
# Report on the bundle in the current directory
okfctl analyze

# Report on a bundle elsewhere
okfctl analyze ./mykb

# The same report as JSON, for a script
okfctl analyze --format json ./mykb
```

Flags:

```
      --aging-days int                  age (days) past which a node's review basis (verified/generated/modified/created) is listed as aging (default 180); advisory only, staleness comes from stale_after
      --cluster-min int                 min nodes sharing a tag to flag a synthesis cluster (default 3)
      --coverage-threshold int          min distinct nodes mentioning a term to report a coverage gap (default 3)
      --format string                   output format: text (the report for people) or json (the versioned JSON envelope, schema okfctl.dev/v1) (default "text")
      --no-ignore[=true|false]          walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --thin-lines int                  body line count below which a node is thin (default 15)
      --time-sensitive-fraction float   flag a time-sensitive node once its age >= fraction*aging-days (default 0.5); undated marked nodes are always flagged
```


## okfctl bundle

Create a bundle, import one from a Markdown tree, or summarize one


### okfctl bundle import

Turn a plain Markdown tree into a bundle; a dry run unless you pass `--write`

import reads the Markdown tree in source-dir and builds a bundle from it in dest-dir. Without `--write` it is a dry run: it prints what it would do and writes nothing, not even dest-dir. With `--write` it writes the bundle, then validates it and prints the result. source-dir is only read, never changed. dest-dir must not be inside source-dir, and it must be missing or an empty directory.

Every node needs a type, and import never makes one up. A file keeps the type its own frontmatter gives it. Otherwise the first rule in `--type-map` whose pattern matches the file's path gives it one, else `--default-type` does. A file none of those covers is not imported, and the report lists it as needing a decision. A type map is a YAML file of `pattern: Type` lines, tried in order. In a pattern, * matches within one directory, ** matches across directories, and ? matches one character.

Each file is copied byte for byte with frontmatter added: type, title (the first `# ` heading, else the file name), and created and modified (now, the way `okfctl node new` stamps them; SOURCE_DATE_EPOCH pins it). Frontmatter a file already has is kept as written; only missing keys are added. A file whose frontmatter does not parse is skipped and listed. The body is never reflowed or retitled, and no link is rewritten: the tree keeps its layout, so relative links between files still resolve.

import writes index.md and log.md itself, the way the node commands do, and log.md gets one entry recording the import. A source file named index.md or log.md is a name the bundle reserves. It is imported as index-imported.md or log-imported.md in the same directory, or skipped if that name is taken, and the report lists it either way. Other files are listed and left behind unless you pass `--copy-assets`. Hidden files and directories are never imported, and vendored and build directories (node_modules, venv, dist, ...) are skipped unless you pass `--no-ignore`. Symbolic links are never followed.

The report gives a count for each rule, then the files needing a type, the files skipped and why, the renamed files, and the exact command that applies the plan. `--format` json prints it as the versioned JSON envelope. created and modified record the import, not the files' history. Once the bundle is committed to git, `okfctl node refresh` can set modified from it.

The guide at https://okfctl.dev/guides/importing/ walks through an import.

```
okfctl bundle import <source-dir> <dest-dir> [flags]
```

Example:

```
$ mkdir -p notes/wine
$ printf '# Tannin\n\nGrape skins. See [oak](oak.md).\n' > notes/wine/tannin.md
$ printf '# Oak\n' > notes/wine/oak.md
$ printf '# Scratch\n' > notes/scratch.md
$ printf 'wine/**: Concept\n' > types.yaml
$ okfctl bundle import notes kb --type-map types.yaml
Dry run: nothing written. Plan to import notes into kb:

3 Markdown files: 2 to import, 1 with no type, 0 skipped.

Types:
  2  wine/** -> Concept

No type (no rule matched and no --default-type), not imported:
  scratch.md

Links are not rewritten: the tree keeps its layout, so relative links still resolve.

To apply:
  okfctl bundle import notes kb --type-map types.yaml --write
$ okfctl bundle import notes kb --type-map types.yaml --write
Wrote 2 nodes from notes into kb, plus index.md and log.md:

3 Markdown files: 2 imported, 1 with no type, 0 skipped.

Types:
  2  wine/** -> Concept

No type (no rule matched and no --default-type), not imported:
  scratch.md

Links are not rewritten: the tree keeps its layout, so relative links still resolve.

validate: OK: bundle conforms to OKF v0.3

Next:
  okfctl lint kb
  okfctl node refresh kb   (after a git commit: set modified from git history)
```

Flags:

```
      --copy-assets[=true|false]   also copy non-Markdown files, such as images, keeping their paths
      --default-type string        type for a file no rule matches (no default: such a file is listed, not imported)
      --format string              output format: text (the report for people) or json (the versioned JSON envelope, schema okfctl.dev/v1) (default "text")
      --no-ignore[=true|false]     also import vendored and build directories (node_modules, venv, dist, ...) skipped by default; hidden directories are never imported
      --type-map file              YAML file of ordered pattern: Type rules; the first pattern matching a file's path gives its type
      --write[=true|false]         write the bundle (without it, import is a dry run that writes nothing)
```


### okfctl bundle info

Show a bundle's node count and declared OKF version

info prints three lines about the bundle in dir (the current directory by default): how many concept nodes it has, how many reserved files (index.md and log.md at each level), and the okf_version it declares. In the example wine/ gets an index.md of its own, so one node in a subdirectory makes three reserved files.

The version comes from the frontmatter of the bundle-root index.md. When that has none, info reads the older .okf sidecar file. If neither declares one, info prints undeclared. okfctl then reads it the way a v0.2 bundle is read.

info only reads. To find out if the bundle conforms, run `okfctl validate`.

```
okfctl bundle info [dir]
```

Example:

```
$ okfctl bundle init cellar
Initialized OKF bundle in cellar
$ okfctl node new wine/tannin --type Concept --bundle cellar
Created cellar/wine/tannin.md
$ okfctl bundle info cellar
nodes: 1
reserved: 3
okf_version: 0.3 (declared in index.md)
```


### okfctl bundle init

Create a bundle with index.md and log.md, declared OKF v0.3

init creates a bundle in dir (the current directory if you leave dir off) and makes the directory when it's missing. It writes the two files every bundle reserves. The root index.md declares okf_version "0.3" in its frontmatter. log.md starts with a placeholder line.

There are no concept nodes at first. Add them with `okfctl node new`; index.md and log.md change with each node you add.

init never checks for a bundle that's there. Run it on one and it exits 0 after overwriting index.md and log.md. The root frontmatter (a title or description you added) and the change history are gone, but none of your nodes are touched. If you aren't sure a directory is empty, run `okfctl bundle info` on it first.

```
okfctl bundle init [dir]
```

Example:

```
$ okfctl bundle init newkb
Initialized OKF bundle in newkb
$ ls newkb
index.md
log.md
$ cat newkb/index.md
---
okf_version: "0.3"
---

# Knowledge Base

_Progressive-disclosure entry point. Add "start here" links as nodes land._
```


## okfctl completion

Generate a shell completion script

completion prints a bash, zsh, or fish script to stdout. Load it in your shell (or save it where your shell looks for completions) and Tab will fill in okfctl's commands and flags.

Give it one of those three shell names. Anything else exits 1. completion only prints the script. Where you save it is up to you.

```
okfctl completion [bash|zsh|fish]
```

Example:

```
# Load bash completions for the current shell
source <(okfctl completion bash)

# Install zsh completions
okfctl completion zsh > "${fpath[1]}/_okfctl"

# Install fish completions
okfctl completion fish > ~/.config/fish/completions/okfctl.fish
```


## okfctl config

Read and write okfctl's own settings

config reads and writes config.json, okfctl's settings file. Set $OKFCTL_CONFIG_HOME to choose its directory; without it okfctl uses the okfctl directory under your OS's user config directory. Plugins read the file too (okfctl-search looks up model_path there). Names you save with `okfctl registry` go in it as keys that start with `registry.`.


### okfctl config get

Get a config value

get prints the value saved under one key. If the key isn't set, get exits 1. For all of them, run `okfctl config list`.

```
okfctl config get <key>
```

Example:

```
# Print one config value
okfctl config get model_path
```


### okfctl config list

List all config values

list prints each saved key as key = value, sorted by key. Keys that start with `registry.` show up here too. `okfctl registry list` shows just those.

```
okfctl config list
```

Example:

```
# Show every stored config key and value
okfctl config list
```


### okfctl config set

Set a config value

set saves a value under a key and prints nothing. Setting a key again replaces its value. okfctl doesn't check key names. Misspell one and you've made a new key.

```
okfctl config set <key> <value>
```

Example:

```
# Point okfctl-search at a local model2vec model
okfctl config set model_path ~/models/potion-base-8M
```


## okfctl connect

Clone a remote bundle, or fast-forward the copy you have

connect gets you a local copy of a remote bundle over git. Name the source with a name you saved through `okfctl registry add`, or give it a git URL (a local path counts). With no directory argument it uses the last part of the URL minus .git, the name `git clone` would pick.

A missing or empty directory gets a fresh clone. A checkout of the same source gets `git pull --ff-only`. If your copy and the remote have both gained commits, that pull fails and connect exits 1 with git's message. Nothing gets merged or rebased.

connect won't touch any other directory with files in it. It exits 1 there. It also exits 1 on a word that's neither a saved name nor a URL, and tells you how to register it.

```
okfctl connect <name|git-url> [dir]
```

Example:

```
# Clone a registered remote into a directory named after the source
okfctl connect knowledge

# Clone an ad-hoc git URL into a chosen directory
okfctl connect https://github.com/acme/kb.git ./kb

# Re-run to fast-forward an existing checkout
okfctl connect knowledge ./kb
```


## okfctl eval

Check how far you can trust a bundle's nodes

eval checks how far you can trust a bundle's nodes, using the four TACA dimensions (Transparency, Accuracy, Calibration, Alignment). okfctl can check only the first one by itself.

eval transparency is the gate. It looks for a grade and citations on each node and makes sure citations to other nodes in the bundle resolve. Put it in CI.

eval sample is for the other three. It picks nodes and writes a worksheet with what okfctl could read from each one, leaving the judgment blank for you to fill in, by hand or with a model you run yourself.

The grades, the checks, and the worksheet are okfctl's own, not part of the OKF spec. The guide at https://okfctl.dev/guides/trust-evaluation/ walks through both commands on an example bundle.


### okfctl eval sample

Write a worksheet for the checks okfctl can't run: accuracy, alignment, calibration

sample picks a few nodes and writes a worksheet for the three checks okfctl can't do by itself. Accuracy: do the cited sources back the claims? Alignment: does the node answer the question its title and description set up? Calibration: does its grade survive a second look?

okfctl copies in everything it can read from each node (title, grades, trust tier, sources, candidate claims) and leaves the answer slots empty. You fill them in by hand or with a model.

On a pull request, use `--changed-since` `<ref>` to take the nodes changed since that git ref. Otherwise `--sample` N takes N at random. Run it again with the same `--seed` to get the same nodes back. With neither flag you get nothing. JSON is the default. Use `--format` md for a worksheet people will read.

```
okfctl eval sample [bundle-dir] [flags]
```

Example:

```
# A worksheet for 5 random nodes
okfctl eval sample --sample 5 --format md ./mykb

# JSON for the nodes changed on this branch
okfctl eval sample --changed-since origin/main ./mykb
```

Flags:

```
      --changed-since string     sample only nodes changed since this git ref (e.g. origin/main)
      --format string            output format: json (machine eval-set) or md (human worksheet) (default "json")
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --sample int               size of a deterministic random sample (ignored when --changed-since is set)
      --seed int                 seed for reproducible --sample selection (default: a fixed seed)
```


### okfctl eval transparency

Check that each node has a grade and citations, and that internal citations resolve

transparency checks that each node shows where it came from. It prints one line per finding, then a count. It exits 0 by default. With `--strict` it exits 1 on any finding.

It never edits a file.

It has four checks:

    grade-missing        the node has neither an epistemic nor an authority grade
    grade-vocabulary     a grade value fewer than --min-grade-vocabulary nodes
                         use (likely a typo)
    uncited              no sources, no # Citations section, and no link to
                         another node
    citation-unresolved  a sources entry names a .md path in the bundle that
                         doesn't exist

It doesn't fetch http(s) citations. Fetching needs the network. Leave those to eval sample and to yourself.

```
okfctl eval transparency [bundle-dir] [flags]
```

Example:

```
# Report findings (exits 0)
okfctl eval transparency ./mykb

# Fail CI on any finding
okfctl eval transparency --strict ./mykb

# Print findings as JSON, in the versioned envelope
okfctl eval transparency --format json ./mykb
```

Flags:

```
      --format string              output format: text (the report for people) or json (the versioned JSON envelope, schema okfctl.dev/v1) (default "text")
      --min-grade-vocabulary int   min nodes carrying a grade value for it to count as corpus vocabulary (default 2)
      --no-ignore[=true|false]     walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --strict[=true|false]        exit non-zero if there are any findings (default: advisory, exit 0)
```


## okfctl graph

Export the bundle's link graph, or write it as a static site


### okfctl graph export

Print the link graph as JSON, Graphviz DOT, GraphML, or one HTML page

graph export prints the bundle's link graph for another tool to draw or check. Each node is a concept with its path, title, type, and top-level directory. Orphans are flagged. Each edge is a link or path field from one concept to another.

JSON is the default. `--format` dot writes Graphviz DOT. Pipe that to dot -Tsvg for a picture. `--format` graphml writes GraphML for graph tools such as Gephi, yEd, and Cytoscape, with every node field the JSON carries. `--format` html writes one page: the view serve draws, with the graph inside it, so it opens straight from disk and works offline. Every format comes out the same, byte for byte, for an unchanged bundle. It never edits a file.

`--node` `<node-path>` exports only that node's neighborhood: the node, every concept within `--depth` links of it (default 1, following links either way, as search `--neighbors` counts them), and the links among them. Each node keeps the orphan flag it has in the whole graph. A large bundle's graph runs to megabytes; a neighborhood is small enough to hand to an agent.

`--limit` N, with `--node`, keeps at most N nodes: the node itself, then the nearest of the rest (by depth, then path), and the links among them. The JSON then adds total_nodes and total_edges, the neighborhood's size before the cut, and truncated, whether the cut dropped anything; other formats print a note on stderr when it did. Without `--limit` (or 0) the whole neighborhood prints.

The export formats and the orphan flag are okfctl's own, not part of the OKF spec. The guide at https://okfctl.dev/guides/graph/ shows a real use for each format.

```
okfctl graph export [bundle-dir] [flags]
```

Example:

```
# Print the graph of the bundle in the current directory as JSON
okfctl graph export

# Print a bundle elsewhere as Graphviz DOT
okfctl graph export --format dot ./mykb

# Draw it as an SVG with Graphviz
okfctl graph export --format dot ./mykb | dot -Tsvg > graph.svg

# Write GraphML for Gephi or yEd
okfctl graph export --format graphml ./mykb > graph.graphml

# Write one HTML page to open from disk or attach to a build
okfctl graph export --format html ./mykb > graph.html

# Only the concepts within 2 links of one node
okfctl graph export --node concepts/income-statement.md --depth 2 ./mykb

# At most 25 of them, nearest first, with the counts before the cut
okfctl graph export --node concepts/income-statement.md --limit 25 ./mykb
```

Flags:

```
      --depth int                with --node: how many links out the neighborhood reaches (default 1)
      --format string            output format: json, dot, graphml, or html (default "json")
      --limit int                with --node: keep at most this many nodes, nearest first (0: all); JSON adds total_nodes, total_edges, truncated
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --node string              export only this node's neighborhood (a node path)
```


### okfctl graph site

Write the serve page and its graph data to a directory for a static host

graph site writes the view serve draws as plain files, so a static host or a CI artifact shows the graph with no okfctl running. It writes four files to `--out`:

  index.html      the serve page with the graph inside it (the same bytes as graph export `--format` html)
  graph.json      the graph serve sends at /graph.json (the same bytes as graph export)
  api-graph.json  the compact graph serve sends at /api/graph, the data index.html carries
  .okfctl-site    a marker saying okfctl wrote this directory

index.html loads nothing over the network, so it opens from disk or from any path on a host. An unchanged bundle writes the same bytes every time.

`--out` must not be inside the bundle; graph site never writes there. `--out` must be missing, empty, or a directory an earlier graph site wrote (it holds .okfctl-site). In that last case the four files are rewritten and anything else in the directory, like a CNAME file, is left alone. Any other directory is refused, so an export can't overwrite your files.

The site is okfctl's own feature, not part of the OKF spec. The guide at https://okfctl.dev/guides/graph/ shows how to publish it.

```
okfctl graph site [bundle-dir] --out <dir> [flags]
```

Example:

```
# Write the bundle in the current directory to ./_site
okfctl graph site --out _site

# Write a bundle elsewhere, then open the page from disk
okfctl graph site ./mykb --out /tmp/mykb-site
open /tmp/mykb-site/index.html
```

Flags:

```
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --out string               directory to write the site to (required)
```


## okfctl index

Rebuild or check the generated index.md files


### okfctl index build

Rewrite every index.md to list the bundle's current nodes

build writes an index.md into the bundle root and into each directory under it that has concept nodes in it. Each lists its directory's nodes by title (plus the description where a node has one) and then links to the subdirectories. In the example a node moved with mv(1) leaves the index stale: check exits 1 until build fixes it.

You'll seldom need it: six node commands (new, mv, rm, edit, refresh, promote) rebuild the index when they finish. build is for the times you add, move, or delete node files yourself.

Each subdirectory's link ends with a short summary (concept count, types, the tags common to most of its nodes, a subtree total for deeper trees) that tells you what a branch holds. `--shape-tag-min` and `--shape-tag-max` tune the tag list. `--no-shape` drops the summary.

A rebuild keeps the root index.md's frontmatter (where the bundle's okf_version, title, and description live) and its H1, plus any description you add after a subdirectory link. Everything else in each index.md okfctl wrote is rewritten from scratch, and an index.md okfctl wrote in a directory with no nodes left is deleted.

An index.md with anything okfctl doesn't write (an intro paragraph, notes, your own heading, frontmatter on a subdirectory index) is left alone: build names it on stderr and exits 1. Move the prose into a node, or rerun with `--overwrite-hand-written` to replace the file (the root frontmatter and H1 still survive). A subdirectory index.md with frontmatter is a concept stored where the spec puts an index (validate fails it); `okfctl node promote` moves it out of the way first.

```
okfctl index build [dir] [flags]
```

Example:

<!-- transcript: exit 1 okfctl index check atlas -->
```
$ okfctl bundle init atlas
Initialized OKF bundle in atlas
$ okfctl node new tannin --type Concept --title Tannin --bundle atlas
Created atlas/tannin.md
$ mkdir atlas/wine && mv atlas/tannin.md atlas/wine/
$ okfctl index check atlas
index.md is out of date; run `okfctl index build` to regenerate
okfctl: index.md is out of date
$ okfctl index build atlas
Wrote 2 index.md file(s) under atlas
$ cat atlas/index.md
---
okf_version: "0.3"
---

# Knowledge Base

## Subdirectories

* [Wine](wine/) (1 concept · Concept)
```

Flags:

```
      --no-ignore[=true|false]                walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --no-shape[=true|false]                 omit the subdirectory shape suffix (concept count, types, shared tags, subtree total)
      --overwrite-hand-written[=true|false]   also rewrite (or remove) index.md files okfctl did not generate; the bundle-root frontmatter and H1 are still kept
      --shape-tag-max int                     cap the shared-tag list at this many tags (most-shared-first, ellipsis on truncation) (default 12)
      --shape-tag-min int                     a shared tag prints only when at least this many of a directory's own concepts carry it (default 2)
```


### okfctl index check

Exit 1 if any index.md is out of date, without writing

check renders each index.md the way `okfctl index build` would and compares the result with what's on disk. It writes nothing. When every file matches it prints "OK: index.md is current" and exits 0. Otherwise it names the first file that's missing, stale, or left in a directory with no nodes, then exits 1. In the example the node written with printf hasn't reached the index.

Put check in CI: lint `--strict` won't flag a stale index.

Pass the `--shape-tag-min`, `--shape-tag-max`, and `--no-shape` flags you built with. Build with `--no-shape` and check with the default flags: any index that links a subdirectory reads as stale.

check doesn't fix anything. build does. When the file at fault is one okfctl didn't write, the report says so: build leaves that file alone, so fix it by hand or rebuild with `--overwrite-hand-written`.

```
okfctl index check [dir] [flags]
```

Example:

<!-- transcript: exit 1 okfctl index check pantry -->
```
$ okfctl bundle init pantry
Initialized OKF bundle in pantry
$ printf -- '---\ntype: Concept\ntitle: Tannin\n---\n' > pantry/tannin.md
$ okfctl index check pantry
index.md is out of date; run `okfctl index build` to regenerate
okfctl: index.md is out of date
$ okfctl index build pantry
Wrote 1 index.md file(s) under pantry
$ cd pantry && okfctl index check
OK: index.md is current
```

Flags:

```
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --no-shape[=true|false]    omit the subdirectory shape suffix (concept count, types, shared tags, subtree total)
      --shape-tag-max int        cap the shared-tag list at this many tags (most-shared-first, ellipsis on truncation) (default 12)
      --shape-tag-min int        a shared tag prints only when at least this many of a directory's own concepts carry it (default 2)
```


## okfctl lint

Report what a curator should look at: orphans, unlinked mentions, broken links, hygiene

lint reports what a careful curator would want a second look at. You can pass validate with a node no other node links to, or with a node that names another and doesn't link it. lint prints one line per finding, then a count. It exits 0 by default. Run lint `--strict` in CI and it exits 1 on any finding.

It never edits a file unless you pass `--fix`. No finding makes a bundle fail the spec, so validate can pass where lint doesn't. These are its checks:

    orphan                   nothing links to the node, not index.md or log.md either
    missing-xref             the body names another node's title but doesn't link it
    broken-link              a link or path field finds no node, but one with that
                             file name exists elsewhere
    coverage-gap             an alias some node declares, mentioned by at least
                             --coverage-threshold nodes, with no node of its own
    type-hygiene             type values that differ only by case or a plural s
    tag-hygiene              tags that fold to one spelling (case, separators, or a
                             plural of a tag already in use)
    status-lifecycle         a status the spec doesn't define, so the node isn't stable
    spec-version             a per-node okf_spec_version key (the version belongs
                             on the bundle-root index.md)
    source-missing-resource  a sources entry with no resource
    timestamp-form           a timestamp that's neither an RFC 3339 date-time
                             with an offset nor a plain date
    verified-event           a verified event missing by or at
    superseded-by            a superseded_by that finds no concept, or sits on a
                             node that isn't deprecated
    computation-runtime      an Attested Computation with no runtime
    computation-missing      an Attested Computation with no computation file and
                             no fenced block under a Computation heading, so it
                             isn't attestable
    computation-file-and-fence
                             an Attested Computation that gives its computation
                             both as a file and as a fenced block
    computation-path         a computation that isn't a path, or a path that
                             finds no file in the bundle
    computation-parameter    a parameters entry missing its name or type
    footnote-definition      a footnote label defined twice, or a definition with
                             no text
    footnote-ref-repeat      one footnote label twice in a run of adjacent
                             references, like [^2][^3][^3]

One check is off by default. Turn it on with `--check`, or list it under lint_checks in the bundle's .okf file (lint_checks: one-way-link):

    one-way-link             a node links to another that doesn't link back;
                             one finding per pair, keyed on the linking node

Two title checks are off by default too. Turn each on with `--check`, or with its own key in the bundle's .okf file:

    title-length             a title longer than title_max_chars, counted in
                             characters, not bytes (--check alone uses 60)
    title-subtitle           a title with a subtitle after " — ", " – ", ": ",
                             or "; " (.okf: title_subtitle: forbid)

A node with no title is never a title finding. A .okf value okfctl can't read, such as title_max_chars: sixty, exits 1 before any check runs.

A link to a file that exists nowhere isn't a finding. The spec treats it as knowledge no one has written yet. analyze lists it under coverage. The two hygiene checks group spellings that look alike, but two tags can look alike and still mean different things. Read the finding first and rename later. An unparseable stale_after gets a timestamp-form finding and never counts as fresh.

`--semantic` adds two checks that read the index okfctl-search index build writes. similar-unlinked flags two nodes that read alike with no link between them. no-semantic-neighbors flags a node with nothing close to it. Nodes added since the last build aren't in the index. lint can't check them and names them in one stale-index finding. lint loads no model to do this. It reads the index. With no index on disk, lint exits 1 and says to build one.

similar-unlinked shows each node's five best pairs by default. A pair stays when it is in the top five of either node, and is still reported once. One similar-unlinked-capped finding counts the pairs left out, so a capped run never looks cleaner than it is. Under `--since` it counts only the pairs left out on the changed nodes. `--max-similar-per-node` sets the number, and 0 shows every pair.

`--since` keeps only findings on nodes added or modified since a git ref, counting changes not yet committed and new files git doesn't track yet. It applies to every check, keyed on the node a finding names, so findings about the whole bundle (type-hygiene, tag-hygiene, coverage-gap) drop out. Two semantic findings are the exception and stay, scoped to the changed nodes: similar-unlinked-capped counts only the changed nodes' pairs, and stale-index names only the changed nodes missing from the index. A one-way-link finding is kept when the changed node is the one that links without a link back. A ref git can't resolve, or a bundle outside a git repository, exits 1 before any check runs. `--min-backlinks`, with `--since`, flags each node added since the ref that fewer other nodes link to than the number you give. Links from index.md and log.md don't count.

Every finding has a rule ID, such as okf/link/broken; the rule reference lists them. `--strict-rules` takes a glob over rule IDs and exits 1 only when a finding's rule matches, so CI can fail on broken links and leave the rest as advice. `--ignore-rules` drops matching findings from every output. In a glob, * stays within one part of the ID and ** crosses the slashes. Both flags repeat. A glob that matches no rule is an error, so a typo can't switch a gate off.

`--format` sarif prints a SARIF 2.1.0 log for code scanning. It declares every rule and gives each finding the path of the node it's about, relative to the bundle. A finding about the whole bundle has no location. Every rule is a note unless `--strict-rules` matches it, and then it's an error. okfctl writes the file and uploads nothing.

`--fix` missing-xref edits nodes instead of reporting. In each node it links the first mention of each title missing-xref found, keeping the text as written. It links only a mention the check counts, and only in running prose: never inside code or raw HTML code elements (`<code>`, `<kbd>`, `<pre>` and the like), an HTML block, link text, a footnote definition, a # Citations entry, a URL or frontmatter. It passes over a mention joined into a longer name by -, _ or . (gke-labs) for the next one. The destination takes the form most of the bundle's links use, /-rooted or relative to the file. A finding with no mention a link can go on (only inside other link text, say) is listed as skipped. `--dry-run` prints each planned link with its line before and after and writes nothing. Without it, each changed node goes through node edit's steps: the bundle is validated with every new body first and nothing is written if that fails, then each node gets modified set to now and an "edited `<path>`" line in log.md, and index.md is rebuilt once. `--since` narrows the fix to nodes changed since the ref. A title listed under xref_ignore in the bundle's .okf file (xref_ignore: grain, baseline) is never reported or linked, for a title that is also a plain word.

```
okfctl lint [bundle-dir] [flags]
```

Example:

```
# Report findings for the bundle in the current directory (exits 0)
okfctl lint

# Fail CI on any finding
okfctl lint --strict ./mykb

# Print findings as JSON for another tool, in the versioned envelope
okfctl lint --format json ./mykb

# Add the similarity checks (needs okfctl-search index build ./mykb first)
okfctl lint --semantic ./mykb

# Show every similar-unlinked pair, not just each node's top five
okfctl lint --semantic --max-similar-per-node 0 ./mykb

# On a pull request, list missing backlinks from the nodes it changed
okfctl lint --check one-way-link --since origin/main ./mykb

# Gate titles on the nodes a pull request changed (.okf: title_max_chars: 60)
okfctl lint --strict-rules 'okf/hygiene/title*' --since origin/main ./mykb

# Also flag new nodes that fewer than two others link to
okfctl lint --since origin/main --min-backlinks 2 ./mykb

# Fail CI on link findings only, and leave the semantic checks out
okfctl lint --strict-rules 'okf/link/*' --ignore-rules 'okf/semantic/*' ./mykb

# Write a SARIF log for a code-scanning upload
okfctl lint --format sarif ./mykb > okfctl.sarif

# Preview the links --fix would add for missing-xref, then add them
okfctl lint --fix missing-xref --dry-run ./mykb
okfctl lint --fix missing-xref ./mykb
```

Flags:

```
      --check stringArray            also run an optional check: one-way-link, title-length, title-subtitle (repeatable; adds to the .okf lint_checks, title_max_chars, and title_subtitle keys)
      --coverage-threshold int       min distinct nodes that must mention a term to report a coverage gap (default 3)
      --dry-run[=true|false]         with --fix: print each planned edit and write nothing
      --fix string                   edit nodes to fix one check's findings instead of reporting them: missing-xref links each title's first mention
      --format string                output format: text (the report for people), json (the versioned JSON envelope, schema okfctl.dev/v1), or sarif (a SARIF 2.1.0 log for code scanning) (default "text")
      --ignore-rules stringArray     drop findings whose rule ID matches this glob from every output format (repeatable; same glob syntax as --strict-rules)
      --max-similar-per-node int     show each node's top N similar-unlinked pairs and count the rest in one finding; 0 shows all (used only with --semantic) (default 5)
      --min-backlinks int            with --since, flag each node added since the ref that fewer than N other nodes link to
      --min-neighbor-score float     score a node's best neighbor must reach to count as connected (default 0.20; used only with --semantic)
      --no-ignore[=true|false]       walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --semantic[=true|false]        also run similarity checks against the index built by 'okfctl-search index build'
      --similarity-threshold float   cosine score at/above which two unlinked nodes are reported (default 0.80; used only with --semantic)
      --since string                 report only findings on nodes added or modified since this git ref (e.g. origin/main)
      --strict[=true|false]          exit non-zero if there are any findings (default: advisory, exit 0)
      --strict-rules stringArray     exit non-zero if any finding's rule ID matches this glob, such as okf/link/* (repeatable; * stays within one segment, ** crosses /)
```


## okfctl log

Add to or print the bundle's log.md change history


### okfctl log append

Add a line to today's entry in log.md

append adds `--message` as one line under today's date in the log.md at the root of dir (the current directory by default), and writes today's date heading first if the log doesn't have one, because dates run newest first. No log.md? append creates it. In the example, `<DATE>` stands for today's date. Today is your local date, or the UTC date of SOURCE_DATE_EPOCH when it is set.

You need it only for changes made outside okfctl. Eight node commands (new, mv, rm, edit, adopt, refresh, promote, verify) write their own line.

Whatever sits above the first date heading, your title included, is left alone. The placeholder line `okfctl bundle init` wrote goes away, and older okfctl bullets with their date inline move under a date heading of their own. Only the first line of a message gets in. Leave off `--message` and append exits 1.

```
okfctl log append [dir] [flags]
```

Example:

```
$ okfctl bundle init journal
Initialized OKF bundle in journal
$ okfctl log append --message 'split the oak node into barrel and cask' journal
Appended log entry
$ okfctl log show journal
# Change Log

## <DATE>
* split the oak node into barrel and cask
```

Flags:

```
      --message string   the change entry text (required)
```


### okfctl log show

Print log.md as it is on disk

show prints the root log.md of dir (the current directory by default) byte for byte, to read or to pipe into another tool. In the example two nodes get created and one gets moved. All three land under one date heading, newest first.

show never writes. It won't reformat the file or check its layout; `okfctl validate` does that. A log.md in a subdirectory is ignored. With no log.md at all, show prints nothing and exits 0.

```
okfctl log show [dir]
```

Example:

```
$ okfctl bundle init diary
Initialized OKF bundle in diary
$ okfctl node new wine/tannin --type Concept --bundle diary
Created diary/wine/tannin.md
$ okfctl node new wine/oak --type Concept --bundle diary
Created diary/wine/oak.md
$ okfctl node mv wine/oak barrel/oak --bundle diary
Moved wine/oak.md -> barrel/oak.md (0 inbound link(s) rewritten)
$ okfctl log show diary
# Change Log

## <DATE>
* moved wine/oak.md -> barrel/oak.md
* created wine/oak.md
* created wine/tannin.md
```


## okfctl mcp

Serve a bundle to MCP clients over stdio

mcp holds okfctl's Model Context Protocol commands. serve runs a read-only MCP server over stdio for one bundle, so a client whose only extension point is MCP can search the bundle, read its nodes and link graph, see lint findings, and get corpus stats.


### okfctl mcp serve

Run a read-only MCP server over stdio for one bundle

serve runs a Model Context Protocol server for the bundle in bundle-dir (the current directory when omitted). An MCP client starts it as a command and talks to it over stdin and stdout; stdout carries protocol messages only, and notes and logs go to stderr. Closing stdin stops it, with exit status 0.

It offers these tools, each answering exactly what the matching command prints for the bundle as it is at the moment of the call:

    okf_graph            okfctl graph export --format json, with node, depth,
                         and limit
    okf_lint             okfctl lint --format json
    okf_node             okfctl node show --format json, with path, offset,
                         and limit
    okf_search           okfctl search --format json, with query, field, limit,
                         neighbors, and depth
    okf_stats            GET /api/v1/stats from okfctl-api
    okf_semantic_search  GET /api/v1/search from okfctl-api; only with --embedder

okf_graph, okf_lint, okf_node, and okf_search declare the JSON Schema okfctl schema show prints for their command. A failure the command would print as an error envelope comes back as a tool error carrying that envelope. okf_node refuses a path outside the bundle root, as node show does.

On a large bundle the whole graph, or every match for a common word, runs to hundreds of kilobytes or more. okf_search's limit and okf_graph's node and limit keep a reply small enough for an agent to read; with limit, each reply says how big the answer was before the cut.

okf_semantic_search reads the index okfctl-search index build writes, so `--embedder` must name the embedder that built it. Without `--embedder` the tool isn't offered.

It never edits a file. It speaks MCP revision 2026-07-28 and the earlier revisions a client negotiates with initialize. The guide at https://okfctl.dev/guides/mcp/ shows how to connect a client.

```
okfctl mcp serve [bundle-dir] [flags]
```

Example:

```
# Serve the bundle in the current directory
okfctl mcp serve

# Serve a bundle elsewhere, with semantic search over its index
okfctl mcp serve --embedder hash ./mykb

# A client config entry: the command and its arguments
{"command": "okfctl", "args": ["mcp", "serve", "/path/to/mykb"]}
```

Flags:

```
      --embedder string          offer okf_semantic_search, encoding queries with this embedder: hash or model2vec; it must be the one the index was built with
      --model-path string        model2vec model directory (overrides the model_path config key)
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
```


## okfctl migrate

Upgrade a v0.1 or v0.2 bundle to OKF v0.3: plan, preview, apply

migrate moves a bundle that declares OKF v0.1 or v0.2 (or none) to v0.3 in place. Run it twice. The first run writes a plan file and changes nothing else. The next one, with `--apply`, makes those edits and declares okf_version "0.3" in the bundle-root index.md. Then it validates the result. With `--dry-run`, apply prints the diff it would write and writes nothing.

A rule makes each edit. For a v0.1 bundle, timestamp turns into generated.at. Any body # Citations entry that names one follow-able resource is copied to the sources list, titled with the cited work's name when the entry marks one (never the full entry text). An entry with no URL but one DOI, arXiv id, PubMed id, or ISBN (checksum verified) gets a resource built from it, offline: doi.org, arxiv.org, pubmed.ncbi.nlm.nih.gov, or openlibrary.org. Nothing is fetched to check it. Each converted entry's source gets an id (its plain key, else its list number, else `cite-<n>`; unique with case folded), the entry's full text becomes the footnote definition [^id], and body [k] references become [^id]. A source title that holds its whole entry is cut to the work's name, or removed when the entry names none, once that footnote holds the text. A title that opens with the entry's [key] but was annotated past the entry's text has that text added to the footnote first, then is cut the same way. An entry that names two or more resources is split into one source per resource (a code-span URL counts only when the entry names no resource outside code and the span is that URL alone), with ids `<id>`, `<id>-2`, `<id>-3`; the first holds the full entry text as its footnote, a later one its link text or resource, and each body [k] becomes [^id][^id-2]... A resource that two entries name stays one source: the first entry that names it alone owns it (else the first that splits), and every other entry's [k] cites that source's id too; an entry splits into the parts it owns, and its first owned part holds its text. Once every entry's text opens the footnote definition of one of its sources (alone, or followed by a moved title annotation) and every resource it names is a source's resource, the body # Citations list is removed; otherwise it stays. For v0.3, a leading / goes on any link or path field that resolves only from the bundle root, so it still points at the same file. A timestamp that has an offset but isn't in RFC 3339 form is respelled.

Judgment items are the cases no rule can settle. prose-citation marks a citation with no resource, or whose every resource another entry owns, so it names no work of its own. missing-actor marks a timestamp rename with no actor. timestamp-no-offset is a date-time with no offset, and timestamp-invalid is a timestamp where no date can be found. source-title-unnamed marks an entry whose untitled source gets no name, source-title-conflict one that names a different work than its source's title, and source-title-unpreserved a whole-entry title kept because no footnote holds its text. citation-ref-unclear marks a body [k] near the word "brief", "citation", or "node", or a link, in the same paragraph, list item, or table row, or the label of an undefined [text][k], or a [k] that opens a line before a colon ([^k]: would be a footnote definition); citation-unattached a second entry for one resource, and source-id-collision a node whose ids would collide. citations-kept marks a # Citations list that removing would lose something from, and names each entry and what it would lose. All of them wait for you to decide them. To resolve a prose-citation item, write a "resource" (an absolute URL, a bundle path, or a plain-words scope descriptor), and optionally a "title", on the item in the plan file, and plan again with `--resolve` `<that plan>`: the entry converts like any other. Apply refuses a plan whose items carry a resource it has not planned. While a prose-citation or missing-actor item is left, apply holds the version: okfctl reads those items the old way only in a bundle that declares 0.2 or older (or nothing). `--force-declare` on the first run overrides the hold.

migrate never refuses a bundle on v0.3, on a later version, or on one okfctl doesn't know. It never rewrites one to an older version.

```
okfctl migrate <bundle> [flags]
```

Example:

```
# Write the plan; nothing in the bundle changes
okfctl migrate ./mykb --plan migrate-plan.json --generated-by human:casey

# See the diff the apply would write, without writing it
okfctl migrate ./mykb --apply --plan migrate-plan.json --dry-run

# Apply the plan, declare v0.3 if nothing is held, and validate
okfctl migrate ./mykb --apply --plan migrate-plan.json

# After writing a resource on prose-citation items in the plan, plan them
okfctl migrate ./mykb --plan migrate-plan.json --resolve migrate-plan.json
```

Flags:

```
      --apply[=true|false]           phase 2: read the plan and apply it (default is phase 1: plan only)
      --dry-run[=true|false]         with --apply: write nothing; print the diff the real apply would write
      --force-declare[=true|false]   phase 1: declare v0.3 even while prose-citation or missing-actor items remain (okfctl then stops reading them the v0.2 way)
      --generated-by string          actor (who or what made the change) recorded as generated.by for each timestamp rename
      --plan string                  migration plan file (written in phase 1, read in phase 2) (default "migrate-plan.json")
      --resolve string               phase 1: plan file whose prose-citation items carry a resource (and optional title) to convert those entries with; may be the --plan file itself
```


## okfctl node

Create, move, remove, edit, and read concept nodes


### okfctl node adopt

Turn existing Markdown files into nodes in place, then update log.md and index.md

adopt makes each Markdown file you name in the bundle `--bundle` names (the current directory by default) into a concept node where it stands. The .md suffix is optional. Use it to bring a repository of notes into a bundle without moving a file. `--all` adopts every .md file that isn't a concept yet. index.md and log.md are never concepts, and adopt refuses them.

The spec says a concept file starts with a line that is exactly `---`. adopt handles three shapes:

A file with no frontmatter gets a new block at the top, holding the `--set` and `--source` fields. The rest of the file becomes the body, byte for byte.

A file that opens with an HTML comment and then a `---` YAML block has the block moved to line 1, its bytes as they were, and the comment put right after it as the start of the body. If the YAML doesn't parse, or text other than blank lines sits between the comment and the `---`, adopt refuses and changes nothing. With only blank lines after the comment, the `---` line has to open a closed block that holds YAML keys: a horizontal rule, an unclosed `---`, or an empty block could be either, so adopt refuses those too. okfctl doesn't read such a file as a concept until you adopt it: validate reports it as not a concept, with no frontmatter.

A file that already starts with `---` keeps its shape. `--set` and `--source` change it exactly as `okfctl node edit` would.

`--set` and `--source` work as they do on node edit, which describes them in full. Every file has to come out with a non-empty type, so a file without one needs `--set` `type=<type>`. A file that changes gets modified set to now and an "adopted `<path>`" line in log.md, and index.md is rebuilt once at the end. A file that is already a concept, with nothing to set, is listed as unchanged and not written.

`--dry-run` prints a unified diff of each change and writes nothing. adopt checks every file before it writes one: a refused file, or a file that would fail validate, makes adopt list each problem, exit 1, and leave every file as it was.

`--format` json prints the result in the okfctl.dev/v1 envelope: one entry per file with its shape, its action, and on `--dry-run` its diff.

```
okfctl node adopt <path>... [flags]
```

Example:

<!-- transcript: exit 1 okfctl node adopt draft --bundle drafts -->
```
$ okfctl bundle init drafts
Initialized OKF bundle in drafts
$ printf '# KCD Texas\n\nOne day of talks.\n' > drafts/kcd.md
$ printf -- '<!-- draft notes -->\n---\ntitle: Draft\n---\n\nText.\n' > drafts/draft.md
$ okfctl node adopt draft --bundle drafts
okfctl: 1 file(s) refused; nothing was written:
  draft.md: would not be a concept: it has no non-empty type; pass --set type=<type> (OKF spec, "Concepts, assets, and other files")
$ okfctl node adopt kcd --set type=venue --bundle drafts --dry-run
--- a/kcd.md
+++ b/kcd.md
@@ -1,3 +1,8 @@
+---
+type: venue
+modified: <TIMESTAMP>
+---
+
 # KCD Texas

 One day of talks.
1 file(s) would be adopted (dry run; nothing written)
$ okfctl node adopt kcd draft --set type=note --bundle drafts
adopted draft.md (comment-first)
adopted kcd.md (no-frontmatter)
2 file(s) adopted
$ cat drafts/draft.md
---
title: Draft
type: note
modified: <TIMESTAMP>
---

<!-- draft notes -->

Text.
$ okfctl validate drafts
OK: bundle conforms to OKF v0.3
```

Flags:

```
      --all[=true|false]         adopt every .md file in the bundle that is not a concept yet
      --bundle string            bundle directory to operate on (default ".")
      --dry-run[=true|false]     print a unified diff of each change and write nothing
      --format string            output format: text (the report for people) or json (the versioned JSON envelope, schema okfctl.dev/v1) (default "text")
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --set stringArray          set a frontmatter field, key=value (repeatable); works as on node edit
      --source stringArray       add a sources entry, resource=<r>,id=<id>,title=<t> (repeatable); works as on node edit
```


### okfctl node edit

Edit a node in your editor or from flags, then validate and log the change

edit opens the node at `<path>` in your editor and waits for it to close. The editor is $OKFCTL_EDITOR, then $VISUAL, then $EDITOR (vi if none is set). The .md suffix is optional. The example sets OKFCTL_EDITOR=true, a program that exits at once, as if you closed the editor without changing anything.

After the editor closes, edit validates the whole bundle and, if that passes with the node's type still set, sets modified to now, adds "edited `<path>`" to log.md, and rebuilds each index.md. created stays as it was. With SOURCE_DATE_EPOCH set, now is that Unix time in UTC. A node changed in your editor without okfctl keeps its old modified date. validate reports that later as git drift.

A failed check prints the findings and exits 1. So does an emptied type (the file is no longer a concept). Either way your change stays on disk and nothing else is touched. Fix it and run edit again.

The variable's whole value is taken as one program name. `OKFCTL_EDITOR="code --wait"` fails. Put the arguments in a short script and name the script there.

To edit without an editor, pass `--body-file`, `--set`, or both. No editor runs. `--body-file` `<file>` replaces the body with that file's content and keeps the frontmatter; `--body-file` - reads standard input, and an empty body is allowed. Content whose first line is a `---` frontmatter fence is refused: pass only the body. `--set` key=value sets one frontmatter field and can be repeated. Other keys keep their place and their text, and a new key goes at the end. tags=a,b sets the list [a, b], and repeating `--set` tags adds to it; aliases works the same way. Each `--set` `sources=<resource>` adds one sources entry, and together they replace the list. Any other key takes one value, written as a string. An empty value removes the key. `--set` refuses created, modified, and keys whose value is a mapping (generated, verified, and others): edit those in your editor. Keys are top-level only, so `--set` refuses a key with a dot in it (provenance.author=x) instead of writing it as a literal key.

`--source` writes one sources entry with more than a resource, and can be repeated; together they replace the list. It takes key=value pairs separated by commas, written in the order given: resource=https://example.com/a,id=1,title=Example. resource is required in each entry. id is the key a footnote cites, and a number-like id is quoted so it stays a string. usage_count must be a whole number. Other keys, such as author or an x- key, are written as strings. A comma ends a value only when another key= follows it, so title=Oak, a guide keeps its comma. To put ",key=" inside a value, wrap the value in double quotes and write "" for a quote: title="Pick a, b=c". `--source` can't be used with `--set` sources.

The checks and the log and index steps are the same as after an editor. One thing differs: edit judges the new content before it writes it. If it fails, edit prints the findings and exits 1, and the node, log.md, and index.md stay byte for byte as they were. A missing or refused `--body-file`, or a refused `--set`, exits 1 before anything is written.

When `--set` title= gives a title that breaks the bundle's .okf title_max_chars or title_subtitle: forbid, edit prints a warning on standard error after it writes. It never refuses the edit for it.

edit won't open index.md or log.md.

```
okfctl node edit <path> [flags]
```

Example:

<!-- transcript: exit 1 okfctl node edit tannin --set type= --bundle desk -->
```
$ okfctl bundle init desk
Initialized OKF bundle in desk
$ okfctl node new tannin --type Concept --bundle desk
Created desk/tannin.md
$ OKFCTL_EDITOR=true okfctl node edit tannin --bundle desk
tannin.md edited; bundle valid
$ okfctl log show desk
# Change Log

## <DATE>
* edited tannin.md
* created tannin.md
$ printf 'Tannin dries the palate.\n' | okfctl node edit tannin --body-file - --set status=draft --set tags=wine,taste --bundle desk
tannin.md edited; bundle valid
$ grep -E '^(status|tags):' desk/tannin.md
status: draft
tags: [wine, taste]
$ okfctl node edit tannin --set type= --bundle desk
tannin.md: no longer a concept: it has no non-empty type, so every consumer skips it (OKF spec, "Concepts, assets, and other files")
okfctl: tannin.md is no longer a concept after edit
$ grep '^type:' desk/tannin.md
type: Concept
```

Flags:

```
      --body-file string         replace the body with this file's content (- reads standard input); no editor runs
      --bundle string            bundle directory to operate on (default ".")
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --set stringArray          set a frontmatter field, key=value (repeatable); no editor runs
      --source stringArray       add a sources entry, resource=<r>,id=<id>,title=<t> (repeatable); no editor runs
```


### okfctl node list

List every concept node with its type, sorted by path

list prints one line per concept node in the bundle given by `--bundle` (the current directory by default), sorted by path, with the node's type in the second column. Use it to see what a bundle holds, or to find nodes of one type with grep.

index.md and log.md never appear. Neither does a .md file with no type, such as a README.md. The spec doesn't count those as concepts, and `okfctl validate` warns about them. list only reads.

The guide at https://okfctl.dev/guides/inspect-and-repair/ walks through show, list, refresh, and promote.

```
okfctl node list [flags]
```

Example:

```
$ okfctl bundle init catalog
Initialized OKF bundle in catalog
$ okfctl node new wine/tannin --type Concept --bundle catalog
Created catalog/wine/tannin.md
$ okfctl node new grape/sangiovese --type 'Grape Variety' --bundle catalog
Created catalog/grape/sangiovese.md
$ echo 'Notes for editors.' > catalog/README.md
$ okfctl node list --bundle catalog
grape/sangiovese.md                      Grape Variety
wine/tannin.md                           Concept
```

Flags:

```
      --bundle string   bundle directory to operate on (default ".")
```


### okfctl node mv

Move or rename a node and rewrite every link that points at it

mv takes the node at `<old>` to `<new>` in the bundle `--bundle` names (the current directory by default, with the .md suffix optional on either path). Links find their target by path. So mv rewrites each link in the bundle that pointed at the old path, README files included: one that started with / still starts with / while a relative one gets worked out again from its own file. Then mv adds "moved `<old>` -> `<new>`" to log.md and rebuilds each index.md.

Directories skipped by default, like build/ and dist/, aren't read, so links in them stay as written. `--no-ignore` reads and rewrites them too.

Try `--dry-run` first: it prints the move and each rewrite with nothing written.

The links in the moved node stay as written. Relative ones that worked from the old directory can point at nothing from the new one. `okfctl lint` reports them as broken-link.

With a file at `<new>`, mv exits 1 and changes nothing. It won't move index.md or log.md, nor put a node at either name.

```
okfctl node mv <old> <new> [flags]
```

Example:

```
$ okfctl bundle init map
Initialized OKF bundle in map
$ okfctl node new wine/tannin --type Concept --title Tannin --bundle map
Created map/wine/tannin.md
$ okfctl node new wine/oak --type Concept --title Oak --bundle map
Created map/wine/oak.md
$ echo 'Oak barrels add [tannin](tannin.md).' >> map/wine/oak.md
$ okfctl node mv wine/tannin wine/tannins --dry-run --bundle map
move wine/tannin.md -> wine/tannins.md
  rewrite wine/oak.md: tannin.md -> tannins.md
$ okfctl node mv wine/tannin wine/tannins --bundle map
Moved wine/tannin.md -> wine/tannins.md (1 inbound link(s) rewritten)
$ tail -n 1 map/wine/oak.md
Oak barrels add [tannin](tannins.md).
```

Flags:

```
      --bundle string            bundle directory to operate on (default ".")
      --dry-run[=true|false]     print the plan without touching disk
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
```


### okfctl node new

Create a concept node, then update log.md and index.md

new writes a concept node at `<path>` in the bundle `--bundle` names (the current directory by default). The .md suffix is optional. You have to pass `--type` (a file with no type isn't a concept). Any value works. The spec leaves the list of types open. The node gets that type and created and modified timestamps, plus the `--title` if you gave one. With no title, the heading is the file name.

Then new adds "created `<path>`" to log.md and rebuilds each index.md, and that's why `okfctl index check` passes right after. If the `--bundle` directory is missing, new makes it and declares no okf_version.

With a type template for `--type` in the bundle, the node starts from that template's fields and body headings. Templates live in the bundle itself or in another bundle named by the .okf templates key or `--templates-from`. Run `okfctl template list` to see them.

`--body-file` `<file>` writes that file's content as the body in place of the heading (and any template body headings); `--body-file` - reads it from standard input. The frontmatter is the same as without it, template fields included. An empty file gives a node with frontmatter only. The file holds only the body: content whose first line is a `---` frontmatter fence is refused. new reads the file before it writes anything, so a missing or refused file exits 1 and leaves the bundle as it was. It also validates the node before it writes it: when the node would fail, new prints the findings, exits 1, and writes nothing.

`--set` key=value and `--source` set frontmatter fields as the node is made, so one call writes the whole node. They work as they do on `okfctl node edit`, which describes them in full. tags=a,b and aliases=a,b each write a list, and repeating the key adds to it. Each `--source` `resource=<r>,id=<id>,title=<t>` writes one sources entry with those keys in that order. `--set` type is refused: use `--type`. The node is validated before it is written, the same as with `--body-file`.

Overwriting a node, writing outside the bundle, and a path that starts with a dot all exit 1.

When the bundle's .okf sets title_max_chars or title_subtitle: forbid and the title breaks it, new prints a warning on standard error and writes the node anyway. okfctl lint reports the same thing as title-length or title-subtitle.

created and modified are the current time in your local offset. Set SOURCE_DATE_EPOCH to a Unix time and both are that instant in UTC instead, so two runs write the same bytes; see the Environment section of the command reference.

To change a node later, use `okfctl node edit`.

```
okfctl node new <path> [flags]
```

Example:

<!-- transcript: exit 1 okfctl node new tannin --bundle shelf -->
```
$ okfctl bundle init shelf
Initialized OKF bundle in shelf
$ okfctl node new tannin --bundle shelf
okfctl: --type is required: every node needs a non-empty type (OKF spec, "Frontmatter")
$ okfctl node new tannin --type Concept --title Tannin --bundle shelf
Created shelf/tannin.md
$ cat shelf/tannin.md
---
type: Concept
title: Tannin
created: <TIMESTAMP>
modified: <TIMESTAMP>
---

# Tannin
$ okfctl index check shelf
OK: index.md is current
$ printf '# Oak\n\nOak barrels add tannin.\n' | okfctl node new oak --type Concept --body-file - --bundle shelf
Created shelf/oak.md
$ tail -n 3 shelf/oak.md
# Oak

Oak barrels add tannin.
$ okfctl node new cork --type Concept --set aliases=bark,stopper --source resource=https://example.com/cork,id=1,title=Cork --bundle shelf
Created shelf/cork.md
$ grep -A4 '^aliases:' shelf/cork.md
aliases: [bark, stopper]
sources:
  - resource: "https://example.com/cork"
    id: "1"
    title: "Cork"
```

Flags:

```
      --body-file string         use this file's content as the body (- reads standard input)
      --bundle string            bundle directory to operate on (default ".")
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --set stringArray          set a frontmatter field, key=value (repeatable); tags and aliases take a list
      --source stringArray       add a sources entry, resource=<r>,id=<id>,title=<t> (repeatable)
      --templates-from string    resolve type templates from this bundle directory, overriding the .okf templates key
      --title string             title for the new node (omitted from frontmatter when empty)
      --type string              type to assign the new node (required; any non-empty value)
```


### okfctl node promote

Turn each subdirectory index.md that holds a concept into its own node

promote fixes a concept written as a subdirectory's index.md, which validate fails. The spec says an index file there has no frontmatter. promote moves each one to a node beside it named after the directory, so grape/index.md turns into grape/grape.md. `--name` picks another name. The body and created carry over as they were. Links to the old place get rewritten in both spellings, grape/index.md and grape/. One log.md line goes in per move. Then the index is rebuilt and grape/index.md is a generated list again.

`--dry-run` prints each move and rewrite with nothing written.

Run promote first. Until then, index build and each node command that changes the bundle leave such an index.md alone and warn about it. Only index build `--overwrite-hand-written` replaces it, and that drops the concept. The root index.md isn't touched; the spec lets it hold bundle metadata. A taken target name makes promote exit 1 with nothing changed.

The guide at https://okfctl.dev/guides/inspect-and-repair/ shows the files before and after a promote.

```
okfctl node promote <bundle> [flags]
```

Example:

<!-- transcript: exit 1 okfctl validate handbook -->
```
$ okfctl bundle init handbook
Initialized OKF bundle in handbook
$ mkdir handbook/grape
$ printf -- '---\ntype: Concept\ntitle: Grape\n---\n\nThe fruit.\n' > handbook/grape/index.md
$ printf -- '---\ntype: Concept\ntitle: Tannin\n---\n\nTannin comes from [grape](grape/) skins.\n' > handbook/tannin.md
$ okfctl validate handbook
FAIL grape/index.md: index files contain no frontmatter; only the bundle-root index may carry frontmatter (OKF spec, "Index files")
okfctl: 1 conformance finding(s)
$ okfctl node promote --dry-run handbook
would promote grape/index.md -> grape/grape.md
  rewrite tannin.md: grape/ -> grape/grape.md
1 index(es) would be promoted (dry run; nothing written)
$ okfctl node promote handbook
promoted grape/index.md -> grape/grape.md (1 inbound link(s) rewritten)
1 index(es) promoted
$ tail -n 1 handbook/tannin.md
Tannin comes from [grape](grape/grape.md) skins.
$ cd handbook && okfctl validate .
OK: bundle conforms to OKF v0.3
```

Flags:

```
      --dry-run[=true|false]     list what would change and exit 0 without writing
      --name string              basename for every promoted concept file (default: the directory name)
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
```


### okfctl node refresh

Set modified to each node's last git commit date

refresh fixes the git drift `okfctl validate` warns about: a node whose modified timestamp disagrees with the day git last committed it. Each drifting node gets that commit day as its modified date and a "refreshed `<path>`" line in log.md. The index is rebuilt once at the end. created and the body don't change. Put a path after the bundle to fix one node.

The example commits a node created today with a January date. validate warns. `--dry-run` lists the change and writes nothing. After refresh makes it, validate passes. Outside a git repository nothing drifts, and refresh exits 0 having done nothing.

A bulk commit (a migration, a reformat) is the case to watch. Refreshing from it would stamp its date on every node it touched and wipe out their real history. So refresh stops when one commit accounts for half or more of a plan of 10 or more changes: it exits 1 and prints the commit's SHA. Add that SHA to .okf-drift-ignore-revs in the bundle root (it works like git blame `--ignore-revs-file`) and drift looks past the commit to the one before. `--yes` refreshes anyway.

The guide at https://okfctl.dev/guides/inspect-and-repair/ shows a node's file before and after a refresh.

```
okfctl node refresh <bundle> [path] [flags]
```

Example:

```
$ okfctl bundle init ledger
Initialized OKF bundle in ledger
$ okfctl node new tannin --type Concept --bundle ledger
Created ledger/tannin.md
$ git -C ledger init -q && git -C ledger add .
$ GIT_COMMITTER_DATE=2026-01-15T12:00:00Z git -C ledger -c user.name=me -c user.email=me@example.com commit -q -m import
$ okfctl validate ledger
warning tannin.md: modified <DATE> disagrees with git last-commit 2026-01-15; run `okfctl node refresh` to fix it (or `okfctl node edit` per node)
1 drift warning(s)
$ okfctl node refresh --dry-run ledger
would refresh tannin.md: <DATE> -> 2026-01-15
1 node(s) would be refreshed (dry run; nothing written)
$ okfctl node refresh ledger
refreshed tannin.md: <DATE> -> 2026-01-15
1 node(s) refreshed
$ okfctl validate ledger
OK: bundle conforms to OKF v0.3
```

Flags:

```
      --dry-run[=true|false]     list what would change and exit 0 without writing
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --yes[=true|false]         refresh even when a single commit dominates the plan (overrides the bulk-commit guard)
```


### okfctl node rm

Delete a node and list the nodes it leaves with no inbound links

rm deletes the node at `<path>` from the bundle `--bundle` names (the current directory by default). The .md suffix is optional. Then it adds "removed `<path>`" to log.md, rebuilds each index.md, and lists as orphaned each node the deleted one linked to that no other node links to now. Its directory's index.md still lists it, so lint doesn't report it as an orphan. In the example oak was tannin's only link.

Run it with `--dry-run` first to print the same list and leave the node in place.

Links that pointed at the deleted node stay as they were. The spec allows a broken link, and afterward validate and lint pass. Only `okfctl analyze` mentions them, as dangling forward-links. To find them yourself, grep the bundle for the old path first.

rm won't delete index.md or log.md; it exits 1.

```
okfctl node rm <path> [flags]
```

Example:

```
$ okfctl bundle init rack
Initialized OKF bundle in rack
$ okfctl node new tannin --type Concept --bundle rack
Created rack/tannin.md
$ okfctl node new oak --type Concept --bundle rack
Created rack/oak.md
$ echo 'Oak barrels add [tannin](tannin.md).' >> rack/oak.md
$ okfctl node rm oak --dry-run --bundle rack
remove oak.md
  orphaned: tannin.md
$ okfctl node rm oak --bundle rack
Removed oak.md
  orphaned: tannin.md
```

Flags:

```
      --bundle string            bundle directory to operate on (default ".")
      --dry-run[=true|false]     print the plan without touching disk
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
```


### okfctl node show

Print one node's path, type, and body

show prints a node's path and type, then its Markdown body, from the bundle `--bundle` names (the current directory by default). The .md suffix is optional. The type gets a line of its own: you see what kind of concept you're reading before the body starts. The rest of the frontmatter (title, timestamps, sources) stays hidden. cat the file for that, or use `--format` json, which prints the path, type, every frontmatter key, and the body in the okfctl.dev/v1 envelope.

show never writes. Any path that isn't a concept node exits 1 with "node not found", index.md and log.md included. The spec says neither is ever a concept (the two files every bundle reserves). A path outside the bundle root exits 1 without reading anything: an absolute path, one whose .. climbs out of the root, or one through a symlink that leads out of it.

`--limit` N prints at most N bytes of the body, and `--offset` O starts it O bytes in, so a large node can be read a part at a time. A cut never splits a UTF-8 character. The path, type, and frontmatter always print whole. With `--format` json, data then also carries body_bytes (the whole body's size), truncated, and, when more remains, next_offset, the `--offset` for the next part. In text a note on stderr names that offset. With neither flag (or both 0) show prints the whole body, as it always has.

The guide at https://okfctl.dev/guides/inspect-and-repair/ walks through show, list, refresh, and promote.

```
okfctl node show <path> [flags]
```

Example:

<!-- transcript: exit 1 okfctl node show index --bundle reader -->
```
$ okfctl bundle init reader
Initialized OKF bundle in reader
$ okfctl node new wine/oak --type Concept --title Oak --bundle reader
Created reader/wine/oak.md
$ echo 'Oak barrels add tannin.' >> reader/wine/oak.md
$ okfctl node show wine/oak --bundle reader
path: wine/oak.md
type: Concept

# Oak
Oak barrels add tannin.

$ okfctl node show index --bundle reader
okfctl: node not found: index.md
```

Flags:

```
      --bundle string            bundle directory to operate on (default ".")
      --format string            output format: text (the report for people) or json (the versioned JSON envelope, schema okfctl.dev/v1) (default "text")
      --limit int                print at most this many bytes of the body (0: all); --format json adds body_bytes, truncated, and next_offset
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --offset int               start the body this many bytes in (a next_offset okfctl printed)
```


### okfctl node verify

Record that someone checked a node: append a verified event

verify records a check. It appends one event, by and at, to the verified list of each node you name in the bundle `--bundle` names (the current directory by default). The .md suffix is optional. Earlier events stay as they were; verify only appends. A verified written as one mapping with no list dash, which the spec allows, becomes a list with the original event first.

`--by` is required, and okfctl never fills it in from git or the environment. It is the actor who checked the content: `<scheme>:<id>`, such as human:alice, team:docs or process:nightly, or `<producer>/<version>` for a tool, such as my_agent/1.0. Other schemes are accepted. Only a human: actor makes a node human-reviewed. team:, process: and every other actor make it machine-confirmed, because they don't name the person who checked (OKF spec, "Actor convention" and "Trust tiers").

at is the current time in your local offset. Set SOURCE_DATE_EPOCH to a Unix time and it is that instant in UTC instead, the same as created and modified from node new.

verify doesn't change modified, created, generated, or the body. A check doesn't change the content. A check counts toward the trust tier only while it is at or after generated.at, so rewriting a node after it was verified drops its tier until someone verifies it again.

One path writes at once. Two or more paths, or `--all` for every concept node, print the plan and write nothing until you add `--write`. A node the same actor verified less than 24 hours before is skipped and listed; `--force` verifies it again. `--write` refuses a run that would stamp 10 or more nodes and at least half the bundle's nodes: it exits 1 and says why, since one person rarely checks most of a bundle at once. Add `--yes` if they did.

Each node written gets a "verified `<path>` by `<actor>`" line in log.md. index.md doesn't list verified, so it isn't rebuilt. A path that isn't a concept node, index.md and log.md included, exits 1 before anything is written.

The guide at https://okfctl.dev/guides/trust-evaluation/ shows the trust tier before and after a check.

```
okfctl node verify <path>... --by <actor> [flags]
```

Example:

<!-- transcript: exit 1 okfctl node verify tannin --bundle bench -->
```
$ okfctl bundle init bench
Initialized OKF bundle in bench
$ okfctl node new tannin --type Concept --bundle bench
Created bench/tannin.md
$ okfctl node new oak --type Concept --bundle bench
Created bench/oak.md
$ okfctl node verify tannin --bundle bench
okfctl: --by is required: name who checked the content, such as --by human:alice (okfctl never guesses it)
$ okfctl node verify tannin --by human:alice --bundle bench
verified tannin.md
1 node(s) verified by human:alice at <TIMESTAMP>
$ grep -A1 '^verified:' bench/tannin.md
verified:
  - {by: "human:alice", at: "<TIMESTAMP>"}
$ okfctl node verify --all --by human:alice --bundle bench
would verify oak.md
skip tannin.md: human:alice verified it at <TIMESTAMP>, less than 24 hours ago (--force verifies it again)
1 node(s) would be verified by human:alice at <TIMESTAMP> (plan; nothing written, add --write to write it)
```

Flags:

```
      --all[=true|false]         verify every concept node in the bundle (prints a plan unless --write)
      --bundle string            bundle directory to operate on (default ".")
      --by string                actor who checked the content, such as human:alice (required; human: gives human-reviewed, any other actor machine-confirmed)
      --force[=true|false]       verify again a node the same actor verified less than 24 hours ago
      --format string            output format: text (the report for people) or json (the versioned JSON envelope, schema okfctl.dev/v1) (default "text")
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --write[=true|false]       write a multi-node run; without it two or more nodes only print the plan
      --yes[=true|false]         write even when the run stamps 10 or more nodes and at least half the bundle
```


## okfctl plugin

Find and install `okfctl-<name>` plugins

A plugin is any executable named `okfctl-<name>` on your PATH. When okfctl has no command called `<name>`, `okfctl <name>` runs `okfctl-<name>` with the rest of your arguments and exits with its status. git and kubectl do the same. okfctl's own commands always beat a plugin with the same name.

This is not the Agent Plugins package that gives okfctl's skills to an AI agent. The guide at https://okfctl.dev/guides/agent-skills/ covers that.


### okfctl plugin install

Copy an `okfctl-<name>` executable into okfctl's plugins directory

plugin install copies an executable named `okfctl-<name>` into okfctl's plugins directory: $OKFCTL_CONFIG_HOME/plugins if that's set, otherwise okfctl/plugins under your OS's user config directory. `--dir` picks another directory. The copy gets mode 755 and replaces any plugin with the same name there.

A source that isn't named `okfctl-<name>` exits 1. install doesn't touch your PATH. If the directory isn't on it, install prints a note. Add the directory yourself so `okfctl <name>` and `okfctl plugin list` can find the plugin.

```
okfctl plugin install <source> [flags]
```

Example:

```
# Install a plugin executable into the managed plugins dir
okfctl plugin install ./okfctl-search

# Install into a specific directory
okfctl plugin install --dir ~/bin ./okfctl-search
```

Flags:

```
      --dir string   directory to install into (defaults to the managed plugins dir)
```


### okfctl plugin list

List `okfctl-<name>` plugin executables found on PATH

plugin list prints each `okfctl-<name>` executable it finds on your PATH, with its path. When two directories hold the same name, the first one on PATH is the one `okfctl <name>` runs. `--path` scans a different list of directories.

list only reads. When it finds no plugins it says so on stderr and exits 0.

```
okfctl plugin list [flags]
```

Example:

```
# List discovered plugins on $PATH
okfctl plugin list

# Scan a specific PATH
okfctl plugin list --path ~/bin
```

Flags:

```
      --path string   PATH to scan for plugins (defaults to $PATH)
```


## okfctl registry

Manage named remote bundle sources (git URLs)

registry names your remote bundle sources. Each one is a plain git URL. The name lets you type `okfctl connect knowledge` in place of the URL. It works like `git remote`. There's no hosted service or account behind it. The names live in okfctl's config file.


### okfctl registry add

Save a name for a remote bundle's git URL

add saves a name for a git URL in okfctl's config. Saving a name that exists points it at the new URL. add then prints Updated in place of Added. Names use letters, digits, hyphens, underscores, and dots. Anything else exits 1.

add clones nothing. Run `okfctl connect <name>` to get a local copy.

```
okfctl registry add <name> <git-url>
```

Example:

```
# Register a remote bundle source
okfctl registry add knowledge https://github.com/acme/knowledge-base.git
```


### okfctl registry list

List saved remote names and their git URLs

list prints each saved name and its git URL, one per line, sorted by name. With none saved it prints a notice and exits 0. It only reads.

```
okfctl registry list
```

Example:

```
# List every registered remote source
okfctl registry list
```


### okfctl registry remove

Forget a saved remote name

remove (or rm) deletes a saved name from okfctl's config. If the name isn't saved, remove exits 1. It forgets the name and nothing more. Any copy you made with `okfctl connect` stays where it is.

```
okfctl registry remove <name>
```

Example:

```
# Unregister a remote source
okfctl registry remove knowledge
```


### okfctl registry show

Print a remote source's git URL

show prints the git URL saved under one name. If nothing is saved under it, show exits 1. It only reads.

```
okfctl registry show <name>
```

Example:

```
# Print one remote's git URL
okfctl registry show knowledge
```


## okfctl schema

Print the JSON Schema for each command's JSON output

schema describes the JSON okfctl prints. list names each command that prints JSON and the shape of what it prints. show prints a command's JSON Schema (draft 2020-12), generated from the Go types the command prints, so it can't fall behind the code.

analyze, lint, search, and eval transparency print the versioned envelope under `--format` json. graph export and eval sample write a bare JSON file format with no envelope.


### okfctl schema list

List each command that prints JSON, and the shape it prints

list prints one line per command that prints JSON: the command, whether its output is the versioned envelope or a bare export, and the shape of the data. okfctl schema show `<command>` prints the full schema.

```
okfctl schema list
```

Example:

```
okfctl schema list
```


### okfctl schema show

Print the JSON Schema for one command's JSON output, or for all of them

show prints the JSON Schema (draft 2020-12) for a command's JSON output. Name the command as you type it (eval transparency) or with a dash (eval-transparency). `--all` prints one document that holds every command's schema.

The schema is generated from the Go types okfctl prints. The same documents are published at https://okfctl.dev/schemas/v1/.

```
okfctl schema show <command> | --all [flags]
```

Example:

```
# The schema for lint --format json
okfctl schema show lint

# Every schema in one document
okfctl schema show --all
```

Flags:

```
      --all[=true|false]   print every command's schema as one document
```


## okfctl search

Find nodes by text or by link distance, with no model or index

search finds the nodes that contain your query in one of four fields (title, tags, type, body) and prints each with its path, type, and matching fields. Case doesn't matter. It needs no model or index. `--field` narrows it to one of those fields. No match prints nothing and exits 0.

Give more than one bundle directory to search them all at once. Each result names the bundle it came from: the title the bundle-root index.md declares, or else the directory name. Two bundles with the same name are told apart by the end of their paths, as in "kb (team-a/kb)". Results are sorted by bundle name, then by path inside each bundle, whatever order the directories were given in; word search has no score to rank one bundle's hits against another's. In text output each line starts with the bundle name when there is more than one bundle. With `--format` json every result carries a bundle member, even for one bundle.

A directory that is missing, unreadable, or not a bundle (a file, or a directory with no Markdown files) is skipped with a warning, on stderr in text and in the envelope's warnings with `--format` json, and the other bundles are still searched. search exits 0 when at least one bundle was searched, and 1 when none could be, or on a usage error. The legacy `--json` output and `--neighbors` read one bundle only.

`--neighbors` `<node-path>` asks a different question: which nodes sit within `--depth` links of that node, following links either way.

`--limit` N prints at most N results, the first N in the order above, for either question. With `--format` json the envelope then carries total, how many results there were before the cut; in text a note on stderr says so when some were left out. With no `--limit` (or 0) every result prints, as it always has.

It never edits a file. To search by meaning, install the okfctl-search plugin and run `okfctl-search --semantic "query"`.

```
okfctl search [query] [bundle-dir...] [flags]
```

Example:

```
# Search every field in the bundle in the current directory
okfctl search "income statement"

# Match titles only, in a bundle elsewhere
okfctl search --field title revenue ./mykb

# Search two bundles at once; each hit names its bundle
okfctl search revenue ./mykb ./team-kb

# The first 10 matches, and how many there were in all
okfctl search --format json --limit 10 revenue ./mykb

# Nodes within 2 links of one node
okfctl search --neighbors concepts/income-statement.md --depth 2 ./mykb

# Results as JSON, in the versioned envelope
okfctl search --format json revenue ./mykb
```

Flags:

```
      --depth int                neighborhood traversal depth (hops) (default 1)
      --field string             lexical match fields: any|title|tag|type|body (default "any")
      --format string            output format: text (the report for people) or json (the versioned JSON envelope, schema okfctl.dev/v1) (default "text")
      --limit int                print at most this many results (0: all); --format json adds total, the count before the cut
      --neighbors string         graph mode: node path to traverse from
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
```


## okfctl serve

Explore the bundle's notes and links in your browser

serve runs a web server on 127.0.0.1:8080 with an explorer for the bundle in your browser. Open a note and it sits in the middle with the notes it links with around it, its text beside them, and the links on each side listed; search, filter by type, top-level directory, or orphan, and walk from note to note. Dashed nodes are orphans. It works from a phone to a desktop, and the page is part of the binary.

serve never edits the bundle, and it keeps up with your edits: at most once a second it checks the size and modification time of every file it reads, and when one has changed it loads the bundle again. The open page notices within a second or two and redraws, keeping the note you have open. An unchanged bundle is never loaded twice. It listens only on your own machine unless you pass `--addr`.

Besides the page, serve answers these read-only routes, which a script can use too:

  /graph.json                 the graph, the same bytes graph export prints
  /api/graph                  the same graph in compact columns, for the page
  `/api/node?path=<node-path>`  one node: its facts, its body as safe HTML, and its links
  `/api/search?q=<text>`        the nodes okfctl search finds (field= and limit= work too)
  /api/version                which load of the bundle serve is answering from

Each time it loads the bundle, serve builds the page, /graph.json, and /api/graph. It renders a node the first time someone asks for it after a load and keeps the result, and it runs each search when it arrives. Every answer is gzipped for a browser that accepts it and carries an ETag, so a reload that finds nothing new costs a 304 and no data.

The web view is okfctl's own feature, not part of the OKF spec. The guide at https://okfctl.dev/guides/graph/ shows what it draws and how to read it.

```
okfctl serve [bundle-dir] [flags]
```

Example:

```
# Serve the bundle in the current directory on http://127.0.0.1:8080
okfctl serve

# Serve a bundle elsewhere on another port
okfctl serve --addr 127.0.0.1:9000 ./mykb
```

Flags:

```
      --addr string   address to bind (loopback by default) (default "127.0.0.1:8080")
```


## okfctl template

Inspect the type templates a bundle uses

A type template is a node, typed `Type Template`, that says which fields and body sections a node of some type should have. Only two other commands read templates. `okfctl node new --type` builds the new node from the one for that type, and `okfctl validate --templates` warns when a node drifts. Try `okfctl template list` first to see what your bundle has.

Templates are okfctl's own feature, not part of the OKF spec. The guide at https://okfctl.dev/guides/templates/ shows how to write one and check a bundle against it in CI.


### okfctl template list

List each type template's target type, field and section counts, and source

template list prints one line for each type template the bundle uses: the type it governs, how many fields and body sections it asks for, and its source file. With no templates it prints a notice and exits 0.

A template can sit in the bundle itself or in a separate template bundle named by `templates: <path>` in the bundle's .okf file. `--templates-from` points at a different one for this run. If the bundle and the referenced one both define a type, the local template wins and its line ends with [shadows referenced template].

list only reads. Templates are okfctl's own convention and not part of the OKF spec. They never change what plain validate accepts. If the referenced template bundle can't be read, list exits 1 and names the path.

```
okfctl template list [bundle-dir] [flags]
```

Example:

```
# List templates declared by the current bundle
okfctl template list

# List templates in a bundle elsewhere
okfctl template list ./bundles/knowledge

# Resolve templates from a specific bundle, overriding the .okf reference
okfctl template list --templates-from ../okf-type-templates ./bundles/knowledge
```

Flags:

```
      --templates-from string   resolve type templates from this bundle directory, overriding the .okf templates key
```


### okfctl template show

Print one type template's fields and body sections

template show prints the template that governs one type: its source file, its required and recommended fields, and its body sections. `okfctl node new --type` scaffolds new nodes from it. `okfctl validate --templates` warns if a node drifts from it.

It finds templates the way template list does, so your own `Type Template` node beats one from the bundle named by the .okf `templates:` key or by `--templates-from`. If no template governs the type, show exits 1. It never changes the bundle.

```
okfctl template show <target-type> [bundle-dir] [flags]
```

Example:

```
# Show the template that governs the "Runbook" type
okfctl template show Runbook

# Show a template in a bundle elsewhere
okfctl template show Runbook ./bundles/knowledge

# Resolve from a specific template bundle, overriding the .okf reference
okfctl template show Runbook --templates-from ../okf-type-templates ./bundles/knowledge
```

Flags:

```
      --templates-from string   resolve type templates from this bundle directory, overriding the .okf templates key
```


## okfctl validate

Check that a bundle conforms to the OKF spec, and optionally to your team's type templates

validate checks a bundle against the rules every conformant OKF bundle has to meet. Every node, index.md and log.md has to be valid UTF-8, and a FAIL names the byte offset of the first bad sequence. Every frontmatter block has to parse as a YAML mapping. Each reserved index.md and log.md has to follow the spec's layout for it. A conformance failure prints FAIL and always exits 1.

It never edits a file. A .md file with no frontmatter or no type isn't a concept to the spec. validate warns about it and the run still passes. It also warns about drift: a node whose modified date disagrees with its last git commit (outside a git repo it's silent), or an okf_version in the legacy .okf sidecar that disagrees with the one in index.md.

Drift is advice: the run exits 0 unless you pass `--strict`.

`--templates` checks each node against your team's type template and reports where a node strays as more drift. The templates can live in another bundle, named by the .okf templates: key or by `--templates-from`. An unknown type or an extra key never fails conformance.

```
okfctl validate [bundle-dir] [flags]
```

Example:

```
# Check the bundle in the current directory
okfctl validate

# Check a bundle elsewhere
okfctl validate ./mykb

# Also check type templates, and fail CI on any drift
okfctl validate --templates --strict ./mykb

# Take the templates from another bundle instead of the .okf reference
okfctl validate --templates --templates-from ../okf-type-templates ./mykb
```

Flags:

```
      --no-ignore[=true|false]   walk EVERY directory, including vendored/derived ones (node_modules, venv, dist, ...) that are skipped by default; dot directories are never part of the bundle
      --strict[=true|false]      exit non-zero on any drift (git drift and, with --templates, template drift); default: advisory, exit 0
      --templates[=true|false]   also run the opt-in type-template overlay, reporting drift as warnings
      --templates-from string    resolve type templates from this bundle directory, overriding the .okf templates key
```


## okfctl version

Print the okfctl version

version prints the okfctl version, the git commit it came from, and the build date: the same line as `okfctl --version`. Release builds fill in all three. If you built from source or used `go install`, you'll see the module version Go recorded (dev when there isn't one) with commit none and built unknown.

```
okfctl version
```

Example:

```
# Print the build version
okfctl version
```
