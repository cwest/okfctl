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
#
#   --roots DIR           look for bundles under DIR (repeatable)
#   --env PATH            a file or directory the agent reads: skills,
#                         instructions, scripts (repeatable)
#   --mcp-config FILE     an MCP config file the agent loads (repeatable)
#   --skills-dir DIR      a directory okfctl's skills should be installed in
#                         (repeatable)
#   --release-skills DIR  compare installed skills with DIR/<skill>/SKILL.md
#                         instead of downloading the installed release's copy
#
# Exit status: 0 with no findings, 1 with findings, 2 on a usage error.

set -uo pipefail

OKFCTL="${OKFCTL:-okfctl}"
OKFCTL_SEARCH="${OKFCTL_SEARCH:-okfctl-search}"
OKFCTL_SKILLS=(using-okfctl auditing-okfctl okf-authoring okf-curation-health okf-migrate-plan okf-semantic-search)
RELEASE_URL="https://raw.githubusercontent.com/cwest/okfctl"

roots=() envs=() mcps=() skilldirs=() release_skills=""

usage() {
  sed -n '/^# Usage:/,/^# Exit status/p' "$0" | sed 's/^# \{0,1\}//' >&2
  exit 2
}

while [ $# -gt 0 ]; do
  case "$1" in
    --roots|--env|--mcp-config|--skills-dir|--release-skills)
      [ $# -ge 2 ] || usage
      case "$1" in
        --roots) if [ -d "$2" ]; then roots+=("$(cd "$2" && pwd)"); else roots+=("$2"); fi ;;
        --env) envs+=("$2") ;;
        --mcp-config) mcps+=("$2") ;;
        --skills-dir) skilldirs+=("$2") ;;
        --release-skills) release_skills="$2" ;;
      esac
      shift 2 ;;
    -h|--help) usage ;;
    *) echo "audit-okfctl: unknown argument: $1" >&2; usage ;;
  esac
done

tmp="$(mktemp -d "${TMPDIR:-/tmp}/audit-okfctl.XXXXXX")" || exit 2
trap 'rm -rf "$tmp"' EXIT
findings="$tmp/findings"
: > "$findings"

# finding WHERE PROBLEM FIX
finding() { printf '%s\t%s\t%s\n' "$1" "$2" "$3" >> "$findings"; }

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
# A directory is a bundle root when its root index.md opens frontmatter, or
# when `okfctl bundle info` says it declares an okf_version. `okfctl validate`
# can't answer this: it passes on an empty directory.
is_bundle() {
  local first
  first="$(head -n 1 "$1/index.md" 2>/dev/null | tr -d '\r')"
  [ "$first" = "---" ] && return 0
  [ -n "$version" ] || return 1
  grep -q '^okf_version: .*declared in' <<< "$("$OKFCTL" bundle info "$1" 2>/dev/null)"
}

bundles=()
if [ ${#roots[@]} -gt 0 ]; then
  for r in "${roots[@]}"; do
    [ -d "$r" ] || finding "$r" "--roots directory does not exist" "pass a directory that exists"
  done
  while IFS= read -r d; do
    # Only the topmost root counts; a bundle's subdirectories are part of it.
    inside=""
    for b in "${bundles[@]+"${bundles[@]}"}"; do
      case "$d" in "$b"/*) inside=1 ;; esac
    done
    [ -z "$inside" ] && is_bundle "$d" && bundles+=("$d")
  done < <(
    for r in "${roots[@]}"; do
      [ -d "$r" ] || continue
      r="${r%/}"
      find "$r" \( -type d \( -name node_modules -o -name '.?*' \) ! -path "$r" -prune \) -o \
        -type f \( -name index.md -o -name .okf \) -print 2>/dev/null
    done | while IFS= read -r f; do dirname "$f"; done | sort -u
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
for b in "${bundles[@]+"${bundles[@]}"}"; do
  decl="$("$OKFCTL" bundle info "$b" 2>/dev/null | sed -n 's/^okf_version: //p')"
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
# The files the agent reads: text files only, minus okfctl's own skills (step 2
# and okfctl's CI cover those) and git internals.
# ---------------------------------------------------------------------------
files=()
if [ ${#envs[@]} -gt 0 ]; then
  while IFS= read -r f; do
    skip=""
    for s in "${OKFCTL_SKILLS[@]}"; do
      case "$f" in */"$s"/*) skip=1 ;; esac
    done
    [ -z "$skip" ] && grep -Iq . "$f" 2>/dev/null && files+=("$f")
  done < <(
    for e in "${envs[@]}"; do
      if [ -f "$e" ]; then echo "$e"
      elif [ -d "$e" ]; then find "$e" -type d -name .git -prune -o -type f -print 2>/dev/null
      else finding "$e" "--env path does not exist" "pass a file or directory that exists"
      fi
    done | sort -u
  )
fi

# ---------------------------------------------------------------------------
# 3. Raw bundle access: code that names a bundle path (or a reserved file)
# next to a read or write verb, with no okfctl on it.
# ---------------------------------------------------------------------------
# code_lines FILE: print LINE:TEXT for the code in FILE. In Markdown that is
# fenced blocks and `inline code`, one inline span per output line, so prose
# that only describes a file ("rm won't delete index.md") is left alone. In
# any other file it is every line.
code_lines() {
  awk '
    FNR == 1 { md = (FILENAME ~ /\.(md|markdown|mdx)$/); infence = 0 }
    {
      if (!md) { print FNR ":" $0; next }
      if ($0 ~ /^[[:space:]]*(```|~~~)/) { infence = !infence; next }
      if (infence) { print FNR ":" $0; next }
      line = $0
      while (match(line, /`[^`]+`/)) {
        print FNR ":" substr(line, RSTART + 1, RLENGTH - 2)
        line = substr(line, RSTART + RLENGTH)
      }
    }
  ' "$1"
}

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

verb_re='(^|[^[:alnum:]_.-])(cat|less|head|tail|grep|rg|sed|awk|find|yq|wc|ls|mv|cp|rm|touch|tee)([^[:alnum:]_-]|$)|git (show|log|grep)|open\(|read_text|write_text|readFile|writeFile|>>'

replacement() { # replacement LINE: the okfctl command that does what LINE does
  local l="$1" w
  case "$l" in
    *'>>'*) echo 'okfctl log append --message "<text>" <bundle> for log.md, okfctl node edit <path> --body-file - --bundle <bundle> for a node'; return ;;
    *"git show"*|*"git log"*|*"git grep"*)
      echo "okfctl log show <bundle> for history; okfctl has no command to read a node at an old revision, so file that gap at https://github.com/cwest/okfctl/issues"; return ;;
  esac
  w="$(printf '%s\n' "$l" | grep -oE "$verb_re" | head -n 1 | tr -cd '[:alnum:]_(')"
  case "$w" in
    cat|less|head|tail|open\(|read_text|readFile) echo "okfctl node show <path> --bundle <bundle> (MCP: okf_node)" ;;
    grep|rg) echo "okfctl search <query> <bundle> (MCP: okf_search)" ;;
    find|ls|wc) echo "okfctl node list --bundle <bundle>, or okfctl bundle info <bundle> for counts (MCP: okf_stats)" ;;
    mv) echo "okfctl node mv <old> <new> --bundle <bundle>" ;;
    rm) echo "okfctl node rm <path> --bundle <bundle>" ;;
    cp|touch) echo "okfctl node new <path> --type <type> --bundle <bundle>" ;;
    *) echo "okfctl node edit <path> --set <key>=<value> --bundle <bundle>, or --body-file - for the body" ;;
  esac
}

for f in "${files[@]+"${files[@]}"}"; do
  while IFS= read -r hit; do
    ln="${hit%%:*}"
    text="${hit#*:}"
    case "$text" in *okfctl*) continue ;; esac
    grep -qF -f "$patterns" <<< "$text" || continue
    grep -qE "$verb_re" <<< "$text" || continue
    shown="$(printf '%s' "$text" | sed 's/^[[:space:]]*//' | cut -c1-120)"
    finding "$f:$ln" "touches bundle files without okfctl: $shown" "$(replacement "$text")"
  done < <(code_lines "$f")
done

# ---------------------------------------------------------------------------
# 4. Stale references: each okfctl command and flag the files name must
# resolve in the installed binary.
# ---------------------------------------------------------------------------
# Invocations come from code only: fenced blocks and `inline code` in
# Markdown, every line in any other file. Output: FILE:LINE<TAB>invocation.
extract() {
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
  ' "$@"
}

cache="$tmp/resolved"
: > "$cache"
# resolve BIN PROG W1 W2: print the command path PROG has for W1 [W2]
# ("okfctl node list"), or nothing when there is none. `--help` exit status
# alone can't tell: an unknown word after a group prints the group's help and
# exits 0. The Usage line can: it names the full path of a real command, and a
# group's own Usage line ends in "[command]". Answers are cached in a file
# (bash 3.2, the macOS default, has no associative arrays).
resolve() {
  local bin="$1" prog="$2" w1="$3" w2="$4" key="$1 $3 $4" h out="-" hit
  hit="$(awk -F'\t' -v k="$key" '$1 == k { print $2; found = 1; exit } END { exit !found }' "$cache")" && {
    [ "$hit" = "-" ] || echo "$hit"
    return
  }
  if h="$("$prog" "$w1" --help 2>&1)"; then
    case "$h" in
      *"$bin $w1 [command]"*)
        out="$bin $w1"
        if [ -n "$w2" ]; then
          out="-"
          if h="$("$prog" "$w1" "$w2" --help 2>&1)"; then
            case "$h" in *"$bin $w1 $w2"*) out="$bin $w1 $w2" ;; esac
          fi
        fi ;;
      *"$bin $w1"*) out="$bin $w1" ;;
    esac
  fi
  printf '%s\t%s\n' "$key" "$out" >> "$cache"
  [ "$out" = "-" ] || echo "$out"
}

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
      path="$(resolve "$bin" "$prog" "$w1" "$w2")"
      if [ -z "$path" ]; then
        path="$(resolve "$bin" "$prog" "$w1" "")"
        if [ -z "$path" ] && [ "$bin" = "okfctl" ] && command -v "okfctl-$w1" >/dev/null 2>&1; then
          continue # a plugin on PATH: okfctl runs okfctl-<name> for it
        fi
        if [ -z "$path" ]; then
          finding "$where" "\`$bin $w1\` is not a command in okfctl $version" "find its current name in \`$bin --help\` (or install the okfctl-$w1 plugin, if it is one)"
          continue
        fi
        # A leaf's second word is an argument (lint mykb). A group's second
        # word has to be one of its subcommands.
        if grep -qF "$bin $w1 [command]" <<< "$("$prog" "$w1" --help 2>&1)"; then
          finding "$where" "\`$bin $w1 $w2\` is not a command in okfctl $version" "find its current name in \`$bin $w1 --help\`"
          continue
        fi
      fi
    fi
    read -ra cmdwords <<< "${path#"$bin"}"
    for tok in "${words[@]}"; do
      [[ "$tok" =~ ^--[a-z][a-z0-9-]*(=.*)?$ ]] || continue
      flag="${tok%%=*}"
      [ "$flag" = "--help" ] && continue
      # An unknown flag is a parse error even with --help; a known one isn't.
      ferr="$("$prog" "${cmdwords[@]+"${cmdwords[@]}"}" "$flag=x" --help 2>&1 >/dev/null || true)"
      if grep -q 'unknown flag' <<< "$ferr"; then
        finding "$where" "\`$flag\` is not a flag of \`$path\` in okfctl $version" "see \`$path --help\` for the current flag"
      elif ! grep -qE -- "(^|[[:space:],])$flag([[:space:]=[]|$)" <<< "$("$prog" "${cmdwords[@]+"${cmdwords[@]}"}" --help 2>&1)"; then
        # okfctl keeps a renamed or replaced flag working but hides it from
        # --help: it still parses, so the instruction works today and breaks
        # when the old name is removed.
        finding "$where" "\`$flag\` is hidden from \`$path --help\` in okfctl $version (a deprecated or legacy name)" "use the flag \`$path --help\` lists in its place"
      fi
    done
  done < <(extract "${files[@]}")
fi

# ---------------------------------------------------------------------------
# 5. Findings
# ---------------------------------------------------------------------------
sort -u "$findings" -o "$findings"
n="$(grep -c . "$findings")"
echo "findings: $n"
awk -F'\t' '{ printf "F%d %s\n   problem: %s\n   fix: %s\n", NR, $1, $2, $3 }' "$findings"
[ "$n" -eq 0 ]
