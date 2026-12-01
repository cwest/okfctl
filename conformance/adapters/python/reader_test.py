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
"""Tests for the Python reference reader and its runner.

    python3 -m unittest discover -s conformance/adapters/python -p '*_test.py'
"""

import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import okf_reader  # noqa: E402
import run  # noqa: E402


def edge(f, t, via="link"):
    return {"from": f, "to": t, "via": via}


class CompareTest(unittest.TestCase):
    def test_sets_ignore_order_and_repeats(self):
        exp = {"conformant": True, "edges": [edge("a.md", "b.md"), edge("b.md", "a.md", "path")]}
        got = {"conformant": True, "edges": [edge("b.md", "a.md", "path"), edge("a.md", "b.md"), edge("a.md", "b.md")]}
        self.assertEqual(run.compare(exp, got), [])

    def test_extra_output_ignored(self):
        got = {"conformant": True, "warnings": ["x"], "concepts": ["a.md"]}
        self.assertEqual(run.compare({"conformant": True}, got), [])

    def test_flipped_edge_fails(self):
        exp = {"conformant": True, "edges": [edge("a.md", "b.md")]}
        got = {"conformant": True, "edges": [edge("a.md", "c.md")]}
        diffs = run.compare(exp, got)
        self.assertIn("edges: missing a.md -> b.md (link)", diffs)
        self.assertIn("edges: unexpected a.md -> c.md (link)", diffs)

    def test_via_is_part_of_the_edge(self):
        exp = {"conformant": True, "edges": [edge("a.md", "b.md", "path")]}
        got = {"conformant": True, "edges": [edge("a.md", "b.md", "link")]}
        self.assertNotEqual(run.compare(exp, got), [])

    def test_missing_field_fails(self):
        self.assertNotEqual(run.compare({"conformant": True, "edges": []}, {"conformant": True}), [])

    def test_any_of(self):
        exp = {"conformant": True, "any_of": [{"edges": [edge("a.md", "b.md", "path")]}, {"edges": []}]}
        self.assertEqual(run.compare(exp, {"conformant": True, "edges": []}), [])
        self.assertEqual(run.compare(exp, {"conformant": True, "edges": [edge("a.md", "b.md", "path")]}), [])
        self.assertIn(
            "any_of: the output matches no permitted alternative",
            run.compare(exp, {"conformant": True, "edges": [edge("a.md", "b.md")]}),
        )

    def test_frontmatter_null_means_absent(self):
        exp = {"conformant": True, "frontmatter": {"a.md": {"description": None}}}
        self.assertEqual(run.compare(exp, {"conformant": True, "frontmatter": {"a.md": {}}}), [])
        self.assertNotEqual(run.compare(exp, {"conformant": True, "frontmatter": {"a.md": {"description": "x"}}}), [])


class YAMLTest(unittest.TestCase):
    def test_scalars_and_collections(self):
        fm = okf_reader.parse_yaml(
            'type: Wine\nversion: "0.3"\ncount: 3\nok: true\nnothing: ~\n'
            "tags: [red, 'white wine', \"ros\\u00e9\"]\n"
            "sources:\n  - resource: /a.md\n    x-k: v\n  - resource: b.md\n"
            "nested:\n  inner:\n    deep: 1\n"
            "flow: {a: 1, b: [x, y]}\n"
        )
        self.assertEqual(fm["type"], "Wine")
        self.assertEqual(fm["version"], "0.3")
        self.assertEqual(fm["count"], 3)
        self.assertIs(fm["ok"], True)
        self.assertIsNone(fm["nothing"])
        self.assertEqual(fm["tags"], ["red", "white wine", "rosé"])
        self.assertEqual(fm["sources"], [{"resource": "/a.md", "x-k": "v"}, {"resource": "b.md"}])
        self.assertEqual(fm["nested"], {"inner": {"deep": 1}})
        self.assertEqual(fm["flow"], {"a": 1, "b": ["x", "y"]})

    def test_errors(self):
        for bad in ("tags: [red, white\n", "a: 1\na: 2\n", "- just\n- a list\n", "a: |\n  text\n", "a: 1\n   b: 2\n"):
            with self.assertRaises(okf_reader.YAMLError, msg=bad):
                okf_reader.parse_yaml(bad)


class ResolveTest(unittest.TestCase):
    def test_rules(self):
        r = okf_reader.resolve
        self.assertEqual(r("guide/wine.md", "oak.md"), "guide/oak.md")  # §6 rule 3
        self.assertEqual(r("guide/wine.md", "/oak.md"), "oak.md")  # §6 rule 2
        self.assertEqual(r("guide/wine.md", "../oak.md#x"), "oak.md")
        self.assertEqual(r("wine.md", "my%20oak.md"), "my oak.md")
        self.assertIsNone(r("wine.md", "https://example.com/oak.md"))  # §6 rule 1
        self.assertIsNone(r("wine.md", "../outside.md"))  # external
        self.assertIsNone(r("wine.md", "#top"))
        self.assertIsNone(r("wine.md", "all queries in project X"))  # §5.1 descriptor

    def test_links(self):
        body = (
            "[a](a.md) ![img](i.png) [[Wiki]] `[c](c.md)` [ref][r] [b](<b.md> \"T\")\n\n"
            "```\n[d](d.md)\n```\n\n[r]: r.md\n[unused]: u.md\n[^f]: note\n"
        )
        self.assertEqual(okf_reader.links(body), ["a.md", "b.md", "r.md"])


class ReadTest(unittest.TestCase):
    def test_bundle(self):
        with tempfile.TemporaryDirectory() as d:
            files = {
                "index.md": '---\nokf_version: "0.3"\n---\n\n# KB\n',
                "oak.md": "---\ntype: Wood\ntags: solo\nempty: \"\"\n---\n\n# Oak\n",
                "README.md": "# not a concept\n",
                ".hidden/x.md": "---\ntype: X\n---\n",
                "guide/wine.md": "---\ntype: Wine\nsources:\n  - resource: /oak.md\n---\n\n[oak](/oak.md) [[Oak]]\n",
            }
            for rel, text in files.items():
                p = os.path.join(d, rel)
                os.makedirs(os.path.dirname(p), exist_ok=True)
                with open(p, "w", encoding="utf-8") as f:
                    f.write(text)
            got = okf_reader.read(d)
        self.assertTrue(got["conformant"])
        self.assertEqual(got["concepts"], ["guide/wine.md", "oak.md"])
        self.assertEqual(got["edges"], [edge("guide/wine.md", "oak.md"), edge("guide/wine.md", "oak.md", "path")])
        self.assertEqual(got["frontmatter"]["oak.md"], {"type": "Wood", "tags": ["solo"]})


if __name__ == "__main__":
    unittest.main()
