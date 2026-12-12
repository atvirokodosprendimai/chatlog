// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

import { test } from "node:test"
import assert from "node:assert/strict"
import { readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { answer } from "../src/answer.ts"

const dir = join(import.meta.dirname, "..", "testdata", "answer")
const cases = readdirSync(dir).filter((f) => f.endsWith(".in.json")).map((f) => f.slice(0, -".in.json".length)).sort()

test("answer fixtures exist", () => {
  assert.ok(cases.length > 0, `no *.in.json in ${dir}`)
})

for (const name of cases) {
  test(`answer ${name}`, () => {
    const input = JSON.parse(readFileSync(join(dir, `${name}.in.json`), "utf8"))
    const want = JSON.parse(readFileSync(join(dir, `${name}.out.json`), "utf8"))
    assert.deepStrictEqual(answer(input.event, input.out), want)
  })
}
