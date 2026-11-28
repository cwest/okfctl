# Extending okfctl with plugins

A plugin adds a command to okfctl. Any program named `okfctl-<name>` on your
`PATH` turns into `okfctl <name>`. It works the way
[`git`](https://git-scm.com/docs/git) and
[`kubectl`](https://kubernetes.io/docs/tasks/extend-kubectl/kubectl-plugins/)
plugins work. Below are the plugin that ships with okfctl and the steps to
write your own (a team report or a CI check or a shortcut for
something you type all the time).

## Bundled plugins

okfctl ships with one plugin:

| Plugin | What it does | Guide | Commands and flags |
|---|---|---|---|
| [`okfctl-search`](../commands/okfctl-search.md) | finds nodes by meaning instead of by exact words, using a small language model on your disk | [Search](search.md) | [okfctl-search reference](../commands/okfctl-search.md) |

Each install method in the [install guide](../install.md) puts `okfctl-search`
next to `okfctl`. There's nothing more to install. Type its whole name,
`okfctl-search`, to run it. okfctl has its own `search` command for word and
link search. okfctl's own commands win over a plugin with the same name, and
`okfctl search` will never get to the plugin.

## Write a plugin

Write a plugin in whatever language you like. This one is a shell script that
prints how many nodes are in a bundle. Save it in a file named `okfctl-nodes`:

```sh
#!/bin/sh
# okfctl nodes: print how many nodes a bundle has
"$OKFCTL" bundle info "${1:-.}" | grep "^nodes:"
```

When okfctl starts a plugin it sets `OKFCTL` to its own path. The script calls
`okfctl bundle info` through that path. It talks to the okfctl you
typed, even if some other copy sits on your `PATH`.

Make the file executable, install it, and run it:

<!-- transcript: setup
$ okfctl bundle init mykb
$ okfctl node new wine/tannin.md --type Reference --title "Tannin" --bundle mykb
$ printf '#!/bin/sh\n# okfctl nodes: print how many nodes a bundle has\n"$OKFCTL" bundle info "${1:-.}" | grep "^nodes:"\n' > okfctl-nodes
-->
```text
$ chmod +x okfctl-nodes
$ okfctl plugin install ./okfctl-nodes --dir bin
installed okfctl-nodes -> bin/okfctl-nodes
note: bin is not on your PATH; add it so `okfctl nodes` and `okfctl plugin list` find this plugin
$ PATH="$PWD/bin:$PATH" okfctl nodes mykb
nodes: 1
```

`plugin install` copied the script into `bin` and set its execute bit. Then it
warned you that `bin` isn't on your `PATH` (okfctl looks for plugins on your
`PATH` and nowhere else). The last line adds `bin` to the `PATH` for that one
command, and `okfctl nodes` ran the script.

Whatever you type after the plugin's name goes to the plugin, flags too. okfctl
exits with the plugin's exit status. When the plugin exits 1 your CI step fails
just as it would for one of okfctl's own commands.

## Where plugins live

Leave off `--dir` and `plugin install` copies the plugin to the `plugins`
directory next to okfctl's settings file. With `$OKFCTL_CONFIG_HOME` set, that's
`$OKFCTL_CONFIG_HOME/plugins`. If not, it's `okfctl/plugins`
under your system's config location, and the install message prints its path.
Put that directory on your `PATH` one time. Each plugin you install there will
show up.

`plugin install` accepts only a file named `okfctl-<name>`:

<!-- transcript: exit 1 okfctl plugin install ./count-nodes --dir bin -->
```text
$ cp okfctl-nodes count-nodes
$ okfctl plugin install ./count-nodes --dir bin
okfctl: plugin source "count-nodes" must be named okfctl-<name>
```

okfctl finds plugins by their names, and a file called anything else could never
run as `okfctl <name>`. Here the install exits 1 and copies nothing.

## See which plugins okfctl will find

<!-- transcript: exit 1 PATH="$PWD/bin:$PATH" okfctl nodez -->
```text
$ okfctl plugin list --path bin
okfctl-nodes	bin/okfctl-nodes
$ PATH="$PWD/bin:$PATH" okfctl nodez
okfctl: unknown command "nodez" for "okfctl"

Did you mean this?
	node
	nodes

```

The list shows `okfctl-nodes` and its path, `bin/okfctl-nodes`. That's one line
per plugin: name, then path. With `--path bin`, `plugin list` looked in `bin`.
Without `--path`, okfctl reads your `PATH`, and a normal install lists
`okfctl-search` as well. If two directories hold a plugin with the same name,
okfctl lists and runs the one that comes first on your `PATH`.

The typo `nodez` exited 1. Look at the suggestions: `node` is one of okfctl's
commands, and `nodes` is the plugin you just installed.

## Windows

To find plugins, okfctl checks if each file has its execute permission
set. Windows files don't have that permission. On Windows okfctl finds no
plugins, and `okfctl <name>` won't run them. Run `okfctl-search` by its own
name there, and call your own plugins by their file names.
