---
name: okf-authoring
description: Use when creating or changing nodes in an OKF bundle with okfctl. Covers bundle init, node new/show/list/mv/rm/promote/adopt, turning an existing Markdown repo into a bundle in place, type templates, and the reserved index.md and log.md files.
version: 2.0.0
author: okfctl
license: Apache-2.0
metadata:
  hermes:
    tags: [okfctl, okf, authoring, knowledge-graph, nodes, templates]
    related_skills: [okf-curation-health, okf-semantic-search]
    sharing: shareable
---

# Authoring OKF nodes with okfctl

## Overview

Make a bundle with two nodes, link one to the other, then rename the target:

```text
$ okfctl bundle init mykb
Initialized OKF bundle in mykb
$ okfctl node new concepts/tannin.md --type Reference --title Tannin --bundle mykb
Created mykb/concepts/tannin.md
$ okfctl node new concepts/oak.md --type Reference --title Oak --bundle mykb
Created mykb/concepts/oak.md
$ printf '\nOak barrels add [tannin](tannin.md) to red wine.\n' >> mykb/concepts/oak.md
$ okfctl node mv concepts/tannin.md concepts/tannins.md --bundle mykb
Moved concepts/tannin.md -> concepts/tannins.md (1 inbound link(s) rewritten)
$ tail -1 mykb/concepts/oak.md
Oak barrels add [tannin](tannins.md) to red wine.
$ okfctl index check mykb
OK: index.md is current
```

Bundles are directories of Markdown files. Each concept node is one file with
YAML frontmatter (`type`, `title`) and a body. Its path is its identity.
Nodes link to each other with ordinary relative Markdown links. That's why
`node mv` had to rewrite the link in `oak.md`. `node new` and `node mv` also
rebuilt `index.md` and logged each change in `log.md` (`index check` passes
with no separate index build).

All you need for any command on this page is the `okfctl` binary. Install it with
`brew install cwest/tap/okfctl`.

## When to Use

- You want to start a bundle.
- You need to add, edit, rename, or delete some nodes.
- You have a folder or repository of Markdown files to make into a bundle
  without moving them.
- You want new nodes of one type to start from a team template.
- You want the reserved `index.md` and `log.md` to stay current.

Orphans and broken links are in `okf-curation-health` with the CI gates.
Similarity is in `okf-semantic-search`.

## Create a bundle

```text
$ okfctl bundle info mykb
nodes: 2
reserved: 3
okf_version: 0.3 (declared in index.md)
```

`bundle init` writes two reserved files, `index.md` and `log.md`. The root
`index.md` carries `okf_version: "0.3"` in its frontmatter (OKF v0.3 §8.1).
There's no `.okf` sidecar. `reserved: 3` above counts the root index, the
`concepts/index.md` that `node new` added, and `log.md`.

Bundles with no declared version report `okf_version: undeclared (v0.2
fallbacks apply, §12.1)`. Upgrade it with `okfctl migrate` (see
`okf-migrate-plan`).

## Add and read nodes

This is the file `node new` wrote. It stamps `created` and `modified`:

```text
$ cat mykb/concepts/tannins.md
---
type: Reference
title: Tannin
created: <TIMESTAMP>
modified: <TIMESTAMP>
---

# Tannin
$ okfctl node list --bundle mykb
concepts/oak.md                          Reference
concepts/tannins.md                      Reference
$ okfctl node show concepts/oak.md --bundle mykb
path: concepts/oak.md
type: Reference

# Oak

Oak barrels add [tannin](tannins.md) to red wine.

```

`--type` takes any string. OKF leaves `type` values open (§4.1). `validate`
accepts `Reference`, `Concept`, and any type that you make up.

`okfctl node edit <path> --bundle <dir>` opens the node in `$OKFCTL_EDITOR` (then
`$VISUAL`, then `$EDITOR`, then `vi`) and validates the bundle when the editor
exits. In an agent shell with no terminal, pass `--body-file <file>` (or
`--body-file -` for standard input) to replace the body, and repeatable
`--set key=value` to set a top-level frontmatter field. No editor runs. The
file holds only the body, so content that starts with a `---` fence is
refused. `--set` refuses `created`, `modified`, dotted keys, and keys whose
value is a mapping. The new content is checked before it is written: on a
failure edit exits 1 and the node, `log.md`, and `index.md` stay as they
were. `node new` takes `--body-file`, `--set`, and `--source` too, so one
call writes the whole node. `tags=a,b` and `aliases=a,b` write lists. Each
`--source resource=<url>,id=<id>,title=<title>` writes one `sources` entry
(§5.1), and together they replace the list.

## Start nodes from a type template

A template is a node with `type: Type Template` that lives in the bundle
(tool config has no say in it):

```text
$ mkdir -p mykb/templates
$ printf -- '---\ntype: Type Template\ntarget_type: Playbook\nrequired_fields: [title, description, owner]\nrecommended_fields: [tags]\nbody_sections: [Trigger, Steps, Rollback, Verification]\n---\n\n# Playbook Template\n' > mykb/templates/playbook.md
$ okfctl template list mykb
Playbook	3 required field(s), 4 body section(s)	(source: templates/playbook.md)
$ okfctl node new playbooks/restart.md --type Playbook --title "Restart Service" --bundle mykb
Created mykb/playbooks/restart.md (from Playbook template)
$ cat mykb/playbooks/restart.md
---
type: Playbook
title: Restart Service
created: <TIMESTAMP>
modified: <TIMESTAMP>
description: TODO
owner: TODO
tags:
---

# Restart Service

## Trigger

## Steps

## Rollback

## Verification
```

With a template for the `--type` you asked for, `node new` stubs each
listed field with `TODO`, leaves the recommended ones empty, and writes a
`##` heading for each body section. `okfctl template show Playbook mykb`
prints one template's fields. Checking existing nodes against a template is
`validate --templates` (see `okf-curation-health`).

## Move and remove nodes

Preview first. `--dry-run` lists all the links it would rewrite and writes
nothing:

```text
$ okfctl node mv concepts/tannins.md concepts/tannin.md --bundle mykb --dry-run
move concepts/tannins.md -> concepts/tannin.md
  rewrite concepts/oak.md: tannins.md -> tannin.md
$ okfctl node rm concepts/oak.md --bundle mykb --dry-run
remove concepts/oak.md
  orphaned: concepts/tannins.md
```

`node rm --dry-run` shows the nodes that would be left with no inbound
links. Raw `mv` or `git mv` rewrites nothing (links to the old path just
break).

## Promote directory-as-concept indexes

Corpora from Obsidian, Hugo, Jekyll, and most wikis put a concept's
frontmatter in each directory's `index.md`. OKF reserves `index.md` for
navigation and lets only the bundle root's carry frontmatter (§8, §8.1).
`validate` fails each of the others. `node promote` moves each one to a sibling
concept and rewrites the links:

<!-- transcript: exit 1 okfctl validate ./corp -->
```text
$ okfctl bundle init corp
Initialized OKF bundle in corp
$ mkdir -p corp/gke
$ printf -- '---\ntype: Concept\ntitle: GKE\n---\n\n# GKE\n' > corp/gke/index.md
$ printf -- '---\ntype: Concept\ntitle: Overview\n---\n\n# Overview\n\nSee [GKE](gke/).\n' > corp/overview.md
$ okfctl validate ./corp
FAIL gke/index.md: index files contain no frontmatter; only the bundle-root index may carry frontmatter (OKF spec, "Index files")
okfctl: 1 conformance finding(s)
$ okfctl node promote corp --dry-run
would promote gke/index.md -> gke/gke.md
  rewrite overview.md: gke/ -> gke/gke.md
1 index(es) would be promoted (dry run; nothing written)
$ okfctl node promote corp
promoted gke/index.md -> gke/gke.md (1 inbound link(s) rewritten)
1 index(es) promoted
$ okfctl validate corp
OK: bundle conforms to OKF v0.3
$ okfctl lint --strict corp
OK: no lint findings
```

Promote leaves the body and `created` as they were. It rewrites the `gke/` and
`gke/index.md` spellings of inbound links, writes a fresh `index.md` with no
frontmatter, appends to `log.md`, and doesn't touch the root index.
`--name overview` names each promoted file `overview.md` (the default is the
directory name). Finish with `lint --strict` and check that there are no
`broken-link` findings.

## Turn an existing Markdown repo into a bundle

A repository of notes is already a bundle on disk. What it lacks is the
frontmatter that makes each file a concept. `node adopt` adds it in place, so
nothing moves and git history stays with each file. Use it instead of `sed`
or a script: it keeps the body byte for byte, stamps `modified`, logs each
file, and rebuilds the index.

It takes the two shapes a hand-kept repo tends to have. A file with no
frontmatter gets a new block holding the `--set` fields. A file that opens
with an HTML comment and then a `---` YAML block isn't a concept (§4: the file
MUST start with a line that is exactly `---`), and okfctl doesn't read it as
one. adopt moves the YAML block, bytes unchanged, to line 1 and puts the
comment right under it as the start of the body:

<!-- transcript: setup
$ okfctl bundle init writing
$ printf -- '<!-- authoring notes -->\n---\ntitle: Launch post\nstatus: published\n---\n\nWe shipped.\n' > writing/launch.md
$ printf '# KCD Texas\n\nOne day of talks.\n' > writing/kcd.md
-->
```text
$ okfctl node adopt launch --set type=post --set publication_status=published --set status= --bundle writing --dry-run
--- a/launch.md
+++ b/launch.md
@@ -1,7 +1,10 @@
-<!-- authoring notes -->
 ---
 title: Launch post
-status: published
+type: post
+publication_status: published
+modified: <TIMESTAMP>
 ---
+
+<!-- authoring notes -->

 We shipped.
1 file(s) would be adopted (dry run; nothing written)
$ okfctl node adopt launch --set type=post --set publication_status=published --set status= --bundle writing
adopted launch.md (comment-first)
1 file(s) adopted
$ okfctl node adopt kcd --set type=venue --bundle writing
adopted kcd.md (no-frontmatter)
1 file(s) adopted
$ okfctl validate writing
OK: bundle conforms to OKF v0.3
```

The steps for a whole repository:

1. `okfctl validate <dir>` lists every `.md` file that isn't a concept yet.
   Decide which ones are notes. A README, a plan, or a test fixture can stay
   a plain file; the spec allows that.
2. Run `node adopt` once per type with the files of that type, all in one
   call, `--dry-run` first. Every file needs a non-empty `type`. `--set`
   works as it does on `node edit`, so one call can also rename a key
   (`--set new=value --set old=`).
3. adopt checks every file before it writes any. YAML after the comment that
   doesn't parse, text between the comment and the `---`, a `---` right
   after the comment that opens no closed YAML mapping (a horizontal rule,
   an unclosed `---`, an empty block), or a file that
   would fail `validate` makes it list each problem and write nothing. Fix
   those files in your editor and run it again.
4. Declare the version with `okfctl migrate` (see `okf-migrate-plan`), then
   `okfctl index build <dir>`, `okfctl validate <dir>`, and
   `okfctl lint --strict <dir>`.

`--all` adopts every `.md` file that isn't a concept, which in a mixed repo
usually takes in files that aren't notes. A file that is already a concept
keeps its shape; `--set` changes it exactly as `node edit` would.

## Keep index.md and log.md current

Files added by hand, outside okfctl, make the index stale:

<!-- transcript: exit 1 okfctl index check ./mykb -->
```text
$ printf -- '---\ntype: Reference\ntitle: Ash\n---\n\n# Ash\n' > mykb/concepts/ash.md
$ okfctl index check ./mykb
index.md is out of date; run `okfctl index build` to regenerate
okfctl: index.md is out of date
$ okfctl index build mykb
Wrote 4 index.md file(s) under mykb
$ okfctl index check mykb
OK: index.md is current
$ okfctl log append mykb --message "added ash by hand"
Appended log entry
$ okfctl log show mykb
# Change Log

## <DATE>
* added ash by hand
* created playbooks/restart.md
* moved concepts/tannin.md -> concepts/tannins.md
* created concepts/oak.md
* created concepts/tannin.md
```

`index build` writes one `index.md` per directory that holds concepts (§8).
`index check` exits 1 when any is stale (CI can gate on it). `log.md`
groups entries under `## YYYY-MM-DD` headings, newest first (§9). The node
commands log their own changes. Use `log append` for edits you made by hand.

## Common Pitfalls

1. Don't hand-edit `index.md`. okfctl keeps a file that holds anything it
   doesn't write (an intro, notes, your own heading): `index build` names it
   and exits 1, `index check` fails on it, and the node verbs warn on every
   run. Put content in concept nodes. `index build --overwrite-hand-written`
   takes the file back.
2. `index.md` and `log.md` are reserved files. Nothing links to `log.md`
   (lint never calls it an orphan).
3. Plain `mv` or `git mv` leaves inbound links pointing at the old path.
   Use `okfctl node mv`.
4. `node rm --dry-run` is the one place you see which nodes the removal
   orphans. Don't skip it.
5. Files added outside okfctl stay out of the index until `index build`
   rebuilds it. Lint reports them as orphans until then. Run `index check` in
   CI.

## Verification Checklist

- [ ] `okfctl bundle info <dir>` shows the node and reserved counts you wanted
- [ ] New nodes appear in `okfctl node list --bundle <dir>`
- [ ] Templated nodes printed `(from <Type> template)` when created
- [ ] Each `node mv`, `node rm`, `node promote`, and `node adopt` was run with
      `--dry-run` first
- [ ] `okfctl index check <dir>` exits 0
- [ ] Hand edits are recorded with `okfctl log append`
