# Remote sources: `registry` and `connect`

Some bundles live in someone else's git repository, like your team's notes, and
this guide shows how to read them. There's no okfctl server or account involved.
`okfctl connect` calls your own `git` to clone the repository the first time and
to pull new changes after that. `okfctl registry` saves short names for the URLs,
the way `git remote` does. You type `okfctl connect team-notes` and okfctl looks
up the URL.

You could do the same with `git clone` and `git pull`. `connect` does it in one
command that knows which of the two to run, and it refuses to touch a directory
that isn't a copy of that bundle.

## Connect to a bundle

The remote here is a git repository at `./wine.git` that has a bundle with one
node. HTTPS and SSH URLs work the same way, and so does any other URL that
`git clone` accepts.

<!-- transcript: setup
$ okfctl bundle init upstream
$ okfctl node new wine/tannin.md --type Reference --title "Tannin" --bundle upstream
$ git -C upstream init -q
$ git -C upstream add -A
$ git -C upstream -c user.name=Example -c user.email=you@example.com commit -q -m "add tannin"
$ git clone -q --bare upstream wine.git
-->
```text
$ okfctl registry add wine ./wine.git
Added remote "wine" -> ./wine.git
$ okfctl registry list
wine	./wine.git
$ okfctl connect wine
Connected ./wine.git -> wine
$ okfctl bundle info wine
nodes: 1
reserved: 3
okf_version: 0.3 (declared in index.md)
```

`registry add` saved the name `wine` for the URL. `connect wine` looked up the
name and cloned the repository to a new directory, also called `wine`. Like
`git clone`, it names the directory after the URL and drops a trailing `.git`.
`bundle info` shows what came down: one node. You now have an ordinary git
checkout, and okfctl's other commands work on it like any bundle.

## Get new changes

Someone adds a second node and pushes it to the remote. Run the same command
again:

<!-- transcript: setup
$ okfctl node new wine/oak.md --type Reference --title "Oak" --bundle upstream
$ git -C upstream add -A
$ git -C upstream -c user.name=Example -c user.email=you@example.com commit -q -m "add oak"
$ git -C upstream push -q ../wine.git HEAD
-->
```text
$ okfctl connect wine
Updated wine from ./wine.git
$ okfctl bundle info wine
nodes: 2
reserved: 3
okf_version: 0.3 (declared in index.md)
```

This time `wine` was a copy of that repository. `connect` ran
`git pull --ff-only` and the node count went from 1 to 2. With `--ff-only` the
pull never rewrites your history. Say you made commits of your own that the
remote doesn't have. Then the pull fails and nothing in your copy changes. Sort it out
with git and run `connect` again.

## What `connect` won't touch

Point `connect` at a directory that holds something else and it refuses:

<!-- transcript: exit 1 okfctl connect wine upstream -->
```text
$ okfctl connect wine upstream
okfctl: destination upstream exists, is not empty, and is not a checkout of this source; refusing to overwrite
```

`upstream` has files in it and isn't a clone of `./wine.git`. `connect` exits 1
and changes nothing there. An empty directory gets a fresh clone, and so does a
path that doesn't exist.

## Manage the names

```text
$ okfctl registry show wine
./wine.git
$ okfctl registry remove wine
Removed remote "wine"
$ okfctl registry list
no remote sources registered
```

`registry show` prints the URL for one name. `registry remove` (or `registry rm`
for short) forgets the name and never deletes the cloned directory. Run
`registry add` with a name that's taken and it points the name at the new URL.
okfctl writes the names to its settings file as keys that start with
`registry.`. `okfctl config list` shows them too.

You don't need to save a name at all. Give `connect` a URL, plus a directory if
you want to pick one:

```sh
okfctl connect https://github.com/acme/kb.git ./kb
```

## Private repositories

okfctl never asks for passwords or tokens. `connect` calls your own `git`, and
any repository you can clone now (with your SSH key or git's credential helper)
works here with no extra steps.
