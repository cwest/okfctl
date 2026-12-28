# Connecting an MCP client

Some AI clients can't run a command and read what it prints. Their one way to
reach a tool is the [Model Context Protocol](https://modelcontextprotocol.io)
(MCP). `okfctl mcp serve` is a read-only MCP server for one bundle. A client
starts it as a command and talks to it over stdin and stdout. Through it, the
client can search the bundle, read its nodes and its link graph, see lint
findings, and get corpus stats.

Each tool answers with exactly what an okfctl command prints for the bundle
right now, so an MCP client and a person at a shell never see two different
answers. MCP isn't part of the OKF spec; the server is okfctl's own front
door. [ADR 0009](../adr/0009-mcp-server-surface.md) records why it exists and
why it looks the way it does.

## Tell your client how to start it

An MCP client keeps a list of servers, each one a command and its arguments.
Add one entry that runs `okfctl mcp serve` with the path to your bundle. Most
clients read a JSON file with this shape. Check your client's docs for the
file's name and the key the list lives under:

```json
{
  "mcpServers": {
    "okfctl": {
      "command": "okfctl",
      "args": ["mcp", "serve", "/path/to/mykb"]
    }
  }
}
```

The client needs `okfctl` on its `PATH`; `brew install cwest/tap/okfctl` puts
it there. The server checks the bundle on every call and reloads it when a
file has changed, so you can keep editing notes while a client is connected,
and the next answer reflects the edit. Between edits it doesn't load the bundle
again, so a lookup like `okf_node` or `okf_search` takes milliseconds.
`okf_lint` still runs every check on each call.
Closing stdin stops the server, with exit status 0.

## The tools

| Tool | What it returns | The same as |
|---|---|---|
| `okf_graph` | Every concept with an orphan flag, and every link between two concepts, or only those around one node | `okfctl graph export --format json` |
| `okf_lint` | Lint findings, each with its rule ID | `okfctl lint --format json` |
| `okf_node` | One node's path, type, every frontmatter key, and its body | `okfctl node show --format json` |
| `okf_search` | Nodes containing a word, in their title, tags, type, or body | `okfctl search --format json` |
| `okf_stats` | Node, link, and orphan counts, the types, folders, and statuses in use, whether `index.md` is current, and whether a semantic index exists | `GET /api/v1/stats` from [`okfctl-api`](plugins.md) |
| `okf_semantic_search` | Nodes closest in meaning to a query, with scores and snippets | `GET /api/v1/search` from `okfctl-api` |

`okf_search` takes `query`, and `field` (`any`, `title`, `tag`, `type`, or
`body`) to narrow it. Instead of `query` it can take `neighbors`, a node path,
and `depth`, to find the nodes within that many links of the node. `limit`
caps either kind of answer. `okf_node` takes `path`, the node's path from the
bundle root, such as `wine/oak.md`; the `.md` is optional. It also takes
`offset` and `limit` to read a large body a part at a time. So an agent can
find nodes with `okf_search` and then read the one it wants with `okf_node`.
`okf_graph` takes `node` and `depth` to return
only that node's neighborhood, and `limit` to cap how many of its nodes come
back. Each argument is the command's flag of the same
name: `okf_search {"query": "oak", "limit": 10}` answers exactly what
`okfctl search --format json --limit 10 oak` prints.
`okf_semantic_search` takes the parameters of `/api/v1/search`, spelled with
underscores (`not_path`, `half_life`), with the same defaults and the same
range checks. The tool still accepts the old name of `min_recency_weight`,
which the changelog lists. `okf_lint` and `okf_stats` take no arguments.

### Keep replies small

An agent reads every byte a tool returns, and a client may set a large reply
aside unread. On a knowledge base of 590 notes and about 12,000 links, the
whole graph is over 3 MB and a search for a common word can match most of the
notes. Ask for less:

- `okf_search` with `limit` returns at most that many results. Its reply then
  carries `total`, how many matched, so the agent knows whether to narrow the
  query or raise the limit. Without `limit` you get every match, as before.
- `okf_graph` with `node` returns that node, the nodes within `depth` links of
  it (default 1), and the links among them. Each node keeps the orphan flag it
  has in the whole graph. Around a hub that can still be hundreds of nodes, so
  add `limit`: the reply keeps at most that many, the node first and then the
  nearest, and carries `total_nodes`, `total_edges`, and `truncated` so the
  agent knows what it didn't get.
- `okf_node` with `limit` returns at most that many bytes of the body, and
  `next_offset` says where to pick up. The frontmatter always comes back
  whole. Paging through a large node is described below.

`okf_graph`, `okf_lint`, `okf_node`, and `okf_search` each declare the JSON
Schema `okfctl schema show` prints for their command as their output schema,
and their structured result is the exact JSON the command prints. When the
command would print an error envelope, as for a bundle directory that doesn't
exist, the tool returns a tool error carrying that envelope.
[Machine-readable output](machine-output.md) describes the envelope.

`okf_node` reads only inside the bundle. A path that starts with `/`, climbs
out with `..`, or goes through a symlink that leads outside the bundle comes
back as a tool error with code `path_outside_bundle`, and nothing out there
is read. A path that isn't a concept node, `index.md` and `log.md` included,
is `node_not_found`.

A node's body can run to hundreds of kilobytes, and a reply carries it twice
(as text and as structured content), so one read can fill an agent's context.
`okf_node` takes `limit`, the most body bytes to return, and `offset`, where to
start. They are `node show`'s `--limit` and `--offset`. With `limit` the
frontmatter still comes back whole, and `data` gains `body_bytes` (the whole
body's size), `truncated`, and, when more remains, `next_offset`. Pass that
back as `offset` to read the next part; the parts join to the body byte for
byte, and a cut never splits a UTF-8 character. Leave both out and the reply
is the whole node, exactly as before. Neither has a default, so the tool
answers what `node show --format json` prints for the same arguments.

`limit` counts the body's own bytes. A reply is larger: it holds the slice as
JSON (a newline or quote becomes two bytes) and the whole frontmatter, and
carries both twice. On a real 590-node bundle, `limit` 20000 kept every reply
for its largest node, 772,109 bytes on disk, between 40 and 82 KB. About 40 KB
of each is the envelope and a long frontmatter, which `limit` never cuts.

`okf_stats` reports two indexes separately. `index_current` is true when
every `index.md` matches what `okfctl index build` would write, the same check
`okfctl index check` runs with its default flags, and `index_drift` carries the
first difference that check reports when it isn't. `semantic_index_present` is
true when `.okfctl/index.db`, the file `okfctl-search index build` writes,
exists. A bundle that doesn't use semantic search reports `false` there and is
still healthy. `index_healthy` is deprecated; it now equals `index_current`.

Every tool is marked read-only, idempotent, and closed-world. No tool writes
anything, so a call never changes the bundle. The lint findings are advice,
as they are on the command line: the call succeeds whatever it finds.

`okf_semantic_search` reads the index `okfctl-search index build` writes, so
it's offered only when you start the server with `--embedder`, naming the
embedder that built the index. [Search](search.md) shows how to build one.
For the offline `hash` embedder, the client entry's arguments become:

```json
["mcp", "serve", "--embedder", "hash", "/path/to/mykb"]
```

## Watch a session

A client and the server trade one JSON-RPC message per line. You can play the
client's part yourself, which is a quick way to check that a bundle and
an okfctl install work before you wire up a client. Make a two-note bundle:

```text
$ okfctl bundle init cellar
Initialized OKF bundle in cellar
$ okfctl node new wine/tannin --type Concept --title Tannin --bundle cellar
Created cellar/wine/tannin.md
$ okfctl node new wine/oak --type Concept --title Oak --bundle cellar
Created cellar/wine/oak.md
$ printf '\nOak aging adds [tannin](tannin.md).\n' >> cellar/wine/oak.md
```

Write the messages a client sends at the start of a session to a file, one per
line. A client on MCP revision 2025-11-25 or earlier first sends `initialize`
and then `notifications/initialized`. After that it can list the tools and
call one. Pipe the file into the server. It answers each request that has an
`id`, one line each, and exits when the input ends:

```text
$ echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"demo","version":"1"}}}' > session.jsonl
$ echo '{"jsonrpc":"2.0","method":"notifications/initialized"}' >> session.jsonl
$ echo '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' >> session.jsonl
$ echo '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"okf_search","arguments":{"query":"oak"}}}' >> session.jsonl
$ echo '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"okf_node","arguments":{"path":"wine/oak.md"}}}' >> session.jsonl
$ okfctl mcp serve cellar < session.jsonl > replies.jsonl
$ wc -l < replies.jsonl | tr -d ' '
4
```

The `initialize` reply names the revision the server agreed to and the one
capability it offers, tools:

```text
$ jq -c 'select(.id == 1) | .result | [.protocolVersion, .serverInfo.name, .capabilities]' replies.jsonl
["2025-11-25","okfctl",{"tools":{}}]
```

`tools/list` names the five tools a server without `--embedder` offers, each
with its read-only hints, and the schema `okf_search` answers in:

```text
$ jq -r 'select(.id == 2) | .result.tools[].name' replies.jsonl
okf_graph
okf_lint
okf_node
okf_search
okf_stats
$ jq -c 'select(.id == 2) | .result.tools[3] | [.annotations.readOnlyHint, .inputSchema.required, .outputSchema."$id"]' replies.jsonl
[true,["query"],"https://okfctl.dev/schemas/v1/search.schema.json"]
```

The `tools/call` reply is the search result. Its text block is exactly what
`okfctl search --format json` prints for the same query, byte for byte:

```text
$ jq -c 'select(.id == 3) | .result.structuredContent.data[] | [.path, .matched_on]' replies.jsonl
["wine/oak.md",["body","title"]]
$ okfctl search --format json oak cellar > cli.json
$ jq -j 'select(.id == 3) | .result.content[0].text' replies.jsonl | cmp - cli.json && echo same
same
```

The search found `wine/oak.md`. The `okf_node` reply reads it: the path, the
type, every frontmatter key, and the body. Its text block is exactly what
`okfctl node show --format json` prints:

```text
$ jq -c 'select(.id == 4) | .result.structuredContent.data | [.path, .type, .frontmatter.title, .body]' replies.jsonl
["wine/oak.md","Concept","Oak","# Oak\n\nOak aging adds [tannin](tannin.md).\n"]
$ okfctl node show wine/oak.md --bundle cellar --format json > node.json
$ jq -j 'select(.id == 4) | .result.content[0].text' replies.jsonl | cmp - node.json && echo same
same
```

The same session can ask for less. With `limit`, the reply keeps that many
results and says how many there were; with `node`, `okf_graph` returns one
neighborhood:

```text
$ echo '{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"okf_search","arguments":{"query":"tannin","limit":1}}}' >> session.jsonl
$ echo '{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"okf_graph","arguments":{"node":"wine/oak.md"}}}' >> session.jsonl
$ okfctl mcp serve cellar < session.jsonl > replies.jsonl
$ jq -c 'select(.id == 5) | .result.structuredContent | [(.data | length), .total]' replies.jsonl
[1,2]
$ jq -c 'select(.id == 6) | .result.structuredContent | [.nodes[].path]' replies.jsonl
["wine/oak.md","wine/tannin.md"]
```

A client on revision 2026-07-28 skips the handshake. It puts its protocol
version and capabilities in each request's `_meta` and starts with
`server/discover`, which lists every revision the server speaks:

```text
$ echo '{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}' | okfctl mcp serve cellar | jq -c '.result.supportedVersions'
["2026-07-28","2025-11-25","2025-06-18","2025-03-26","2024-11-05"]
```

## When a request goes wrong

A line that isn't JSON, or a call to a tool that doesn't exist, gets a
JSON-RPC error with the code the protocol names, and the server keeps going.
Here the second line still gets its answer after the first:

```text
$ printf 'not json\n{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":"okf_validate"}}\n' | okfctl mcp serve cellar | jq -c '.error'
{"code":-32700,"message":"Parse error: the line is not valid JSON"}
{"code":-32602,"message":"unknown tool \"okf_validate\""}
```

There's no `okf_validate` yet. `validate` prints only text today, and a tool
can't return a JSON shape the command itself doesn't have. Arguments a tool
can't accept, like a `k` that isn't a number, come back as a tool error the
client's model can read and correct, not as a protocol error.

Everything the server writes to stdout is a protocol message. Notes, such as
the one about skipping a `node_modules` directory, go to stderr, where most
clients keep a log.
