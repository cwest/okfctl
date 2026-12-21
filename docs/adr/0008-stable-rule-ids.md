# 8. Stable rule IDs for lint and eval transparency findings

- **Status:** Accepted (2026-12-20)
- **Deciders:** Casey West
- **Sources:** issue [#138](https://github.com/cwest/okfctl/issues/138); code `internal/okf/rules.go`, `cmd/finding_data.go`, `internal/refdocs/rules.go`
- **Related:** [ADR 0007](0007-machine-output-contract.md) (the envelope that carries `rule_id`)

## Context

A `lint` or `eval transparency` finding was a `check` name, a path, and a
message. Nothing else named what kind of finding it was, so a CI config that
wanted to waive one kind or count another had to match on `check` or scrape the
message. The list of `check` names lived in a comment on `LintFinding.Check`.
That comment had drifted: it named 16 checks, while the code emitted 23
(`similar-unlinked`, `no-semantic-neighbors`, `stale-index`, and the four
`eval transparency` checks were missing). SARIF output and per-rule waivers
come next, and both need a fixed ID for each rule with a description and a help
link.

## Decision

**1. A rule registry in code.** `internal/okf/rules.go` declares every rule:
a hierarchical ID (`okf/<group>/<name>`, such as `okf/link/broken`), the legacy
`check` name, a short PascalCase name, a one-line description, a default
level, the command that runs it, the OKF v0.3 sections it reads (or none, for
okfctl's own curation checks), and a help URI. Every check name is a `Check*`
constant. Tests fail when a constant has no rule, a rule names no constant, a
finding is built with a bare string as its check, or a registered rule cannot
be reached from a fixture through the CLI.

**2. Every rule is a `note`.** lint and eval transparency give curation
advice. The spec failures are `validate`'s, and `validate` has no rule IDs.
`--strict` decides whether a finding fails a build; the level does not.

**3. `rule_id` rides in the envelope only.** `--format json` findings carry
`rule_id` right after `check`. `--json` keeps printing the bare array without
it, byte for byte, as ADR 0007 promises; the goldens from main pin that. `check`
stays in both.

**4. The help URI is a page generated from the registry.** Each rule's help
URI is `https://okfctl.dev/reference/rules/#<id with / as ->`.
`cmd/gendocs` writes `docs/commands/rules.md` from the registry, the site
publishes it at `/reference/rules/`, and a drift test fails when the committed
page and the registry differ.

**5. Rule IDs are a stability commitment.** Within a major release:

- a rule ID keeps its meaning and is never renamed or removed;
- a rule keeps its `check` name;
- new rules can appear in any release, so a caller must treat an unknown ID as
  one more finding.

Renaming or removing a rule ID, or pointing an ID at a different kind of
finding, is a breaking change. It ships only in a major release whose notes say
so. `TestRules_IDsArePinned` lists every ID, so a rename fails the build
instead of slipping through a refactor. A rule's description, help text, and
spec citation can be reworded in any release.

## Consequences

- A CI config can key on `rule_id` and keep working when a message is
  reworded.
- Adding a check now takes a constant, a registry entry, a pinned ID, and a
  fixture that triggers it. The tests name whichever is missing.
- The rule reference is generated, so it can't fall behind the code the way
  the old comment did.
- `check` and `rule_id` both stay. Two names for one thing is the price of not
  breaking `--json` readers and the shipped skills that match on `check`.
- SARIF output can map each registered rule to a SARIF rule descriptor without
  inventing IDs.
