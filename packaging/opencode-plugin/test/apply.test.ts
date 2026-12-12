// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

import { test } from "node:test"
import assert from "node:assert/strict"
import { readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { apply } from "../src/apply.ts"

const dir = join(import.meta.dirname, "..", "testdata", "apply")
const cases = readdirSync(dir).filter((f) => f.endsWith(".in.json")).map((f) => f.slice(0, -".in.json".length)).sort()

test("apply fixtures exist", () => {
  assert.ok(cases.length > 0, `no *.in.json in ${dir}`)
})

for (const name of cases) {
  test(`apply ${name}`, () => {
    const input = JSON.parse(readFileSync(join(dir, `${name}.in.json`), "utf8"))
    const want = JSON.parse(readFileSync(join(dir, `${name}.out.json`), "utf8"))
    const before = structuredClone(input.arg)
    assert.deepStrictEqual(apply(input.api, input.hook, input.effect, input.arg), want)
    assert.deepStrictEqual(input.arg, before, "apply changed its input arg")
  })
}
