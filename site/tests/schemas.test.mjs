// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// schemas.test.mjs proves okfctl.dev serves each JSON Schema at the URL its
// $id names. The schemas are generated from the Go types and committed under
// public/schemas/v1/ (refdocs.TestSchemas_NoDrift keeps them current); this
// test checks the BUILT site in dist/, the bytes GitHub Pages serves, so a
// schema that never reaches the site fails here. Run `npm run build` first
// (the package.json test script does).

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile, readdir } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const siteRoot = join(here, "..");
const source = join(siteRoot, "public", "schemas", "v1");
const built = join(siteRoot, "dist", "schemas", "v1");

test("every committed schema is served at the URL its $id names", async () => {
  const names = (await readdir(source)).filter((n) => n.endsWith(".schema.json")).sort();
  assert.ok(names.includes("all.schema.json"), "all.schema.json is committed");
  assert.ok(names.includes("lint.schema.json"), "lint.schema.json is committed");
  for (const name of names) {
    const committed = await readFile(join(source, name), "utf8");
    const served = await readFile(join(built, name), "utf8");
    assert.equal(served, committed, `${name} reaches dist/ unchanged`);
    const doc = JSON.parse(served);
    assert.equal(doc.$schema, "https://json-schema.org/draft/2020-12/schema", `${name} is draft 2020-12`);
    assert.equal(doc.$id, `https://okfctl.dev/schemas/v1/${name}`, `${name} $id is its published URL`);
  }
});
