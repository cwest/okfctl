# Adopting an existing Markdown tree

You already have notes: a folder of Markdown files, maybe a wiki export or a
docs directory, with links between them. `okfctl bundle import` turns that
tree into a bundle in a new directory. It adds the frontmatter each note
needs, copies every body byte for byte, and writes the `index.md` and `log.md`
a bundle keeps. The tree you start from is only read, never changed.

Import is a dry run unless you pass `--write`. Run it first without, read
the report, then run the command the report ends with.

New to bundles? Read [Concepts](../concepts.md) first.

## What a note needs

The [OKF spec](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md)
asks little of a note. Its
["Concepts, assets, and other files"](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md#32-concepts-assets-and-other-files)
section counts a `.md` file as a concept when it has frontmatter with a
non-empty `type`. A Markdown file without one is still allowed in a bundle,
but every tool skips it. `type` is the only key the spec requires, and it
leaves the values open: `Reference`, `Recipe`, and `Meeting Notes` are all
fine.

So the one thing import needs from you is a type for each note, and it never
picks one for you. You give it rules.

## Plan an import

`types.yaml` below is a type map: `pattern: Type` lines, tried top to bottom,
and the first pattern that matches a file's path (relative to `notes`) gives
its type. In a pattern, `*` matches within one directory, `**` matches across
directories, and `?` matches one character. Quote a pattern that starts with
`*`, since YAML reads a bare one as an alias: `"**/README.md": Readme`.

Make a small tree to try it on, then plan the import. Run these in an empty
directory:

```text
$ mkdir -p notes/wine notes/recipes notes/img
$ printf '# Tannin\n\nComes from grape skins and [oak](oak.md).\n' > notes/wine/tannin.md
$ printf -- '---\ntitle: Oak barrels\nowner: cellar team\n---\n\nOak adds [tannin](tannin.md).\n' > notes/wine/oak.md
$ printf '# Wine\n\nStart with [tannin](tannin.md).\n' > notes/wine/index.md
$ printf '# Braised short ribs\n\nUse a wine with [tannin](../wine/tannin.md).\n\n![The pot](../img/pot.png)\n' > notes/recipes/braise.md
$ printf 'Call the butcher.\n' > notes/todo.md
$ printf 'PNG' > notes/img/pot.png
$ printf 'wine/**: Concept\nrecipes/**: Recipe\n' > types.yaml
$ okfctl bundle import notes kb --type-map types.yaml
Dry run: nothing written. Plan to import notes into kb:

5 Markdown files: 4 to import, 1 with no type, 0 skipped.

Types:
  3  wine/** -> Concept
  1  recipes/** -> Recipe

No type (no rule matched and no --default-type), not imported:
  todo.md

Reserved names (index.md and log.md belong to the bundle):
  wine/index.md -> wine/index-imported.md

Other files, not copied (pass --copy-assets to copy them):
  img/pot.png

Links are not rewritten: the tree keeps its layout, so relative links still resolve.

To apply:
  okfctl bundle import notes kb --type-map types.yaml --write
$ ls
notes
types.yaml
```

Nothing was written, not even `kb`. The report says what would happen to
every file:

- **Types** counts the notes each rule covers, in the order you wrote the
  rules. A rule that matched nothing shows `0`, which usually means a typo
  in its pattern.
- **No type** lists the notes no rule matched. They aren't imported. Give
  them a rule, or pass `--default-type Note` to type everything left over.
  There's no built-in default.
- **Reserved names** lists source files called `index.md` or `log.md`. The
  bundle's own `index.md` and `log.md` take those names, so import never
  overwrites one with your file. `wine/index.md` comes in as
  `wine/index-imported.md` instead. If that name is taken in your tree too,
  the file is skipped and listed under **Skipped**.
- **Other files** are anything that isn't Markdown. The recipe embeds
  `img/pot.png`, so it should come along. That's what `--copy-assets` does.

## Write it

Add `--default-type Note` for `todo.md`, and `--copy-assets` for the image:

```text
$ okfctl bundle import notes kb --type-map types.yaml --default-type Note --copy-assets --write
Wrote 5 nodes from notes into kb, plus index.md and log.md:

5 Markdown files: 5 imported, 0 with no type, 0 skipped.

Types:
  3  wine/** -> Concept
  1  recipes/** -> Recipe
  1  --default-type -> Note

Reserved names (index.md and log.md belong to the bundle):
  wine/index.md -> wine/index-imported.md

Other files, copied:
  img/pot.png

Links are not rewritten: the tree keeps its layout, so relative links still resolve.

validate: OK: bundle conforms to the OKF spec floor

Next:
  okfctl lint kb
  okfctl node refresh kb   (after a git commit: set modified from git history)
```

After writing, import runs `validate` on the new bundle and prints the
result. A bundle import wrote that fails `validate` is an okfctl bug: the
command exits 1 and asks you to report it.

`kb` holds the same tree, plus the reserved files:

```text
$ find kb -type f | sort
kb/img/pot.png
kb/index.md
kb/log.md
kb/recipes/braise.md
kb/recipes/index.md
kb/todo.md
kb/wine/index-imported.md
kb/wine/index.md
kb/wine/oak.md
kb/wine/tannin.md
$ cat kb/log.md
# Change Log

## <DATE>
* imported 5 node(s) from notes with okfctl bundle import
```

## What changed in each file

Only the frontmatter. A note with none gets a new block in front of its first
line:

```text
$ cat kb/wine/tannin.md
---
type: Concept
title: Tannin
created: <TIMESTAMP>
modified: <TIMESTAMP>
---
# Tannin

Comes from grape skins and [oak](oak.md).
```

- `type` comes from the first matching rule, else `--default-type`.
- `title` is the text of the note's first `# ` heading, outside any code
  block. A note with no such heading gets its file name: `todo.md` is titled
  `todo`.
- `created` and `modified` are the time of the import, in the same form
  `okfctl node new` writes. Set `SOURCE_DATE_EPOCH` to pin them, and two
  runs write the same bytes.

A note that already has frontmatter keeps every key exactly as written:
spacing, quoting, comments, and keys okfctl doesn't know. Import adds only
what's missing, after the existing keys:

```text
$ cat kb/wine/oak.md
---
title: Oak barrels
owner: cellar team
type: Concept
created: <TIMESTAMP>
modified: <TIMESTAMP>
---

Oak adds [tannin](tannin.md).
```

A `type` the note already carries always wins over the map, and the report
lists those notes under **Types**, next to the type a rule would have given
them. A note that already has `modified` but no `created` gets neither, so
import never writes a `created` later than the `modified` it found.

Everything after the frontmatter is byte for byte what was in `notes`. Import
doesn't reflow, retitle, or rewrite links. It keeps the tree's layout, so a
relative link like `../wine/tannin.md` still points at the same note.

## What import leaves out

Some files can't come in safely, and the report lists each one with the
reason:

- Frontmatter that doesn't parse as YAML. Fix it in the source and run
  import again.
- A file that starts with a `---` line and has no closing one. Import can't
  tell a frontmatter block from a horizontal rule, so it doesn't guess.
- A `type` that isn't a string, such as a list. Import never replaces a type
  you wrote.
- A file that isn't valid UTF-8, or that has a byte order mark before its
  frontmatter.
- Frontmatter laid out in a way okfctl can't add a key to without rewriting
  the keys around it, such as an indented mapping. Add the keys by hand.
- Symbolic links. Import never follows one.

Hidden files and directories (names starting with `.`) are never imported:
the spec says they aren't part of a bundle. Vendored and build directories
(`node_modules`, `venv`, `env`, `__pycache__`, `site-packages`, `vendor`,
`target`, `dist`, and `build`, at any depth) are skipped and listed, unless
you pass `--no-ignore`. The other commands that walk a bundle skip the same
directories.

## When import refuses

Import writes only into a directory that's missing or empty, and never into
the tree it reads:

<!-- transcript: exit 1 okfctl bundle import notes notes/kb --default-type Note -->
<!-- transcript: exit 1 okfctl bundle import notes kb --default-type Note -->
```text
$ okfctl bundle import notes notes/kb --default-type Note
okfctl: destination is inside the source directory: notes/kb is inside notes; import never writes into the tree it reads
$ okfctl bundle import notes kb --default-type Note
okfctl: destination exists and is not an empty directory: kb holds 6 entries; import only writes into an absent or empty directory
```

Both checks run before anything is read or written, dry run or not. With
`--format json`, a refusal is an error document with the code
`dest_inside_source`, `dest_not_empty`, or `source_not_found` (see
[Machine-readable output](machine-output.md)).

## Read the report from a script

`--format json` prints the report in okfctl's versioned JSON envelope.
`okfctl schema show bundle import` prints its shape:

```text
$ okfctl bundle import notes kb2 --type-map types.yaml --format json | jq -r '.data.counts.imported, .data.unmatched[], .data.apply_command'
4
todo.md
okfctl bundle import notes kb2 --type-map types.yaml --write
```

## After the import

`created` and `modified` record the import, not the notes' history. Once the
bundle is in git, `okfctl node refresh` sets each `modified` to the day git
last committed the note (see
[Inspecting and repairing nodes](inspect-and-repair.md)). Run `okfctl lint`
next. On a fresh import it mostly reports orphans, notes nothing links to,
and coverage gaps, which are the curation work import leaves to you (see
[Curation health](curation-health.md)).

One lint class to expect: a renamed `index-imported.md` keeps the H1 your old
index page had, often the folder's name. `missing-xref` then reports every
note that mentions that word without linking the page. If the old index page
only listed its folder's notes, the generated `index.md` does that job now.
Delete it with `okfctl node rm`. Otherwise give it a clearer title with
`okfctl node edit`.
