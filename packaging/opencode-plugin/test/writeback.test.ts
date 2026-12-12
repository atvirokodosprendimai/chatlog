// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

import { test } from "node:test"
import assert from "node:assert/strict"
import { fire } from "../src/run.ts"

// fire with fake deps: the runner exits 0, answer gives context, apply is the real one (a deep copy plus one part).
test("write back keeps opencode's array elements (===) and appends only the new tail", async () => {
  const first = { id: "prt_1", sessionID: "ses_w", messageID: "msg_w", type: "text", text: "hi" }
  const parts = [first]
  const arg = { input: { sessionID: "ses_w", messageID: "msg_w" }, output: { message: { id: "msg_w", sessionID: "ses_w", role: "user" }, parts } }
  const got = await fire(
    { run: async () => ({ code: 0, stdout: "" }), log: () => {}, answer: () => ({ context: "ctx", deny: "", log: [] }) },
    "v1",
    "chat.message",
    arg,
    { directory: "/tmp/och2c/proj" },
  )
  assert.deepStrictEqual(got, { throw: "", hold: "" })
  assert.equal(arg.output.parts, parts, "the array opencode holds is the same array")
  assert.equal(arg.output.parts.length, 2)
  assert.equal(arg.output.parts[0], first, "the existing element is the same object")
  assert.equal((arg.output.parts[1] as any).text, "ctx")
  assert.deepStrictEqual(
    { id: (arg.output.parts[1] as any).id, sessionID: (arg.output.parts[1] as any).sessionID, messageID: (arg.output.parts[1] as any).messageID },
    { id: "prt_1_chatlog", sessionID: "ses_w", messageID: "msg_w" },
  )
})
