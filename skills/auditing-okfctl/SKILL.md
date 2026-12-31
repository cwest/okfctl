---
name: auditing-okfctl
description: Use after installing or upgrading okfctl, or when asked whether an agent environment uses okfctl correctly. A read-only audit that finds the OKF bundles, checks each has an MCP server, checks okfctl's skills are installed and match the installed release, flags scripts and instructions that read or write bundle files without okfctl, and flags okfctl commands and flags that no longer exist.
version: 1.0.0
author: okfctl
license: Apache-2.0
metadata:
  okfctl:
    version: "0.26.1"
  hermes:
    tags: [okfctl, okf, audit, upgrade, mcp, skills]
    related_skills: [using-okfctl]
    sharing: shareable
---

# Auditing an agent environment's okfctl use

## Overview

The `using-okfctl` skill sets the rule: every read or write of an OKF bundle
goes through okfctl. This skill checks that an environment follows it, and
that nothing in it has drifted from the okfctl you have installed. Run it
after every okfctl upgrade. Commands and flags change between releases, and
an instruction that worked last month can name a command that's gone.

The audit only reads. It never edits a bundle, a skill, or a config file. It
prints a list of findings, each naming a file, the problem, and the fix, for
you or a person to act on.

The audit has five checks. `scripts/audit-okfctl.sh`, in this skill's folder,
runs them all:

```sh
bash <skill-dir>/scripts/audit-okfctl.sh \
  --roots <dir-with-your-repos> \
  --env <agent-skills-dir> --env <agent-instructions-file> --env <agent-scripts-dir> \
  --mcp-config <agent-mcp-config-file> \
  --skills-dir <where-okfctl-skills-are-installed> \
  --exclude <dir-to-skip>
```

Every flag repeats. Pass what you have and leave out the rest; a check whose
input is missing is skipped, not failed. The script exits 0 with no findings
and 1 with any. Each check is also written out below, so you can run it by
hand or adapt it to an environment the script doesn't fit.

The script is meant to run over a whole agent home after every upgrade, so it
stays fast on tens of thousands of files. It skips directories no agent reads
instructions from (version control, `node_modules`, virtualenvs, package and
build caches, `tmp`), files of 1 MiB or more, and `.log` and `.jsonl` files,
which record what ran rather than say what to run. It asks okfctl about each
command and flag once, however many files name it. A directory it can't read
becomes one `note:` line at the end of the report.

## When to Use

- You just installed okfctl, or upgraded it.
- You're setting up an agent to work in OKF bundles.
- Someone asks whether the agents use okfctl, or why a bundle's index or log
  drifted.
- A new bundle joined the environment.

## What to collect first

The audit needs four kinds of path. They differ by agent client, so find them
in your client's docs:

- **Roots**: the directories your bundles live under, such as a source
  checkout directory.
- **Environment files**: everything the agent reads as instructions or runs as
  code: its skills directory, its instructions file (`AGENTS.md` or its
  client's equivalent), and its scripts or hooks.
- **MCP config**: the file where the agent's MCP servers are listed.
- **Skills directory**: where okfctl's skills are installed.

## Check 1: which bundles exist, and which have an MCP server

A directory is a bundle root when `okfctl bundle info` reports an
`okf_version` it declares, in its root `index.md` or a `.okf` file. A
directory whose root `index.md` has frontmatter (OKF v0.3 §8.1) but declares
no version is a *possible* bundle. The spec allows a bundle like that, but a
static-site generator's docs folder looks the same, so list it apart and
check nothing else about it. `okfctl validate` can't tell you either way: it
passes on an empty directory, because a bundle-root `index.md` is optional
(§3, §8).

For each candidate directory:

```sh
okfctl bundle info <dir>
head -n 1 <dir>/index.md
```

The last line of `bundle info` reads `okf_version: 0.3 (declared in index.md)`
or `(declared in .okf)` for a bundle. Otherwise, a first line of `---` in the
root `index.md` marks a possible bundle. A directory with neither isn't a
bundle. Only the topmost root counts: a bundle's subdirectories are part of
it.

A possible bundle that really is one should declare its version (§8.1
recommends it), and `okfctl migrate <dir> --plan <file>` then `--apply` does
that. Leave anything else out of the audit with `--exclude <dir>`, which the
script also applies to test fixtures and copies of a bundle you don't want
reported.

Then look in the MCP config for an entry that runs `okfctl mcp serve` with
that bundle's absolute path as a whole value. A path that only shares a
prefix (`/src/kb2` for `/src/kb`) doesn't count, and neither does a relative
path, because it depends on the directory the client starts in. A bundle with
no such entry is a finding. A possible bundle gets no MCP finding.

**Fix:** add an entry for it,
`{"command": "okfctl", "args": ["mcp", "serve", "<bundle>"]}`, named for the
bundle, with `<bundle>` as an absolute path.

## Check 2: okfctl's skills are installed and current

okfctl ships six skills: `using-okfctl`, `auditing-okfctl`, `okf-authoring`,
`okf-curation-health`, `okf-migrate-plan`, and `okf-semantic-search`. Each
should be in the skills directory, and each should match the copy at the git
tag of the okfctl you have installed:

```sh
okfctl version
curl -fsSL https://raw.githubusercontent.com/cwest/okfctl/v<version>/skills/<skill>/SKILL.md \
  | cmp - <skills-dir>/<skill>/SKILL.md
```

A missing skill is a finding. A skill that differs is a finding too: it was
written for another okfctl release, or edited by hand. Pass
`--release-skills <dir>` to the script to compare against a local checkout
instead of downloading.

**Fix:** install or replace the skill from the matching tag, or update the
plugin through your agent client.

## Check 3: raw bundle access

Search the environment files for code that touches a bundle without okfctl: a
bundle path, or `index.md` or `log.md`, on the same line as a read or write
verb, with no `okfctl` on that line. The verbs are shell (`cat`, `head`,
`tail`, `grep`, `rg`, `sed`, `awk`, `find`, `yq`, `wc`, `ls`, `mv`, `cp`,
`rm`, `touch`, `tee`, `>>`), git (`git show`, `git log`, `git grep`), and
file APIs (`open(`, `read_text`, `write_text`, `readFile`, `writeFile`). In
Markdown, only fenced code blocks and inline code count. Prose that describes
a file is fine.

Each hit is a finding. The fix depends on the verb:

| The hit does | Replace it with |
|---|---|
| `cat`, `head`, `tail`, or a file read of a node | `okfctl node show <path> --bundle <bundle>` (MCP: `okf_node`) |
| `grep` or `rg` over the bundle | `okfctl search <query> <bundle>` (MCP: `okf_search`) |
| `find`, `ls`, or `wc` to list or count nodes | `okfctl node list --bundle <bundle>`, or `okfctl bundle info <bundle>` for counts (MCP: `okf_stats`) |
| `>>` onto `log.md` | `okfctl log append --message "<text>" <bundle>` |
| `sed`, `yq`, or a file write on a node | `okfctl node edit <path> --set <key>=<value> --bundle <bundle>`, or `--body-file -` for the body |
| `mv` of a node | `okfctl node mv <old> <new> --bundle <bundle>` |
| `rm` of a node | `okfctl node rm <path> --bundle <bundle>` |
| `cp` or `touch` to make a node | `okfctl node new <path> --type <type> --bundle <bundle>` |
| `git show` or `git log` for a node's history | `okfctl log show <bundle>` for history; for a node at an old revision, see below |

okfctl has no command yet that prints a node as it was at an older commit.
Report that hit as a gap and file it at https://github.com/cwest/okfctl/issues
rather than leave the script as the answer. The `using-okfctl` skill's task
table lists every other command.

## Check 4: stale okfctl references

Every `okfctl` command and flag the environment files name must still exist in
the installed binary. For each invocation found in code (as in check 3):

```sh
okfctl node list --help
okfctl lint --strict=x --help
```

`--help` exiting 0 is not enough to prove a command exists. An unknown word
after a group command prints the group's help and still exits 0. Read the
`Usage:` line instead: it names the full command (`okfctl node list`) for a
real one and only the group (`okfctl node [command]`) for an unknown one. For
a flag, pass `--<flag>=x --help` and read stderr, not the exit code. An
unknown flag prints `unknown flag: --<flag>`. A known flag may still exit 1
when `x` isn't a valid value (`okfctl lint --strict=x --help` reports
`invalid argument "x" for "--strict"`, because `--strict` is a boolean), and
that error proves the flag exists.

A word okfctl doesn't know may be a plugin: okfctl runs `okfctl-<name>` from
your `PATH` for `okfctl <name>`. Check `okfctl plugin list` before calling it
stale.

**Fix:** find the current name in `okfctl --help` or
`okfctl <command> --help` and update the line.

A flag can also be on its way out. When a release renames a flag, okfctl keeps
the old name working but hides it from `--help` (running it prints
`--<old> is deprecated; use --<new> instead`). The same goes for a legacy flag
another one replaced, such as `--json`, which `--format json` replaced. A
flag that parses but isn't in `okfctl <command> --help` is a finding: it works
today and breaks when the old name goes. **Fix:** use the flag `--help` lists.

## Check 5: report

The script prints the bundles it found, then one numbered finding per problem:

```text
okfctl: 0.26.1
bundles:
  /src/team-kb  okf_version: 0.3 (declared in index.md)  mcp: yes
  /src/wiki  okf_version: 0.2 (declared in .okf)  mcp: no
possible bundles (index.md has frontmatter, no okf_version declared; not audited):
  /src/site/docs/guide
  (a real bundle should declare okf_version, OKF v0.3 §8.1; anything else, skip with --exclude <dir>)
note: skipped 1 unreadable path(s), first: /home/agent/private
findings: 3
F1 /src/wiki
   problem: no okfctl MCP server serves this bundle by its absolute path
   fix: add {"command": "okfctl", "args": ["mcp", "serve", "/src/wiki"]} to the agent's MCP config
F2 agent/scripts/count-nodes.sh:4
   problem: touches bundle files without okfctl: find /src/team-kb -name '*.md' | wc -l
   fix: okfctl node list --bundle <bundle>, or okfctl bundle info <bundle> for counts (MCP: okf_stats)
F3 agent/skills/kb.md:12
   problem: `okfctl node lst` is not a command in okfctl 0.26.1
   fix: find its current name in `okfctl node --help`
```

If you ran the checks by hand, write findings the same way: where, problem,
fix. Fix nothing on your own initiative. Hand the list to the person who owns
the environment, unless they asked you to make the fixes.

## Common Pitfalls

- Calling a directory a bundle because `okfctl validate` passed on it. That
  passes on an empty directory too.
- Calling a directory a bundle because its `index.md` has frontmatter. Docs
  sites do too. Without a declared `okf_version` it's only a possible bundle.
- Running `okfctl bundle init` to "check" a directory. It overwrites
  `index.md` and `log.md`, so the root frontmatter and the change history are
  lost.
- Trusting `--help` exit 0 as proof that a subcommand exists. Read the
  `Usage:` line.
- Auditing okfctl's own skills for stale commands. okfctl's CI already runs
  every command they document against each release. Check 2 covers them: if
  they match the release, they're current.
- Fixing findings in a bundle by hand. The fixes all go through okfctl.

## Verification Checklist

- [ ] Every candidate directory was classified with the discovery rule, not
      with `validate`
- [ ] Each bundle was checked for an MCP server entry
- [ ] All six okfctl skills were checked against the installed release
- [ ] Every environment file was searched for raw bundle access
- [ ] Every `okfctl` command and flag in those files resolves in the installed binary
- [ ] Each finding names the file, the problem, and the fix
