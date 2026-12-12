// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

import { test } from "node:test"
import assert from "node:assert/strict"
import { makeSetup } from "../src/server.ts"

// harness: a setup whose SessionStart run waits until the test calls release(); log records each run's start and
// SessionStart's end; placed records what apply was asked to place.
async function harness() {
  const log: string[] = []
  const placed: { hook: string; context: string }[] = []
  let release = () => {}
  const gate = new Promise<void>((r) => (release = r))
  const regs: Record<string, (arg: any) => Promise<void>> = {}
  const hookOf = (scope: string) => ({
    hook: async (name: string, fn: (arg: any) => Promise<void>) => {
      regs[`${scope}.${name}`] = fn
      return { dispose: () => {} }
    },
  })
  const setup = makeSetup({
    run: async (event) => {
      log.push(`${event}:start`)
      if (event === "SessionStart") {
        await gate
        log.push("SessionStart:end")
      }
      return { code: 0, stdout: "{}" }
    },
    log: () => {},
    answer: (event) => ({ context: event === "SessionStart" ? "start ctx" : "", deny: "", log: [] }),
    apply: (_api, hook, effect, arg) => {
      placed.push({ hook, context: effect.context })
      return { arg, throw: "", hold: "" }
    },
  })
  await setup({ location: { directory: "/tmp/och/proj" }, tool: hookOf("tool"), session: hookOf("session") })
  return { log, placed, regs, release: () => release() }
}

// settle lets every promise that can move without the gate move (setImmediate runs after the microtask queue drains)
const settle = () => new Promise<void>((r) => setImmediate(r))

test("server: two concurrent tool hooks of a new session wait for its one SessionStart", async () => {
  const { log, regs, release } = await harness()
  const a = regs["tool.execute.before"]({ sessionID: "s", id: "a", tool: "shell", input: {} })
  const b = regs["tool.execute.before"]({ sessionID: "s", id: "b", tool: "shell", input: {} })
  await settle()
  assert.deepStrictEqual(log, ["SessionStart:start"], "no PreToolUse runs before SessionStart has finished")
  release()
  await Promise.all([a, b])
  assert.deepStrictEqual(log, ["SessionStart:start", "SessionStart:end", "PreToolUse:start", "PreToolUse:start"])
})

test("server: a context hook waits for a session start in flight and places its context", async () => {
  const { log, placed, regs, release } = await harness()
  const a = regs["tool.execute.before"]({ sessionID: "s", id: "a", tool: "shell", input: {} })
  const ctx = regs["session.context"]({ sessionID: "s" })
  await settle()
  release()
  await Promise.all([a, ctx])
  assert.deepStrictEqual(
    placed.filter((p) => p.hook === "session.context"),
    [{ hook: "session.context", context: "start ctx" }],
  )
  assert.equal(log.filter((l) => l === "SessionStart:start").length, 1)
})
