# Machine-readable output: `--format json`

Scripts, CI jobs, and agents should read okfctl's results as JSON, not scrape
the report printed for people. Four commands return a result you can ask for
as JSON: `analyze`, `lint`, `search`, and `eval transparency`. Give any of them
`--format json` and it prints one JSON document on stdout, in the same shape
every time, whether the command worked or failed.

## The envelope

The examples use the `mykb` bundle from the
[curation health guide](curation-health.md). `lint --format json` prints:

```json
{
  "okfctl": {
    "schema": "okfctl.dev/v1",
    "command": "lint",
    "version": "v0.15.1"
  },
  "status": "ok",
  "data": [
    {
      "check": "type-hygiene",
      "rule_id": "okf/hygiene/type",
      "path": "",
      "message": "type-hygiene: near-duplicate type values likely refer to one type: Reference, reference"
    },
    ...
  ]
}
```

- `okfctl.schema` names the shape of this document. It stays `okfctl.dev/v1`
  until the envelope changes in a way that would break a reader (see below).
- `okfctl.command` is the command that wrote it, such as `lint` or
  `eval transparency`.
- `okfctl.version` is the okfctl version, the same one `okfctl version` prints.
- `status` is `ok` or `error`.
- `data` is the command's result. For `lint` and `eval transparency` it's the
  list of findings, sorted by path and then check. For `search` it's the
  matching nodes. For `analyze` it's the whole report as one object.

Read `status` first, then `data`. A script that only wants the findings can
pull them out with `jq`:

<!-- transcript: setup
$ cp -R "$TRANSCRIPT_FIXTURES/curation-health/mykb" mykb
-->
```text
$ okfctl lint --format json mykb | jq -r '.status, (.data | length)'
ok
6
```

An empty result is an empty list, never `null`, so `jq '.data | length'`
always works.

## Rule IDs

Each `lint` and `eval transparency` finding carries a `rule_id` next to its
`check`: `okf/hygiene/type` for `type-hygiene`, `okf/link/broken` for
`broken-link`. The [rule reference](../commands/rules.md) lists every rule,
and each one has its own anchor there. Key a CI config on `rule_id`, not on
`check` or `message`:

```text
$ okfctl lint --format json mykb | jq -r '.data[] | "\(.rule_id) \(.check)"' | sort
okf/frontmatter/status-lifecycle status-lifecycle
okf/frontmatter/timestamp-form timestamp-form
okf/hygiene/type type-hygiene
okf/link/broken broken-link
okf/link/missing-xref missing-xref
okf/link/missing-xref missing-xref
```

A rule ID never changes meaning and is never renamed or removed within a major
release. New rules can appear in any release, so treat an ID you don't know as
one more finding. `--json` doesn't carry `rule_id`; its output stays as it
was.

## When a command fails

A failure is a JSON document too. It goes to stdout, the command exits 1, and
nothing is written to stderr. `data` is gone, and `error` says what went wrong:

```text
$ okfctl lint --format json nothere > out.json; echo "exit status: $?"
exit status: 1
$ jq -r '.status, .error.code, .error.path' out.json
error
bundle_not_found
nothere
$ jq -r .error.message out.json | cut -d: -f1
load bundle
```

`message` is the sentence okfctl prints without `--format json`. `path` names
the file or directory the failure is about, when there is one. Branch on
`code`, never on `message`: the words can change, the codes don't. These are
the codes:

| Code | Meaning |
|---|---|
| `bundle_not_found` | the bundle directory does not exist |
| `bundle_unreadable` | the bundle exists but okfctl could not read it (permissions or I/O) |
| `git_failed` | a git command okfctl ran to scope the result failed |
| `internal` | an error okfctl has not classified; the message carries the detail |
| `invalid_git_ref` | git cannot resolve the ref given, or the ref begins with a dash |
| `node_not_found` | the node path given is not a node in the bundle |
| `not_a_git_repo` | the option needs git history and the bundle is not in a git repository |
| `semantic_index_mismatch` | the semantic index was built with a different model and cannot be scored |
| `semantic_index_missing` | a semantic option needs an index and none is on disk |
| `semantic_index_unreadable` | the semantic index exists but could not be read |
| `unknown_check` | a check named on the command line or in the bundle's `.okf` file does not exist |
| `unknown_field` | the search field given is not one okfctl searches |
| `unknown_format` | the `--format` value is not one the command emits |
| `usage` | the arguments or flag values are invalid or conflict |

New codes can appear in a later release. Treat a code you don't know as a
failure.

`--strict` is not a failure of the command. `lint --strict --format json` with
findings prints the `ok` document with the findings, then exits 1, so CI fails
and the script still gets the list:

```text
$ okfctl lint --strict --format json mykb > out.json; echo "exit status: $?"
okfctl: 6 lint finding(s)
exit status: 1
$ jq -r '.status, (.data | length)' out.json
ok
6
```

The `okfctl: 6 lint finding(s)` line goes to stderr, as it does without
`--format json`. Stdout holds only the JSON.

## What the schema promises

Within `okfctl.dev/v1`, okfctl won't remove or rename `okfctl`, `status`,
`data`, or `error`, won't change what `status` or an error code means, and
won't drop a code. A release can add a code, or a new field inside a command's
`data`, so ignore fields you don't use. A change that would break a reader
ships as `okfctl.dev/v2`, and the release notes say so.

## Reading the shape: `okfctl schema`

Every JSON shape okfctl prints has a JSON Schema (draft 2020-12), built from
the Go types the command prints, so it can't fall behind the code.
`okfctl schema list` names each command that prints JSON:

```text
$ okfctl schema list
COMMAND            OUTPUT    DATA
analyze            envelope  object: AnalyzeReport
eval sample        export    array of NodeEvalScaffold
eval transparency  envelope  array of EvalFinding
graph export       export    object: Graph
lint               envelope  array of LintFinding
search             envelope  array of SearchResult; with --neighbors, array of NeighborResult
```

`envelope` means the command prints the document above under `--format json`.
`export` means it writes a bare JSON file with no envelope (see the last
section). `okfctl schema show <command>` prints one command's schema, and
`okfctl schema show --all` prints one document that holds them all:

```text
$ okfctl schema show lint | jq -r '."$id", (.oneOf | length)'
https://okfctl.dev/schemas/v1/lint.schema.json
2
```

The two `oneOf` branches are the `ok` document and the `error` document. Each
schema is published at its `$id`, so a validator can fetch it by URL. With
[check-jsonschema](https://check-jsonschema.readthedocs.io/):

```sh
okfctl lint --format json mykb > out.json
check-jsonschema --schemafile https://okfctl.dev/schemas/v1/lint.schema.json out.json
```

The schemas leave objects open: a member the schema doesn't list is allowed,
because a later release can add one inside `data`. They do pin
`okfctl.schema` to `okfctl.dev/v1` and `okfctl.command` to the command, so a
document from the wrong command or a future `v2` fails.

## `--json`, the older form

Before `--format json`, these commands took `--json`. It still works and still
prints exactly what it always did: the bare `data` value with no envelope, and
on failure, a sentence on stderr and nothing on stdout. It's hidden from
`--help` now. Scripts that already read it don't need to change, and the
agent skills okfctl ships still use it. New scripts should use
`--format json`. You can't give both flags at once.

```text
$ okfctl lint --json mykb | jq length
6
```

## Exports aren't results

Two other commands take `--format`, and there it means a file format:
`graph export --format json|dot` writes the link graph for Graphviz or another
tool ([link graph guide](graph.md)), and `eval sample --format json|md` writes
a worksheet ([trust evaluation guide](trust-evaluation.md)). That output is
data you asked to export, so it never comes wrapped in the envelope.
`okfctl schema show graph export` and `okfctl schema show eval sample` print
the shape of those files.

Why okfctl works this way is written down in
[ADR 0007](../adr/0007-machine-output-contract.md).
