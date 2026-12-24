# 7. Machine-output contract: a versioned JSON envelope behind `--format json`

- **Status:** Accepted (2026-12-20)
- **Deciders:** Casey West
- **Sources:** issue [#139](https://github.com/cwest/okfctl/issues/139); code `internal/envelope/envelope.go`, `cmd/output.go`
- **Related:** [ADR 0002](0002-path-dispatch-extension-model.md) (plugins that will read this output)

## Context

Machine output grew one command at a time. `analyze`, `lint`, `search`, and
`eval transparency` each took a `--json` flag that prints a bare array or
object. Nothing in that output says which okfctl wrote it or what shape to
expect, so a caller can't tell a format change from a bug. A failure under
`--json` wrote prose to stderr (`okfctl: load bundle: lstat ...`) and nothing to
stdout, so a script parsing stdout got an empty document and had to scrape the
message to learn what went wrong.

Rule IDs, the MCP server, and federated search all emit through this output
next. Each of them needs one shape to target and a way to say "this failed,
and here is why" that a program can branch on.

Two other commands also take `--format`: `graph export --format json|dot` and
`eval sample --format json|md`. Those flags choose a file format for data the
caller asked to export. They are not command results.

## Decision

**1. One envelope for every command result.** `--format json` on `analyze`,
`lint`, `search`, and `eval transparency` prints:

```json
{
  "okfctl": {"schema": "okfctl.dev/v1", "command": "lint", "version": "v0.16.0"},
  "status": "ok",
  "data": []
}
```

`data` is the exact value `--json` prints, in the same order. `command` is the
command path below the root (`eval transparency`). `version` is the build
version `okfctl version` reports.

A failure prints the same `okfctl` block, `"status": "error"`, and an `error`
object instead of `data`, on **stdout**, and exits non-zero. Nothing goes to
stderr:

```json
{
  "okfctl": {"schema": "okfctl.dev/v1", "command": "lint", "version": "v0.16.0"},
  "status": "error",
  "error": {"code": "bundle_not_found", "message": "load bundle: lstat ./missing: no such file or directory", "path": "./missing"}
}
```

`message` is the text human mode prints after `okfctl: `. `path` names the file
or directory the failure is about, when there is one.

A `--strict` gate is not an error. `lint --strict --format json` with findings
prints the `ok` envelope with the findings and exits 1, as `--json --strict`
does.

`--format text` is the default and prints the human report, unchanged. Human
mode still prints a failure as `okfctl: <err>` on stderr.

**2. Registered error codes.** `error.code` is one of a fixed set declared in
`internal/envelope` with what it means: `bundle_not_found`,
`bundle_unreadable`, `git_failed`, `internal`, `invalid_git_ref`,
`node_not_found`, `not_a_git_repo`, `semantic_index_mismatch`,
`semantic_index_missing`, `semantic_index_unreadable`, `unknown_check`,
`unknown_field`, `unknown_format`, `usage`. A failure nobody classified reports
`internal`, never an empty or invented code. Two tests hold this: every code
constant has a registry entry, and no code outside `internal/envelope` becomes
an `envelope.Code` except through a registered constant.

**3. The `schema` stability promise.** `okfctl.dev/v1` names the envelope's
shape, not the release. Within `v1`:

- the `okfctl`, `status`, `data`, and `error` members and their meanings don't
  change;
- a code in the registry keeps its meaning and is never removed;
- new error codes and new members inside a command's `data` may appear in any
  release, so a caller must ignore members it doesn't know and treat an
  unknown code as a failure.

Removing or renaming an envelope member, changing what `status` or a code
means, or changing a command's `data` from an array to an object is a breaking
change. It ships as `okfctl.dev/v2`, in a release whose notes say so, and never
in a patch release.

**4. `--json` stays the bare payload.** `--json` keeps printing exactly what it
printed before, byte for byte, and its failures stay prose on stderr. It is
hidden from `--help` and the command reference, and documented here and in the
guides as the legacy form. The shipped agent skills
(`skills/okf-curation-health`, `skills/okf-semantic-search`) and users'
scripts parse the bare array today; switching `--json` to the envelope would
break them in a minor release. `--json` and `--format` together is a usage
error.

**5. Data exports stay unwrapped.** `graph export --format json|dot` and
`eval sample --format json|md` write a file format the caller chose, for
another tool to read: a graph for Graphviz or a visualizer, a worksheet for a
person or a model. Wrapping the JSON forms would change those files' shape for
no reader's benefit and leave the `dot` and `md` forms with no equivalent.
They never emit an envelope; a test asserts it.

## Consequences

- A caller reads one shape everywhere: check `status`, then read `data` or
  branch on `error.code`. A failure is a JSON document on stdout, not an empty
  stream and a sentence on stderr.
- The data a command emits is defined once. `--format json`'s `data` and
  `--json` come from the same value, and a test fails if they ever differ.
- okfctl now carries two machine forms of the same output until `--json` is
  removed. Removing it is a breaking change for the skills and scripts that
  read it, so it needs its own decision and a major release.
- Every new error path that can reach a `--format json` command needs a code.
  An unclassified one still works, as `internal`, but callers can't branch on
  it, so leaving a path uncoded is a visible gap rather than a silent one.
- The `schema` string is a promise. A change to the envelope or to a command's
  `data` shape has to be weighed against it, which slows down some changes on
  purpose.
- `okfctl schema show <command>` prints each shape as JSON Schema, generated
  from the Go types the command prints and committed under
  `site/public/schemas/v1/`. A test fails when a committed schema falls behind
  the types, when a command takes `--format json` without a schema, or when a
  command prints a type its schema doesn't list. A change to a `data` shape
  therefore shows up as a schema diff in review, where it can be weighed
  against the promise above.
- The word "format" now means two things: a result format on the four result
  commands, and a file format on the two export commands. The guides say which
  is which.
- Rule IDs, the first new member inside `data`, follow in
  [ADR 0008](0008-stable-rule-ids.md): `lint` and `eval transparency` findings
  carry `rule_id` in the envelope and never in `--json`.
- Multi-bundle `search` (issue
  [#140](https://github.com/cwest/okfctl/issues/140)) added two things within
  `v1`, both additive under the promise above. Each lexical `search` result in
  `data` gained a `bundle` member, in the envelope only; `--json` stays the
  v0.16.0 bytes and refuses more than one bundle. The envelope gained an
  optional `warnings` member beside `data`: inputs a command skipped while
  still answering, each shaped like `error` and coded from the same registry
  (which gained `not_a_bundle`). It is omitted when empty and only declared in
  the schema of a command that emits it, so no envelope printed before it
  changes. A new optional envelope member removes, renames, and redefines
  nothing, readers already ignore members they don't know, and the published
  schemas leave objects open, so a document with `warnings` still validates
  against the v0.16.0 schema. The schema stays `okfctl.dev/v1`.
- Bounded replies (issue
  [#359](https://github.com/cwest/okfctl/issues/359)) added one more optional
  envelope member on the same terms. `search --limit N` keeps the first N
  results in `data` and sets `total`, the count before the cut, between `data`
  and `warnings`. `total` is present only when `--limit` is given, ok
  envelopes only, and declared only in the schema of a command that takes the
  flag (`search`). With no `--limit` the envelope has the bytes it had before,
  `--json` stays the bare array (cut by `--limit`, with nowhere to put
  `total`), and there is no default limit, because one would change existing
  output. The schema stays `okfctl.dev/v1`.
