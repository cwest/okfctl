# Starting and authoring a bundle

Start here if you have okfctl [installed](../install.md) and haven't made a
bundle. You'll make two notes that link to each other, then rename one and
delete the other and watch what happens to the links. Then you'll record an
edit you made by hand. The last section sets up a template that puts the
fields your team wants into each new note of one type. New to bundles and
nodes? Read [Concepts](../concepts.md) first.

## From nothing to a valid bundle

Run these in an empty directory:

```text
$ okfctl bundle init mykb
Initialized OKF bundle in mykb
$ okfctl node new concepts/tannin.md --type Reference --title "Tannin" --bundle mykb
Created mykb/concepts/tannin.md
$ okfctl node new concepts/oak.md --type Reference --title "Oak" --bundle mykb
Created mykb/concepts/oak.md
$ echo 'Oak barrels add [tannin](tannin.md) to red wine.' >> mykb/concepts/oak.md
$ echo 'Most of it comes from [oak](oak.md) barrels.' >> mykb/concepts/tannin.md
$ okfctl validate mykb
OK: bundle conforms to the OKF spec floor
$ okfctl bundle info mykb
nodes: 2
reserved: 3
okf_version: 0.3 (declared in index.md)
```

The two `echo` lines add a link each way, oak to tannin and tannin to oak.
`validate` passing means the bundle meets the spec floor, the minimum all OKF
bundles have to meet.

`bundle init` wrote two files, an `index.md` at the top declaring the spec
version and an empty `log.md`. Be careful with it on a folder that might
hold a bundle. It never checks first. Run it on an existing bundle and it
overwrites the two files, and the header you added to `index.md` and the whole
change history are gone (your notes stay put). Run `okfctl bundle info`
first if you aren't sure.

Each `node new` made a note and did the bookkeeping:

```text
$ head -3 mykb/concepts/tannin.md
---
type: Reference
title: Tannin
$ cat mykb/concepts/index.md
# Concepts

## Concepts

* [Oak](oak.md)
* [Tannin](tannin.md)
$ okfctl index check mykb
OK: index.md is current
```

The note starts with a YAML header holding the type and title you gave it.
Below the three lines `head` shows are `created` and `modified` timestamps and
a `# Tannin` heading. `node new` also wrote `concepts/index.md` listing the two
notes, added a link to the `concepts` folder in the main index, and put a
line in `log.md`. The new index file is the third one `bundle info` counts as
`reserved`. You never ran `index build`. Node commands rebuild the index as
they go, and the [index and freshness guide](index-and-freshness.md) explains
when you'd run it yourself.

Leave off `--type` and `node new` exits 1 and writes nothing. Any non-empty
name works. The spec has no list of allowed types.

## Moving and removing nodes

A note's path is its only name. Rename `tannin.md` by hand and the link in
`oak.md` points at nothing. `node mv` renames the file and fixes that link.
Add `--dry-run` the first time to see what it would do:

```text
$ okfctl node mv concepts/tannin.md concepts/tannins.md --bundle mykb --dry-run
move concepts/tannin.md -> concepts/tannins.md
  rewrite concepts/oak.md: tannin.md -> tannins.md
$ okfctl node mv concepts/tannin.md concepts/tannins.md --bundle mykb
Moved concepts/tannin.md -> concepts/tannins.md (1 inbound link(s) rewritten)
$ tail -1 mykb/concepts/oak.md
Oak barrels add [tannin](tannins.md) to red wine.
```

Look at the last line. The link in `oak.md` now says `tannins.md`. It's still
the short relative link you typed, and a diff of `oak.md` shows one changed
word. `node mv` also logged the move and rebuilt the index.

`node mv` rewrites links that point *to* the moved note. Links in the note
itself stay as written. In this case nothing broke: tannins stayed in the same
folder, and its link to `oak.md` still resolves. Move a note to a different
folder and its own relative links can break. `okfctl lint` reports each one as
`broken-link` and suggests the fixed path.

`node rm` deletes a note. Start with `--dry-run` again:

```text
$ okfctl node rm concepts/oak.md --bundle mykb --dry-run
remove concepts/oak.md
  orphaned: concepts/tannins.md
```

The `orphaned:` line names each note oak linked to that no other note links
to. Oak was the only note pointing at tannins. You get the warning while you
can still change your mind, and the dry run wrote nothing. Now delete it:

```text
$ okfctl node rm concepts/oak.md --bundle mykb
Removed concepts/oak.md
  orphaned: concepts/tannins.md
$ okfctl lint mykb
OK: no lint findings
$ okfctl analyze mykb | grep -A1 dangling
## Coverage gaps — dangling forward-links (research opportunities)
  - concepts/tannins.md → missing: oak.md
```

`node rm` left two loose ends. Tannins still links to `oak.md`, and that file
is gone. `node rm` doesn't touch links pointing at the note it removes. The
spec allows a link to a missing file because it may point at a note no one
has written. `validate` and `lint` pass. `okfctl analyze` is where
those links show up, in the last line above. Tannins has no notes linking to
it now, but `lint` didn't call it an orphan. Lint counts the link from
`concepts/index.md`, and the index still lists tannins.

The [curation health guide](curation-health.md) explains `lint` and `analyze`
in depth.

## Record changes you make by hand

`node new`, `mv`, and `rm` wrote their own log lines. If you open `tannins.md`
in your editor and reword it, okfctl can't know. Tell the log:

```text
$ okfctl log append mykb --message "reworded the tannins node"
Appended log entry
$ tail -n 5 mykb/log.md
* reworded the tannins node
* removed concepts/oak.md
* moved concepts/tannin.md -> concepts/tannins.md
* created concepts/oak.md
* created concepts/tannin.md
```

All five entries sit under one heading with today's date, newest on top.
`okfctl node edit` saves you the extra step. It opens the note in
`$OKFCTL_EDITOR` (or `$VISUAL`, then `$EDITOR`, then `vi`), and after you save
and quit it checks the bundle again, bumps `modified`, and writes the log line
for you.

A script or an agent can make the same change with no editor at all.
`--body-file` takes the new body from a file, or from standard input with `-`,
and `--set` changes one frontmatter field:

```text
$ printf 'Grape skins and oak both add tannin.\n' | okfctl node edit concepts/tannins --body-file - --set status=draft --bundle mykb
concepts/tannins.md edited; bundle valid
```

If the new content would fail the check, nothing is written: the note, the log,
and the index stay exactly as they were. `okfctl node new` takes
`--body-file` too.

## Hold a team to a convention with a type template

Suppose you want a one-line `description` on each `Reference` note. The index
prints it next to the link. The spec doesn't require one, but a **type
template** can. That's a note whose type is `Type Template`. Try it in a second
bundle:

```text
$ okfctl bundle init teamkb
Initialized OKF bundle in teamkb
```

Save this as `teamkb/templates/reference.md`:

```markdown
---
type: Type Template
title: Reference template
target_type: Reference
required_fields: [title, description]
recommended_fields: [tags]
body_sections: [Summary, Sources]
---

# Reference template

Every Reference node needs a title and a one-line description.
```

`target_type` names the type the template applies to. `node new` finds the
template anywhere in the bundle and starts each new `Reference` note from it:

<!-- transcript: setup
$ mkdir -p teamkb/templates
$ printf -- '---\ntype: Type Template\ntitle: Reference template\ntarget_type: Reference\nrequired_fields: [title, description]\nrecommended_fields: [tags]\nbody_sections: [Summary, Sources]\n---\n\n# Reference template\n\nEvery Reference node needs a title and a one-line description.\n' > teamkb/templates/reference.md
-->
```text
$ okfctl template list teamkb
Reference	2 required field(s), 2 body section(s)	(source: templates/reference.md)
$ okfctl node new concepts/legs.md --type Reference --title "Legs" --bundle teamkb
Created teamkb/concepts/legs.md (from Reference template)
$ sed -n '/^description:/,$p' teamkb/concepts/legs.md
description: TODO
tags:
---

# Legs

## Summary

## Sources
```

Look at what came out. Where the template wants a `description` you get a
`TODO` to replace. `tags` sits empty because the template only recommends it.
The two body sections are there as headings with nothing under them.

Now delete the `description` line and run `validate` three ways:

<!-- transcript: exit 1 okfctl validate --templates --strict teamkb -->
```text
$ grep -v '^description:' teamkb/concepts/legs.md > legs.tmp
$ mv legs.tmp teamkb/concepts/legs.md
$ okfctl validate teamkb
OK: bundle conforms to the OKF spec floor
$ okfctl validate --templates teamkb
warning concepts/legs.md: missing required field: description (template Reference)
1 drift warning(s)
$ okfctl validate --templates --strict teamkb
warning concepts/legs.md: missing required field: description (template Reference)
1 drift warning(s)
okfctl: 1 drift warning(s)
```

Plain `validate` passes. It never reads templates. `--templates` shows the
missing field as a warning and still exits 0, and with `--strict` added the
warning exits 1 for CI. okfctl calls a note that doesn't match its template
*drift*.

Two or more bundles can use one set of templates. Put the templates in a
bundle of their own and point the others at it. okfctl reads a `templates:`
line from a one-line settings file named `.okf` at the top of a bundle:

```text
$ okfctl bundle init otherkb
Initialized OKF bundle in otherkb
$ printf 'templates: ../teamkb\n' > otherkb/.okf
$ okfctl template list otherkb
Reference	2 required field(s), 2 body section(s)	(source: ../teamkb/templates/reference.md)
```

The source column shows `otherkb` using `teamkb`'s template. The path starts
from the bundle holding `.okf`. For one run, `--templates-from <dir>` works
too. If a bundle has its own template for the same `target_type`, its own
one wins.

The [type templates guide](templates.md) covers every key a template can
hold, the edge cases, and the `validate` line to put in CI.

## Next

The [index and freshness guide](index-and-freshness.md) puts `index check` in
CI. The [curation health guide](curation-health.md) adds `lint --strict` next
to it.
