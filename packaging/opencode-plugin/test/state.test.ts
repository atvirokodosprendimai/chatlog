// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

import { test } from "node:test"
import assert from "node:assert/strict"
import { makePlugin } from "../src/v1.ts"

// state.ts is imported inside each test, so a missing export fails that test alone
const state = () => import("../src/state.ts")

test("capped: past the cap the oldest key is gone, the newest kept; set of an existing key refreshes it", async () => {
  const { capped } = await state()
  const m = capped<number>(3)
  for (const [i, k] of ["a", "b", "c", "d"].entries()) m.set(k, i)
  assert.equal(m.size, 3)
  assert.equal(m.has("a"), false)
  assert.equal(m.get("d"), 3)
  m.set("b", 9) // b is now the newest: c goes next
  m.set("e", 4)
  assert.deepStrictEqual([...m.keys()], ["d", "b", "e"])
})

test("heldStore: more keys than the cap drops the oldest key's text, keeps the newest", async () => {
  const { heldStore } = await state()
  const h = heldStore({ maxKeys: 2 })
  h.add("k1", "one")
  h.add("k2", "two")
  h.add("k3", "three")
  assert.equal(h.drain("k1"), "")
  assert.equal(h.drain("k2"), "two")
  assert.equal(h.drain("k3"), "three")
})

test("heldStore: held text over maxBytes keeps the newest pieces, a long piece its last bytes on a character", async () => {
  const { heldStore } = await state()
  const h = heldStore({ maxBytes: 10 })
  h.add("s", "aaaa")
  h.add("s", "bbbb") // "aaaa\n\nbbbb" is 10 bytes: kept whole
  h.add("s", "cccc")
  assert.equal(h.drain("s"), "bbbb\n\ncccc")
  assert.equal(h.drain("s"), "")
  const one = heldStore({ maxBytes: 5 })
  one.add("s", "ab€€") // 8 bytes; the last 5 start inside the first euro sign
  assert.equal(one.drain("s"), "€")
})

test("v1: session.deleted drops the session's held context, its calls' held context and its subagent id", async () => {
  const events: string[] = []
  const placed: { hook: string; context: string }[] = []
  const plugin = makePlugin({
    run: async (event) => {
      events.push(event)
      return { code: 0, stdout: "{}" }
    },
    log: () => {},
    answer: (event) => ({ context: event === "SessionStart" || event === "PreToolUse" ? `${event} ctx` : "", deny: "", log: [] }),
    // like apply: an event and a before hook cannot place context, they hold it
    apply: (_api, hook, effect, arg) => {
      placed.push({ hook, context: effect.context })
      const holds = hook === "event" || hook === "tool.execute.before"
      return { arg, throw: "", hold: holds ? effect.context : "" }
    },
  })
  const h = await plugin({ directory: "/tmp/och/proj" })

  await h.event({ event: { type: "session.created", properties: { info: { id: "s1" } } } })
  await h["tool.execute.before"]({ sessionID: "s1", callID: "c1", tool: "bash" }, { args: {} })
  await h.event({ event: { type: "session.created", properties: { info: { id: "kid", parentID: "s1" } } } })
  await h.event({ event: { type: "session.idle", properties: { sessionID: "kid" } } })
  await h.event({ event: { type: "session.deleted", properties: { info: { id: "s1" } } } })
  await h.event({ event: { type: "session.deleted", properties: { info: { id: "kid" } } } })
  placed.length = 0
  await h["experimental.chat.system.transform"]({ sessionID: "s1" }, { system: [] })
  await h["tool.execute.after"]({ sessionID: "s1", callID: "c1", tool: "bash", args: {} }, { output: "" })
  await h.event({ event: { type: "session.idle", properties: { sessionID: "kid" } } })

  assert.deepStrictEqual(
    placed.filter((p) => p.hook !== "event"),
    [{ hook: "tool.execute.after", context: "" }],
  )
  assert.deepStrictEqual(events, ["SessionStart", "PreToolUse", "SubagentStop", "SessionEnd", "SessionEnd", "PostToolUse", "Stop"])
})
test("heldStore defaults: 1000 keys and 64 KiB per key (README promise 6)", async () => {
  const { heldStore, MAX_KEYS, MAX_HELD_BYTES } = await import("../src/state.ts")
  assert.deepEqual([MAX_KEYS, MAX_HELD_BYTES], [1000, 65536])
  const h = heldStore()
  for (let i = 0; i <= 1000; i++) h.add(`k${i}`, "x")
  assert.equal(h.drain("k0"), "", "the 1001st key evicts the first")
  assert.equal(h.drain("k1000"), "x")
  h.add("big", "a".repeat(70000))
  assert.equal(h.drain("big").length, 65536, "a piece over 64 KiB keeps its last 64 KiB")
})
