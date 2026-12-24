# Using okfctl from Go

A Go program can read a bundle with the code okfctl itself uses. Import
[`github.com/cwest/okfctl/pkg/okf`](https://pkg.go.dev/github.com/cwest/okfctl/pkg/okf),
load the bundle, then call the function named after the command you'd have
typed (`Validate`, `Lint`, `Analyze`, `BuildGraph`, `Search`). You get back
what the command prints, as Go values, and there's nothing to parse.

The package only reads. To create, edit, move, and remove nodes, and to rebuild
`index.md`, run `okfctl`: those commands check things around each write that
the Go API leaves out.

## Add it to your module

```sh
go get github.com/cwest/okfctl@latest
```

That pulls in okfctl's module, and the build takes only the packages you
import.

## Check a bundle

This program does what `okfctl validate` does. It loads the bundle in the
directory you give it, prints each conformance failure, and exits 1 if there are
any:

```go
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/cwest/okfctl/pkg/okf"
)

func main() {
	b, err := okf.Load(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	findings := okf.Validate(b)
	for _, f := range findings {
		fmt.Printf("FAIL %s: %s\n", f.Path, f.Message)
	}
	for _, w := range okf.ValidateWarnings(b) {
		fmt.Printf("warning %s: %s\n", w.Path, w.Message)
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}
```

`Load` fails only when it can't read the directory. Even a bundle that breaks the
spec still loads, and `Validate` says what's wrong with it. Any file with no
`type` isn't a concept to the spec: it shows up in `ValidateWarnings` and never
fails the check. An unknown `type` passes too. The spec leaves `type`
open.

## Lint, analyze, graph, and search

The other functions take the loaded bundle too:

```go
for _, f := range okf.Lint(b, okf.LintOptions{}) {
	fmt.Println(f.RuleID, f.Path, f.Message)
}

report := okf.Analyze(b, okf.AnalyzeOptions{}) // zero fields take the defaults
fmt.Println(report.Summary.Nodes, "nodes")

g := okf.BuildGraph(b)
fmt.Println(len(g.Nodes), "nodes,", len(g.Edges), "links")

for _, r := range okf.Search(b, "tannin", okf.FieldAny) {
	fmt.Println(r.Path, r.MatchedOn)
}
```

Each `LintFinding` carries the stable rule ID that `lint --format json` prints
as `rule_id` (`okf/link/broken` for a broken link), and the
[rule reference](../commands/rules.md) lists them all. `Lint` does the checks
`okfctl lint` uses by default. Pass `Checks: okf.OptionalLintChecks()` to add
the opt-in ones. The semantic checks need an embedding index and stay with
the `okfctl lint --semantic` command.

`Analyze` measures ages from okfctl's clock. Set `SOURCE_DATE_EPOCH` and it
measures from that instant, as the command does, and a test gets
the same report each time.

## How the results compare to okfctl's JSON

Most result types carry JSON tags, and each matches one CLI output:

- Marshal what `BuildGraph` returns and you get the bytes
  `okfctl graph export --format json` writes.
- Marshal an `AnalyzeReport` and you get the `data` member of
  `okfctl analyze --format json`.
- A `SearchResult` marshals to one element of `okfctl search --json`. The
  `--format json` envelope adds a `bundle` member to each element.
- A `LintFinding` marshals to one element of `okfctl lint --json`. The
  `--format json` envelope adds `rule_id`, which the Go type holds in `RuleID`
  but tags `json:"-"`, so a plain marshal leaves it out.
- `Finding`, what `Validate` returns, has no JSON tags.

Where the names match, a script ported from the CLI to Go keeps its field
names. The [machine-readable output guide](machine-output.md) describes each
output.

## What can change

okfctl is at v0, and `pkg/okf` follows its release tags:

- A patch release changes nothing in the package's exported API.
- A minor release can add functions, types, fields, and methods.
- A minor release removes or changes something only after a prior release has
  marked it `Deprecated` and named its replacement, and the release notes say
  what changed.

[`pkg/okf/api.txt`](https://github.com/cwest/okfctl/blob/main/pkg/okf/api.txt)
lists all the exported names and the fields of each type, and a test fails when the
package and that file disagree. Any change to the API shows up as a diff to
that file in the pull request that makes it.
[ADR 0010](../adr/0010-public-go-api.md) records the decision and the reasons
for it.
