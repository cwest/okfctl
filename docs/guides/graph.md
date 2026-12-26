# Seeing the link graph

Every link between two notes in a bundle is an arrow, and okfctl will show
you all of them. `okfctl serve` opens an explorer in your browser: one note at
a time in the middle, the notes it links with around it, and its text beside
them, from a phone up to a desktop. `okfctl graph export` prints the same graph as JSON,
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

![The okfctl serve explorer on the cellar bundle. Tannin sits in the middle of the canvas with Oak, Nebbiolo, and Acidity around it, each joined by a blue line for "linked from". A trail, a 2-hop toggle, a legend, and a small bundle map sit over the canvas, and the reading pane on the right shows Tannin's title, path, a one-line summary of its facts, and its text.](../assets/serve-cellar.png)

The top bar names the bundle and counts it: `4 notes`, `3 links`, `1 orphan`,
and the `okf_version` the bundle declares (`no version declared` when it
declares none). Before you open a note, the page shows an outline: each
folder at the bundle root (here `grapes` and `wine`) is a chapter, and its
notes are listed by how many other notes they link with, or A to Z. On a
phone the outline is the home screen.

Open a note, from the outline or by searching, and it moves to the middle of
the canvas with each note it links with on a ring around it. The color of
each line says which way the link runs: gold for a note it links to, blue for
a note that links to it, and gray for both ways. Open Tannin and all three of
the others sit around it on blue lines. `2-hop` adds a faint halo of the
notes those neighbors link with. A neighbor's label is the start of its title,
cut at the first dash, colon, or parenthesis; labels never overlap, and one
with no room to fit shows when you point at its dot or zoom in. A dashed pink
ring marks an orphan. The picture for a note is the same on every load.

The reading pane beside the canvas (a sheet you drag up from the bottom, on a
phone) shows the note's type, folder, full title, path, its facts on one line,
and its text, which `serve` renders as HTML with any raw HTML dropped. Under
the text, `Links to` and `Linked from` list the notes on each side with
counts, and `×3` marks a note linked three times, so the counts add up. A link
inside the text opens that note in the explorer.

Click any note to walk to it; the trail at the top records the walk, and your
browser's back and forward buttons walk it too. Each note has its own address
(`#/wine/tannin.md`), so you can bookmark or share one. Drag to pan, scroll or
pinch to zoom, and the map in the corner shows the whole bundle with each
folder as a region; click a region to jump to its most-linked note. Press `/`
(or ⌘K) to search titles and paths, and `Esc` to close. `Filters` dims the
notes outside a type, a folder, or the orphans, and never moves a dot. With
reduced motion turned on in your system settings, the page skips the short
animation between notes.

The page keeps up with your edits. `serve` writes nothing back, but at most
once a second it checks the size and modification time of every file it
reads, and when one has changed it loads the bundle again. The open page asks
`serve` once a second whether it has, and redraws when it has, keeping the
note you have open. Edit a note's title and the new title is on
the page within a second or two, while `serve` keeps running and the tab stays
open. A bundle nobody touches is loaded once. Give it a path that doesn't exist
(`okfctl serve missing`) and it exits 1 with `no such file or directory` in
place of an address.

By default the server listens on `127.0.0.1:8080`, and only your own machine
can open it. Use `--addr` when port 8080 is taken (`--addr 127.0.0.1:9000`).
Think twice about `0.0.0.0:8080`: that opens the page to your whole network
with no login in front of it. On a busy port, `serve` prints its address line
and then dies with `bind: address already in use`.

`/graph.json` returns the bytes `graph export` prints (it's the same code).
The page itself reads the other routes, and a script can too:

| Route | What it returns |
|---|---|
| `/api/graph` | The same graph in compact columns: node arrays (`p` path, `t` title, `ty` and `h` indexes into the `types` and `hoods` tables, `o` orphan, `d` distinct neighbors), edges as distinct `[from, to]` index pairs in `e`, in `m` how many links each pair stands for, and in `okf` the `okf_version` the bundle declares (absent when it declares none) |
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

Open `cellar.html` in a browser and you get the explorer from
[Draw it in your browser](#draw-it-in-your-browser): the outline, the canvas,
the trail, the map, the filters, and search by title and path. The graph sits
in the page as compact JSON, the same bytes `serve` sends at `/api/graph`,
escaped so that no title can end the page's script early. That keeps the page
small: for a bundle of 598 notes and 12,378 links it is about a ninth the size
it would be carrying the full `graph export` JSON.

The page carries the graph, not the notes' text. Its reading pane shows each
note's type, folder, title, path, and both link lists, and says that the text
needs `okfctl serve`. Carrying every note's text would make the page as big
as the bundle.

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

The static page searches titles and paths, which it carries. It can't search
the notes' text, since it doesn't carry that; `serve` answers word search at
`/api/search` (the matches `okfctl search` finds). Searching by meaning needs
a model and an index at query time, which neither carries.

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

The explorer draws one note's neighborhood at a time, never the whole graph,
so it stays readable at thousands of notes. To see the whole graph laid out at
once, export DOT for Graphviz or GraphML for Gephi and let them draw it.

## Next

- The [curation health guide](curation-health.md) shows `lint` and `analyze`
  reporting orphans and broken links, and failing CI on them.
- The [search guide](search.md) walks the same graph with
  `search --neighbors`. It ignores the direction of each arrow.
- The [command reference](../commands/README.md) lists every flag on `serve`,
  `graph export`, and `graph site`.
