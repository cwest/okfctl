#!/usr/bin/env python3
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
"""A minimal OKF v0.3 reader and conformance adapter, standard library only.

It is written from conformance/README.md and the OKF spec, not from any other
reader, so the suite has a second, independent implementation. It reads a
bundle and prints the adapter output the README defines:

    python3 okf_reader.py <bundle-dir>

Scope: enough of OKF to read the suite's bundles. Frontmatter is parsed with a
small YAML subset (block mappings, block sequences, flow sequences, plain and
quoted scalars). A block that uses YAML outside that subset is reported as not
parsing, which is §11.1 rule 1. The reader does not apply the optional §12.1
bundle-root fallback.
"""

import json
import os
import re
import sys
from urllib.parse import unquote

RESERVED = {"index.md", "log.md"}  # §3.1
LIST_FIELDS = ("tags", "sources", "verified", "parameters")  # §11.2 rule 2


class YAMLError(ValueError):
    pass


# ---------------------------------------------------------------------------
# Frontmatter (§4): a block between two lines that are exactly `---`.


def split_frontmatter(text):
    """Return (yaml_text, body, present)."""
    lines = text.split("\n")
    if not lines or lines[0].rstrip("\r") != "---":
        return None, text, False
    for i in range(1, len(lines)):
        if lines[i].rstrip("\r") == "---":
            return "\n".join(lines[1:i]), "\n".join(lines[i + 1:]), True
    return None, text, False  # no closing delimiter: not a frontmatter block


def parse_yaml(src):
    lines = []
    for raw in src.split("\n"):
        raw = raw.rstrip("\r")
        if raw.strip() == "" or raw.lstrip().startswith("#"):
            continue
        if "\t" in raw[: len(raw) - len(raw.lstrip())]:
            raise YAMLError("tab indentation")
        lines.append((len(raw) - len(raw.lstrip(" ")), raw.strip()))
    if not lines:
        return {}
    value, pos = _parse_block(lines, 0, lines[0][0])
    if pos != len(lines):
        raise YAMLError("unexpected indentation at line %d" % (pos + 1))
    if not isinstance(value, dict):
        raise YAMLError("frontmatter is not a mapping")
    return value


def _parse_block(lines, pos, indent):
    if lines[pos][1].startswith("- ") or lines[pos][1] == "-":
        return _parse_seq(lines, pos, indent)
    return _parse_map(lines, pos, indent)


_KEY = re.compile(r'^("(?:[^"\\]|\\.)*"|\'(?:[^\']|\'\')*\'|[^\s:#\'"][^:#]*?)\s*:(?:\s+(.*))?$')


def _parse_map(lines, pos, indent, first=None):
    out = {}
    pending = first  # a "- key: value" item's first entry, already consumed
    while pending is not None or pos < len(lines):
        if pending is not None:
            ind, text, pending = indent, pending, None
            advance = 0
        else:
            ind, text = lines[pos]
            advance = 1
            if ind < indent:
                break
            if ind > indent:
                raise YAMLError("unexpected indentation at line %d" % (pos + 1))
        m = _KEY.match(text)
        if not m:
            raise YAMLError("not a mapping entry: %r" % text)
        key = _scalar(m.group(1))
        if key in out:
            raise YAMLError("duplicate key %r" % key)
        rest = m.group(2)
        pos += advance
        if rest is None or rest == "":
            if pos < len(lines) and lines[pos][0] > ind:
                out[key], pos = _parse_block(lines, pos, lines[pos][0])
            elif pos < len(lines) and lines[pos][0] == ind and lines[pos][1].startswith("- "):
                out[key], pos = _parse_seq(lines, pos, ind)
            else:
                out[key] = None
        else:
            out[key] = _inline(rest)
    return out, pos


def _parse_seq(lines, pos, indent):
    out = []
    while pos < len(lines):
        ind, text = lines[pos]
        if ind != indent or not (text.startswith("- ") or text == "-"):
            if ind > indent:
                raise YAMLError("unexpected indentation at line %d" % (pos + 1))
            break
        item = text[2:].strip() if text != "-" else ""
        pos += 1
        if item == "":
            if pos < len(lines) and lines[pos][0] > ind:
                value, pos = _parse_block(lines, pos, lines[pos][0])
            else:
                value = None
        elif _KEY.match(item) and not item.startswith(("[", "{", '"', "'")):
            # "- key: value" starts a mapping whose keys sit two columns in.
            value, pos = _parse_map(lines, pos, ind + 2, first=item)
        else:
            value = _inline(item)
        out.append(value)
    return out, pos


def _inline(text):
    text = _strip_comment(text)
    if text.startswith("["):
        items, rest = _flow_seq(text, 0)
        if text[rest:].strip():
            raise YAMLError("text after flow sequence")
        return items
    if text.startswith("{"):
        items, rest = _flow_map(text, 0)
        if text[rest:].strip():
            raise YAMLError("text after flow mapping")
        return items
    if text.startswith(("|", ">", "&", "*", "!")):
        raise YAMLError("unsupported YAML: %r" % text)
    return _scalar(text)


def _strip_comment(text):
    if text.startswith(('"', "'")):
        return text
    m = re.search(r"\s#", text)
    return text[: m.start()].rstrip() if m else text


def _flow_seq(text, i):
    assert text[i] == "["
    i += 1
    out = []
    while True:
        i = _skip_ws(text, i)
        if i >= len(text):
            raise YAMLError("unclosed flow sequence")
        if text[i] == "]":
            return out, i + 1
        if text[i] == "[":
            value, i = _flow_seq(text, i)
        elif text[i] == "{":
            value, i = _flow_map(text, i)
        else:
            value, i = _flow_scalar(text, i, ",]")
        out.append(value)
        i = _skip_ws(text, i)
        if i < len(text) and text[i] == ",":
            i += 1
        elif i >= len(text) or text[i] != "]":
            raise YAMLError("unclosed flow sequence")


def _flow_map(text, i):
    assert text[i] == "{"
    i += 1
    out = {}
    while True:
        i = _skip_ws(text, i)
        if i >= len(text):
            raise YAMLError("unclosed flow mapping")
        if text[i] == "}":
            return out, i + 1
        key, i = _flow_scalar(text, i, ":,}")
        i = _skip_ws(text, i)
        if i >= len(text) or text[i] != ":":
            raise YAMLError("flow mapping entry without ':'")
        i = _skip_ws(text, i + 1)
        if i < len(text) and text[i] == "[":
            value, i = _flow_seq(text, i)
        elif i < len(text) and text[i] == "{":
            value, i = _flow_map(text, i)
        else:
            value, i = _flow_scalar(text, i, ",}")
        out[key] = value
        i = _skip_ws(text, i)
        if i < len(text) and text[i] == ",":
            i += 1
        elif i >= len(text) or text[i] != "}":
            raise YAMLError("unclosed flow mapping")


def _flow_scalar(text, i, stops):
    if i < len(text) and text[i] in "\"'":
        q = text[i]
        j = i + 1
        while j < len(text):
            if q == '"' and text[j] == "\\":
                j += 2
                continue
            if text[j] == q:
                if q == "'" and j + 1 < len(text) and text[j + 1] == "'":
                    j += 2
                    continue
                return _scalar(text[i: j + 1]), j + 1
            j += 1
        raise YAMLError("unclosed quoted scalar")
    j = i
    while j < len(text) and text[j] not in stops:
        j += 1
    return _scalar(text[i:j].strip()), j


def _skip_ws(text, i):
    while i < len(text) and text[i] in " \t":
        i += 1
    return i


def _scalar(text):
    """A YAML 1.2 core-schema scalar."""
    if len(text) >= 2 and text[0] == text[-1] == '"':
        try:
            return json.loads(text)
        except ValueError as e:
            raise YAMLError("bad double-quoted scalar") from e
    if len(text) >= 2 and text[0] == text[-1] == "'":
        return text[1:-1].replace("''", "'")
    if text[:1] in ("\"", "'"):
        raise YAMLError("unclosed quoted scalar")
    if text[:1] in ("[", "{", "]", "}"):
        raise YAMLError("unexpected flow indicator: %r" % text)
    if text in ("", "~", "null", "Null", "NULL"):
        return None
    if text in ("true", "True", "TRUE"):
        return True
    if text in ("false", "False", "FALSE"):
        return False
    if re.fullmatch(r"[-+]?[0-9]+", text):
        return int(text)
    if re.fullmatch(r"[-+]?(\.[0-9]+|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?", text):
        return float(text)
    return text


# ---------------------------------------------------------------------------
# The bundle.


def normalize(fm):
    """§11.2 rules 1 and 2: absent-equivalent values, single-item lists."""
    out = {}
    for k, v in fm.items():
        if v is None or v == "" or v == []:
            continue
        out[k] = v
    for k in LIST_FIELDS:
        if k in out and not isinstance(out[k], list):
            out[k] = [out[k]]
    return out


def read_bundle(root):
    files = {}  # rel -> text, for every .md under the root
    others = set()  # every other file and directory, for link resolution
    real_root = os.path.realpath(root)
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = sorted(d for d in dirnames if not d.startswith("."))  # §3.2 rule 4
        rel_dir = os.path.relpath(dirpath, root).replace(os.sep, "/")
        rel_dir = "" if rel_dir == "." else rel_dir
        if rel_dir:
            others.add(rel_dir)
        for name in sorted(filenames):
            if name.startswith("."):
                continue
            full = os.path.join(dirpath, name)
            if not os.path.realpath(full).startswith(real_root + os.sep):
                continue  # §3.2 rule 5
            rel = rel_dir + "/" + name if rel_dir else name
            if name.endswith(".md"):
                with open(full, encoding="utf-8") as f:
                    files[rel] = f.read()
            else:
                others.add(rel)
    return files, others


def read(root):
    files, _ = read_bundle(root)
    violations, concepts, frontmatter, bodies = [], [], {}, {}
    for rel, text in sorted(files.items()):
        yaml_text, body, present = split_frontmatter(text)
        fm = {}
        if present:
            try:
                fm = parse_yaml(yaml_text)
            except YAMLError:
                violations.append({"file": rel, "rule": "§11.1 rule 1"})
                continue
        base = rel.rsplit("/", 1)[-1]
        if base in RESERVED:
            if not reserved_ok(rel, base, present, body):
                violations.append({"file": rel, "rule": "§11.1 rule 2"})
            continue  # §3.1: never a concept
        if isinstance(fm.get("type"), str) and fm["type"].strip():  # §3.2 rule 1
            concepts.append(rel)
            frontmatter[rel] = normalize(fm)
            bodies[rel] = body
    edges = []
    concept_set = set(concepts)
    for rel in concepts:
        for target in links(bodies[rel]):
            to = resolve(rel, target)
            if to in concept_set:
                edges.append({"from": rel, "to": to, "via": "link"})
        for value in path_fields(frontmatter[rel]):
            to = resolve(rel, value)
            if to in concept_set:
                edges.append({"from": rel, "to": to, "via": "path"})
    return {
        "conformant": not violations,
        "violations": violations,
        "concepts": concepts,
        "edges": dedupe(edges),
        "frontmatter": frontmatter,
    }


def reserved_ok(rel, base, has_frontmatter, body):
    if base == "index.md":
        return rel == "index.md" or not has_frontmatter  # §8, §8.1
    if has_frontmatter:  # §9: log.md has no frontmatter
        return False
    for line in body.split("\n"):  # §9: ISO 8601 date headings
        if line.startswith("## ") and not re.fullmatch(r"## \d{4}-\d{2}-\d{2}\s*", line):
            return False
    return True


# ---------------------------------------------------------------------------
# Links (§6.1) and path fields (§6.2), resolved by §6.

_INLINE_LINK = re.compile(r"(?<!!)\[[^\]]*\]\(\s*<?([^)\s>]+)>?(?:\s+[^)]*)?\)")
_REF_DEF = re.compile(r"^ {0,3}\[([^\]]+)\]:\s+<?(\S+?)>?(?:\s.*)?$", re.M)
_FENCE = re.compile(r"^(```|~~~).*?^\1\s*$", re.M | re.S)
_CODE_SPAN = re.compile(r"`[^`\n]*`")


def links(body):
    """Link targets: inline [text](target) and used reference definitions.
    [[wikilinks]] are not links (§6.1), and neither is code."""
    text = _CODE_SPAN.sub("", _FENCE.sub("", body))
    out = [m.group(1) for m in _INLINE_LINK.finditer(text)]
    for m in _REF_DEF.finditer(text):
        label = m.group(1)
        if label.startswith("^"):
            continue  # a footnote, not a link
        rest = text[: m.start()] + text[m.end():]
        if re.search(r"\]\[" + re.escape(label) + r"\]|\[" + re.escape(label) + r"\](?![(:\[])", rest, re.I):
            out.append(m.group(2))
    return out


def path_fields(fm):
    values = [fm.get("resource"), fm.get("computation"), fm.get("superseded_by")]
    for item in fm.get("sources") or []:
        if isinstance(item, dict):
            values.append(item.get("resource"))
    for k in ("executor", "attester"):
        if isinstance(fm.get(k), dict):
            values.append(fm[k].get("resource"))
    return [v for v in values if isinstance(v, str) and v.strip()]


def resolve(from_file, value):
    """The bundle-relative path value names, or None (§6)."""
    v = value.strip()
    if not v or re.search(r"\s", v) or v.startswith("#"):
        return None  # empty, a scope descriptor, or an in-page anchor
    if re.match(r"^[A-Za-z][A-Za-z0-9+.-]*:", v):
        return None  # rule 1: an absolute URL
    v = unquote(re.split(r"[#?]", v, maxsplit=1)[0])
    if v.startswith("/"):
        base = []  # rule 2: from the bundle root
    else:
        base = from_file.split("/")[:-1]  # rule 3: from the file's directory
    parts = list(base)
    for seg in v.split("/"):
        if seg in ("", "."):
            continue
        if seg == "..":
            if not parts:
                return None  # outside the bundle root: external
            parts.pop()
        else:
            parts.append(seg)
    return "/".join(parts)


def dedupe(edges):
    seen, out = set(), []
    for e in edges:
        k = (e["from"], e["to"], e["via"])
        if k not in seen:
            seen.add(k)
            out.append(e)
    return out


def main(argv):
    if len(argv) != 2:
        print("usage: okf_reader.py <bundle-dir>", file=sys.stderr)
        return 2
    json.dump(read(argv[1]), sys.stdout, indent=2, ensure_ascii=False)
    sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
