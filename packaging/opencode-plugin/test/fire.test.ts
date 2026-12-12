// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// fire, the one hook call, with fake deps: a refusal survives a failing log or apply, held context survives a
// failure, and the real apply's appends reach the arrays opencode holds (2.x result.content, system).

import { test } from "node:test"
import assert from "node:assert/strict"
import { fire, type Deps } from "../src/run.ts"

const ctx = { directory: "/tmp/och2/proj" }
const deny = { context: "", deny: "no", log: ["chatlog note"] }
const before = { tool: "shell", sessionID: "s", id: "c", input: { command: "ls" } }

test("fire: a refusal is returned even when the log and apply throw", async () => {
  const deps: Deps = {
    run: async () => ({ code: 0, stdout: "{}" }),
    log: () => {
      throw new Error("log down")
    },
    answer: () => deny,
    apply: () => {
      throw new Error("apply broke")
    },
  }
  assert.deepEqual(await fire(deps, "v2", "tool.execute.before", before, ctx), { throw: "no", hold: "" })
})

test("fire: held context is handed back when apply fails, not lost", async () => {
  const lines: string[] = []
  const deps: Deps = {
    run: async () => ({ code: 0, stdout: "{}" }),
    log: (s) => void lines.push(s),
    answer: () => ({ context: "", deny: "", log: [] }),
    apply: () => {
      throw new Error("apply broke")
    },
  }
  assert.deepEqual(await fire(deps, "v2", "session.context", { sessionID: "s", system: [] }, ctx, "held text"), { throw: "", hold: "held text" })
  assert.equal(lines.length, 1)
})

test("fire: the real apply appends to 2.x result.content and system in place", async () => {
  const deps: Deps = {
    run: async () => ({ code: 0, stdout: "{}" }),
    log: () => {},
    answer: () => ({ context: "ctx", deny: "", log: [] }),
  }
  const first = { type: "text", text: "out" }
  const content = [first]
  const after = { ...before, status: "completed", result: { output: { exit: 0, output: "out" }, content } }
  await fire(deps, "v2", "tool.execute.after", after, ctx)
  assert.equal(after.result.content, content)
  assert.equal(content[0], first)
  assert.deepEqual(content[1], { type: "text", text: "ctx" })

  const sysFirst = { type: "text", text: "base" }
  const system = [sysFirst]
  await fire(deps, "v2", "session.context", { sessionID: "s", system }, ctx, "held")
  assert.equal(system[0], sysFirst)
  assert.deepEqual(system[1], { type: "text", text: "held" }) // session.context has no chatlog event: held text only
})

test("fire: a frozen field opencode left unchanged is not written back", async () => {
  const deps: Deps = { run: async () => ({ code: 0, stdout: "{}" }), log: () => {}, answer: () => ({ context: "ctx", deny: "", log: [] }) }
  const result = { output: Object.freeze({ exit: 0, output: "out" }), content: [] as any[] }
  const after = { ...before, status: "completed", result }
  const got = await fire(deps, "v2", "tool.execute.after", after, ctx)
  assert.deepEqual(got, { throw: "", hold: "" })
  assert.equal(result.content.length, 1)
})
