// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

import { test } from "node:test"
import assert from "node:assert/strict"
import { readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { translate } from "../src/translate.ts"
import { makeSetup } from "../src/server.ts"

const dir = join(import.meta.dirname, "..", "testdata", "translate")
const load = (name: string) => JSON.parse(readFileSync(join(dir, name), "utf8"))
const cases = readdirSync(dir).filter((f) => f.endsWith(".in.json")).sort()

test("there are translate fixtures", () => {
  assert.ok(cases.length >= 18, `found ${cases.length}`)
})

for (const f of cases) {
  const name = f.slice(0, -".in.json".length)
  test(`translate ${name}`, () => {
    const { api, hook, arg, ctx } = load(f)
    assert.deepStrictEqual(translate(api, hook, arg, ctx), load(`${name}.out.json`))
  })
}

test("makeSetup: v2 prompt, tool before, tool after reach chatlog as the translated events, in order", async () => {
  const seen: { event: string; stdin: string }[] = []
  const regs: Record<string, (arg: any) => Promise<void>> = {}
  let disposed = 0
  const hookOf = (scope: string) => ({
    hook: async (name: string, fn: (arg: any) => Promise<void>) => {
      regs[`${scope}.${name}`] = fn
      return { dispose: () => disposed++ }
    },
  })
  const setup = makeSetup({
    run: async (event, stdin) => {
      seen.push({ event, stdin })
      return { code: 0, stdout: "" }
    },
    log: () => {},
    answer: () => ({ context: "", deny: "", log: [] }),
    apply: (_api, _hook, _effect, arg) => ({ arg, throw: "", hold: "" }),
  })
  const dispose = await setup({ location: { directory: "/tmp/och/proj" }, tool: hookOf("tool"), session: hookOf("session") })

  await regs["session.prompt"](load("v2-prompt.in.json").arg)
  await regs["tool.execute.before"](load("v2-before-shell.in.json").arg)
  await regs["tool.execute.after"](load("v2-after-shell.in.json").arg)

  const want = ["v2-session-start", "v2-prompt", "v2-before-shell", "v2-after-shell"].map((n) => load(`${n}.out.json`))
  assert.deepStrictEqual(
    seen.map((s) => s.event),
    want.map((w) => w.event),
  )
  seen.forEach((s, i) => assert.deepStrictEqual(JSON.parse(s.stdin), want[i].input))

  dispose()
  assert.equal(disposed, 5)
})
