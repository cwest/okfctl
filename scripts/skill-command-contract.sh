#!/usr/bin/env bash
# Copyright 2026 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# skill-command-contract.sh — prove the SHIPPED skills work, not just the
# manifest. It runs every command the shipped skills document against the
# okfctl / okfctl-search binaries already on PATH (the CI job installs the
# RELEASED binaries there, which is the whole point: a `go build` would hide a
# packaging break). The manifest gate proves plugin.json is well-formed; this
# proves an agent following the SKILLs gets working commands.
#
# Four parts, each described where it is defined below:
#   1. existence sweep  — every documented subcommand resolves (--help exits 0)
#   1b. router sweep    — every command AND flag in using-okfctl and
#                         auditing-okfctl resolves, inline code included
#   2. workflow runs     — each skill's happy path, asserting output AND exit code
#   3. --self-test       — the negative control: plant a bogus command, prove
#                          each sweep goes RED (a job that cannot fail is
#                          decoration)
#
# Usage:
#   skill-command-contract.sh              run self-test, then sweep + workflows
#   skill-command-contract.sh --self-test  run only the negative control

set -euo pipefail

OKFCTL="${OKFCTL:-okfctl}"
OKFCTL_SEARCH="${OKFCTL_SEARCH:-okfctl-search}"

info() { printf '==> %s\n' "$*"; }
fail() { printf 'FAIL: %s\n' "$*" >&2; return 1; }

# ---------------------------------------------------------------------------
# Extraction
# ---------------------------------------------------------------------------
# extract_commands SKILLS_DIR: print one "binary<TAB>command<TAB>subcommand" row
# per DISTINCT documented invocation found in fenced code blocks under
# SKILLS_DIR. Only fenced code blocks are scanned, so prose that merely names a
# verb ("okfctl migrate refuses to guess") is not mistaken for a command. A line
# is an invocation when, after stripping a leading "$ " prompt, its first token
# is `okfctl` or `okfctl-search`. The next token is the command; the token after
# that is the subcommand IF it looks like one (lowercase, may contain a dash) and
# is not a flag or a path — group commands (node, bundle, index, ...) always take
# a real subcommand, so this is what makes `node list` distinct from a bare
# positional bundle arg.
extract_commands() {
  local skills_dir="$1"
  local f
  for f in "$skills_dir"/*/SKILL.md; do
    [ -f "$f" ] || continue
    awk '
      /^```/ { infence = !infence; next }
      !infence { next }
      {
        line = $0
        sub(/^[[:space:]]*\$[[:space:]]+/, "", line)   # drop a "$ " prompt
        sub(/^[[:space:]]+/, "", line)
        n = split(line, tok, /[[:space:]]+/)
        if (n < 2) next
        bin = tok[1]
        if (bin != "okfctl" && bin != "okfctl-search") next
        cmd = tok[2]
        # command must be a bare word (a subcommand name), not a flag/path/redir
        if (cmd !~ /^[a-z][a-z-]*$/) next
        subcmd = ""
        if (n >= 3 && tok[3] ~ /^[a-z][a-z-]*$/) subcmd = tok[3]
        print bin "\t" cmd "\t" subcmd
      }
    ' "$f"
  done | sort -u
}

# ---------------------------------------------------------------------------
# 1. Existence sweep
# ---------------------------------------------------------------------------
# sweep_skills SKILLS_DIR: assert every documented command resolves against the
# installed binary. Returns 0 iff every documented command resolves; prints each
# unresolved command.
#
# Two subtleties, both grounded in what the binary actually reports (never a
# hardcoded command list that could itself drift):
#
#   1. `--help` exit code alone is NOT a valid existence probe: cobra treats an
#      unknown token after a GROUP command as an argument, prints the group's
#      help, and exits 0 (`okfctl node lst --help` -> exit 0). The reliable
#      discriminator is the `Usage:` line, which names the FULL command path for
#      a real command (`okfctl node list`) but only the group
#      (`okfctl node [command]`) for a bogus subcommand.
#
#   2. A GROUP command's 2nd token is a real subcommand (`node list`); a LEAF
#      command's 2nd token is a POSITIONAL argument (`lint mykb`, `validate
#      mykb`). We must probe the subcommand for a group but NOT mistake a leaf's
#      bundle-path arg for one. Group-ness is read from the binary: a group's
#      own `--help` Usage line ends in `[command]`.
sweep_skills() {
  local skills_dir="$1"
  local rc=0 bin cmd sub prog cmdhelp want subhelp
  while IFS=$'\t' read -r bin cmd sub; do
    [ -n "$bin" ] || continue
    prog="$OKFCTL"
    [ "$bin" = "okfctl-search" ] && prog="$OKFCTL_SEARCH"

    # Probe the command itself first. Its Usage line must name it.
    cmdhelp="$("$prog" "$cmd" --help 2>&1)" || { echo "  unresolved (non-zero): $bin $cmd"; rc=1; continue; }
    case "$cmdhelp" in
      *"$bin $cmd"*) : ;;
      *) echo "  unresolved: $bin $cmd (no Usage line names it)"; rc=1; continue ;;
    esac

    # Only descend into a subcommand when $cmd is a GROUP (its Usage line ends in
    # "[command]"). For a leaf command the captured 2nd token is a positional
    # arg, not a subcommand — probing it would be a false positive.
    [ -n "$sub" ] || continue
    case "$cmdhelp" in
      *"$bin $cmd [command]"*) : ;;   # group — descend
      *) continue ;;                   # leaf — 2nd token is a positional arg
    esac
    want="$bin $cmd $sub"
    subhelp="$("$prog" "$cmd" "$sub" --help 2>&1)" || { echo "  unresolved (non-zero): $want"; rc=1; continue; }
    case "$subhelp" in
      *"$want"*) : ;;
      *) echo "  unresolved: $want (no Usage line names it)"; rc=1 ;;
    esac
  done < <(extract_commands "$skills_dir")
  return "$rc"
}

# ---------------------------------------------------------------------------
# 1b. Router-skill sweep: commands AND flags, fenced and inline code
# ---------------------------------------------------------------------------
# using-okfctl and auditing-okfctl teach okfctl as a whole: using-okfctl's task
# table names every command in `inline code`, and both show flags. The sweep
# above reads fenced blocks only and checks command names only, so these two
# get a stricter one: every okfctl invocation in a fenced block (indented or
# not) or an inline code span must name a real command, and every --flag on it
# must be one the command accepts AND lists in its --help (okfctl keeps a
# renamed or legacy flag working but hides it, and a skill must not teach a
# name that's on its way out). This is the release-over-release guard: the job
# runs the latest release, so a command or flag that release drops fails here.
ROUTER_SKILLS=(using-okfctl auditing-okfctl)

# extract_invocations FILE...: print "FILE:LINE<TAB>invocation" for every
# okfctl or okfctl-search invocation in code. A code line is split on | && ;
# and $( so a pipeline's okfctl stage is found; a "$ " prompt and leading
# VAR=value assignments are dropped.
extract_invocations() {
  awk '
    function emit(s,   n, i, seg, segs) {
      n = split(s, segs, /\||&&|;|\$\(/)
      for (i = 1; i <= n; i++) {
        seg = segs[i]
        sub(/^[[:space:]]*(\$[[:space:]]+)?/, "", seg)
        while (seg ~ /^[A-Z_][A-Z0-9_]*=[^ ]* /) sub(/^[^ ]+ /, "", seg)
        if (seg ~ /^okfctl(-search)?[[:space:]]/) print FILENAME ":" FNR "\t" seg
      }
    }
    FNR == 1 { infence = 0 }
    {
      if ($0 ~ /^[[:space:]]*```/) { infence = !infence; next }
      if (infence) { emit($0); next }
      line = $0
      while (match(line, /`[^`]+`/)) {
        emit(substr(line, RSTART + 1, RLENGTH - 2))
        line = substr(line, RSTART + RLENGTH)
      }
    }
  ' "$@"
}

# sweep_router_skills SKILLS_DIR: 0 iff every invocation in the router skills
# resolves, flags included; prints each one that doesn't.
sweep_router_skills() {
  local skills_dir="$1" rc=0 files=() s where inv bin prog w1 w2 path help tok flag ferr
  local -a words cmdwords
  for s in "${ROUTER_SKILLS[@]}"; do
    [ -f "$skills_dir/$s/SKILL.md" ] || { echo "  missing: $skills_dir/$s/SKILL.md"; return 1; }
    files+=("$skills_dir/$s/SKILL.md")
  done
  while IFS=$'\t' read -r where inv; do
    read -ra words <<< "$inv"
    bin="${words[0]}"
    prog="$OKFCTL"; [ "$bin" = "okfctl-search" ] && prog="$OKFCTL_SEARCH"
    w1="" w2=""
    [[ "${words[1]:-}" =~ ^[a-z][a-z-]*$ ]] && w1="${words[1]}"
    [ -n "$w1" ] && [[ "${words[2]:-}" =~ ^[a-z][a-z-]*$ ]] && w2="${words[2]}"
    path="$bin"
    if [ -n "$w1" ]; then
      # Same Usage-line rule as sweep_skills: exit 0 alone proves nothing.
      if ! help="$("$prog" "$w1" --help 2>&1)"; then
        echo "  unresolved: $where: $bin $w1"; rc=1; continue
      fi
      case "$help" in
        *"$bin $w1 [command]"*)
          if [ -z "$w2" ]; then
            path="$bin $w1"
          elif help="$("$prog" "$w1" "$w2" --help 2>&1)" && [[ "$help" == *"$bin $w1 $w2"* ]]; then
            path="$bin $w1 $w2"
          else
            echo "  unresolved: $where: $bin $w1 $w2"; rc=1; continue
          fi ;;
        *"$bin $w1"*) path="$bin $w1" ;;
        *) echo "  unresolved: $where: $bin $w1 (no Usage line names it)"; rc=1; continue ;;
      esac
    fi
    read -ra cmdwords <<< "${path#"$bin"}"
    help="$("$prog" "${cmdwords[@]+"${cmdwords[@]}"}" --help 2>&1)"
    for tok in "${words[@]}"; do
      [[ "$tok" =~ ^--[a-z][a-z0-9-]*(=.*)?$ ]] || continue
      flag="${tok%%=*}"
      [ "$flag" = "--help" ] && continue
      # An unknown flag fails to parse even with --help; a known one doesn't.
      ferr="$("$prog" "${cmdwords[@]+"${cmdwords[@]}"}" "$flag=x" --help 2>&1 >/dev/null || true)"
      if grep -q 'unknown flag' <<< "$ferr"; then
        echo "  unknown flag: $where: $path $flag"; rc=1
      elif ! grep -qE -- "(^|[[:space:],])$flag([[:space:]=[]|$)" <<< "$help"; then
        echo "  hidden (deprecated or legacy) flag: $where: $path $flag"; rc=1
      fi
    done
  done < <(extract_invocations "${files[@]}")
  return "$rc"
}

# ---------------------------------------------------------------------------
# 2. Workflow runs — each asserts OUTPUT and EXIT CODE, not just "it ran".
# ---------------------------------------------------------------------------
# Invocation form is part of the contract the skills document: `node new` /
# `node list` take `--bundle <name>`; `index build` / `index check` / `lint` /
# `validate` / `bundle info` take a POSITIONAL path. Each workflow below uses the
# exact form its SKILL documents, so a one-sided change (skill OR CLI) fails CI.

assert_contains() { # HAYSTACK NEEDLE LABEL
  case "$1" in
    *"$2"*) : ;;
    *) fail "$3: expected output to contain '$2', got: $1" ;;
  esac
}

workflow_authoring() {
  info "okf-authoring: bundle init -> node new -> node list -> index build -> validate -> lint --strict -> bundle info"
  local out
  "$OKFCTL" bundle init mykb >/dev/null 2>&1 || fail "authoring: bundle init"
  # `node new` / `node list` take --bundle; the rest take a positional path.
  "$OKFCTL" node new concepts/tannin.md --type Reference --title "Tannin" --bundle mykb >/dev/null 2>&1 \
    || fail "authoring: node new"
  out="$("$OKFCTL" node list --bundle mykb)"
  assert_contains "$out" "concepts/tannin.md" "authoring: node list"
  "$OKFCTL" index build mykb >/dev/null 2>&1 || fail "authoring: index build"
  out="$("$OKFCTL" validate mykb)"
  # The job runs the latest RELEASE, which may predate the current banner
  # wording, so assert the part every release prints.
  assert_contains "$out" "OK: bundle conforms to" "authoring: validate"
  # After index build the node is reachable, so --strict must exit 0.
  "$OKFCTL" lint mykb --strict >/dev/null 2>&1 || fail "authoring: lint --strict exited non-zero on a clean indexed bundle"
  out="$("$OKFCTL" bundle info mykb)"
  assert_contains "$out" "nodes: 1" "authoring: bundle info node count"
  # bundle init created ./mykb in CWD; clean it up.
  rm -rf mykb
  echo "  authoring workflow OK"
}

workflow_curation_health() {
  info "okf-curation-health: lint --strict (exit 0 clean), index check (exit 0 current)"
  local out
  "$OKFCTL" bundle init mykb >/dev/null 2>&1 || fail "curation: bundle init"
  "$OKFCTL" node new concepts/oak.md --type Concept --title "Oak" --bundle mykb >/dev/null 2>&1 \
    || fail "curation: node new"
  "$OKFCTL" index build mykb >/dev/null 2>&1 || fail "curation: index build"
  # lint --strict on a clean, indexed bundle exits 0.
  "$OKFCTL" lint mykb --strict >/dev/null 2>&1 || fail "curation: lint --strict exited non-zero on a clean indexed bundle"
  # index check exits 0 when the index is current.
  out="$("$OKFCTL" index check mykb)"
  assert_contains "$out" "index.md is current" "curation: index check"
  rm -rf mykb
  echo "  curation-health workflow OK"
}

workflow_migrate_plan() {
  info "okf-migrate-plan: migrate <v0.1 bundle> --plan <file>; assert the plan targets the version the installed binary scaffolds"
  local w plan out want
  w="$(mktemp -d)"
  # Derive the expected target from the installed binary instead of pinning a
  # number: `bundle init` declares the version this build targets, and the
  # plan's target_version must match it. A pinned value breaks the job on the
  # first release that moves the target (the job installs the LATEST release).
  "$OKFCTL" bundle init "$w/fresh" >/dev/null 2>&1 || fail "migrate: bundle init (deriving the target version)"
  want="$("$OKFCTL" bundle info "$w/fresh" | sed -n 's/^okf_version: \([0-9][0-9.]*\).*/\1/p')"
  [ -n "$want" ] || fail "migrate: could not read the target version from bundle info"
  mkdir -p "$w/v01/concepts"
  printf 'okf_version: 0.1\n' > "$w/v01/.okf"
  printf -- '---\ntype: Index\ntitle: Index\nokf_version: 0.1\n---\n\n# Index\n\n- [Tannin](concepts/tannin.md)\n' > "$w/v01/index.md"
  printf '# Change Log\n' > "$w/v01/log.md"
  printf -- '---\ntype: Concept\ntitle: Tannin\ntimestamp: 2026-01-15T09:30:00Z\n---\n\n# Tannin\n\nSee https://en.wikipedia.org/wiki/Tannin\n\n# Citations\n\n- https://en.wikipedia.org/wiki/Tannin\n' > "$w/v01/concepts/tannin.md"
  plan="$w/migrate-plan.json"
  out="$("$OKFCTL" migrate "$w/v01" --plan "$plan")"
  assert_contains "$out" "Wrote $plan" "migrate: plan write message"
  [ -f "$plan" ] || fail "migrate: plan file was not written to $plan"
  assert_contains "$(cat "$plan")" "\"target_version\": \"$want\"" "migrate: plan target_version"
  rm -rf "$w"
  echo "  migrate-plan workflow OK (target_version $want)"
}

workflow_semantic_search() {
  info "okf-semantic-search: config list (exit 0); lint --semantic WITHOUT an index -> exit 1 naming 'okfctl-search index build'"
  local out rc
  # config list is read-only and exits 0 (empty config is fine).
  "$OKFCTL" config list >/dev/null 2>&1 || fail "semantic: config list exited non-zero"
  "$OKFCTL" bundle init mykb >/dev/null 2>&1 || fail "semantic: bundle init"
  "$OKFCTL" node new concepts/tannin.md --type Concept --title "Tannin" --bundle mykb >/dev/null 2>&1 \
    || fail "semantic: node new"
  # lint --semantic with no index must ERROR (exit 1) with the actionable message.
  set +e
  out="$("$OKFCTL" lint mykb --semantic 2>&1)"
  rc=$?
  set -e
  [ "$rc" -ne 0 ] || fail "semantic: lint --semantic without an index unexpectedly exited 0"
  assert_contains "$out" "okfctl-search index build" "semantic: missing-index error names the fix"
  rm -rf mykb
  echo "  semantic-search workflow OK"
}

run_workflows() {
  local w
  w="$(mktemp -d)"
  ( cd "$w" && workflow_authoring )
  ( cd "$w" && workflow_curation_health )
  workflow_migrate_plan
  ( cd "$w" && workflow_semantic_search )
  rm -rf "$w"
}

# workflow_audit REPO_ROOT: run auditing-okfctl's script on a made-up agent
# environment against the installed release. Both controls: the clean
# environment exits 0 with no findings, and the dirty one exits 1 with exactly
# the planted findings (raw reads, a missing MCP server, a fabricated command,
# an unknown flag). A non-bundle directory and an empty one must not be
# reported as bundles, since validate passes on both.
workflow_audit() {
  local repo_root="$1" audit w out rc
  audit="$repo_root/skills/auditing-okfctl/scripts/audit-okfctl.sh"
  info "auditing-okfctl: audit-okfctl.sh on a clean and a dirty agent environment"
  w="$(mktemp -d)"
  "$OKFCTL" bundle init "$w/repos/kb" >/dev/null 2>&1 || fail "audit: bundle init"
  "$OKFCTL" node new wine/oak --type Concept --title Oak --bundle "$w/repos/kb" >/dev/null 2>&1 || fail "audit: node new"
  mkdir -p "$w/repos/wiki" "$w/repos/empty" "$w/repos/notes" "$w/clean" "$w/dirty"
  printf 'okf_version: 0.2\n' > "$w/repos/wiki/.okf"
  printf '# Notes\n' > "$w/repos/notes/README.md"
  printf '{"mcpServers": {"kb": {"command": "okfctl", "args": ["mcp", "serve", "%s"]}}}\n' "$w/repos/kb" > "$w/mcp.json"
  # shellcheck disable=SC2016  # literal Markdown — no expansion intended
  printf 'Count nodes with `okfctl bundle info repos/kb`.\n\n```sh\nokfctl lint --strict repos/kb\n```\n' > "$w/clean/AGENTS.md"
  # shellcheck disable=SC2016
  printf 'Count nodes with `find repos/kb -name "*.md" | wc -l`.\n\n```sh\nokfctl frobnicate repos/kb\nokfctl lint --frobnicate repos/kb\n```\n' > "$w/dirty/AGENTS.md"
  printf 'print(open("repos/kb/index.md").read())\n' > "$w/dirty/count.py"

  set +e
  out="$(cd "$w" && bash "$audit" --roots repos --env clean --mcp-config mcp.json 2>&1)"
  rc=$?
  set -e
  case "$out" in *"findings: 1"*) : ;; *) fail "audit: clean env: want exactly the wiki MCP finding, got: $out" ;; esac
  [ "$rc" -eq 1 ] || fail "audit: clean env with one finding exited $rc, want 1"
  assert_contains "$out" "repos/kb  okf_version: 0.3 (declared in index.md)  mcp: yes" "audit: index.md bundle found, MCP seen"
  assert_contains "$out" "repos/wiki  okf_version: 0.2 (declared in .okf)  mcp: no" "audit: .okf bundle found"
  case "$out" in *repos/empty*|*repos/notes*) fail "audit: a directory with no bundle marker was reported as a bundle: $out" ;; esac

  set +e
  out="$(cd "$w" && bash "$audit" --env clean 2>&1)"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || fail "audit: clean env (no roots) exited $rc, want 0: $out"
  assert_contains "$out" "findings: 0" "audit: clean env has no findings"

  set +e
  out="$(cd "$w" && bash "$audit" --roots repos --env dirty 2>&1)"
  rc=$?
  set -e
  [ "$rc" -eq 1 ] || fail "audit: dirty env exited $rc, want 1: $out"
  assert_contains "$out" "findings: 4" "audit: dirty env finding count"
  assert_contains "$out" "dirty/AGENTS.md:1" "audit: find | wc over a bundle"
  assert_contains "$out" "dirty/count.py:1" "audit: open() of index.md"
  # shellcheck disable=SC2016  # literal backticks in the expected output
  assert_contains "$out" '`okfctl frobnicate` is not a command' "audit: fabricated command"
  # shellcheck disable=SC2016
  assert_contains "$out" '`--frobnicate` is not a flag of `okfctl lint`' "audit: unknown flag"

  # A bundle path matches only as a whole config value: serving prefix/kb2
  # does not serve prefix/kb, and a relative path is not resolved.
  "$OKFCTL" bundle init "$w/prefix/kb" >/dev/null 2>&1 || fail "audit: bundle init prefix/kb"
  "$OKFCTL" bundle init "$w/prefix/kb2" >/dev/null 2>&1 || fail "audit: bundle init prefix/kb2"
  printf '{"mcpServers": {"kb2": {"command": "okfctl", "args": ["mcp", "serve", "%s"]}, "rel": {"command": "okfctl", "args": ["mcp", "serve", "prefix/kb"]}}}\n' "$w/prefix/kb2" > "$w/mcp-prefix.json"
  set +e
  out="$(cd "$w" && bash "$audit" --roots prefix --mcp-config mcp-prefix.json 2>&1)"
  rc=$?
  set -e
  [ "$rc" -eq 1 ] || fail "audit: prefix env exited $rc, want 1: $out"
  assert_contains "$out" "prefix/kb  okf_version: 0.3 (declared in index.md)  mcp: no" "audit: kb2 entry does not serve kb"
  assert_contains "$out" "prefix/kb2  okf_version: 0.3 (declared in index.md)  mcp: yes" "audit: kb2 entry serves kb2"
  assert_contains "$out" "findings: 1" "audit: prefix env finding count"

  # An index.md with frontmatter but no okf_version (a static-site docs page)
  # is only a possible bundle: listed apart, never given an MCP finding. A
  # declared bundle beside it still is one. --exclude drops a directory from
  # discovery and from the environment walk alike.
  mkdir -p "$w/site/docs/guide" "$w/site/fixtures/kb" "$w/site-env/skip"
  printf -- '---\ntitle: Guide\nsidebar_position: 2\n---\n\n# Guide\n' > "$w/site/docs/guide/index.md"
  printf -- '---\nokf_version: "0.3"\n---\n\n# Fixture\n' > "$w/site/fixtures/kb/index.md"
  printf '{"mcpServers": {}}\n' > "$w/mcp-empty.json"
  # shellcheck disable=SC2016
  printf 'Count with `find site/fixtures/kb -name \"*.md\" | wc -l`.\n' > "$w/site-env/skip/AGENTS.md"
  set +e
  out="$(cd "$w" && bash "$audit" --roots site --mcp-config mcp-empty.json 2>&1)"
  rc=$?
  set -e
  [ "$rc" -eq 1 ] || fail "audit: possible-bundle env exited $rc, want 1: $out"
  assert_contains "$out" "possible bundles (index.md has frontmatter, no okf_version declared; not audited):" "audit: possible tier listed"
  assert_contains "$out" "  $w/site/docs/guide" "audit: frontmatter-only index.md is a possible bundle"
  assert_contains "$out" "site/fixtures/kb  okf_version: 0.3 (declared in index.md)  mcp: no" "audit: declared bundle still found"
  assert_contains "$out" "findings: 1" "audit: no MCP finding for a possible bundle"
  case "$out" in *"site/docs/guide  okf_version"*) fail "audit: a possible bundle was listed as a bundle: $out" ;; esac
  set +e
  out="$(cd "$w" && bash "$audit" --roots site --exclude site/fixtures --env site-env --exclude site-env/skip --mcp-config mcp-empty.json 2>&1)"
  rc=$?
  set -e
  [ "$rc" -eq 0 ] || fail "audit: --exclude env exited $rc, want 0: $out"
  assert_contains "$out" "findings: 0" "audit: --exclude drops the bundle and the env file"
  case "$out" in *site/fixtures*|*site-env/skip*) fail "audit: an --exclude directory was still audited: $out" ;; esac

  # An unreadable directory under --roots or --env is one note at the end, not
  # find's error text. Root reads everything, so this half needs a normal user.
  if [ "$(id -u)" -ne 0 ]; then
    mkdir -p "$w/locked-env/sealed" "$w/locked-roots/sealed"
    chmod 000 "$w/locked-env/sealed" "$w/locked-roots/sealed"
    set +e
    out="$(cd "$w" && bash "$audit" --roots locked-roots --env locked-env 2>&1)"
    rc=$?
    set -e
    chmod 755 "$w/locked-env/sealed" "$w/locked-roots/sealed"
    [ "$rc" -eq 0 ] || fail "audit: unreadable-path env exited $rc, want 0: $out"
    assert_contains "$out" "note: skipped 2 unreadable path(s), first: $w/locked-" "audit: unreadable paths become one note"
    case "$out" in *"Permission denied"*|*"find:"*) fail "audit: find's error text leaked into the report: $out" ;; esac
  fi

  # Cost guard: okfctl is asked about each command and flag once, however many
  # files name them. A wrapper counts the calls; 20 files and 200 files naming
  # the same commands and flags must cost the same number of okfctl runs (the
  # old per-line, per-flag spawning made 200 real files take over a minute).
  local n calls20 calls200 real
  real="$(command -v "$OKFCTL")"
  printf '#!/usr/bin/env bash\necho x >> "%s"\nexec "%s" "$@"\n' "$w/calls" "$real" > "$w/okfctl-counting"
  chmod +x "$w/okfctl-counting"
  for n in 20 200; do
    mkdir -p "$w/cost$n"
    i=0
    while [ "$i" -lt "$n" ]; do
      # shellcheck disable=SC2016
      printf 'Run `okfctl lint --strict <dir>` and `okfctl node list --bundle <dir>`.\n\n```sh\nokfctl search --limit 5 oak <dir>\nokfctl frobnicate <dir>\n```\n' > "$w/cost$n/skill$i.md"
      i=$((i + 1))
    done
    : > "$w/calls"
    set +e
    out="$(cd "$w" && OKFCTL="$w/okfctl-counting" bash "$audit" --env "cost$n" 2>&1)"
    set -e
    assert_contains "$out" "findings: $n" "audit: cost$n finds the fabricated command in every file"
    if [ "$n" -eq 20 ]; then calls20="$(grep -c . "$w/calls")"; else calls200="$(grep -c . "$w/calls")"; fi
  done
  [ "$calls20" -eq "$calls200" ] || fail "audit: okfctl ran $calls20 times for 20 files but $calls200 for 200; a lookup is not cached"
  echo "  audit cost: $calls200 okfctl runs for 200 files (same as 20)"

  rm -rf "$w"
  echo "  auditing-okfctl workflow OK"
}

# ---------------------------------------------------------------------------
# 3. Self-test (negative control)
# ---------------------------------------------------------------------------
# Prove the sweep CAN fail: plant a bogus command into a scratch copy of the
# skills, assert the sweep goes RED; then confirm the pristine copy sweeps
# GREEN. A green-only run proves nothing — a job that cannot fail is decoration.
self_test() {
  local repo_root="$1"
  local scratch
  scratch="$(mktemp -d)"
  cp -R "$repo_root/skills" "$scratch/skills"

  # Green baseline: the pristine copy sweeps clean against the installed binary.
  if ! sweep_skills "$scratch/skills"; then
    rm -rf "$scratch"
    fail "self-test: pristine skills did not sweep green"
  fi

  # Plant a bogus command; the sweep MUST go red.
  # shellcheck disable=SC2016  # literal command text — no expansion intended
  printf '\n```sh\n$ okfctl node lst --bundle mykb\n```\n' \
    >> "$scratch/skills/okf-authoring/SKILL.md"
  if sweep_skills "$scratch/skills" >/dev/null 2>&1; then
    rm -rf "$scratch"
    fail "self-test: sweep did NOT go red on a bogus command (okfctl node lst)"
  fi

  rm -rf "$scratch"
  echo "self-test OK: the sweep catches a bogus documented command"

  router_self_test "$repo_root"
}

# router_self_test REPO_ROOT: the router sweep's negative control. The pristine
# router skills sweep green; then each planted defect, one at a time, must turn
# it red: a fabricated command in inline code (where using-okfctl's table
# lives), a fabricated subcommand in a fenced block, an unknown flag, and a
# hidden legacy flag (lint's --json, which --format json replaced).
router_self_test() {
  local repo_root="$1" scratch plant
  scratch="$(mktemp -d)"
  cp -R "$repo_root/skills" "$scratch/pristine"
  if ! sweep_router_skills "$scratch/pristine"; then
    rm -rf "$scratch"
    fail "self-test: pristine router skills did not sweep green"
  fi
  # shellcheck disable=SC2016  # literal command text — no expansion intended
  for plant in \
    '| Fabricated task | `okfctl frobnicate <dir>` | |' \
    $'```sh\n$ okfctl node frobnicate --bundle mykb\n```' \
    '| Fabricated flag | `okfctl lint --frobnicate <dir>` | |' \
    '| Legacy flag | `okfctl lint --json <dir>` | |'; do
    rm -rf "$scratch/planted"
    cp -R "$scratch/pristine" "$scratch/planted"
    printf '\n%s\n' "$plant" >> "$scratch/planted/using-okfctl/SKILL.md"
    if sweep_router_skills "$scratch/planted" >/dev/null 2>&1; then
      rm -rf "$scratch"
      fail "self-test: router sweep did NOT go red on: $plant"
    fi
  done
  rm -rf "$scratch"
  echo "self-test OK: the router sweep catches a fabricated command, subcommand, flag, and a hidden flag"
}

# ---------------------------------------------------------------------------
main() {
  local repo_root
  repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

  if [ "${1:-}" = "--self-test" ]; then
    self_test "$repo_root"
    return 0
  fi

  info "okfctl:        $("$OKFCTL" version 2>&1 || echo '(version failed)')"
  info "okfctl-search: $("$OKFCTL_SEARCH" --help >/dev/null 2>&1 && echo present || echo MISSING)"

  # The negative control runs first, every time, so the guard can never rot into
  # a silent no-op that green-lights real drift.
  info "negative control (self-test)"
  self_test "$repo_root"

  info "existence sweep — every documented subcommand resolves"
  if sweep_skills "$repo_root/skills"; then
    echo "  existence sweep OK"
  else
    fail "existence sweep found a documented command the shipped CLI does not have"
  fi

  info "router sweep — every command and flag using-okfctl and auditing-okfctl name resolves"
  if sweep_router_skills "$repo_root/skills"; then
    echo "  router sweep OK"
  else
    fail "router sweep found a command or flag the shipped CLI does not have (or hides)"
  fi

  info "workflow runs"
  run_workflows
  workflow_audit "$repo_root"

  echo "ALL SKILL-COMMAND CONTRACT CHECKS PASSED"
}

main "$@"
