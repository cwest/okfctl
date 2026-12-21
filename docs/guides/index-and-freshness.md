# Keeping `index.md` current and fixing freshness drift

Use this guide if okfctl isn't the only thing that edits your bundle. Maybe
you write notes in a text editor. Scripts make some, and `git pull` brings in
others. Two things go stale then, and nothing tells you. The `index.md` files
stop listing all your notes. And the `modified` date in a note's header stops
matching the day git last committed it. okfctl calls the date mismatch
*drift*, its word for any note that stops matching something it should (git's
date here, a template in other guides). Each section below breaks one of
these on a bundle you build in an empty directory. Then you run the check that
catches it and fix it. Each check exits 1 on a problem, and that exit code
fails a CI job.

## Catch a stale index

Start a bundle and write three notes into it by hand, the way an editor or
script would. Each one has a one-line `description`:

<!-- transcript: exit 1 okfctl index check mykb -->
```text
$ okfctl bundle init mykb
Initialized OKF bundle in mykb
$ mkdir mykb/wine
$ printf -- '---\ntype: Reference\ntitle: Acidity\ndescription: Why a wine tastes fresh.\ntags: [taste]\nmodified: 2026-03-02\n---\n\n# Acidity\n' > mykb/wine/acidity.md
$ printf -- '---\ntype: Reference\ntitle: Tannin\ndescription: The drying grip in red wine.\ntags: [taste]\nmodified: 2026-03-02\n---\n\n# Tannin\n\nThe dyring grip in red wine.\n' > mykb/wine/tannin.md
$ printf -- '---\ntype: Reference\ntitle: Body\ndescription: How heavy a wine feels in the mouth.\ntags: [taste]\n---\n\n# Body\n' > mykb/wine/body.md
$ okfctl index check mykb
index.md is out of date; run `okfctl index build` to regenerate
okfctl: index.md is out of date
```

The node commands (`node new`, `node mv`, `node rm`, and the rest) rewrite
`index.md` as they go. Nothing does that for a file you write yourself, for
one a script writes, or for one that arrives in a `git pull`. `index check`
compares each `index.md` with what okfctl would write and exits 1 on any
difference. It also fails when an `index.md` is missing, and on one left over in a
folder with no notes left in it. `index build` fixes all three:

```text
$ okfctl index build mykb
Wrote 2 index.md file(s) under mykb
$ okfctl index check mykb
OK: index.md is current
$ cat mykb/wine/index.md
# Wine

## Concepts

* [Acidity](acidity.md) - Why a wine tastes fresh.
* [Body](body.md) - How heavy a wine feels in the mouth.
* [Tannin](tannin.md) - The drying grip in red wine.
$ tail -n 3 mykb/index.md
## Subdirectories

* [Wine](wine/) (3 concepts · Reference · shared tags: taste)
```

In `wine/index.md` each note's title is a link, and its `description` comes
after it. okfctl writes an `index.md` in each folder that lists only that
folder, with links relative to it. Put `okfctl index check` in CI. Any pull
request that leaves an index stale fails its build, and main stays current.

## What `index build` keeps

Rebuilding is safe to repeat. The header of the top `index.md` is where the
bundle declares its OKF version. It can also hold a `title`, `description`,
`license`, and keys of your own. `index build` leaves that header byte for
byte as it was. If there's no header and an older `.okf` file declares the
version, the rebuild adds a header holding that one key.

okfctl adds the part in parentheses, `(3 concepts · Reference · shared tags:
taste)`. It tells a reader what `wine/` holds with no need to open it: how many
notes, what type, and the tags most of them carry. `okfctl index build
--help` lists the flags that tune it or turn it off.

Two hand edits survive a rebuild. One is a new main heading in the top
`index.md`. The other is a description you add to a folder's entry, like
`* [Wine](wine/) - tasting vocabulary`. Any other change makes the file yours,
as the next section explains.

A folder okfctl skips by name, like `build/`, only gets an entry from a build
with `--no-ignore`. Later rebuilds without the flag, by `index build` or by a
node command, keep that entry as it is, description and all, and never add one
for a skipped folder that isn't listed. The
[curation health guide](curation-health.md#what-every-command-skips) lists the
skipped names.

## When an `index.md` has your own writing in it

okfctl rewrites an `index.md` only when it recognizes each line as its own,
meaning the heading, the `## Subdirectories` and `## Concepts` headings, the
link lines, and its placeholder lines. Add one paragraph of your own and the file is
yours. `index build` won't touch it, and it tells you:

<!-- transcript: exit 1 okfctl index build mykb -->
```text
$ printf '# Wine\n\nTasting notes, newest first.\n' > mykb/wine/index.md
$ okfctl index build mykb
Wrote 1 index.md file(s) under mykb
warning: kept hand-written wine/index.md: okfctl did not generate it, so it was not rewritten or removed
hint: edit the file(s) by hand, or run `okfctl index build --overwrite-hand-written` to replace them with the generated index
okfctl: kept 1 hand-written index.md file(s)
$ cat mykb/wine/index.md
# Wine

Tasting notes, newest first.
```

`index build` kept your heading and sentence. It exited 1 too, and that
fails CI.
`index check` fails on that file too and calls it hand-written. Node commands
print the same warning, but the note change itself goes through. Folders
with no notes left follow the rule as well: okfctl deletes the old `index.md`
there only if okfctl wrote it.

You've got two ways out. Put the links you want into the file by hand. Or let
okfctl take the file back:

```text
$ okfctl index build --overwrite-hand-written mykb
Wrote 2 index.md file(s) under mykb
$ okfctl index check mykb
OK: index.md is current
```

`--overwrite-hand-written` replaces your file with the generated one. On the
top `index.md` it still saves the header and the heading.

## Catch a `modified` date that git contradicts

People forget to change `modified` when they edit a note. Git doesn't forget.
In a bundle under git, okfctl compares the date in the header with the day git
last committed the file. Put the bundle in git with two commits. The commit
dates are set by hand, March 2 and April 10. The second commit
fixes a typo in tannin and leaves its `modified` field at March 2:

<!-- transcript: setup
$ git config --global user.email you@example.com
$ git config --global user.name You
-->
<!-- transcript: exit 1 okfctl validate --strict mykb -->
```text
$ git -C mykb init -q
$ git -C mykb add -A
$ GIT_COMMITTER_DATE=2026-03-02T12:00:00Z git -C mykb commit -q --date=2026-03-02T12:00:00Z -m "Start the wine notes"
$ sed 's/dyring/drying/' mykb/wine/tannin.md > mykb/tannin.tmp
$ mv mykb/tannin.tmp mykb/wine/tannin.md
$ GIT_COMMITTER_DATE=2026-04-10T12:00:00Z git -C mykb commit -q --date=2026-04-10T12:00:00Z -am "Fix a typo in tannin"
$ okfctl validate mykb
warning wine/tannin.md: modified 2026-03-02 disagrees with git last-commit 2026-04-10; run `okfctl node refresh` to fix it (or `okfctl node edit` per node)
1 drift warning(s)
$ okfctl validate --strict mykb
warning wine/tannin.md: modified 2026-03-02 disagrees with git last-commit 2026-04-10; run `okfctl node refresh` to fix it (or `okfctl node edit` per node)
1 drift warning(s)
okfctl: 1 drift warning(s)
```

You get the note's name and the two dates. Plain `validate` warns and exits
0, and `--strict` makes the same warning exit 1 for CI. The check never
writes to a file. Outside a git repository there's
no history to compare with, and you get no warning.

`node refresh` fixes it:

```text
$ okfctl node refresh mykb --dry-run
would refresh wine/tannin.md: 2026-03-02 -> 2026-04-10
1 node(s) would be refreshed (dry run; nothing written)
$ okfctl node refresh mykb
refreshed wine/tannin.md: 2026-03-02 -> 2026-04-10
1 node(s) refreshed
$ okfctl validate mykb
OK: bundle conforms to the OKF spec floor
```

`--dry-run` shows the change and writes nothing. Without the flag, `refresh` set `modified`
to the day of the last commit and added a line to `log.md`. It didn't touch
`created` or the body. To fix one note and leave the rest, name it:
`okfctl node refresh mykb wine/tannin.md`.

## Keep a bulk commit from erasing your dates

Git knows the day a file changed. It has no idea why. Commit the refresh, then
say that on May 1 you add a `wine` tag to all three notes in one commit:

```text
$ GIT_COMMITTER_DATE=2026-04-10T12:30:00Z git -C mykb commit -q --date=2026-04-10T12:30:00Z -am "Refresh modified"
$ for n in tannin acidity body; do sed 's/^tags: \[taste\]/tags: [taste, wine]/' mykb/wine/$n.md > mykb/tag.tmp && mv mykb/tag.tmp mykb/wine/$n.md; done
$ GIT_COMMITTER_DATE=2026-05-01T12:00:00Z git -C mykb commit -q --date=2026-05-01T12:00:00Z -am "Tag every node wine"
$ okfctl validate mykb
warning wine/acidity.md: modified 2026-03-02 disagrees with git last-commit 2026-05-01; run `okfctl node refresh` to fix it (or `okfctl node edit` per node)
warning wine/tannin.md: modified 2026-04-10 disagrees with git last-commit 2026-05-01; run `okfctl node refresh` to fix it (or `okfctl node edit` per node)
2 drift warning(s)
```

You didn't rewrite acidity on May 1. You added a word to its tags. If you run
`node refresh` now, it puts May 1 on acidity and tannin, and March 2 and April
10 are gone for good. Body gets no warning because its header has no
`modified` field for git to contradict.

List the commit in a file named `.okf-drift-ignore-revs` at the top of the
bundle:

```text
$ git -C mykb rev-parse HEAD >> mykb/.okf-drift-ignore-revs
$ okfctl validate mykb
OK: bundle conforms to the OKF spec floor
```

If a note's last commit is on the list, the check looks past it to the
commit under it. Tannin falls back to the typo fix, and acidity to the first
commit. Commits you didn't list still count, and next week's typo fix gets
caught as usual. The format is the one `git blame --ignore-revs-file` reads.
Put one commit hash per line, whole or at least its first seven characters.
Blank lines and `#` comments are fine. Commit the file with the bundle.

okfctl points you at this file in two places. `okfctl migrate --apply` prints
a reminder to list its commit after you make it. And `node refresh` refuses to
run if it would change 10 or more notes and half or more of them trace back
to one commit. It prints that commit and the line to add. `--yes` overrides
the refusal, and then it rewrites the dates.

## Make the output reproducible

Every okfctl command that writes a date reads the clock, so run the same
script twice and the files differ by a few seconds. Fixtures you regenerate in
CI, and drift checks that compare a fresh build with a committed one, need the
same bytes every time. Set `SOURCE_DATE_EPOCH` to a Unix time and every date
okfctl writes is that instant:

```text
$ SOURCE_DATE_EPOCH=1791599400 okfctl bundle init repro
Initialized OKF bundle in repro
$ SOURCE_DATE_EPOCH=1791599400 okfctl node new tannin --type Concept --bundle repro
Created repro/tannin.md
$ cat repro/tannin.md
---
type: Concept
created: 2026-10-10T02:30:00Z
modified: 2026-10-10T02:30:00Z
---

# tannin
$ cat repro/log.md
# Change Log

## 2026-10-10
* created tannin.md
$ okfctl validate repro
OK: bundle conforms to the OKF spec floor
```

Run it again tomorrow, or on a machine in Tokyo, and you get the same files.
The instant is written in UTC, with a `Z` on the end, the way the
[Reproducible Builds](https://reproducible-builds.org/specs/source-date-epoch/)
convention asks. Without the variable, okfctl writes your local time and its
offset, as it always has. That's 22:30 on October 9 in New York for this
value, and the log's date heading would say October 9 too.

A value that isn't a whole number of seconds stops every command before it
writes anything. The bundle still holds one node:

<!-- transcript: exit 1 SOURCE_DATE_EPOCH=tomorrow okfctl node new oak --type Concept --bundle repro -->
```text
$ SOURCE_DATE_EPOCH=tomorrow okfctl node new oak --type Concept --bundle repro
okfctl: SOURCE_DATE_EPOCH="tomorrow" is not a valid Unix time: it must be a whole number of seconds since 1970-01-01T00:00:00Z, from 0 to 253402300799 (the output of `date +%s`); unset it to use the current time
$ okfctl bundle info repro
nodes: 1
reserved: 2
okf_version: 0.3 (declared in index.md)
```

If the bundle is in git, date the commit from the same value in UTC, for
example `GIT_AUTHOR_DATE="@$SOURCE_DATE_EPOCH +0000"` and the same for
`GIT_COMMITTER_DATE`. The `modified` check above compares the day in the
note's header with the day git recorded, each in its own time zone. A commit
dated in New York at 22:30 records October 9, and the note says October 10.

## Next

The [curation health guide](curation-health.md) adds `lint --strict` and
[`eval transparency --strict`](trust-evaluation.md), the other two checks that belong in CI.

[Inspecting and repairing nodes](inspect-and-repair.md) shows a note's file
before and after `node refresh`.
