# Machine-readable output: `--format json`

Scripts, CI jobs, and agents should read okfctl's results as JSON, not scrape
the report printed for people. Eight commands return a result you can ask for
as JSON: `analyze`, `lint`, `search`, `eval transparency`, `node show`,
`node verify`, `node adopt`, and `bundle import`. Give any of them `--format json` and it prints one JSON
document on stdout, in the same shape every time, whether the command worked
or failed.

## The envelope

The examples use the `mykb` bundle from the
[curation health guide](curation-health.md). `lint --format json` prints:

```json
{
  "okfctl": {
    "schema": "okfctl.dev/v1",
    "command": "lint",
    "version": "0.25.0"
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
  matching nodes. For `analyze` it's the whole report as one object. For
  `node show` it's one node's path, type, frontmatter, and body. For
  `node verify` it's the event written (or planned) and what happened to each
  node. For `node adopt` it's each file named, with the shape it was in, what
  happened to it, and on `--dry-run` its diff. For `bundle import` it's the import report as one object (see the
  [import guide](importing.md)).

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

## Fail on some rules, drop others

`--strict` fails a build on any finding. `--strict-rules` takes a glob over
rule IDs and fails only when a finding's rule matches. Every finding is still
reported. In `mykb`, `okf/link/*` matches the broken link and the two missing
cross-references, and the build fails on those three:

```text
$ okfctl lint --strict-rules 'okf/link/*' --format json mykb > out.json; echo "exit status: $?"
okfctl: 3 lint finding(s) from a --strict-rules rule
exit status: 1
$ jq '.data | length' out.json
6
```

`--ignore-rules` drops findings whose rule matches from every output: the
report, `--json`, `--format json`, and SARIF. An ignored finding can't fail
`--strict` or `--strict-rules`:

```text
$ okfctl lint --ignore-rules 'okf/link/*' --ignore-rules 'okf/hygiene/*' mykb
status-lifecycle: wine/acidity.md has status "retired", which the OKF spec does not define (draft|stable|deprecated), so the concept is not stable and filters to current knowledge exclude it. If this is an epistemic grade, move it to `epistemic`
timestamp-form: wine/legs.md generated.at = "2026-06-20 10:00:00" is not an OKF timestamp (an RFC 3339 date-time with an offset, e.g. "2026-06-30T14:00:00Z", or a full-date, e.g. "2026-06-30"); a date-time without an offset is not valid
2 lint finding(s)
```

In a glob, `*` matches within one part of the ID and `**` crosses the
slashes, so `okf/*` matches nothing and `okf/**` matches every rule. `?`
matches one character. Both flags repeat. A glob that matches no rule is an
error rather than a no-op, so a typo can't quietly switch a gate off:

<!-- transcript: exit 1 okfctl lint --strict-rules broken-link mykb -->
```text
$ okfctl lint --strict-rules broken-link mykb
okfctl: --strict-rules: rule pattern "broken-link" matches no registered rule (patterns match rule IDs, not check names: broken-link is okf/link/broken)
```

With neither flag, `lint` prints and exits exactly as it did before they
existed.

## SARIF for code scanning

`lint --format sarif` prints a [SARIF 2.1.0](https://docs.oasis-open.org/sarif/sarif/v2.1.0/errata01/os/sarif-v2.1.0-errata01-os-complete.html)
log, the format GitHub code scanning and other review tools read. The log
declares every rule, not only the ones that fired, each with its description
and a link to its entry in the rule reference. Each finding is a result with
its `ruleId`, a `level`, and the message `lint` prints:

```text
$ okfctl lint --format sarif mykb | jq -c '.runs[0].results[] | [.ruleId, .level, .locations[0].physicalLocation.artifactLocation.uri]'
["okf/hygiene/type","note",null]
["okf/frontmatter/status-lifecycle","note","wine/acidity.md"]
["okf/link/broken","note","wine/legs.md"]
["okf/link/missing-xref","note","wine/legs.md"]
["okf/frontmatter/timestamp-form","note","wine/legs.md"]
["okf/link/missing-xref","note","wine/oak.md"]
```

- **Locations are files.** A finding about a node points at the node's path,
  relative to the bundle root (`uriBaseId` is `BUNDLEROOT`). okfctl doesn't
  give line numbers, because most findings are about a node as a whole.
- **A finding about the whole bundle has no location.** `type-hygiene` above
  is about two `type` values spread across the bundle, not about one file, so
  its result carries no `locations` rather than a made-up one.
- **Every result is a `note`** unless `--strict-rules` matches its rule, and
  then it's an `error`. `--strict` doesn't change the level, only the exit
  status.
- **A clean bundle** prints a log with `"results": []`, so an upload closes the
  alerts the last run raised.

Stdout holds only the log. When `lint` fails before it can write one (a
missing bundle, a bad glob), stdout stays empty and the error goes to stderr,
since a JSON error document there would be the wrong shape for a SARIF
reader. `--format sarif` is `lint`'s alone; the other commands answer it with
`unknown_format`.

### Upload from GitHub Actions

okfctl writes the file and uploads nothing. GitHub's
[`upload-sarif`](https://docs.github.com/en/code-security/how-tos/find-and-fix-code-vulnerabilities/integrate-with-existing-tools/upload-sarif-file)
action does the upload. This workflow lints a bundle at `bundles/knowledge`,
fails the build on link findings, and uploads every finding:

```yaml
name: okfctl
on: [push, pull_request]
permissions:
  contents: read
  security-events: write   # upload-sarif needs it
jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: install okfctl
        run: curl -sSL https://okfctl.dev/install.sh | sh
      - name: lint
        # --strict-rules sets the exit status; the SARIF is written either way.
        run: okfctl lint --format sarif --strict-rules 'okf/link/*' bundles/knowledge > okfctl.sarif
      - name: point locations at the repository
        if: always()
        # lint writes paths relative to the bundle; code scanning reads them
        # relative to the repository root. Drop this step for a bundle at the root.
        run: |
          jq '(.runs[].results[].locations[]?.physicalLocation.artifactLocation.uri) |= "bundles/knowledge/" + .' \
            okfctl.sarif > tmp.sarif && mv tmp.sarif okfctl.sarif
      - name: upload
        if: always()   # upload even when the lint step failed the build
        uses: github/codeql-action/upload-sarif@v4
        with:
          sarif_file: okfctl.sarif
          category: okfctl
```

Pin the actions to a commit SHA in a real workflow, as okfctl's own CI does.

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
| `confirmation_required` | a guard refused a bulk write as a likely mistake; re-run with `--yes` to write it anyway |
| `dest_inside_source` | the destination directory is inside the source directory, so import would write into the tree it reads |
| `dest_not_empty` | the destination exists and is not an empty directory, so import would mix into or overwrite it |
| `git_failed` | a git command okfctl ran to scope the result failed |
| `internal` | an error okfctl has not classified; the message carries the detail |
| `invalid_git_ref` | git cannot resolve the ref given, or the ref begins with a dash |
| `node_not_found` | the node path given is not a node in the bundle |
| `not_a_bundle` | the path given is a file, or a directory with no Markdown files, so it is not a bundle |
| `not_a_git_repo` | the option needs git history and the bundle is not in a git repository |
| `path_outside_bundle` | the path given is absolute, climbs out of the bundle root, or goes through a symlink that leads out of it, so okfctl does not read it |
| `semantic_index_mismatch` | the semantic index was built with a different model and cannot be scored |
| `semantic_index_missing` | a semantic option needs an index and none is on disk |
| `semantic_index_unreadable` | the semantic index exists but could not be read |
| `source_not_found` | the source directory to import does not exist or is not a directory |
| `unknown_check` | a check named on the command line or in the bundle's `.okf` file does not exist |
| `unknown_field` | the search field given is not one okfctl searches |
| `unknown_format` | the `--format` value is not one the command emits |
| `usage` | the arguments or flag values are invalid or conflict |

New codes can appear in a later release. Treat a code you don't know as a
failure.

A command that reads several inputs can skip one and still answer. `search`
with more than one bundle directory does this: a directory it can't search
goes in a `warnings` list beside `data`, and `status` stays `ok`. Each warning
has the same `code`, `message`, and `path` an `error` has. `warnings` is left
out when nothing was skipped, and only appears on a command whose schema lists
it. The [search guide](search.md#search-several-bundles-at-once) shows one.

A command that takes `--limit` may cut its results short. `search --limit N`
puts at most N results in `data` and adds `total`, the number there were before
the cut, beside it. `total` appears only when you pass `--limit`, so a document
printed without one has the same bytes it always had. The
[search guide](search.md#keep-the-list-short) shows one.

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
`data`, `error`, `warnings`, or `total`, won't change what `status` or an error
code means, and won't drop a code. A release can add a code, a new field inside
a command's `data`, or an optional member beside it (as `warnings` and `total`
were added), so
ignore fields you don't use. A change that would break a reader
ships as `okfctl.dev/v2`, and the release notes say so.

## Reading the shape: `okfctl schema`

Every JSON shape okfctl prints has a JSON Schema (draft 2020-12), built from
the Go types the command prints, so it can't fall behind the code.
`okfctl schema list` names each command that prints JSON:

```text
$ okfctl schema list
COMMAND            OUTPUT    DATA
analyze            envelope  object: AnalyzeReport
bundle import      envelope  object: ImportReport
eval sample        export    array of NodeEvalScaffold
eval transparency  envelope  array of EvalFinding
graph export       export    object: Graph
lint               envelope  array of LintFinding
node adopt         envelope  object: AdoptResult
node show          envelope  object: Node
node verify        envelope  object: VerifyResult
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

Before `--format json`, the first four commands took `--json`. It still works and still
prints exactly what it always did: the bare `data` value with no envelope, and
on failure, a sentence on stderr and nothing on stdout. It's hidden from
`--help` now. Scripts that already read it don't need to change, and the
agent skills okfctl ships still use it. New scripts should use
`--format json`. You can't give both flags at once. `bundle import` came after
`--format json` and has no `--json`.

```text
$ okfctl lint --json mykb | jq length
6
```

## Exports aren't results

Two other commands take `--format`, and there it means a file format:
`graph export --format json|dot|graphml|html` writes the link graph for Graphviz or another
tool ([link graph guide](graph.md)), and `eval sample --format json|md` writes
a worksheet ([trust evaluation guide](trust-evaluation.md)). That output is
data you asked to export, so it never comes wrapped in the envelope.
`okfctl schema show graph export` and `okfctl schema show eval sample` print
the shape of those files.

Why okfctl works this way is written down in
[ADR 0007](../adr/0007-machine-output-contract.md).
