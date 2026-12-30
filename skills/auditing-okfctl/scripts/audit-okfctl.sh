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

# audit-okfctl.sh: a read-only audit of how an agent environment uses okfctl.
# The auditing-okfctl skill explains each check and each fix.
#
# It writes nothing outside its own temporary directory. It reads a bundle's
# files in one place only: the first line of a candidate's root index.md, to
# see whether it opens frontmatter. Every other bundle read goes through okfctl.
#
# Usage:
#   audit-okfctl.sh [--roots DIR]... [--env PATH]... [--mcp-config FILE]...
#                   [--skills-dir DIR]... [--release-skills DIR]
#                   [--exclude DIR]...
#
#   --roots DIR           look for bundles under DIR (repeatable)
#   --env PATH            a file or directory the agent reads: skills,
#                         instructions, scripts (repeatable)
#   --mcp-config FILE     an MCP config file the agent loads (repeatable)
#   --skills-dir DIR      a directory okfctl's skills should be installed in
#                         (repeatable)
#   --release-skills DIR  compare installed skills with DIR/<skill>/SKILL.md
#                         instead of downloading the installed release's copy
#   --exclude DIR         skip DIR and everything under it, in --roots and
#                         --env alike (repeatable)
#
# Exit status: 0 with no findings, 1 with findings, 2 on a usage error.

set -uo pipefail

OKFCTL="${OKFCTL:-okfctl}"
OKFCTL_SEARCH="${OKFCTL_SEARCH:-okfctl-search}"
OKFCTL_SKILLS=(using-okfctl auditing-okfctl okf-authoring okf-curation-health okf-migrate-plan okf-semantic-search)
RELEASE_URL="https://raw.githubusercontent.com/cwest/okfctl"

roots=() envs=() mcps=() skilldirs=() excludes=() release_skills=""

usage() {
  sed -n '/^# Usage:/,/^# Exit status/p' "$0" | sed 's/^# \{0,1\}//' >&2
  exit 2
}

# abspath PATH: PATH made absolute, so --exclude matches what find prints.
abspath() {
  local p="${1%/}"
  [ -n "$p" ] || p="/"
  if [ -d "$p" ]; then (cd "$p" && pwd)
  elif [ -d "$(dirname "$p")" ]; then echo "$(cd "$(dirname "$p")" && pwd)/$(basename "$p")"
  else echo "$p"
  fi
}

while [ $# -gt 0 ]; do
  case "$1" in
    --roots|--env|--mcp-config|--skills-dir|--release-skills|--exclude)
      [ $# -ge 2 ] || usage
      case "$1" in
        --roots) roots+=("$(abspath "$2")") ;;
        --env) envs+=("$(abspath "$2")") ;;
        --mcp-config) mcps+=("$2") ;;
        --skills-dir) skilldirs+=("$2") ;;
        --release-skills) release_skills="$2" ;;
        --exclude) excludes+=("$(abspath "$2")") ;;
      esac
      shift 2 ;;
    -h|--help) usage ;;
    *) echo "audit-okfctl: unknown argument: $1" >&2; usage ;;
  esac
done

tmp="$(mktemp -d "${TMPDIR:-/tmp}/audit-okfctl.XXXXXX")" || exit 2
trap 'rm -rf "$tmp"' EXIT
findings="$tmp/findings"
errs="$tmp/errors"
: > "$findings"
: > "$errs"

# finding WHERE PROBLEM FIX
finding() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" >> "$findings"; }

# walk DIR: print every regular file under DIR that could be something an
# agent reads, one per line. It skips version-control, package, virtualenv,
# build-cache, and temp directories (none of them hold instructions, and
# together they can hold millions of files), each --exclude directory, and
# files of 1 MiB or more. find's errors go to $errs, so an unreadable directory
# becomes one note at the end instead of noise in the report.
PRUNE_NAMES=(.git .hg .svn .venv venv .tox .cache .npm .yarn .pnpm-store .cargo .rustup .gradle .m2
  .terraform .next node_modules __pycache__ site-packages vendor cache caches Caches tmp temp)
walk() {
  local d="${1%/}" n x args=()
  [ -n "$d" ] || d="/"
  for n in "${PRUNE_NAMES[@]}"; do args+=(-name "$n" -o); done
  args+=(-path '*/pkg/mod')
  for x in "${excludes[@]+"${excludes[@]}"}"; do args+=(-o -path "$x"); done
  LC_ALL=C find "$d" \( -type d \( "${args[@]}" \) ! -path "$d" -prune \) -o -type f -size -1024k -print 2>> "$errs"
}

# excluded PATH: true when PATH is an --exclude directory or under one.
excluded() {
  local x
  for x in "${excludes[@]+"${excludes[@]}"}"; do
    case "$1" in "$x"|"$x"/*) return 0 ;; esac
  done
  return 1
}

# ---------------------------------------------------------------------------
# 0. okfctl itself
# ---------------------------------------------------------------------------
version=""
if command -v "$OKFCTL" >/dev/null 2>&1; then
  version="$("$OKFCTL" version 2>/dev/null | awk '{print $2}')"
  version="${version#v}"
else
  finding "PATH" "okfctl is not installed" "brew install cwest/tap/okfctl"
fi
echo "okfctl: ${version:-not installed}"

# ---------------------------------------------------------------------------
# 1. Bundles, and which ones have an MCP server
# ---------------------------------------------------------------------------
# A directory is a bundle when `okfctl bundle info` says it declares an
# okf_version (in its root index.md or a .okf file). A directory whose root
# index.md opens frontmatter but declares no version is only a possible
# bundle: OKF v0.3 §8.1 allows that, but so does a static-site generator's
# docs folder, so the audit lists it and checks nothing else about it.
# `okfctl validate` can't answer either question: it passes on an empty
# directory.
#
# classify DIR sets $cls to "bundle", "possible", or "" and $decl to the
# okf_version line bundle info prints.
classify() {
  local first
  cls="" decl=""
  if [ -n "$version" ]; then
    decl="$("$OKFCTL" bundle info "$1" 2>/dev/null | sed -n 's/^okf_version: //p')"
    case "$decl" in *"declared in"*) cls="bundle"; return ;; esac
  fi
  first="$(head -n 1 "$1/index.md" 2>/dev/null | tr -d '\r')"
  [ "$first" = "---" ] && cls="possible"
}

# under PATH DIR...: true when PATH is one of DIR... or inside one.
under() {
  local p="$1" d
  shift
  for d in "$@"; do
    case "$p" in "$d"|"$d"/*) return 0 ;; esac
  done
  return 1
}

bundles=() decls=() possibles=()
if [ ${#roots[@]} -gt 0 ]; then
  for r in "${roots[@]}"; do
    [ -d "$r" ] || finding "$r" "--roots directory does not exist" "pass a directory that exists"
  done
  while IFS= read -r d; do
    excluded "$d" && continue
    # Only the topmost root counts; a bundle's subdirectories are part of it.
    under "$d" "${bundles[@]+"${bundles[@]}"}" && continue
    classify "$d"
    case "$cls" in
      bundle) bundles+=("$d"); decls+=("$decl") ;;
      possible) under "$d" "${possibles[@]+"${possibles[@]}"}" || possibles+=("$d") ;;
    esac
  done < <(
    for r in "${roots[@]}"; do
      [ -d "$r" ] || continue
      r="${r%/}"
      xargs=()
      for x in "${excludes[@]+"${excludes[@]}"}"; do xargs+=(-o -path "$x"); done
      LC_ALL=C find "$r" \( -type d \( -name node_modules -o -name '.?*' "${xargs[@]+"${xargs[@]}"}" \) ! -path "$r" -prune \) -o \
        -type f \( -name index.md -o -name .okf \) -print 2>> "$errs"
    done | sed 's|/[^/]*$||' | sort -u
  )
fi

# config_values FILE prints each value in an MCP config on its own line: every
# quoted string with its quotes removed, and every bare word between JSON, YAML,
# or TOML punctuation. A bundle path matches only as a whole value. A relative
# path depends on the client's working directory, so the audit can't resolve
# it, and the bundle shows as unserved until the config names it absolutely.
config_values() {
  grep -oE "\"[^\"]*\"|'[^']*'|[^][[:space:]\"',{}=]+" "$1" 2>/dev/null |
    sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"
}

echo "bundles:"
[ ${#bundles[@]} -gt 0 ] || echo "  (none found)"
i=0
for b in "${bundles[@]+"${bundles[@]}"}"; do
  decl="${decls[$i]}"
  i=$((i + 1))
  mcp="not checked"
  if [ ${#mcps[@]} -gt 0 ]; then
    mcp="no"
    for c in "${mcps[@]}"; do
      # A server for this bundle names okfctl, mcp serve, and the bundle path.
      # The path must be a whole value in the config, so /src/kb2 doesn't
      # count as serving /src/kb.
      if grep -qxF -e "$b" -e "$b/" <<< "$(config_values "$c")" && grep -q 'okfctl' "$c" && grep -q 'serve' "$c"; then
        mcp="yes"
      fi
    done
    [ "$mcp" = "yes" ] || finding "$b" "no okfctl MCP server serves this bundle by its absolute path" \
      "add {\"command\": \"okfctl\", \"args\": [\"mcp\", \"serve\", \"$b\"]} to the agent's MCP config"
  fi
  echo "  $b  okf_version: ${decl:-unknown}  mcp: $mcp"
done
if [ ${#possibles[@]} -gt 0 ]; then
  echo "possible bundles (index.md has frontmatter, no okf_version declared; not audited):"
  for p in "${possibles[@]}"; do echo "  $p"; done
  echo "  (a real bundle should declare okf_version, OKF v0.3 §8.1; anything else, skip with --exclude <dir>)"
fi

# ---------------------------------------------------------------------------
# 2. okfctl's skills: installed, and the same as the installed release's
# ---------------------------------------------------------------------------
if [ ${#skilldirs[@]} -gt 0 ]; then
  for s in "${OKFCTL_SKILLS[@]}"; do
    ref="$tmp/release-$s.md"
    if [ -n "$release_skills" ]; then
      cp "$release_skills/$s/SKILL.md" "$ref" 2>/dev/null || : > "$ref"
    elif [ -n "$version" ]; then
      curl -fsSL "$RELEASE_URL/v$version/skills/$s/SKILL.md" -o "$ref" 2>/dev/null || : > "$ref"
    else
      : > "$ref"
    fi
    found=""
    for d in "${skilldirs[@]}"; do
      f="$d/$s/SKILL.md"
      [ -f "$f" ] || continue
      found=1
      if [ ! -s "$ref" ]; then
        echo "note: no release copy of $s to compare $f with (offline, or okfctl ${version:-?} predates the skill)"
      elif ! cmp -s "$ref" "$f"; then
        finding "$f" "differs from the $s skill okfctl ${version:-?} ships" \
          "replace it with skills/$s/SKILL.md from the v${version:-<version>} tag, or update it through your plugin client"
      fi
    done
    [ -n "$found" ] || finding "$s" "okfctl skill is not installed in any --skills-dir" \
      "install skills/$s from https://github.com/cwest/okfctl at the v${version:-<version>} tag"
  done
fi

# ---------------------------------------------------------------------------
# The files the agent reads. Checks 3 and 4 only look at a line that names
# okfctl, a reserved file, or a bundle path, so one batched grep narrows the
# walk to the files that have one. That keeps the audit to a few seconds on an
# environment of tens of thousands of files. okfctl's own skills are left out
# (step 2 and okfctl's CI cover those), and so are logs and transcripts, which
# record what ran rather than tell an agent what to run.
# ---------------------------------------------------------------------------
patterns="$tmp/patterns"
{
  echo "index.md"
  echo "log.md"
  for b in "${bundles[@]+"${bundles[@]}"}"; do
    echo "$b"
    # parent/name catches a relative reference to the same bundle
    echo "$b" | awk -F/ 'NF >= 2 && $(NF-1) != "" { print $(NF-1) "/" $NF }'
  done
} > "$patterns"
{ cat "$patterns"; echo "okfctl"; } > "$tmp/prefilter"

skills_re="/($(IFS='|'; echo "${OKFCTL_SKILLS[*]}"))/"
envlist="$tmp/envfiles"
candidates="$tmp/candidates"
: > "$envlist"
: > "$candidates"
files=()
if [ ${#envs[@]} -gt 0 ]; then
  for e in "${envs[@]}"; do
    if [ -f "$e" ]; then echo "$e"
    elif [ -d "$e" ]; then walk "$e"
    else finding "$e" "--env path does not exist" "pass a file or directory that exists"
    fi
  done | grep -vE -e "$skills_re" -e '\.(log|jsonl)$' | sort -u > "$envlist"
  if [ -s "$envlist" ]; then
    tr '\n' '\0' < "$envlist" | xargs -0 grep -lIF -f "$tmp/prefilter" -- 2>> "$errs" > "$candidates.all"
    while IFS= read -r f; do
      excluded "$f" || { files+=("$f"); printf '%s\0' "$f" >> "$candidates"; }
    done < "$candidates.all"
  fi
fi

# ---------------------------------------------------------------------------
# 3. Raw bundle access: code that names a bundle path (or a reserved file)
# next to a read or write verb, with no okfctl on it.
# ---------------------------------------------------------------------------
# One awk pass over every candidate file. The code in a Markdown file is its
# fenced blocks and `inline code`, one inline span at a time, so prose that
# only describes a file ("rm won't delete index.md") is left alone. In any
# other file every line is code. Each hit prints as a finding line.
verb_re='(^|[^[:alnum:]_.-])(cat|less|head|tail|grep|rg|sed|awk|find|yq|wc|ls|mv|cp|rm|touch|tee)([^[:alnum:]_-]|$)|git (show|log|grep)|open\(|read_text|write_text|readFile|writeFile|>>'

if [ ${#files[@]} -gt 0 ]; then
  # shellcheck disable=SC2016  # awk program, not shell
  xargs -0 env VERB_RE="$verb_re" PATTERNS="$patterns" awk '
    BEGIN {
      re = ENVIRON["VERB_RE"]
      while ((getline p < ENVIRON["PATTERNS"]) > 0) if (p != "") pats[++np] = p
    }
    function fix(text,   w) {
      if (index(text, ">>")) return "okfctl log append --message \"<text>\" <bundle> for log.md, okfctl node edit <path> --body-file - --bundle <bundle> for a node"
      if (text ~ /git (show|log|grep)/) return "okfctl log show <bundle> for history; okfctl has no command to read a node at an old revision, so file that gap at https://github.com/cwest/okfctl/issues"
      match(text, re)
      w = substr(text, RSTART, RLENGTH)
      gsub(/[^[:alnum:]_(]/, "", w)
      if (w ~ /^(cat|less|head|tail|open\(|read_text|readFile)$/) return "okfctl node show <path> --bundle <bundle> (MCP: okf_node)"
      if (w ~ /^(grep|rg)$/) return "okfctl search <query> <bundle> (MCP: okf_search)"
      if (w ~ /^(find|ls|wc)$/) return "okfctl node list --bundle <bundle>, or okfctl bundle info <bundle> for counts (MCP: okf_stats)"
      if (w == "mv") return "okfctl node mv <old> <new> --bundle <bundle>"
      if (w == "rm") return "okfctl node rm <path> --bundle <bundle>"
      if (w ~ /^(cp|touch)$/) return "okfctl node new <path> --type <type> --bundle <bundle>"
      return "okfctl node edit <path> --set <key>=<value> --bundle <bundle>, or --body-file - for the body"
    }
    function check(text,   i, hit, shown) {
      if (index(text, "okfctl")) return
      hit = 0
      for (i = 1; i <= np; i++) if (index(text, pats[i])) { hit = 1; break }
      if (!hit || text !~ re) return
      shown = text
      gsub(/\t/, " ", shown)
      sub(/^[[:space:]]+/, "", shown)
      printf "%s:%d\ttouches bundle files without okfctl: %s\t%s\n", FILENAME, FNR, substr(shown, 1, 120), fix(text)
    }
    FNR == 1 { md = (FILENAME ~ /\.(md|markdown|mdx)$/); infence = 0 }
    {
      if (!md) { check($0); next }
      if ($0 ~ /^[[:space:]]*(```|~~~)/) { infence = !infence; next }
      if (infence) { check($0); next }
      line = $0
      while (match(line, /`[^`]+`/)) {
        check(substr(line, RSTART + 1, RLENGTH - 2))
        line = substr(line, RSTART + RLENGTH)
      }
    }
  ' < "$candidates" >> "$findings"
fi

# ---------------------------------------------------------------------------
# 4. Stale references: each okfctl command and flag the files name must
# resolve in the installed binary.
# ---------------------------------------------------------------------------
# Invocations come from code only: fenced blocks and `inline code` in
# Markdown, every line in any other file. Output: FILE:LINE<TAB>invocation.
extract() {
  # shellcheck disable=SC2016  # awk program, not shell
  xargs -0 awk '
    function emit(s,   n, i, seg, segs) {
      n = split(s, segs, /\||&&|;|\$\(/)
      for (i = 1; i <= n; i++) {
        seg = segs[i]
        sub(/^[[:space:]]*(\$[[:space:]]+)?/, "", seg)
        while (seg ~ /^[A-Z_][A-Z0-9_]*=[^ ]* /) sub(/^[^ ]+ /, "", seg)
        if (seg ~ /^okfctl(-search)?[[:space:]]/) print FILENAME ":" FNR "\t" seg
      }
    }
    FNR == 1 { md = (FILENAME ~ /\.(md|markdown|mdx)$/); infence = 0 }
    {
      if (!md) { emit($0); next }
      if ($0 ~ /^[[:space:]]*(```|~~~)/) { infence = !infence; next }
      if (infence) { emit($0); next }
      line = $0
      while (match(line, /`[^`]+`/)) {
        emit(substr(line, RSTART + 1, RLENGTH - 2))
        line = substr(line, RSTART + RLENGTH)
      }
    }
  ' < "$candidates"
}

# Each answer okfctl gives is cached, so a command's --help runs once and a
# flag is checked once per command, however many files name them. bash 3.2
# (the macOS default) has no associative arrays, so an answer lives in a
# variable named for its key: ckey KEY sets $ck to that name.
ckey() {
  local k="$1"
  k="${k//_/_u}"
  k="${k//-/_h}"
  k="${k// /_s}"
  ck="C_${k//[^A-Za-z0-9_]/_x}"
}

# help_text BIN PROG WORD...: set $help to PROG WORD... --help (stdout and
# stderr) and $help_rc to its exit status.
help_text() {
  local bin="$1" prog="$2" out rc
  shift 2
  ckey "H $bin $*"
  if [ -z "${!ck:-}" ]; then
    out="$("$prog" "$@" --help 2>&1)"
    rc=$?
    printf -v "$ck" '%s|%s' "$rc" "$out"
  fi
  help="${!ck}"
  help_rc="${help%%|*}"
  help="${help#*|}"
}

# flag_state BIN PROG FLAG WORD...: set $fstate to "ok", "unknown" (okfctl
# rejects it), or "hidden" (it parses but --help doesn't list it).
flag_state() {
  local bin="$1" prog="$2" flag="$3" fk ferr re
  shift 3
  ckey "F $bin $* $flag"
  fk="$ck"
  if [ -z "${!fk:-}" ]; then
    # An unknown flag is a parse error even with --help; a known one isn't.
    ferr="$("$prog" "$@" "$flag=x" --help 2>&1 >/dev/null || true)"
    if [[ "$ferr" == *"unknown flag"* ]]; then
      printf -v "$fk" '%s' unknown
    else
      help_text "$bin" "$prog" "$@"
      re="(^|[[:space:],])$flag([[:space:]=[]|$)"
      if [[ "$help" =~ $re ]]; then printf -v "$fk" '%s' ok; else printf -v "$fk" '%s' hidden; fi
    fi
  fi
  fstate="${!fk}"
}

# `--help` exit status alone can't tell whether a command exists: an unknown
# word after a group prints the group's help and exits 0. The Usage line can:
# it names the full path of a real command, and a group's own Usage line ends
# in "[command]".
if [ -n "$version" ] && [ ${#files[@]} -gt 0 ]; then
  while IFS=$'\t' read -r where inv; do
    read -ra words <<< "$inv"
    bin="${words[0]}"
    prog="$OKFCTL"; [ "$bin" = "okfctl-search" ] && prog="$OKFCTL_SEARCH"
    w1="" w2=""
    [[ "${words[1]:-}" =~ ^[a-z][a-z-]*$ ]] && w1="${words[1]}"
    [ -n "$w1" ] && [[ "${words[2]:-}" =~ ^[a-z][a-z-]*$ ]] && w2="${words[2]}"
    path="$bin"
    if [ -n "$w1" ]; then
      help_text "$bin" "$prog" "$w1"
      if [ "$help_rc" != 0 ] || [[ "$help" != *"$bin $w1"* ]]; then
        if [ "$bin" = "okfctl" ] && command -v "okfctl-$w1" >/dev/null 2>&1; then
          continue # a plugin on PATH: okfctl runs okfctl-<name> for it
        fi
        finding "$where" "\`$bin $w1\` is not a command in okfctl $version" "find its current name in \`$bin --help\` (or install the okfctl-$w1 plugin, if it is one)"
        continue
      fi
      path="$bin $w1"
      # A leaf's second word is an argument (lint mykb). A group's second
      # word has to be one of its subcommands.
      if [ -n "$w2" ] && [[ "$help" == *"$bin $w1 [command]"* ]]; then
        help_text "$bin" "$prog" "$w1" "$w2"
        if [ "$help_rc" != 0 ] || [[ "$help" != *"$bin $w1 $w2"* ]]; then
          finding "$where" "\`$bin $w1 $w2\` is not a command in okfctl $version" "find its current name in \`$bin $w1 --help\`"
          continue
        fi
        path="$bin $w1 $w2"
      fi
    fi
    read -ra cmdwords <<< "${path#"$bin"}"
    for tok in "${words[@]}"; do
      [[ "$tok" =~ ^--[a-z][a-z0-9-]*(=.*)?$ ]] || continue
      flag="${tok%%=*}"
      [ "$flag" = "--help" ] && continue
      flag_state "$bin" "$prog" "$flag" "${cmdwords[@]+"${cmdwords[@]}"}"
      case "$fstate" in
        unknown) finding "$where" "\`$flag\` is not a flag of \`$path\` in okfctl $version" "see \`$path --help\` for the current flag" ;;
        # okfctl keeps a renamed or replaced flag working but hides it from
        # --help: it still parses, so the instruction works today and breaks
        # when the old name is removed.
        hidden) finding "$where" "\`$flag\` is hidden from \`$path --help\` in okfctl $version (a deprecated or legacy name)" "use the flag \`$path --help\` lists in its place" ;;
      esac
    done
  done < <(extract)
fi

# ---------------------------------------------------------------------------
# 5. Findings
# ---------------------------------------------------------------------------
# A path the audit couldn't read (a directory without permission, say) is one
# note, not a finding: it's outside what the agent can read too.
if [ -s "$errs" ]; then
  nerr="$(grep -c . "$errs")"
  # LC_ALL=C makes GNU find quote a path in ASCII ('path' or `path'); drop the quotes.
  first="$(head -n 1 "$errs" | sed -e 's/^[a-z]*: //' -e 's/: [^:]*$//' | tr -d "'\140")"
  echo "note: skipped $nerr unreadable path(s), first: $first"
fi
sort -u "$findings" -o "$findings"
n="$(grep -c . "$findings")"
echo "findings: $n"
awk -F'\t' '{ printf "F%d %s\n   problem: %s\n   fix: %s\n", NR, $1, $2, $3 }' "$findings"
[ "$n" -eq 0 ]
