# OKF conformance suite

Two OKF readers can both accept a bundle and still disagree about what it says.
This suite pins down what a reader must observe. Each case is a small bundle
plus the result a reader must produce, written as JSON. The cases are pure data
and depend on no particular implementation. Any reader in any language can run
them through a small adapter.

The suite targets [OKF v0.3](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md).
Section numbers (`§6`, `§11.2 rule 2`) refer to that version.

## Layout

```
conformance/
  README.md            # this file: the adapter contract
  case.schema.json     # JSON Schema (2020-12) for case.json
  cases/
    <id>/
      case.json        # what the case tests and what a reader must observe
      bundle/          # the bundle root the reader loads
  adapters/
    python/            # a minimal reference reader and runner, stdlib only
```

## Cases

Every `case.json` holds:

| Key | Meaning |
| :-- | :-- |
| `id` | The case ID. Equal to the directory name. It starts with the number of the main section it tests. |
| `spec` | The spec clauses the case tests, for example `["§6 rule 3", "§6.1"]`. |
| `kind` | `"consumer"`. This release tests reader behavior only. Producer rules, such as keeping the root `index.md` frontmatter (§8.1), can follow. |
| `description` | What the bundle holds and why the spec requires the result. |
| `control_for` | Optional. The IDs of the cases this case is a control for. |
| `expect` | What a reader must observe. See below. |

Expected results come from the spec. Authors write them by hand and cite the
clause, and never copy one reader's output. Otherwise that reader's bugs would
become the standard.

Each rule has a firing case and a control: a similar bundle that must pass. A
check that only fires less is indistinguishable from a check that broke, so a
control proves the rule is observed and not just that nothing happens.

## The adapter contract

An adapter connects a reader to the suite.

**Input.** The path of one case's `bundle/` directory. That directory is the
bundle root.

**Output.** One JSON object:

```json
{
  "conformant": true,
  "violations": [{ "file": "log.md", "rule": "§11.1 rule 2" }],
  "concepts": ["guide/oak.md", "guide/wine.md", "oak.md"],
  "edges": [{ "from": "guide/wine.md", "to": "guide/oak.md", "via": "link" }],
  "frontmatter": { "guide/wine.md": { "type": "Wine", "tags": ["red, white"] } }
}
```

- `conformant`: whether the bundle is conformant under §11.1.
- `violations`: each file that makes the bundle non-conformant, and the §11.1
  rule it breaks: `"§11.1 rule 1"` (a frontmatter block that does not parse as a
  YAML mapping) or `"§11.1 rule 2"` (a reserved file that does not agree with §8
  or §9). Empty when the bundle is conformant. The suite defines no error codes
  or messages of its own.
- `concepts`: every concept file (§3.2).
- `edges`: every edge of the bundle graph (§6.4). `via` is `"link"` for a §6.1
  link in the body and `"path"` for a §6.2 path field in the frontmatter. A link
  and a path field to the same target are two edges.
- `frontmatter`: for each concept, its frontmatter as the reader holds it after
  the §11.2 rules for absent, empty, and single-item values.

Every path is relative to the bundle root, uses `/`, and has no leading `/`.
An adapter MAY print more keys, such as warnings. The comparison ignores them.

The Go adapter is `internal/conformance/okfctl_adapter_test.go`. The Python adapter is
`adapters/python/okf_reader.py`.

## Comparison

A runner reads each case, runs the adapter on its bundle, and compares the
output with `expect`:

1. `conformant` must be equal. Every case sets it.
2. Each other key that `expect` sets is checked. A key that `expect` does not
   set is not checked. If `expect` sets a key and the output lacks it, the case
   fails.
3. `concepts`, `edges`, and `violations` compare as sets: order and repeats do
   not matter, and the sets must be equal. An edge matches only when `from`,
   `to`, and `via` are all equal.
4. `frontmatter` checks only the files and keys that `expect` names. Each value
   must be equal as JSON. A file that `expect` names must be in the output. An
   expected `null` means the key is absent (§11.2 rule 1).
5. Where the spec says MAY, `expect.any_of` lists the permitted outcomes. Each
   entry may set `concepts`, `edges`, `violations`, or `frontmatter`. The output
   must match at least one entry, and everything else in `expect` too.

A failure names the case ID and shows the expected and the actual result.

## Running the suite

okfctl runs every case from `go test ./...` (`internal/conformance`).

The Python reader needs Python 3.9 or later and nothing else:

```sh
python3 conformance/adapters/python/run.py                       # every case
python3 conformance/adapters/python/run.py 6-relative-and-root-links 6.1-wikilink-is-not-a-link
python3 conformance/adapters/python/okf_reader.py conformance/cases/6-relative-and-root-links/bundle
```

The first two exit non-zero when any selected case fails. The third prints the
adapter output for one bundle.

To check every `case.json` against the schema with a full JSON Schema
validator:

```sh
check-jsonschema --schemafile conformance/case.schema.json conformance/cases/*/case.json
```

## Known divergences

A reader that fails a case lists it, by case ID and with the reason, rather than
changing the expected result. okfctl's list is `knownDivergences` in
`internal/conformance/suite_test.go`. A listed case still runs, and the test
fails if the case starts to pass, so the list cannot go stale.

| Case | Reader | Why |
| :-- | :-- | :-- |
| `12.1-body-link-v0.2-no-fallback` | okfctl | okfctl applies the §12.1 bundle-root fallback to body links as well as path fields in a bundle that declares 0.2 or earlier, or no version. §12.1 names path fields only. |

The Python reference reader lists `12.1-path-field-v0.2-may-fall-back` and
`12.1-path-field-undeclared-may-fall-back` as passing with either outcome: it
does not apply the optional fallback, so it takes the "no edge" alternative.

## Adding a case

1. Make `cases/<id>/bundle/` with the smallest bundle that shows the rule.
   Declare `okf_version` in the root `index.md` unless the case is about an
   undeclared bundle.
2. Write `cases/<id>/case.json` from the spec text. Cite each clause in `spec`.
3. Add a control, or name an existing one with `control_for`.
4. Run the schema check and every reader you have. A reader that fails the new
   case for a real reason lists it as a known divergence.
