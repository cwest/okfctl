# 11. Compact binary layout for the semantic index

- **Status:** Proposed (2026-12-27)
- **Deciders:** Casey West
- **Sources:** code `internal/search/store.go`
- **Related:** [ADR 0004](0004-flat-json-vector-store.md) (the flat store this keeps, in a new file layout), [ADR 0005](0005-pure-go-embedder.md) (the embedder whose vectors land here)

## Context

[ADR 0004](0004-flat-json-vector-store.md) chose a flat, Go-native store and
wrote it as indented JSON "for legibility at this slice," and named the cost:
JSON is larger on disk and slower to parse. On a real bundle of 602 nodes and
8,885 passages under `potion-base-8M` (dim 256), that cost arrived.
`.okfctl/index.db` was 95,860,058 bytes. Each float64 was written as about 20
decimal digits on its own indented line. Parsing it took about 410 ms. Every
`okfctl-search` query and the first `okf_semantic_search` or `/api/v1/search`
after a start paid that time.

The file is okfctl's own derived cache. It is not part of OKF, nothing outside
okfctl reads it, and `okfctl-search index build` can rebuild it at any time. So
its layout is ours to change.

Three facts shaped the layout:

1. **Passage text is most of the payload.** Without vectors, the store is
   about 22.5 MB of JSON, and 20.2 MB of that is passage snippets. Text
   compresses well, so gzip takes the metadata to about 7.7 MB.
2. **Vectors do not compress.** Float64 mantissas are noise to gzip. Raw
   little-endian float64 is 19.4 MB for 9,487 vectors.
3. **Scores must not move.** Float32 would halve the vectors but changes every
   cosine in its low digits and could reorder ties. Keeping float64 makes a
   reloaded index score bit for bit like the one that was saved.

## Decision

Write `.okfctl/index.db` in a versioned binary layout:

- an 8-byte magic `OKFCTLIX` and a `uint32` format version (1);
- a table of metadata blocks, each gzipped JSON: block 0 is the model, dim,
  and whole-node entries; each later block holds up to 512 passages. Every
  record carries its vector length `n` in place of the vector;
- every vector's float64s, little-endian, in store order.

Passages are split into fixed-size blocks so `Load` can gunzip and parse them
in parallel. The block size, gzip level, and record order are fixed, so the
same store always writes the same bytes. `Load` reads a file without the magic
as the original JSON store, so an index written by an older okfctl keeps
working until the next build rewrites it. A file with the magic but an unknown
version is refused with a "rebuild" message rather than misread. The
model-name and vector-size guard (`ErrModelMismatch`) runs on the decoded
store, unchanged.

The ADR 0004 decision stands: one flat file per bundle, a brute-force cosine
scan, and the same pure-Go build. Only the encoding changes.

## Consequences

**What it buys.** On the 602-node bundle the index is 27,150,434 bytes, down
from 95,860,058, and `search.Load` takes a median 33 ms, down from 412 ms.
A cold `okfctl-search --semantic` query takes a median 74 ms, down from
667 ms. Results are the same paths and the same scores, and an existing index
keeps loading.

**What it costs.** The file is no longer readable or diffable as text. Reading
it by hand now takes a small decoder in place of `jq`. The format has a
version to maintain: a later layout needs a new version number, and the reader
must keep accepting version 1 and the JSON form until a release drops them on
purpose. Parallel decoding uses several cores briefly on load.

**What it does not fix.** `/api/v1/search` and `okf_semantic_search` also walk
the whole bundle (`okf.Load`) on their first query, for filters, recency, and
the lexical gate. On this bundle that walk is about 530 ms, so their first
query stays near 0.8 s until the walk itself gets faster. That is a separate
change.
