# Search

This guide shows the two ways to find things in a bundle. `okfctl search`, part
of okfctl itself, finds nodes by the words in them and by the links between
them. The `okfctl-search` plugin finds nodes by meaning, so a search for
"astringent" can find a note that only says "drying grip". Neither one uses the
network. The plugin needs a model file on your disk, and the steps to get one
are below.

All the examples use one three-node bundle. Make it first. Oak links to
tannin, and tannin links to acidity:

```text
$ okfctl bundle init mykb
Initialized OKF bundle in mykb
$ okfctl node new wine/tannin.md --type Reference --title "Tannin" --bundle mykb
Created mykb/wine/tannin.md
$ okfctl node new wine/oak.md --type Reference --title "Oak" --bundle mykb
Created mykb/wine/oak.md
$ okfctl node new wine/acidity.md --type Reference --title "Acidity" --bundle mykb
Created mykb/wine/acidity.md
$ echo 'Oak barrels add [tannin](tannin.md) to red wine.' >> mykb/wine/oak.md
$ echo 'Tannin is the drying grip in red wine. It balances against [acidity](acidity.md).' >> mykb/wine/tannin.md
$ echo 'Acidity makes a wine taste fresh.' >> mykb/wine/acidity.md
```

## Find nodes by word

```text
$ okfctl search tannin mykb
wine/oak.md                              Reference    [body]
wine/tannin.md                           Reference    [body,title]
$ okfctl search --field title tannin mykb
wine/tannin.md                           Reference    [title]
$ okfctl search merlot mykb
```

Each line shows a node's path, its type, and where the word turned up. Oak
matched in its body, and tannin matched in its body and its title. The match
ignores case and looks at the title, tags, type, and body, unless `--field`
narrows it to one of `title`, `tag`, `type`, or `body`.

The search for `merlot` printed nothing and exited 0. Finding nothing isn't an
error. A script can run a search and not treat an empty result as a
failure.

## Find nodes by link

`--neighbors` starts at one node and follows links out from it:

```text
$ okfctl search --neighbors wine/oak.md mykb
wine/tannin.md                           Reference    depth=1
$ okfctl search --neighbors wine/oak.md --depth 2 mykb
wine/tannin.md                           Reference    depth=1
wine/acidity.md                          Reference    depth=2
$ okfctl search --neighbors wine/acidity.md mykb
wine/tannin.md                           Reference    depth=1
```

`--depth` is the number of hops. From oak, one hop gets you to tannin and two
get you to acidity. The last search shows that a link counts in both directions:
acidity links to nothing, but tannin links to it, so tannin is its neighbor.

## Keep the list short

A common word can match most of a large bundle. `--limit` prints only the
first so many results, in the same order as before, and says on stderr how many
there were:

```text
$ okfctl search wine mykb
wine/acidity.md                          Reference    [body]
wine/oak.md                              Reference    [body]
wine/tannin.md                           Reference    [body]
$ okfctl search --limit 2 wine mykb
note: showing 2 of 3 results; raise --limit to see more
wine/acidity.md                          Reference    [body]
wine/oak.md                              Reference    [body]
$ okfctl search --neighbors wine/oak.md --depth 2 --limit 1 mykb
note: showing 1 of 2 results; raise --limit to see more
wine/tannin.md                           Reference    depth=1
```

With `--format json` the count goes in the envelope as `total`, beside `data`,
so a script can tell it didn't get everything:

```text
$ okfctl search --format json --limit 2 wine mykb | jq -c '[(.data | length), .total]'
[2,3]
```

`total` is there whenever you pass `--limit`, even when nothing was cut. With
no `--limit`, or `--limit 0`, every result prints and there's no `total`, the
same output as before the flag existed. There's no default limit, because a
default would change what existing scripts get back.

`index.md` and `log.md` never show up as results. Add `--format json` to get
the results as JSON in a stable order (handy for diffs in CI), wrapped in the
envelope the [machine-readable output guide](machine-output.md) describes, and
see `okfctl search --help` for the rest of the flags.

## Search several bundles at once

Give `okfctl search` more than one bundle directory and it searches them all.
Make a second bundle with one note in it:

```text
$ okfctl bundle init cellar
Initialized OKF bundle in cellar
$ okfctl node new tea/black.md --type Reference --title "Black tea" --bundle cellar
Created cellar/tea/black.md
$ echo 'Black tea is high in tannin.' >> cellar/tea/black.md
$ okfctl search tannin mykb cellar
cellar  tea/black.md                             Reference    [body]
mykb    wine/oak.md                              Reference    [body]
mykb    wine/tannin.md                           Reference    [body,title]
$ okfctl search tannin cellar mykb
cellar  tea/black.md                             Reference    [body]
mykb    wine/oak.md                              Reference    [body]
mykb    wine/tannin.md                           Reference    [body,title]
```

With more than one bundle, each line starts with the bundle the node came
from. The name is the `title` the bundle's top-level `index.md` declares, or
the directory name when it declares none. Two bundles with the same name get
the end of their paths added, so two `kb` directories show up as
`kb (team-a/kb)` and `kb (team-b/kb)`.

The results are sorted by bundle name, then by path inside each bundle, so the
order you give the directories in doesn't matter, as the two runs above show.
Word search has no score that could rank one bundle's matches against
another's, so okfctl doesn't make one up.

A directory that's missing, can't be read, or isn't a bundle (a file, or a
directory with no Markdown files in it) doesn't stop the search. okfctl prints
a warning about it on stderr and searches the rest:

<!-- transcript: exit 1 okfctl search tannin nothere gone -->
```text
$ okfctl search tannin cellar nothere
warning: skipped nothere: load bundle: stat nothere: no such file or directory
cellar  tea/black.md                             Reference    [body]
$ okfctl search tannin nothere gone
okfctl: no bundle could be searched: gone: load bundle: stat gone: no such file or directory; nothere: load bundle: stat nothere: no such file or directory
```

The first search exits 0 because it searched one bundle. The second exits 1
because it couldn't search any.

With `--format json`, every result carries a `bundle` member, even when you
search one bundle, so a script reads the same shape either way. A skipped
directory goes in the document's `warnings` list, with the same `code`,
`message`, and `path` an error carries:

```text
$ okfctl search --format json tannin cellar nothere | jq -c '.data[] | [.bundle, .path]'
["cellar","tea/black.md"]
$ okfctl search --format json tannin cellar nothere | jq -c '.warnings[] | [.code, .path]'
["bundle_not_found","nothere"]
```

`--neighbors` follows links inside one bundle, and the older `--json` output has
no place for a bundle name, so both take one bundle directory only.

## Find nodes by meaning with `okfctl-search`

Word search can't tell that "astringent" and "drying grip" describe the same
thing. `okfctl-search` can. It's a separate program (a plugin) that comes in the
same release as `okfctl`. Each install method in the
[install guide](../install.md) puts both on your machine. Type its own name,
`okfctl-search`, to use it. `okfctl search` always gets you the word search
above.

There are two steps. `index build` reads each node and stores a vector for it,
which is a list of numbers that places the node by what it's about. After that,
a search turns your query into a vector the same way and ranks the nodes by
how close they sit to it.

The piece that turns text to a vector is called an embedder. `okfctl-search`
has two:

- `hash`, the default, needs nothing installed. It only matches words, so it's
  for trying the commands.
- `model2vec` uses a language model that you download one time. It matches
  meaning. The model is a set of files, mostly a table of numbers learned from
  a large amount of text, and words used in similar ways get similar numbers.

### Try it with the default embedder

```text
$ okfctl-search index build mykb
indexed 3 node(s) with hash-test-embedder (dim 64) -> mykb/.okfctl/index.db
$ okfctl-search --semantic "drying grip" mykb
0.3086	wine/tannin.md
	# Tannin Tannin is the drying grip in red wine. It balances against [acidity](acidity.md).
0.0000	wine/acidity.md
	# Acidity Acidity makes a wine taste fresh.
0.0000	wine/oak.md
	# Oak Oak barrels add [tannin](tannin.md) to red wine.
$ okfctl-search related wine/oak.md mykb
0.1936	wine/acidity.md
0.1091	wine/tannin.md
```

`index build` wrote the index to `mykb/.okfctl/index.db` in the bundle and
printed the embedder that made it (`hash-test-embedder` is what `hash` calls
itself). Run it again after you edit nodes. It only re-reads the nodes whose
title or body changed. The index is a compact binary file, not text. An index
built by an older okfctl, which wrote JSON, still works, and the next
`index build` rewrites it in the new form.

`--semantic` printed each node with a score and the start of its text. Higher
means closer in meaning, and 1 is the top. Tannin got a score above zero only
because its text has the words "drying grip" in it. The other two got zero.
That's as far as `hash` goes.

`related` takes a node in place of a query. It lists the nodes closest to that
node and leaves out the node itself.

### Get a model

`okfctl-search` reads [Model2Vec](https://github.com/MinishLab/model2vec) models.
They're light and quick and run on an ordinary CPU with no GPU. Start with
[`minishlab/potion-base-8M`](https://huggingface.co/minishlab/potion-base-8M),
free under the MIT license. okfctl never downloads anything for you. You get
the files yourself:

1. Make a directory for the model.
2. Download its three files from Hugging Face, about 30 MB in all.
3. Tell okfctl where the directory is.

```sh
mkdir -p models/potion-base-8M
cd models/potion-base-8M
for f in config.json model.safetensors tokenizer.json; do
  curl -fLO "https://huggingface.co/minishlab/potion-base-8M/resolve/main/$f"
done
cd ../..
okfctl config set model_path ./models/potion-base-8M
```

`model_path` is saved in okfctl's settings file, and you only set it one time.
okfctl reads a relative path like this one from the directory you're in when you
run a command. If you work from more than one place, give it the full path, starting with `/`.
To try a different model for one run, pass `--model-path <dir>`. Any Model2Vec
model will do if its directory has `config.json`, `model.safetensors`, and
either `tokenizer.json` or `vocab.txt`. Hugging Face lists the
[Model2Vec models](https://huggingface.co/models?library=model2vec) people have
published.

### Search by meaning

Rebuild the index with the model, then search for words the bundle never uses:

<!-- transcript: skip needs a local copy of potion-base-8M, and the test downloads nothing -->
```text
$ okfctl-search --embedder model2vec index build mykb
indexed 3 node(s) with potion-base-8M (dim 256) -> mykb/.okfctl/index.db
$ okfctl-search --embedder model2vec --semantic "astringent mouthfeel" mykb
0.3676	wine/tannin.md
	# Tannin Tannin is the drying grip in red wine. It balances against [acidity](acidity.md).
0.2766	wine/acidity.md
	# Acidity Acidity makes a wine taste fresh.
0.1921	wine/oak.md
	# Oak Oak barrels add [tannin](tannin.md) to red wine.
$ okfctl-search --embedder model2vec related wine/oak.md mykb
0.6368	wine/tannin.md
0.2605	wine/acidity.md
$ okfctl-search --semantic "astringent mouthfeel" mykb
okfctl-search: index model does not match the active embedder; rebuild with 'okfctl-search index build'
```

Neither "astringent" nor "mouthfeel" appears anywhere in the bundle, and tannin
still comes out on top. Now `related` puts tannin far above acidity for oak, and
that matches the wine: oak barrels add tannin.

Look at the last command. It left off `--embedder`, so it ran as `hash` against
an index the model built. It refused and exited 1. An index answers only
to the embedder that made it. Pass `--embedder model2vec` on each command or
rebuild when you switch.

One more refusal is on purpose. With no model path set,
`--embedder model2vec` exits 1 and tells you how to set one. It never falls
back to `hash`, because results from the wrong embedder would look like an
answer.

## Narrow and reorder the results

These flags work with `--semantic`:

- `--k` sets how many results to print (default 5).
- `--path`, `--type`, and `--tag` limit the results to nodes under a path, of a
  type, or with a tag. Repeat a flag to allow more values.
  `--not-path`, `--not-type`, and `--not-tag` leave out the nodes that match.
- `--half-life <days>` lowers the scores of older nodes. `--min-relevance`
  drops weak matches ahead of any aging, and `--min-recency-weight` (default 0.25)
  limits how far age can pull a score down. Its old name, listed in the
  changelog, still works and prints a deprecation notice.
- `--lexical-gate` helps when you search for one name or code that a
  model might blur. It holds on to the meaning-ranked results that contain your
  search term, then adds the word matches the model missed. Literal matches
  never fall off the list. Common words like "the" don't count as terms, and
  word forms match (`hash` finds `hashes`). The gate switches itself off for a
  search with no content words, like `"how should the"`. It also switches off
  for a term in more than 60% of the nodes. A word that common can't narrow
  anything. The filters above still apply with the gate on.

`okfctl lint --semantic` reads the same index to find nodes that are about the
same thing and don't link to each other. The
[curation health guide](curation-health.md) explains it.

`okfctl-search --help` lists all the flags. `okfctl-search index build --help` and
`okfctl-search related --help` describe the subcommands.
