# 10. Public Go API: a read-only facade at `pkg/okf`

- **Status:** Accepted (2026-12-21)
- **Deciders:** Casey West
- **Sources:** issue [#137](https://github.com/cwest/okfctl/issues/137); code `pkg/okf/`, `pkg/okf/api.txt`, `internal/apisurface/`
- **Related:** [ADR 0007](0007-machine-output-contract.md) (the JSON shapes the exposed types carry today), [ADR 0008](0008-stable-rule-ids.md) (the rule IDs on lint findings)

## Context

All of okfctl's bundle logic lives in `internal/okf`, and Go lets only this
module import it. A Go program that wants to know if a bundle conforms (or
what its link graph looks like) has to run the binary and parse its output.
The only Go file outside `internal/` and `cmd/` is `main.go`. The pkg.go.dev
page the README badge points at shows a `main` package and nothing more. You can
import `cmd/`, but it's a cobra command tree with unexported
constructors and not an API.

Publishing Go API is costly to undo. After a caller imports a name, removing
or changing it breaks their build. Three questions need answers first: what
is public, what a release may change, and how the types are exposed.

This is the second proposal for a public package. PR
[#150](https://github.com/cwest/okfctl/pull/150) proposed a read-only
facade at `pkg/okf` in August 2026 and was closed unmerged on 2026-08-21
with no comments or reviews. No reason was recorded, so there is no prior
rejection rationale for this record to answer.

## Decision

**1. The read path only.** `github.com/cwest/okfctl/pkg/okf` exports `Load`,
`Validate`, `ValidateWarnings`, `Lint`, `Analyze`, `BuildGraph`, `Search`, and
`Neighborhood`, with the options and result types they take and return.
`Search` and `Neighborhood` fit as they are. Each takes a bundle and plain
arguments and returns sorted results. Each function is one call into
`internal/okf`, the same call the okfctl command makes, with no logic of its
own. Nothing that writes is public: no node create, move, edit, and remove, no
`index build`, no `log add`, no `migrate`, no `bundle import`. Each of those
commands checks invariants around its write, and those checks would have to be
designed into the API first. Semantic search (`internal/search`) stays
internal. It carries an embedder and an on-disk index with its own lifecycle.
`cmd/` and the other `internal/` packages are wiring for the binaries and never
become API.

**2. Results are aliases; the bundle is a small struct of its own.** The two
options were:

- *Type aliases for every type* (`type Bundle = okf.Bundle`). One definition per
  type and nothing to copy, but every exported field and method of the internal type turns into
  public API, ones added later for the CLI's sake among them.
- *Wrapper types for every type.* You control the surface, and you pay with a second
  copy of each result type to maintain plus a conversion on each call.

Measured on okfctl's types, neither one works everywhere.

Aliasing
`internal/okf.Bundle` and `Node` reaches 33 more internal types through their
exported methods. Among them are `Bundle.OverlayNode` (it replaces a node in
memory), the link resolver (`ResolveLink`, `Ref`, `RefForm`, `PathField`,
`TypedEdge`), and the provenance model (`Source`, `Verification`, `Actor`,
`TrustTier`). Publishing those would freeze the parts of okfctl that change
most. The result and option types are the opposite case. `Finding`,
`LintFinding`, `LintOptions`, the `Analyze*` report types, `Graph`,
`SearchResult`, and `NeighborResult` are plain structs with no exported
methods. Most of their fields carry the JSON names okfctl prints: a `Graph`
marshals to `graph export --format json`, an `AnalyzeReport` to the `data`
member of `analyze --format json`, and a `LintFinding` or `SearchResult` to
one element of the `--json` array (the `--format json` envelope adds
`rule_id` and `bundle`). `Finding` has no JSON tags. ADR 0007 and the
committed schemas under `site/public/schemas/v1/` promise those shapes today. A wrapper
would copy that contract field for field.

So **every result and option type is an alias**. **`Bundle` is a struct
with one unexported field** holding the loaded bundle. Its methods are
`Root`, `OkfVersion`, `DeclaredOkfVersion`, `SkippedDirs`, and
`EscapedSymlinks`. `Node` isn't exported; a caller reads nodes through the
results (`BuildGraph`, `Search`). Adding an accessor later breaks
no caller. Taking one away would be a break.

**3. Every exported name and field is listed in a committed file.** Aliases
publish whatever the internal type exports. A field added to
`internal/okf.LintFinding` for the CLI is new public API with no edit to
`pkg/okf`. `pkg/okf/api.txt` lists the whole surface: functions, constants,
types, and under each type its exported fields (with their JSON tags) and
methods. `go doc` prints an alias as one line, and `internal/apisurface` walks
the alias targets with `go/types` to list them. `go run ./cmd/gendocs` writes the
file, and `TestAPISurface_NoDrift` fails when the package and the file differ,
printing the lines that changed. The same test fails when the surface reaches
an exported internal type that has no alias in `pkg/okf`. A caller could hold
a value of that type and never name it. Any change to the public API is
therefore a diff in the pull request that makes it.

**4. The stability promise under v0.** `pkg/okf` follows the repository's
release tags. While okfctl is at v0:

- a patch release (`v0.18.1`) changes nothing in `pkg/okf`'s exported surface;
- a minor release (`v0.19.0`) may add functions, types, fields, and methods;
- a minor release may remove or change an exported name, field, and
  signature only after one prior release marked it
  `// Deprecated:` and named its replacement, and the release notes name the
  change;
- the behaviour of each function is whatever the matching okfctl command does
  in the same release. A result can gain findings or change because the
  command changed (a new lint rule, a bug fix) and never because of the facade.

At v1 the Go module rules take over: no breaking change unless the module path
gains `/v2`. This promise is about `pkg/okf` and nothing else; `api.txt` lists its
whole extent.

## Consequences

- A Go program can validate, lint, analyze, graph, and search a bundle with
  okfctl's own code. pkg.go.dev shows a package with runnable examples.
- There's still one implementation. The facade's tests compare each function
  with its `internal/okf` counterpart on the repo's fixtures, and with what the
  CLI prints for the same bundle.
- Aliasing the result types ties `pkg/okf` to `internal/okf`'s field names.
  Renaming such a field is now a breaking API change as well as a JSON change.
  The drift test makes the rename visible and the deprecation rule makes it
  slow.
- `api.txt` is one more generated file to commit; `gendocs` writes it with the
  command reference and the schemas, and one command regenerates all three.
- Callers who need nodes, frontmatter, provenance, and link resolution have no
  Go API for them. Each is a later decision, made by adding accessors to
  `Bundle` under this promise, never by aliasing the internal type.
- Writes stay CLI-only. A program that changes a bundle calls okfctl, and that
  holds each write to the checks the commands make today.
