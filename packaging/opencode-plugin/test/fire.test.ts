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

test("fire: a non-zero exit adds nothing, logs one failure line, and does not tell ok", async () => {
  const failed: string[] = []
  let oks = 0
  const deps: Deps = {
    run: async () => ({ code: 2, stdout: "" }),
    log: () => assert.fail("a run failure goes to fail"),
    fail: (s) => void failed.push(s),
    ok: () => void oks++,
  }
  const content: any[] = []
  const after = { ...before, status: "completed", result: { output: {}, content } }
  assert.deepEqual(await fire(deps, "v2", "tool.execute.after", after, ctx), { throw: "", hold: "" })
  assert.equal(content.length, 0)
  assert.equal(failed.length, 1)
  assert.match(failed[0], /PostToolUse exited 2/)
  assert.equal(oks, 0)
  await fire({ ...deps, run: async () => ({ code: 0, stdout: "" }) }, "v2", "tool.execute.after", after, ctx)
  assert.equal(oks, 1, "an exit 0 tells ok")
})

test("fire: a write back that throws after placing does not hand the held text back (no double placement)", async () => {
  const system: any[] = []
  const arg = { sessionID: "s", system, meta: Object.freeze({ a: 1 }) }
  const deps: Deps = {
    run: async () => ({ code: 0, stdout: "" }),
    log: () => {},
    // apply's copy: the held text appended, then a changed leaf on a frozen object opencode holds
    apply: (_api, _hook, effect) => ({ arg: { sessionID: "s", system: [{ type: "text", text: effect.context }], meta: { a: 2 } }, throw: "", hold: "" }),
  }
  const got = await fire(deps, "v2", "session.context", arg, ctx, "held text")
  assert.deepEqual(system, [{ type: "text", text: "held text" }])
  assert.deepEqual(got, { throw: "", hold: "" }, "placed once already: not held again")
})

test("fire: a v1 tool output string gets the context appended (a leaf written back)", async () => {
  const deps: Deps = { run: async () => ({ code: 0, stdout: "" }), log: () => {}, answer: () => ({ context: "ctx", deny: "", log: [] }) }
  const output = { title: "t", output: "", metadata: {} }
  const inp = { tool: "bash", sessionID: "s", callID: "c" }
  await fire(deps, "v1", "tool.execute.after", { input: inp, output }, ctx)
  assert.equal(output.output, "\n\nctx")
})
