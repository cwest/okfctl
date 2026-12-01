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
"""Run the OKF conformance suite against the Python reference reader.

    python3 run.py [case-id ...]

With no arguments it runs every case. It implements the comparison rules in
conformance/README.md and exits 1 when any selected case fails. Set
OKF_CASES_DIR to run a different copy of the cases.
"""

import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import okf_reader  # noqa: E402

CASES = os.environ.get("OKF_CASES_DIR") or os.path.join(HERE, "..", "..", "cases")


def edge_key(e):
    return "%s -> %s (%s)" % (e["from"], e["to"], e["via"])


def violation_key(v):
    return "%s: %s" % (v["file"], v["rule"])


def compare_set(field, want, got, key):
    if got is None:
        return ["%s: missing from the adapter output" % field]
    w, g = {key(x) for x in want}, {key(x) for x in got}
    return ["%s: missing %s" % (field, k) for k in sorted(w - g)] + [
        "%s: unexpected %s" % (field, k) for k in sorted(g - w)
    ]


def compare_checks(exp, got):
    diffs = []
    if "concepts" in exp:
        diffs += compare_set("concepts", exp["concepts"], got.get("concepts"), str)
    if "edges" in exp:
        diffs += compare_set("edges", exp["edges"], got.get("edges"), edge_key)
    if "violations" in exp:
        diffs += compare_set("violations", exp["violations"], got.get("violations"), violation_key)
    for file, keys in sorted((exp.get("frontmatter") or {}).items()):
        have = (got.get("frontmatter") or {}).get(file)
        if have is None:
            diffs.append("frontmatter: %s missing from the adapter output" % file)
            continue
        for k, v in sorted(keys.items()):
            if v is None:
                if have.get(k) is not None:
                    diffs.append("frontmatter: %s %s: expected absent, got %s" % (file, k, json.dumps(have[k])))
            elif k not in have:
                diffs.append("frontmatter: %s %s: expected %s, got absent" % (file, k, json.dumps(v)))
            elif have[k] != v:
                diffs.append("frontmatter: %s %s: expected %s, got %s" % (file, k, json.dumps(v), json.dumps(have[k])))
    return diffs


def compare(exp, got):
    diffs = []
    if got.get("conformant") is None:
        diffs.append("conformant: missing from the adapter output")
    elif got["conformant"] != exp["conformant"]:
        diffs.append("conformant: expected %s, got %s" % (exp["conformant"], got["conformant"]))
    diffs += compare_checks(exp, got)
    alts = exp.get("any_of")
    if not alts:
        return diffs
    lines = []
    for i, alt in enumerate(alts):
        d = compare_checks(alt, got)
        if not d:
            return diffs
        lines += ["  any_of[%d]: %s" % (i, x) for x in d]
    return diffs + ["any_of: the output matches no permitted alternative"] + lines


def main(argv):
    ids = argv[1:] or sorted(d for d in os.listdir(CASES) if os.path.isdir(os.path.join(CASES, d)))
    failed = 0
    for cid in ids:
        case_dir = os.path.join(CASES, cid)
        with open(os.path.join(case_dir, "case.json"), encoding="utf-8") as f:
            case = json.load(f)
        got = okf_reader.read(os.path.join(case_dir, "bundle"))
        diffs = compare(case["expect"], got)
        if diffs:
            failed += 1
            print("FAIL %s (%s)" % (case["id"], ", ".join(case["spec"])))
            for d in diffs:
                print("  " + d)
            print("  expected: " + json.dumps(case["expect"], ensure_ascii=False))
            print("  actual:   " + json.dumps(got, ensure_ascii=False))
        else:
            print("ok   %s" % case["id"])
    print("%d case(s), %d failed" % (len(ids), failed))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
