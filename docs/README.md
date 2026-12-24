# okfctl documentation

## Using okfctl

New to okfctl? Start with [Install](install.md). It shows what each method
prints, then gets into the archives, the Debian and RPM packages, release
signatures, and building from a checkout.

Then read [Concepts](concepts.md) for bundles, nodes, the reserved `index.md`
and `log.md` files, the link graph, and how spec conformance differs from your
team's type templates.

Each guide works through one job:

- [Start and author a bundle](guides/authoring.md)
- [Turn a folder of Markdown notes you already have into a bundle with `bundle import`](guides/importing.md)
- [Hold notes of one type to your team's rules with type templates](guides/templates.md)
- [Update `index.md` and fix freshness drift](guides/index-and-freshness.md)
- [List and read nodes, fix stale dates, and turn a folder's `index.md` into a node](guides/inspect-and-repair.md)
- [Check curation health with `lint` and `analyze`, and fail CI with `--strict`](guides/curation-health.md)
- [Check that each node shows where it came from with `eval transparency`, and write a worksheet for checking its claims with `eval sample`](guides/trust-evaluation.md)
- [Search by text, by graph, and by meaning with `okfctl-search`](guides/search.md)
- [See the link graph with `serve` and `graph export`](guides/graph.md)
- [Read results from a script with `--format json`](guides/machine-output.md)
- [Load, validate, lint, and search a bundle from a Go program with `pkg/okf`](guides/go-api.md)
- [Migrate a bundle to OKF v0.3](guides/migrating.md)
- [See how okfctl reads an older or unknown OKF version](guides/versions.md)
- [Pull in remote bundles with `registry` and `connect`](guides/remote-sources.md)
- [Extend okfctl with plugins](guides/plugins.md)
- [Give an AI agent okfctl's skills](guides/agent-skills.md)
- [Connect an MCP client to a bundle with `mcp serve`](guides/mcp.md)

The [command reference](commands/README.md) has an entry for each command, and
a test checks it against the code. `okfctl <cmd> --help` prints the same text.
The [rule reference](commands/rules.md) lists every rule `lint` and
`eval transparency` report, with the stable ID each finding carries.

## Working on okfctl

- [PRD.md](PRD.md) has the product requirements and what okfctl won't do.
- The [architecture decision records](adr/README.md) say why the code looks the
  way it does.
- The [plans](plans/2026-07-22-roadmap.md) and [specs](specs/) record how each
  change was designed, as of the date on each. For how okfctl behaves today,
  read the guides.

## Reading the spec

okfctl reads and writes the Open Knowledge Format, but the format's authors
decide what it says, in the upstream
[OKF v0.3 specification](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md).
Check its version line (`**Version 0.3**`) when you cite a section, since the
section numbers moved between v0.1 and v0.2, and v0.3 added subsections.

okfctl targets v0.3. [This record](specs/2026-11-26-okf-v0.3-gap-analysis.md)
maps each v0.3 change to the okfctl code that implements it. Don't cite the old
`GoogleCloudPlatform/open-knowledge-format` repo. It's deprecated and stuck at
v0.2.
