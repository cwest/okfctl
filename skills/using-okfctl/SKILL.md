---
name: using-okfctl
description: Use for ANY read or write of an OKF bundle when okfctl is installed. Route every bundle operation (find, read, create, edit, move, remove, link, search, graph, validate, lint, analyze, eval, index, log, migrate, summary, serve, MCP) through okfctl or its MCP tools, never cat, grep, sed, find, yq, or a hand-rolled script. Also covers onboarding (install, find bundles, wire MCP, install skills) and checking the installed version.
version: 1.0.0
author: okfctl
license: Apache-2.0
metadata:
  okfctl:
    version: "0.26.0"
  hermes:
    tags: [okfctl, okf, router, onboarding, mcp, knowledge-graph]
    related_skills: [auditing-okfctl, okf-authoring, okf-curation-health, okf-migrate-plan, okf-semantic-search]
    sharing: shareable
---

# Using okfctl for every OKF bundle operation

## The rule

For any read or write of an OKF bundle that okfctl supports, use okfctl: the
CLI, or the MCP tools when an `okfctl mcp serve` server is configured for that
bundle. Don't read or edit nodes, frontmatter, links, `index.md`, or `log.md`
with `cat`, `grep`, `sed`, `find`, `yq`, or a script of your own.

The reason is what okfctl does around each change. `node new` and `node edit`
stamp `created` and `modified`. Every write adds a line to `log.md` and
rebuilds `index.md`. `node mv` rewrites every link that points at the moved
node, and `node rm` lists the nodes it leaves with no inbound links. A hand
edit skips all of that. Nothing complains at the time. The drift shows up
later as a stale index, an empty change log, or broken links, and someone else
pays for it.

Reads go through okfctl too. A `grep` over a bundle can't tell a concept from a
README, a reserved file from a node, or a link from a word. `okfctl search`,
`node show`, and the MCP tools can.

Here is the rule at work. Three okfctl writes keep the link, the log, and the
index right with no extra step:

```text
$ okfctl bundle init kb
Initialized OKF bundle in kb
$ okfctl node new wine/tannin --type Concept --title Tannin --bundle kb
Created kb/wine/tannin.md
$ okfctl node new wine/oak --type Concept --title Oak --bundle kb
Created kb/wine/oak.md
$ printf 'Oak barrels add [tannin](tannin.md).\n' | okfctl node edit wine/oak --body-file - --bundle kb
wine/oak.md edited; bundle valid
$ okfctl node mv wine/tannin.md wine/tannins.md --bundle kb
Moved wine/tannin.md -> wine/tannins.md (1 inbound link(s) rewritten)
$ okfctl node show wine/oak --bundle kb
path: wine/oak.md
type: Concept

Oak barrels add [tannin](tannins.md).

$ okfctl log show kb
# Change Log

## <DATE>
* moved wine/tannin.md -> wine/tannins.md
* edited wine/oak.md
* created wine/oak.md
* created wine/tannin.md
$ okfctl index check kb
OK: index.md is current
```

## Task to command

Find the task, run the command. Each row names the MCP tool too, when there is
one. The MCP server is read-only, so every write goes through the CLI.
`okfctl <command> --help` gives the full flag list for any row.

| Task | CLI | MCP tool |
|---|---|---|
| See which okfctl is installed | `okfctl version` | |
| Read a command's own docs | `okfctl help`, or `okfctl lint --help` for one command | |
| Learn the JSON a command prints | `okfctl schema list`, `okfctl schema show lint` | |
| Count nodes, see the declared OKF version | `okfctl bundle info <dir>` | `okf_stats` |
| Start a new bundle in an empty directory | `okfctl bundle init <dir>` | |
| Turn a plain Markdown tree into a bundle | `okfctl bundle import <src> <dest> --write` | |
| Turn existing Markdown files into nodes in place | `okfctl node adopt <path>... --set type=<type> --bundle <dir>` (`--dry-run` first; see [Turn an existing Markdown repo into a bundle](#turn-an-existing-markdown-repo-into-a-bundle)) | |
| Save a name for a remote bundle's git URL | `okfctl registry add <name> <git-url>`, `okfctl registry list`, `okfctl registry show <name>`, `okfctl registry remove <name>` | |
| Clone a remote bundle, or update your copy | `okfctl connect <name> <dir>` | |
| List every node with its type | `okfctl node list --bundle <dir>` | `okf_graph` |
| Read one node | `okfctl node show <path> --bundle <dir>` (`--format json` for frontmatter) | `okf_node` |
| Find nodes by word | `okfctl search <query> <dir>` | `okf_search` |
| Find nodes by meaning | `okfctl-search index build <dir>`, then `okfctl-search --semantic "<query>" <dir>` | `okf_semantic_search` |
| Find nodes similar to one node | `okfctl-search related <path>.md <dir>` (needs the `.md` suffix) | |
| See what links to or near a node | `okfctl search --neighbors <path>.md <dir>` (needs the `.md` suffix) | `okf_search` with `neighbors` |
| Get the whole link graph | `okfctl graph export <dir>` | `okf_graph` |
| Create a node | `okfctl node new <path> --type <type> --bundle <dir>` | |
| Edit a node's body or frontmatter | `okfctl node edit <path> --set <key>=<value> --bundle <dir>`, or `--body-file -` for the body | |
| Add a link between nodes | read the body from `okfctl node show <path> --format json --bundle <dir>` (`.data.body`), add the link, then write it back with `okfctl node edit <path> --body-file <file> --bundle <dir>` (see [Add a link](#add-a-link)) | |
| Rename or move a node | `okfctl node mv <old> <new> --bundle <dir>` | |
| Delete a node | `okfctl node rm <path> --bundle <dir>` | |
| Record that someone checked a node | `okfctl node verify <path> --by <actor> --bundle <dir>` | |
| Set `modified` from git history | `okfctl node refresh <dir>` | |
| Turn subdirectory index concepts into nodes | `okfctl node promote <dir>` | |
| See the type templates a bundle uses | `okfctl template list <dir>`, `okfctl template show <type> <dir>` | |
| Check spec conformance | `okfctl validate <dir>` | |
| Find curation problems (orphans, broken links) | `okfctl lint <dir>`, `okfctl lint --strict <dir>` for CI | `okf_lint` |
| Link the title mentions `missing-xref` finds | `okfctl lint --fix missing-xref --dry-run <dir>`, then the same without `--dry-run` | |
| Find thin, stale, or poorly linked areas | `okfctl analyze <dir>` | |
| Check how far to trust nodes | `okfctl eval transparency <dir>`, `okfctl eval sample <dir>` | |
| Rebuild or check `index.md` | `okfctl index build <dir>`, `okfctl index check <dir>` | |
| Add to or read the change log | `okfctl log append --message "<text>" <dir>`, `okfctl log show <dir>` | |
| Upgrade a v0.1 or v0.2 bundle | `okfctl migrate <dir> --plan <file>` | |
| Browse a bundle in a browser | `okfctl serve <dir>` | |
| Publish the browser view as static files | `okfctl graph site <dir> --out <site-dir>` | |
| Serve a bundle to an MCP client | `okfctl mcp serve <dir>` | |
| Read or change okfctl's settings | `okfctl config list`, `okfctl config get <key>`, `okfctl config set <key> <value>` | |
| Find or install okfctl plugins | `okfctl plugin list`, `okfctl plugin install <source>` | |
| Set up shell completion | `okfctl completion zsh` | |

### Add a link

Read the body from the JSON envelope, not from text `node show`. Text output
opens with `path:` and `type:` lines, and `node edit --body-file` stores all
of its input as the body, so piping text `show` into `edit` writes those lines
into the node.

```sh
okfctl node show wine/oak --format json --bundle kb | jq -j .data.body > body.md
printf 'See [tannin](tannin.md).\n' >> body.md
okfctl node edit wine/oak --body-file body.md --bundle kb
```

`node edit` keeps the frontmatter, sets `modified`, and logs the edit.

### Turn an existing Markdown repo into a bundle

When a repository of notes should become a bundle where it stands, don't
write a script that moves comments or prepends frontmatter. `okfctl node
adopt` does it, keeps each body byte for byte, sets `modified`, logs each
file, and rebuilds the index. It takes a file with no frontmatter (it writes
a new block) and a file that opens with an HTML comment and then a `---` YAML
block (it moves the block to line 1 and the comment under it). okfctl reads
the second shape as having no frontmatter until it is adopted, because OKF
v0.3 §4 says a concept file starts with a line that is exactly `---`.

```sh
okfctl validate repo                         # lists each file that isn't a concept yet
okfctl node adopt speaking/venues/kcd-texas speaking/venues/pycon-us --set type=venue --bundle repo --dry-run
okfctl node adopt speaking/venues/kcd-texas speaking/venues/pycon-us --set type=venue --bundle repo
okfctl validate repo
```

Name the files of one type in one call, `--dry-run` first. Every file has to
come out with a non-empty `type`. adopt checks every file before it writes
any, and a refusal (YAML that doesn't parse, text between the comment and the
`---`) lists each problem and writes nothing: fix those files in an editor and
run it again. `okf-authoring` has the full recipe.

### The other okfctl skills

The other okfctl skills go deeper on their rows: `okf-authoring` on the `node`
and `bundle` commands, `okf-curation-health` on `validate` and `lint`,
`okf-migrate-plan` on `migrate`, and `okf-semantic-search` on `okfctl-search`.

### When okfctl can't do the task

Some tasks have no command yet. Say so plainly, to the person you work for, and
file the gap at https://github.com/cwest/okfctl/issues with the task and the
command you expected. Don't script around the gap and don't edit the files by
hand to get past it. Before deciding the gap is real, read
`okfctl <command> --help` for the closest row. Most "missing" features are a
flag on a command that already exists.

## Onboarding

Do these once per machine, then once per bundle.

1. Install okfctl. It puts `okfctl-search` next to it:

   ```sh
   brew install cwest/tap/okfctl
   ```

   The install guide at https://okfctl.dev/install/ has the other methods.

2. Confirm the version, and compare it with the version this skill documents
   (see [Version awareness](#version-awareness)):

   ```sh
   okfctl version
   ```

3. Find the bundles you'll work in. Apply the
   [discovery rule](#is-this-directory-a-bundle) to each candidate directory.

4. Wire one MCP server per bundle into your agent's MCP config, if your agent
   speaks MCP. The entry is a command and its arguments:

   ```json
   {"command": "okfctl", "args": ["mcp", "serve", "/path/to/bundle"]}
   ```

   Give each server a name that says which bundle it serves. To offer
   `okf_semantic_search` as well, build the index with
   `okfctl-search index build <dir>` and add `--embedder hash` (or
   `--embedder model2vec`, matching the index) before the bundle path. Check
   the command by hand first: `okfctl mcp serve --help`.

5. Install okfctl's skills: this one, `auditing-okfctl`, and the four task
   skills. An Agent Plugins client installs all six from
   https://github.com/cwest/okfctl (the root `plugin.json`). Any other client
   can copy the `skills/<name>/` folders from the release tag that matches
   your installed okfctl, such as `v0.26.0`.

6. Run the `auditing-okfctl` skill. It reports anything in your environment
   that still reads bundles by hand.

## Is this directory a bundle?

A directory is a bundle root when it declares an `okf_version`, which
`okfctl bundle info` reports as `declared in index.md` or `declared in .okf`.

A directory whose root `index.md` has YAML frontmatter (OKF v0.3 §8.1) but
declares no version is a *possible* bundle. The spec allows it, and §8.1 says
a bundle SHOULD declare its version, but a static-site generator's docs
folder looks exactly the same. Ask the person who owns it before you treat it
as one. If it is a bundle, `okfctl migrate <dir> --plan <file>` and then
`--apply` add the declaration.

`okfctl validate` passing is NOT proof. A bundle-root `index.md` is optional
(§3, §8), so validate passes on an empty directory and on almost any directory
of Markdown:

```text
$ mkdir empty
$ okfctl validate empty
OK: bundle conforms to OKF v0.3
$ okfctl bundle info empty
nodes: 0
reserved: 0
okf_version: undeclared (v0.2 fallbacks apply)
$ okfctl bundle info kb
nodes: 2
reserved: 3
okf_version: 0.3 (declared in index.md)
```

Read the last line of `okfctl bundle info <dir>`. `declared in ...` means a
bundle. `undeclared` means look for the other marker: an `index.md` at the
directory root whose first line is `---`, which makes it a possible bundle.
With neither, treat the directory as not a bundle and leave it alone. This
check of a candidate's first line is the one place a plain read-only shell
command touches bundle files, because okfctl has no "is this a bundle"
command yet. Once you know a directory is a bundle, every other read goes
through okfctl.

Don't make a directory into a bundle to answer the question.
`okfctl bundle init` on a directory that has an `index.md` or `log.md`
overwrites both, and the root frontmatter and the change history are gone.

## Version awareness

This skill documents okfctl 0.26.0 (the `metadata.okfctl.version` key above).
Commands and flags change from release to release, so trust the binary over
this file and over memory:

```sh
okfctl version
okfctl node edit --help
okfctl schema show node-show
```

- The installed version matches: use the table as written.
- The installed version is newer: a row may have gained flags or a better
  command. Read `okfctl <command> --help` before relying on a row, and update
  the installed skills from the matching release tag.
- The installed version is older: a row may name a command or flag your
  binary lacks. Upgrade okfctl (`brew upgrade okfctl`) rather than working
  around it.

When `--help` and this skill disagree, `--help` wins. When you parse JSON,
take the shape from `okfctl schema show <command>`, never from an example.

## Common Pitfalls

- Reaching for `find <dir> -name '*.md' | wc -l` to count nodes. It counts
  `index.md`, `log.md`, and READMEs. `okfctl bundle info <dir>` counts
  concepts.
- Reading a node with `cat` and missing its frontmatter types. Use
  `okfctl node show <path> --format json --bundle <dir>`.
- Appending to `log.md` with `>>`. Use `okfctl log append --message "<text>"`.
- Writing a link by hand, then renaming the target with `mv`. The link breaks.
  `okfctl node mv` rewrites it.
- Moving a leading HTML comment below the YAML, or prepending a `---` block,
  with `sed` or a script to make files into nodes. `okfctl node adopt` does
  both and keeps the body byte for byte.
- Calling a write through the MCP server. Its tools are read-only by design;
  writes go through the CLI.
- Taking `validate` exit 0 to mean "this is a bundle." See the discovery rule.

## Verification Checklist

- [ ] Every bundle read and write in this task went through okfctl or its MCP tools
- [ ] `okfctl version` matches the version this skill documents, or you read
      `--help` for each command you used
- [ ] After writing, `okfctl validate <dir>` exits 0 and `okfctl index check <dir>` prints `OK: index.md is current`
- [ ] Any gap okfctl couldn't cover is reported, not scripted around
