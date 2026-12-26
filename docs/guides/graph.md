# Seeing the link graph

Every link between two notes in a bundle is an arrow, and okfctl will show
you all of them. `okfctl serve` draws the arrows in your browser, where you
can filter by type or folder and click a note to see what it links to and
what links to it. `okfctl graph export` prints the same graph as JSON,
Graphviz DOT, or GraphML for a script to query or another tool to draw, or as
one HTML page that draws it with no server. `okfctl graph site` writes that
page to a directory you can publish. Notes that nothing points at come out
dashed in every view.

The [OKF spec](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md)
says which arrows exist. Its
["The bundle graph"](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#64-the-bundle-graph)
section names two kinds. One is a Markdown link from one note to another, and
the other is a header path field (like `resource`) whose value leads to another
note. It treats each arrow as a plain relationship with no label, and it stops there.
The web view, the export formats, the static site, the folder grouping, and
the orphan flag are okfctl's additions. The spec doesn't use the word *orphan*. None of these commands
writes to the bundle. Point them at any bundle you can read.

Run everything below in an empty directory. If bundles and links are new to
you, read [Concepts](../concepts.md) first.

## Build a small bundle

Make a bundle with three notes, two in `wine/` and one in `grapes/`, then
write a fourth by hand:

```text
$ okfctl bundle init cellar
Initialized OKF bundle in cellar
$ okfctl node new wine/tannin --type Concept --title Tannin --bundle cellar
Created cellar/wine/tannin.md
$ okfctl node new wine/oak --type Concept --title Oak --bundle cellar
Created cellar/wine/oak.md
$ okfctl node new grapes/nebbiolo --type Grape --title Nebbiolo --bundle cellar
Created cellar/grapes/nebbiolo.md
$ printf '\nOak aging adds [tannin](tannin.md). Barrels deserve a [note](barrel.md) of their own.\n' >> cellar/wine/oak.md
$ printf '\nNebbiolo is high in [tannin](../wine/tannin.md).\n' >> cellar/grapes/nebbiolo.md
$ printf -- '---\ntype: Concept\ntitle: Acidity\n---\n\n# Acidity\n\nAcidity balances [tannin](tannin.md).\n' > cellar/wine/acidity.md
```

Oak and Nebbiolo each link to Tannin, and so does Acidity. Oak also links to
`barrel.md`. No one has written that note. `node new` added the first three
notes to their folder's `index.md`. Acidity, written with `printf`, isn't on
any index.

## Draw it in your browser

Point `serve` at the bundle, then load the address it prints:

<!-- transcript: skip runs until you press Ctrl-C -->
```text
$ okfctl serve cellar
okfctl serve: http://127.0.0.1:8080 (Ctrl-C to stop)
```

![The okfctl serve page for the cellar bundle. Four notes sit in a cluster, with Tannin selected in the middle and Oak, Nebbiolo, and Acidity linked to it. Acidity has a dashed pink ring, and a side panel shows Tannin's path, type, folder, and the three notes that link to it.](../assets/serve-cellar.png)

The count in the top bar reads `4 nodes · 3 edges`. Each note is a dot with
its `title` beside it (or its file name, if it has no title), and a dashed pink
ring marks an orphan. The layout pushes dots apart and pulls linked ones
close, then slows to a stop within a few seconds and scales the drawing to
fit the window. It starts from the same place every time, so the same
bundle draws the same picture on every load.

Click a dot to open a panel on the right. It shows the note's path, its type,
its folder, the word *orphan* when that applies, and two lists (the notes it
links to and the notes that link to it). Click Tannin and the second list
names all three of the others. Close the panel with the ✕.

The two menus in the bar filter the drawing. `type` holds every type the
bundle uses (here `Concept` and `Grape`). `neighborhood` holds each
folder at the bundle root (here `grapes` and `wine`). Pick one and the rest
disappear, along with any arrow that has an end out of view. Notes at the top of the
bundle, outside any folder, have no neighborhood. They show only while that
menu says `all`.

The page keeps up with your edits. `serve` writes nothing back, but at most
once a second it checks the size and modification time of every file it
reads, and when one has changed it loads the bundle again. The open page asks
`serve` once a second whether it has, and redraws when it has, keeping the
note you selected and its panel. Edit a note's title and the new title is on
the page within a second or two, while `serve` keeps running and the tab stays
open. A bundle nobody touches is loaded once. Give it a path that doesn't exist
(`okfctl serve missing`) and it exits 1 with `no such file or directory` in
place of an address.

By default the server listens on `127.0.0.1:8080`, and only your own machine
can open it. Use `--addr` when port 8080 is taken (`--addr 127.0.0.1:9000`).
Think twice about `0.0.0.0:8080`: that opens the page to your whole network
with no login in front of it. On a busy port, `serve` prints its address line
and then dies with `bind: address already in use`.

The page itself draws from `/graph.json`, and that path returns the bytes
`graph export` prints (it's the same code). `serve` also answers four routes a
script, or a future version of the page, can read:

| Route | What it returns |
|---|---|
| `/api/graph` | The same graph in compact columns: node arrays (`p` path, `t` title, `ty` and `h` indexes into the `types` and `hoods` tables, `o` orphan, `d` distinct neighbors), edges as distinct `[from, to]` index pairs in `e`, and in `m` how many links each pair stands for |
| `/api/node?path=wine/oak.md` | One note: its title, type, folder, status (absent reads as `stable`), `generated`, and `sources`, its body as HTML with any raw HTML dropped, and the notes it links to and from |
| `/api/search?q=tannin` | The notes `okfctl search` finds for that text, with `field=` and `limit=` (50 by default, 0 for all) |
| `/api/version` | `{"version": "..."}`, a value that changes each time `serve` loads the bundle again; the page asks for it to know when to redraw |

In the node's HTML, a link to another note points at `#node=` and that note's
path. `serve` resolves it the same way it draws the arrows, so the links in a
note and its arrows in the graph always agree. A path outside the bundle gets a
403 and nothing is read. Any other path gets a 404.

Each time it loads the bundle, `serve` builds the page, `/graph.json`, and
`/api/graph` once. It renders a note the first time someone asks for it after
a load and keeps the result, and it runs each search when the request arrives.
Every answer is gzipped for a browser that asks and tagged with an `ETag`, so a
reload that finds nothing new is a 304 with no body. The page's once-a-second
question is one of those: a few dozen bytes the first time and a 304 after.

`serve` checks only what the bundle loader reads: every Markdown file and the
`.okf` file, plus the names of the other files and folders, since a link may
point at one. It skips what the loader skips, so a change under a hidden
folder like `.git`, or under a vendored folder like `node_modules`, never
triggers a reload. Rewriting an image in place doesn't either: the loader
never reads its bytes, so nothing it draws can change.

## Export the graph

`graph export` prints JSON by default. Each note has a
path, title, type, neighborhood (the first folder in its path, empty at the
top of the bundle), and orphan flag. Each edge has a `from` and a `to`:

```text
$ okfctl graph export cellar | jq '.nodes[1]'
{
  "path": "wine/acidity.md",
  "title": "Acidity",
  "type": "Concept",
  "neighborhood": "wine",
  "orphan": true
}
$ okfctl graph export cellar | jq -c '.edges[]'
{"from":"grapes/nebbiolo.md","to":"wine/tannin.md"}
{"from":"wine/acidity.md","to":"wine/tannin.md"}
{"from":"wine/oak.md","to":"wine/tannin.md"}
```

Notes come out sorted by path and edges by `from`, then `to`. Export an
unchanged bundle twice and you get the same bytes. Commit the export and diff
it later. Scripts want JSON. These queries count the notes that link to
Tannin and list the notes nothing links to:

```text
$ okfctl graph export cellar | jq '[.edges[] | select(.to == "wine/tannin.md")] | length'
3
$ okfctl graph export cellar | jq -r '.nodes[] | select(.orphan) | .path'
wine/acidity.md
```

A big bundle's graph runs to megabytes. `--node` exports only one note's
neighborhood: the note, every note within `--depth` links of it (default 1,
following links either way, as `search --neighbors` does), and the links among
them. Every format takes it:

```text
$ okfctl graph export --node wine/oak.md cellar | jq -c '[.nodes[].path], .edges[]'
["wine/oak.md","wine/tannin.md"]
{"from":"wine/oak.md","to":"wine/tannin.md"}
$ okfctl graph export --node wine/oak.md --depth 2 cellar | jq -c '[.nodes[].path]'
["grapes/nebbiolo.md","wine/acidity.md","wine/oak.md","wine/tannin.md"]
$ okfctl graph export --format dot --node wine/oak.md cellar
digraph okf {
  rankdir=LR;
  "wine/oak.md" [label="Oak"];
  "wine/tannin.md" [label="Tannin"];
  "wine/oak.md" -> "wine/tannin.md";
}
```

Each note keeps the orphan flag it has in the whole graph, so a scoped export
never calls a note an orphan just because its linkers fell outside the scope.

A neighborhood around a hub can still hold hundreds of notes. `--limit N`
keeps at most N of them: the note itself, then the nearest (by depth, then
path), and the links among those. The JSON then says how big the neighborhood
was and whether the cut dropped anything; other formats print a note on
stderr instead:

```text
$ okfctl graph export --node wine/oak.md --depth 2 --limit 2 cellar | jq -c '[.nodes[].path], [.total_nodes, .total_edges, .truncated]'
["wine/oak.md","wine/tannin.md"]
[4,3,true]
```

Without `--limit` none of those three members appear, and the export is
the same as before the flag existed.

To fail CI on an orphan, you don't need `jq`. `okfctl lint --strict` does it
by the same rule (see the
[curation health guide](curation-health.md)).

`--format dot` prints Graphviz input. The graph reads left to right,
each note is labeled with its title, and orphans are dashed:

```text
$ okfctl graph export --format dot cellar
digraph okf {
  rankdir=LR;
  "grapes/nebbiolo.md" [label="Nebbiolo"];
  "wine/acidity.md" [label="Acidity", style=dashed];
  "wine/oak.md" [label="Oak"];
  "wine/tannin.md" [label="Tannin"];
  "grapes/nebbiolo.md" -> "wine/tannin.md";
  "wine/acidity.md" -> "wine/tannin.md";
  "wine/oak.md" -> "wine/tannin.md";
}
```

okfctl doesn't draw pictures itself. Install [Graphviz](https://graphviz.org/)
and pipe the DOT into its `dot` command. Out comes an SVG to open in a browser
or attach to a pull request. PNG works too:

```sh
okfctl graph export --format dot cellar | dot -Tsvg > cellar.svg
okfctl graph export --format dot cellar | dot -Tpng > cellar.png
```

Request SVG from `graph export` and it points you to Graphviz. It rejects any
other format name:

<!-- transcript: exit 1 okfctl graph export --format svg cellar -->
<!-- transcript: exit 1 okfctl graph export --format png cellar -->
```text
$ okfctl graph export --format svg cellar
okfctl: no native svg format; pipe dot to Graphviz: okfctl graph export --format dot | dot -Tsvg > graph.svg
$ okfctl graph export --format png cellar
okfctl: unknown format "png" (want json, dot, graphml, or html)
```

`--format graphml` prints [GraphML](http://graphml.graphdrawing.org/), the XML
graph format that Gephi, yEd, Cytoscape, and NetworkX open. Each note is a
`<node>` whose id is its path, and it carries every field the JSON has, each
declared up front as a `<key>`. Each edge is an `<edge>` with an id of its own,
so the duplicate edges described under [Limits](#limits-and-edge-cases) stay
distinct:

```text
$ okfctl graph export --format graphml cellar > cellar.graphml
$ head -15 cellar.graphml
<?xml version="1.0" encoding="UTF-8"?>
<graphml xmlns="http://graphml.graphdrawing.org/xmlns">
  <key id="path" for="node" attr.name="path" attr.type="string"/>
  <key id="title" for="node" attr.name="title" attr.type="string"/>
  <key id="type" for="node" attr.name="type" attr.type="string"/>
  <key id="neighborhood" for="node" attr.name="neighborhood" attr.type="string"/>
  <key id="orphan" for="node" attr.name="orphan" attr.type="boolean"/>
  <graph id="okf" edgedefault="directed">
    <node id="grapes/nebbiolo.md">
      <data key="path">grapes/nebbiolo.md</data>
      <data key="title">Nebbiolo</data>
      <data key="type">Grape</data>
      <data key="neighborhood">grapes</data>
      <data key="orphan">false</data>
    </node>
$ grep '<edge' cellar.graphml
    <edge id="e0" source="grapes/nebbiolo.md" target="wine/tannin.md"/>
    <edge id="e1" source="wine/acidity.md" target="wine/tannin.md"/>
    <edge id="e2" source="wine/oak.md" target="wine/tannin.md"/>
```

Like the JSON, GraphML comes out sorted and the same bytes every time. A title
holding `<`, `&`, or a quote is escaped, so the file always parses.

## Look at it without a server

`--format html` prints one page: the same view `serve` draws, with the graph
written inside it. Open it from disk, mail it, or attach it to a pull request.
It needs no server and makes no network request, so it works offline:

```text
$ okfctl graph export --format html cellar > cellar.html
```

Open `cellar.html` in a browser and you get the page from
[Draw it in your browser](#draw-it-in-your-browser), with the same filters and
the same panel. The graph sits in the page as compact JSON, the same bytes
`serve` sends at `/api/graph`, escaped so that no title can end the page's
script early. That keeps the page small: for a bundle of 598 notes and 12,378
links it is about a ninth the size it was when the page carried the full
`graph export` JSON.

`graph site` writes the same view as a small static site, for a web host or a
CI artifact. It writes `index.html` (the page `--format html` prints),
`graph.json` (the bytes `serve` sends at `/graph.json`), `api-graph.json` (the
bytes `serve` sends at `/api/graph`), and a `.okfctl-site` marker:

```text
$ okfctl graph site cellar --out cellar-site
Wrote 4 nodes and 3 edges to cellar-site (open cellar-site/index.html)
$ ls -A cellar-site
.okfctl-site
api-graph.json
graph.json
index.html
```

The page reads the graph from itself, never from `/graph.json`, so the site
works from disk and from any path on a host, like
`https://example.com/kb/`. Copy the directory to GitHub Pages, an S3 bucket,
or any other static host, or upload it as a build artifact so a reviewer can
see the graph as it stood at that commit.

`graph site` won't overwrite your files. `--out` has to be missing, empty, or a
directory an earlier `graph site` wrote. That last kind it rewrites, and it
leaves anything else there (a `CNAME` file, say) alone. It never writes inside
the bundle:

<!-- transcript: setup
$ mkdir notes
$ touch notes/todo.txt
-->
<!-- transcript: exit 1 okfctl graph site cellar --out notes -->
<!-- transcript: exit 1 okfctl graph site cellar --out cellar/_site -->
```text
$ okfctl graph site cellar --out notes
okfctl: --out notes is not empty and has no .okfctl-site marker from an earlier graph site; pick an empty or missing directory so the export can't overwrite your files
$ okfctl graph site cellar --out cellar/_site
okfctl: --out cellar/_site is inside the bundle cellar; graph site never writes into the bundle it reads
$ okfctl graph site cellar --out cellar-site
Wrote 4 nodes and 3 edges to cellar-site (open cellar-site/index.html)
```

The static page has no search box; the site carries the graph, not the notes.
`serve` answers word search at `/api/search` (the matches `okfctl search`
finds). Searching by meaning needs a model and an index at query time, which
neither carries.

The JSON `graph export` prints is the graph file itself, for another tool to
read. It never comes wrapped in the envelope that `lint` and the other result
commands print under `--format json` (see the
[machine-readable output guide](machine-output.md)).

## What makes a note an orphan

Orphans are notes no other file links to. Each line on an index or in a
log counts as a link here, even if `index.md` and `log.md` never get dots
of their own. That's why Oak and Nebbiolo aren't dashed, even though no
arrow in the picture points at them: `node new` put each on its folder's
index. You listed Acidity nowhere. Rebuild the index and Acidity joins the rest:

```text
$ okfctl index build cellar
Wrote 3 index.md file(s) under cellar
$ okfctl graph export cellar | jq -r '.nodes[] | select(.orphan) | .path'
```

The query prints nothing now. Self-links are odd. The export draws them
as edges, but a note that links only to itself is still an orphan. `lint`
reports orphans by the same rule.

## Path fields are arrows too

A header field that holds a path, like `resource`, makes an arrow when its
value leads to another note. The spec's
["Path fields"](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#62-path-fields)
section lists the fields. Here a note points at Tannin from its header and
nowhere in its body:

```text
$ printf -- '---\ntype: Metric\ntitle: Grip\nresource: /wine/tannin.md\n---\n\n# Grip\n' > cellar/wine/grip.md
$ okfctl graph export --format dot cellar | grep grip
  "wine/grip.md" [label="Grip", style=dashed];
  "wine/grip.md" -> "wine/tannin.md";
```

Grip links out and gets dashed. Nothing links in to it. The leading
`/` makes the path start at the top of the bundle. Leave the slash off and a
bundle that declares OKF 0.3 reads the path from the note's own folder, and the
[OKF versions guide](versions.md) shows the graph losing an arrow over that
one character.

## Limits and edge cases

A broken link isn't drawn. Oak's link to `barrel.md` leads to no note, and the
graph skips it. The spec says a broken link is fine (it
can be a note no one has written), and the graph only joins notes that
exist. `okfctl analyze` lists every one under its dangling forward-links
heading, and `okfctl lint` flags those that look like a typo for a note that
exists elsewhere.

A note that links to the same target twice gets two identical edges in the
export. Count with care if you total edges in a script.

Only notes are drawn. Markdown files with no frontmatter (or with no `type`)
aren't notes and never appear, and neither does anything in a folder
whose name starts with a dot.

`graph export` skips vendored folders like `node_modules`, prints a note on
stderr saying so, and takes `--no-ignore` to include them. `serve` skips the
same folders silently and has no `--no-ignore`:

```text
$ mkdir -p cellar/node_modules/pkg
$ cp cellar/wine/oak.md cellar/node_modules/pkg/oak.md
$ okfctl graph export cellar | jq '.nodes | length'
note: skipped 1 vendored/derived directory (node_modules); pass --no-ignore to include them
5
$ okfctl graph export --no-ignore cellar | jq '.nodes | length'
6
```

You can't zoom or pan the browser view, and it won't show you a note's text.
It works best on a bundle you can take in at a glance. For a large one, filter
by neighborhood, or export DOT for Graphviz or GraphML for Gephi and let them lay it out.

## Next

- The [curation health guide](curation-health.md) shows `lint` and `analyze`
  reporting orphans and broken links, and failing CI on them.
- The [search guide](search.md) walks the same graph with
  `search --neighbors`. It ignores the direction of each arrow.
- The [command reference](../commands/README.md) lists every flag on `serve`,
  `graph export`, and `graph site`.
