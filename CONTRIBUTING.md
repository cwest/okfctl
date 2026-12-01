<!-- repo:managed -->
# Contributing

Thanks for your interest in contributing.

## The one rule that governs everything

`okfctl` is a **consumer of a specification it doesn't own**. The
[Open Knowledge Format spec](https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md)
is the authority; this tool conforms to it. Where the spec defines behavior, the
spec wins—over convenience, over a maintainer's preference, over what the code
happens to do today.

Two failure directions matter equally:

- **Under-conformance**—emitting or accepting something the spec forbids.
- **Over-conformance**—rejecting something the spec *permits*. The spec leaves
  `type` values open (§4.1) and tolerates unknown keys (§4.1, §11.2), so an unknown
  `type` or a future frontmatter key MUST pass `validate`. Inventing a closed
  vocabulary is a spec violation in the strict direction—and the easier one to
  ship by accident, because it looks like rigor. `okfctl` enforces the spec
  *floor* for everyone and keeps anything stricter behind an explicit opt-in
  overlay (`--templates`, PRD §9.4).

When a behavior is spec-mandated, cite the section (`§4.1`, `§6`, `§11`)
in the code comment, the test name, and the PR body. If a section is genuinely
ambiguous, open an issue rather than resolving it silently in code.

## Workflow

1. Open an issue to discuss substantial changes before coding.
2. Fork and create a topic branch (`topic/<short-name>`).
3. Write tests for your change first (the suites follow test-driven development).
4. Run the conformance gate below and confirm it's green.
5. Open a pull request that explains the *why* of the change and pins the gate
   output (see "What a good PR body contains").

## Running the conformance gate

Every change that touches OKF-defined behavior must be validated against the spec
*before* review—and the validation goes in the PR body as run output, not as a
claim. Run all three layers, cheapest first:

```sh
# 1. Spec-conformance suite — the closed generate -> validate loop.
go test ./internal/okf/ ./internal/conformance/ ./cmd/ -run Conformance -race -v

# 2. Full suite (conformance is necessary, not sufficient).
gofmt -l . && go vet ./... && go test ./... -race

# 3. Real corpus — the gate fixtures can't substitute for. Point the built
#    binary at a real OKF bundle (yours, or clone one) and confirm it stays clean:
go build -o /tmp/okfctl-check . && \
  /tmp/okfctl-check validate <path/to/a/real/bundle> && \
  /tmp/okfctl-check lint --strict <path/to/a/real/bundle>
```

Gate 3 isn't optional: a hand-built fixture only holds shapes the author
already had in mind. A real, sizable bundle surfaces the false positives and edge
cases fixtures never will. If your change touches a detector, prove **both**
controls: a *positive* control (the defect it targets still gets caught) and a
*negative* control (a case that legitimately looks similar stays silent). The
negative control is the one that gets skipped, and it's the one that proves your
change didn't just silence the detector.

If your change touches links, frontmatter, provenance, or freshness, run it
against a bundle that declares v0.3 and against a v0.1 bundle too. A v0.3
bundle turns the legacy fallbacks off and an older one relies on them, so "it
passes" on one alone isn't proof.

## Shown output is tested

`go test ./internal/transcript/` replays every fenced block in `README.md` and
`docs/` that has a `$ okfctl` line, against the binary built from your tree. A
`$ ` line is a command; the lines under it are what it must print, exactly.
Blocks in one file share a working directory, so a later block sees what an
earlier one made. If you change what a command prints, update the docs that
show it, or this test fails and names the line.

The okfctl.dev homepage (`site/src/pages/index.astro`) is held to the same
rule. Each terminal panel there is a `<pre data-transcript>`; colored spans
inside it are stripped before comparing. Put a directive just inside the
panel's wrapper as an Astro comment, `{/* transcript: exit 1 okfctl validate mykb */}`,
so it never reaches the built page. The "at scale" panel replays against a
pinned copy of an upstream sample bundle in `testdata/transcripts/homepage/`.

Write `<DATE>`, `<TIMESTAMP>`, `<SHA>`, or `<TMPDIR>` where a value changes
from run to run. An HTML comment just above a block changes how it replays:

- `<!-- transcript: exit 1 okfctl lint --strict mykb -->` says that command
  exits 1. Every other command must exit 0.
- `<!-- transcript: setup` then `$ ` lines then `-->` builds state the page
  doesn't show. Fixtures live in `testdata/transcripts/`, at
  `$TRANSCRIPT_FIXTURES`.
- `<!-- transcript: skip REASON -->` leaves a block out. The reason is
  required.

## The command reference is generated

`docs/commands/README.md` (published as okfctl.dev/reference/commands/) is
generated from the cobra command tree. Don't edit it by hand. Change the
command's `Short`, `Long`, `Example`, or flag usage in `cmd/`, then regenerate:

```sh
go generate ./cmd    # or: go run ./cmd/gendocs
```

The same run writes `docs/commands/<plugin>.md` for every other binary
`.goreleaser.yaml` ships (today `okfctl-search`). `TestCommandReference_NoDrift`
in `internal/refdocs` fails when any committed reference differs from a fresh
regeneration. README.md links to the `#okfctl-<cmd>` anchors the
generator writes, one `## okfctl <cmd>` heading per top-level command.

Help text is read in a terminal and on the site, by someone who has only the
text in front of them. Say the rule in plain words. Where the
source helps, name the section in words, e.g. `(OKF spec, "Index files")`,
never a bare section number. `TestHelpText_NoSectionSignsOrPRDCitations` fails
on a `§` or `PRD` in any help string. The generator puts `<placeholder>`
tokens and `--flags` in prose into inline code for the site, so write them
plain in the Go source.

## What a good PR body contains

- **Why** the change exists—the problem, not just the diff.
- **Gate output.** Pin before/after counts, not "it passes." `validate 3→0,
  broken-link 0→0` is a result; a green checkmark is not. A count that didn't
  move matters as much as one that did—it's the control proving the change
  didn't silently start hiding findings.
- **Spec citations** for any spec-mandated behavior.
- **Both controls** for any detector change.

## Style

- Follow the conventions visible in the existing codebase. The shipped binary is
  pure Go and self-contained—it carries its own runtime, so it needs no C
  toolchain, interpreter, or model download, and `CGO_ENABLED=0 go build ./...`
  must pass.
- `gofmt -l .` must be empty and `go vet ./...` must be clean before you push.
- Keep commits focused and use [Conventional Commits](https://www.conventionalcommits.org/).
- Sign your commits.

## License

By contributing, you agree that your contributions will be licensed under the
project's [Apache-2.0 License](LICENSE).
