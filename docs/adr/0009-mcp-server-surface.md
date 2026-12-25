# 9. A read-only MCP server over stdio: `okfctl mcp serve`

- **Status:** Accepted (2026-12-21)
- **Deciders:** Casey West
- **Sources:** issue [#135](https://github.com/cwest/okfctl/issues/135); the MCP specification, revision [2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28) ([key changes](https://modelcontextprotocol.io/specification/2026-07-28/changelog), [versioning](https://modelcontextprotocol.io/specification/2026-07-28/basic/lifecycle), [stdio](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/stdio), [tools](https://modelcontextprotocol.io/specification/2026-07-28/server/tools), [`server/discover`](https://modelcontextprotocol.io/specification/2026-07-28/server/discover), [`schema.ts`](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/schema/2026-07-28/schema.ts)); the official Go SDK, [`github.com/modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk) v1.9.1; code `internal/apiserver/handler.go`, `internal/apiserver/search.go`, `cmd/output.go`, `cmd/schema.go`
- **Related:** [ADR 0002](0002-path-dispatch-extension-model.md) (plugins versus built-ins), [ADR 0007](0007-machine-output-contract.md) (the envelope every tool result reuses), [ADR 0008](0008-stable-rule-ids.md) (the rule IDs lint findings carry)

## Context

The packaging rules in `AGENTS.md` read, until this record: "**`plugin.json`
is spec-only + AGENTS.md** (strategy 1). No MCP server and no client shim
directories (`.claude-plugin/`, `.cursor-plugin/`, …)". okfctl reaches agents
one way: the four skills `plugin.json` lists, which shell out to the binary.
That works for any client that can run a subprocess and read its output. A
client whose only extension mechanism is the Model Context Protocol can't
reach okfctl at all: not to search a bundle, read the link graph, or see lint
findings.

Two things changed since the rule was written. okfctl now has one machine
output contract: the `okfctl.dev/v1` envelope with registered error codes
(ADR 0007), a JSON Schema per command from `okfctl schema` with a drift gate,
and stable rule IDs (ADR 0008). An MCP adapter therefore has nothing to
invent; every result it could return already has a shape, a schema, and a
test. And `internal/apiserver` already serves a read-only view of a bundle
over HTTP, so "a second front door that calls the same functions" is a
pattern okfctl has shipped before.

This is the second proposal to reverse the rule. PR
[#149](https://github.com/cwest/okfctl/pull/149) proposed the same change in
August 2026 and was closed unmerged on 2026-08-21 with no comments or reviews,
and its branch was deleted. No reason was recorded, so there is no prior
rejection rationale for this record to answer.

### What the current MCP revision requires

The current revision is **2026-07-28**: the URL
`modelcontextprotocol.io/specification/latest` redirects there, and the
revision's `schema.ts` declares `LATEST_PROTOCOL_VERSION = "2026-07-28"`. It
is the fifth revision in under two years (2024-11-05, 2025-03-26, 2025-06-18,
2025-11-25, 2026-07-28), and it broke the previous one's lifecycle:

- **No handshake.** `initialize` and `notifications/initialized` are gone.
  Every request carries its protocol version and client capabilities in
  `_meta` (`io.modelcontextprotocol/protocolVersion`,
  `io.modelcontextprotocol/clientCapabilities`), and a server MUST NOT rely on
  an earlier request for either. A version the server doesn't support gets
  `UnsupportedProtocolVersionError`, code `-32022`, listing the supported
  versions.
- **`server/discover` is mandatory.** It returns `supportedVersions`,
  `capabilities`, and `_meta["io.modelcontextprotocol/serverInfo"]`. Clients
  that speak both eras send it first on stdio to tell a modern server from a
  legacy one.
- **Results carry `resultType`** (`"complete"` for an ordinary result), and
  list results carry the caching fields `ttlMs` and `cacheScope`.
- **Legacy clients can't fall forward.** The compatibility matrix says a
  client on 2025-11-25 or earlier that talks to a server speaking only
  2026-07-28 fails. A server MAY serve both eras: an `initialize` request
  selects the legacy semantics for that stdio process.

A minimal read-only stdio server must therefore implement `server/discover`,
`tools/list`, and `tools/call` under per-request `_meta`, declare the `tools`
capability, and (to reach today's clients) answer `initialize` as a legacy
server too. On stdio it reads newline-delimited JSON-RPC 2.0 from stdin and
MUST NOT write anything but MCP messages to stdout; logs go to stderr. A client
shuts the server down by closing stdin.

Errors come in two kinds. Protocol errors are JSON-RPC errors: `-32700` parse
error, `-32600` invalid request, `-32601` method not found, `-32602` invalid
params (an unknown tool is `-32602`), plus the MCP range `-32020` to `-32099`
(`-32022` above). Tool execution errors are a normal `tools/call` result with
`isError: true`. The revision files input validation failures (a value out of
range, a wrong type) under tool execution errors, so the model can see the
problem and retry.

A tool declares an `inputSchema` and may declare an `outputSchema`. Since this
revision both may use any JSON Schema 2020-12 keyword (SEP-2106), and the
result's `structuredContent` may be any JSON value that conforms to the
`outputSchema`. A tool that returns structured content SHOULD also return the
same JSON in a text content block. `tools/list` SHOULD come back in a
deterministic order and MUST NOT vary per connection. Tool annotations
(`readOnlyHint`, `destructiveHint`, `idempotentHint`, `openWorldHint`) are
hints a client MUST treat as untrusted.

### The SDK, measured

A spike against `go-sdk` v1.9.1 (not committed) checked the claims that
matter here, using okfctl's own committed `lint.schema.json` and a real
`lint --format json` envelope from the knowledge-base corpus:

- It builds with `CGO_ENABLED=0` for darwin/arm64, linux/arm64, and
  windows/amd64.
- On stdio it answers `server/discover` with
  `supportedVersions: ["2026-07-28", "2025-11-25", "2025-06-18", "2025-03-26",
  "2024-11-05"]`, serves `tools/list` and `tools/call` statelessly, and also
  completes a legacy `initialize` at 2025-11-25. It returns `-32602` for an
  unknown tool, `-32601` for an unknown method, and `-32022` with the
  supported list for an unknown version.
- It accepts okfctl's envelope schema, a 2020-12 `oneOf` of the `ok` and
  `error` branches with `$defs`, verbatim as a tool's `outputSchema`, and
  returns a hand-built envelope as `structuredContent` beside a text block.
- Arguments that fail the input schema come back as `isError: true` with the
  validation message, as the revision asks.
- Two gaps. Its `StdioTransport` ends the server with exit status 1 on the
  first line that isn't JSON-RPC 2.0 (`garbage`, `{"foo":1}`, a batch array),
  where JSON-RPC asks for a `-32700` response. And when stdin closes right
  after a request, the reply is lost: `printf '<tools/call>\n' | server`
  printed nothing in three runs out of three. A 60-line `mcp.Transport` of
  okfctl's own fixed both in the spike: it answers a bad line with `-32700`
  and keeps reading, and it holds EOF until every request already read has its
  response written.
- Its default capabilities advertise `logging`, which 2026-07-28 deprecates,
  and `tools.listChanged: true`. Passing explicit capabilities yields
  `{"tools": {}}`.

The cost, measured on a copy of main at 318b70c (v0.17.0) with the SDK linked
and used:
one new direct require and eight new indirect modules
(`google/jsonschema-go`, `segmentio/asm`, `segmentio/encoding`,
`yosida95/uritemplate`, `golang.org/x/oauth2`, `x/sync`, `x/sys`, `x/time`);
`go.sum` grows from 19 lines to 43; the stripped `okfctl` binary grows from
11,349,906 bytes to 13,790,482 (+2.4 MB, +21%). The SDK's README records it
supporting 2026-07-28 from v1.7.0, released on 2026-07-28, the day the
revision shipped. Its license is Apache-2.0 (older contributions still MIT
during the project's relicensing), which is compatible with okfctl's.

## Decision

**1. okfctl ships a read-only MCP server, and the `AGENTS.md` rule narrows.**
Client shim directories stay banned, and `plugin.json` stays strategy 1: the
manifest declares no MCP server, because the Agent Plugins 1.0.0 schema has no
key for one and a bespoke top-level key would fail its
`additionalProperties: false`. A client configures the server as a command.
Write tools are out of scope here; adding one takes a new ADR with its own
threat model.

**2. The command is `okfctl mcp serve [bundle-dir]`, built in and visible.**
It serves exactly one bundle, `.` when the argument is omitted, over stdio
only. Flags: `--no-ignore` (as on every read command), and `--embedder` plus
`--model-path` for semantic search (decision 4), resolved the way
`resolveEmbedder` in `cmd/okfctl-api/main.go` resolves them, through one
shared function rather than a third copy. It appears in `--help` and
the command reference like any supported command: a hidden command escapes the
help-surface and generated-reference tests, and this one is a front door
people are meant to find. `okfctl mcp` is a group so later MCP commands have
somewhere to live.

**3. The SDK, pinned, with okfctl's own stdio transport.** okfctl adopts
`github.com/modelcontextprotocol/go-sdk`, pinned at v1.9.1 or later. It
supplies its own line-framed `mcp.Transport` for stdin and stdout that answers
an unparseable line with `-32700` and keeps serving, and drains pending
responses before it reports EOF. It sets the server capabilities explicitly to
`{"tools": {}}`. The server targets revision 2026-07-28 and also serves the
legacy revisions the SDK negotiates through `initialize`, so clients on either
side of the handshake change can connect. SDK upgrades arrive through the
existing grouped `gomod` dependabot PR and are reviewed like any other.

**4. The tool set.** Each tool maps one-to-one onto a function okfctl already
calls for the CLI or `/api/v1`, with the same defaults, so MCP can't disagree
with either. Tools are listed sorted by name. Every tool carries
`readOnlyHint: true`, `destructiveHint: false`, `idempotentHint: true`, and
`openWorldHint: false`. A tool reloads the bundle on every call, so a result
matches what the CLI would print for the bundle as it is now (the CLI loads
per invocation too; a server that loaded once at startup would drift as the
bundle is edited).

| Tool | Arguments | Equals | Delegates to (main @ 7bb0b33) | `outputSchema` |
|---|---|---|---|---|
| `okf_graph` | none | `okfctl graph export --format json <dir>` | `okf.BuildGraph` (`internal/okf/graph.go`), the shared serializer `graph export` (`cmd/graph.go`) and `/api/v1/graph` both build on | `graph-export.schema.json` |
| `okf_lint` | none | `okfctl lint --format json <dir>` | `okf.Lint` (`internal/okf/lint.go`) with the checks `resolveLintChecks` (`cmd/lint_since.go`) reads from `.okf lint_checks`, shaped by `lintData` (`cmd/finding_data.go`) so each finding carries `rule_id`, wrapped by `emit` (`cmd/output.go`) | `lint.schema.json` |
| `okf_search` | `query` (string, required); `field` (`any`, `title`, `tag`, `type`, `body`; default `any`) | `okfctl search --format json [--field F] <query> <dir>` | `okf.Search` (`internal/okf/search.go`) attributed by `attribute` (`cmd/search_multi.go`) with `okf.BundleName` (`internal/okf/bundle_name.go`), wrapped by `emit`, the path `runLexical` (`cmd/search.go`) takes | `search.schema.json` |
| `okf_semantic_search` | `query` (string, required); `k`, `half_life`, `decay_floor`, `min_relevance` (numbers), `lexical_gate` (boolean), and `path`, `type`, `tag`, `not_path`, `not_type`, `not_tag` (arrays of strings, OR within each), with the HTTP route's defaults and range checks | `GET /api/v1/search?q=…` on the same bundle and embedder | `search.QueryWith` (`internal/search/query.go`) through the parameter checks and index cache of `(*searchService).handle` and `ensureFresh` (`internal/apiserver/search.go`) | none |
| `okf_stats` | none | `GET /api/v1/stats` on the same bundle | `buildStats` (`internal/apiserver/handler.go`) | none |

Implementing a row means exporting or extracting the named function so both
callers share it; for `okf_semantic_search` that means lifting the parameter
checks out of the HTTP handler so the route and the tool validate the same
way. No tool reimplements query logic in the adapter.

`okf_semantic_search` is listed only when `--embedder` is given, the
condition under which `apiserver.NewHandler` registers `/api/v1/search` (a
non-nil embedder). Without the flag the tool doesn't exist and `tools/list`
returns the other four. The list is fixed for the life of the process, as the
revision requires.

Two candidates stay out. **`okf_validate`** waits for `validate --format
json`: validate prints only text today, its findings carry no rule ID, and it
has no envelope or schema. Defining that shape inside the MCP adapter would
give MCP a contract the CLI lacks, which is exactly the disagreement this
record rules out. Once validate gains `--format json` with a schema, the tool
is a one-row addition. **`analyze`** overlaps `okf_stats` and is large (about
460 KB on the 612-file corpus, against an agent's context window); it can be
added the same way if a client needs it.

**5. Results reuse the envelope and the committed schemas.** For `okf_graph`,
`okf_lint`, and `okf_search`, a result's `structuredContent` is the JSON the
CLI prints for the same command, and the same JSON is the text block. Each
tool's `outputSchema` is the schema `okfctl schema show <command>` prints, the
same bytes committed under `site/public/schemas/v1/`. A failure the CLI would
print as an error envelope (for example `bundle_not_found`) is a tool result
with `isError: true` whose `structuredContent` is that error envelope, which
the schema's `error` branch already covers. `okf_stats` and
`okf_semantic_search` return the `/api/v1` response body; neither has a
published schema, so neither declares an `outputSchema`, and their failures
are `isError: true` with the message the HTTP route prints. Publishing those
two schemas is a separate change. `okfctl schema` gains no entry: MCP adds no
output contract.

**6. Protocol errors follow the revision.** An unparseable line is `-32700`;
an unknown method `-32601`; an unknown tool `-32602`; an unsupported protocol
version `-32022`. Arguments that fail a tool's input schema are a tool
execution error (`isError: true`), not a protocol error, per the revision's
error-handling section. okfctl serves tool calls one at a time, which bounds
the server to one bundle load at once: the rate limit the revision asks for,
sized for a subprocess with one client. EOF on stdin exits 0.

### Alternatives rejected

- **Keep the rule.** It is the cheapest option and it was a fair call when
  written: the skills already reach every client that can run a subprocess,
  and MCP brings a dependency, 2.4 MB, and a spec that rewrote its lifecycle
  five months ago. It was rejected because it leaves MCP-only clients with no
  way in, and because what made an adapter risky is gone: there was no single
  output contract to adapt, and now there is one, with schemas and rule IDs.
  The adapter only moves bytes.
- **Hand-roll JSON-RPC over stdio in the standard library.** This keeps the
  dependency count at three. But a server that reaches today's clients has to
  be dual-era: `server/discover`, per-request `_meta` and version checks,
  `resultType`, the caching fields, `-32022` with a supported list,
  cancellation, input validation against each tool's schema, and the legacy
  `initialize` lifecycle beside all of it. Then it has to follow each new
  revision; there have been five, and the last broke the handshake. The SDK
  shipped 2026-07-28 support the day the revision did. okfctl would own all
  of that for five read-only tools; with the SDK it owns a 60-line transport.
- **A separate plugin binary, `okfctl-mcp`, dispatched as `okfctl mcp`.**
  ADR 0002 moves heavy dependencies into plugins, and this would keep the
  SDK out of the core binary. It was rejected for three reasons. The release
  pipeline ships two binaries, and a third means another build, archive entry,
  package, and Homebrew cask entry to keep in step. A separately installed
  binary can lag the core's version, and a version skew between the MCP
  results and the CLI is the disagreement this record exists to prevent. And
  the envelope helpers the tools need (`emit`, `lintData`, `attribute`,
  `resolveLintChecks`) live in package `cmd`. The SDK's weight is 2.4 MB of
  pure Go, not the model or CGO burden that justified the plugin split for
  semantic search.
- **Streamable HTTP as well as stdio.** It needs the revision's
  authorization framework or a loopback boundary like `okfctl-api`'s, and
  adds a network surface for no client that lacks stdio. If a client needs
  it, it gets its own ADR.
- **Wrap stats, graph, and lint findings in a new MCP-specific shape.** That
  is a second output contract, the thing ADR 0007 forbids. Rejected.

## Consequences

- An MCP-only client can search a bundle, read its graph, see lint findings
  with rule IDs, and get corpus stats, with no subprocess skills involved. The
  skills and the CLI don't change.
- What an MCP tool returns can't drift from the CLI or `/api/v1`: each tool
  calls the same function, and the implementation's parity tests compare each
  result with the CLI or HTTP output for the same bundle, byte for byte after
  decoding. A change to a command's `data` shape now reaches MCP clients too,
  through a schema diff the drift gate already shows in review.
- okfctl takes on its first dependency that tracks an external protocol:
  one new direct require in `go.mod` and eight new indirect modules, among
  them `golang.org/x/oauth2`, which a stdio server never calls. Each one is
  something govulncheck and dependabot now watch.
- Every user's binary grows by about 2.4 MB (21%), whether or not they use
  MCP.
- An SDK upgrade can change protocol behavior. The SDK gates such changes
  behind `MCPGODEBUG` flags it removes two minor releases later, so a bump
  needs its release notes read, and the implementation's protocol tests
  (handshake, `tools/list`, error codes, EOF) are what catch a regression.
- okfctl owns a small transport the SDK's stdio transport makes necessary. If
  a later SDK release answers bad lines with `-32700` and drains responses on
  EOF, the transport can go.
- `validate` gains a reason to grow `--format json`; until it does, MCP
  clients get conformance findings only through `okf_lint`.
- The `AGENTS.md` packaging rule now reads: client shim directories stay
  banned, `plugin.json` stays strategy 1 with no MCP entry, and a read-only
  stdio MCP server built into the binary is allowed per this record.

## Amendments

- **2026-12-24, `okf_node` (issue
  [#358](https://github.com/cwest/okfctl/issues/358)).** A client could find
  nodes but not read one. `node show` gained `--format json` with a committed
  schema (`node-show.schema.json`), and `okf_node` joined the table as the
  kind of one-row addition decision 4 describes: argument `path` (string, required),
  equal to `okfctl node show --format json --bundle <dir> -- <path>`,
  `outputSchema` `node-show.schema.json`. A path outside the bundle root is
  refused with the new code `path_outside_bundle` (OKF v0.3 §3.2 rule 5,
  §11.2): an absolute path or `..` out of the root before the bundle is
  loaded, and a symlink leading out after the load, from the loader's record
  of the symlinks it did not follow. The server lists five tools without
  `--embedder` and six with it.
  No other decision changes.
- **2026-12-24, bounded replies (issue
  [#359](https://github.com/cwest/okfctl/issues/359)), `okf_node` included.**
  Described below.

### Bounded replies (2026-12-24)

Issue [#359](https://github.com/cwest/okfctl/issues/359): on a 590-node
corpus with 12,229 links, `okf_search {"query":"agent"}` answered with a
370,380-byte JSON-RPC line and `okf_graph {}` with 3,317,523 bytes, more than
a client keeps or an agent should read. Each tool gains arguments that map
one-to-one onto new or existing flags of the command its row names, so the
parity rule above holds unchanged:

| Tool | New argument | Flag |
|---|---|---|
| `okf_search` | `limit` (integer) | `search --limit N` (new): at most N results, and the envelope's `total` (ADR 0007) |
| `okf_search` | `neighbors` (string), `depth` (integer) | `search --neighbors P --depth N` |
| `okf_graph` | `node` (string), `depth` (integer) | `graph export --node P --depth N` (new): `okf.ScopedGraph`, the node, every concept within N links either way, and the edges among them |
| `okf_graph` | `limit` (integer) | `graph export --node P --limit N` (new): `okf.LimitedScopedGraph`, at most N nodes of the neighborhood, the node first and then the nearest by depth and path, the edges among them, and `total_nodes`, `total_edges`, and `truncated` |
| `okf_node` | `offset`, `limit` (integers) | `node show --offset O --limit N` (new): at most N body bytes from byte O, cut on a UTF-8 boundary, and `body_bytes`, `truncated`, and, when bytes remain, `next_offset` in `data`; the frontmatter always returns whole |

A neighborhood alone does not bound a reply: on the same corpus a depth-1
`okf_graph` reply line with `node` alone measured a median of 36 KB and a
maximum of 421 KB, with 59 of 590 nodes over 100 KB. `limit` caps it; with
`limit: 15` the maximum measured 73 KB. The three
counts are optional members of the graph export, present only with
`--limit`, so the export without the flag is byte for byte what it was.

`okf_search` still declares no `required` member, because a call may give
`neighbors` instead of `query`, and its input schema has no combinator at the
top level: the Anthropic Messages API refuses a tool `input_schema` with a
root `anyOf`, `oneOf`, or `allOf` and fails the whole request, and clients
that strip one let any arguments through anyway. The command enforces it
instead. A call with neither runs `okfctl search` with no positional at all,
not even the bundle directory, so it gets the CLI's own usage error; with the
directory appended, the directory would become the query over the server's
working directory. The adapter passes each argument as the flag of
the same name and leaves every combination to the command, so a query with
`neighbors`, a negative `limit`, or an unknown node comes back as the CLI's
own error. For that reason the new integer arguments declare no `default` or
`minimum`: the SDK would apply a default the caller never sent, and a minimum
would answer with a schema message instead of the command's error. Neither
tool has a default limit or scope, so a call without the new arguments
returns exactly what it returned before.

`okf_node` came after issue #359 was filed and returned the whole body with no
limit. On the same corpus `ecosystem-watch/release-watch.md` is 772,109 bytes
on disk and its reply line was 1,584,467 bytes. Its row above follows the same
rules: `offset` and `limit` are the flags of the same name, with no default or
minimum, and `body_bytes`, `truncated`, and `next_offset` are optional members
of the `node show` schema (additive under ADR 0007), present only with either
flag. A default for MCP alone would make `okf_node` answer something
`node show --format json` doesn't print, which breaks decision 5, and a default
on the command would change its output. Without the arguments every reply is
byte-identical to before (590/590 nodes on the corpus). With `limit` 20000 the
same node reads in 38 replies of at most 81,126 bytes. `limit` bounds the body,
not the reply: the reply cannot drop below about twice the frontmatter
(40,114 bytes at `limit` 1 on that node), since the frontmatter always returns
whole. The `okf_node` row reads: arguments `path` (required), `offset`,
`limit`; equal to `okfctl node show --format json [--offset O] [--limit L]
--bundle <dir> -- <path>`.
