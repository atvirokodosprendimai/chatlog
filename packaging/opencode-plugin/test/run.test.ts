// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// realRunner and the log port, driven without a real process or clock: a fake child (an EventEmitter with stdout and
// stdin) is handed in as spawn, and the timers are fired by hand.

import { test } from "node:test"
import assert from "node:assert/strict"
import { EventEmitter } from "node:events"
import { realRunner } from "../src/run.ts"

const BIN = "/nonexistent/chatlog-test"

function fakeChild() {
  const child: any = new EventEmitter()
  child.stdout = Object.assign(new EventEmitter(), { setEncoding() {}, destroy() {} })
  child.stderr = Object.assign(new EventEmitter(), { setEncoding() {}, destroy() {} })
  child.stdin = Object.assign(new EventEmitter(), {
    end(s: string) {
      child.wrote = s
    },
  })
  child.killed = [] as string[]
  child.kill = (sig: string) => {
    child.killed.push(sig)
    return true
  }
  return child
}

type Timer = { fn: () => void; ms: number; cleared: boolean }

function fakeClock() {
  const timers: Timer[] = []
  return {
    setTimeout: (fn: () => void, ms: number) => {
      const t = { fn, ms, cleared: false }
      timers.push(t)
      return t
    },
    clearTimeout: (t: any) => {
      if (t) t.cleared = true
    },
    // live is the number of timers set and neither fired nor cleared: 0 once a run has settled
    live: () => timers.filter((t) => !t.cleared).length,
    fire(ms: number) {
      const t = timers.find((x) => x.ms === ms && !x.cleared)
      assert.ok(t, `no live timer of ${ms} ms (timers: ${JSON.stringify(timers.map((x) => [x.ms, x.cleared]))})`)
      t.cleared = true
      t.fn()
    },
  }
}

function rig(spawn?: (bin: string, args: string[]) => any) {
  const child = fakeChild()
  const clock = fakeClock()
  const calls: [string, string[]][] = []
  const run = realRunner({
    bin: BIN,
    timeoutMs: 5000,
    env: {},
    spawn:
      spawn ??
      ((bin: string, args: string[]) => {
        calls.push([bin, args])
        return child
      }),
    setTimeout: clock.setTimeout,
    clearTimeout: clock.clearTimeout,
  } as any)
  return { child, clock, calls, run }
}

// settled reports whether p has settled after the queued microtasks ran.
async function settled(p: Promise<unknown>): Promise<boolean> {
  let s = false
  p.then(() => (s = true))
  await new Promise((r) => setImmediate(r))
  return s
}

test("realRunner: exit 0 without close returns the stdout after a 100 ms drain", async () => {
  const { child, clock, calls, run } = rig()
  const p = run("PreToolUse", '{"x":1}')
  child.stdout.emit("data", '{"a":1}\n')
  child.emit("exit", 0, null)
  assert.equal(await settled(p), false, "finished before the drain")
  clock.fire(100)
  assert.deepEqual(await p, { code: 0, stdout: '{"a":1}\n' })
  assert.deepEqual(calls, [[BIN, ["hook", "PreToolUse"]]])
  assert.equal(child.wrote, '{"x":1}')
  assert.equal(clock.live(), 0, "every timer cleared once settled")
})

test("realRunner: close after exit finishes without waiting for the drain", async () => {
  const { child, clock, run } = rig()
  const p = run("PostToolUse", "{}")
  child.stdout.emit("data", "{}")
  child.emit("exit", 0, null)
  child.emit("close", 0, null)
  assert.deepEqual(await p, { code: 0, stdout: "{}" })
  assert.equal(clock.live(), 0, "the timeout and the drain timer cleared")
})

test("realRunner: a missing binary and a timeout give different codes and reasons", async () => {
  const a = rig()
  const pa = a.run("PreToolUse", "{}")
  a.child.emit("error", Object.assign(new Error(`spawn ${BIN} ENOENT`), { code: "ENOENT" }))
  const ra: any = await pa
  assert.equal(ra.code, -1)
  assert.match(ra.why, new RegExp(BIN))
  assert.match(ra.why, /CHATLOG_BIN or PATH/)

  const b = rig()
  const pb = b.run("PreToolUse", "{}")
  b.clock.fire(5000)
  const rb: any = await pb
  assert.equal(rb.code, -2)
  assert.match(rb.why, /5000 ms/)
  assert.deepEqual(b.child.killed, ["SIGKILL"])
  assert.equal(a.clock.live(), 0, "the timeout cleared after an error")
  assert.equal(b.clock.live(), 0)
})

test("realRunner: stdout over 1 MiB kills the child and gives -3", async () => {
  const { child, clock, run } = rig()
  const p = run("SessionStart", "{}")
  child.stdout.emit("data", "x".repeat(1 << 20))
  assert.equal(await settled(p), false, "exactly the cap is not over it")
  child.stdout.emit("data", "y")
  const r: any = await p
  assert.equal(r.code, -3)
  assert.equal(r.stdout, "")
  assert.deepEqual(child.killed, ["SIGKILL"])
  assert.equal(clock.live(), 0, "the timeout cleared after the cap")
})

test("realRunner: a spawn that throws gives -1, never a rejection", async () => {
  const { run } = rig(() => {
    throw new Error("EACCES")
  })
  const r: any = await run("PreToolUse", "{}")
  assert.equal(r.code, -1)
  assert.match(r.why, /EACCES/)
})

test("realRunner: a child killed by a signal it was not sent gives -4", async () => {
  const { child, clock, run } = rig()
  const p = run("Stop", "{}")
  child.emit("exit", null, "SIGTERM")
  clock.fire(100)
  const r: any = await p
  assert.equal(r.code, -4)
  assert.match(r.why, /SIGTERM/)
  assert.equal(clock.live(), 0)
})

test("realRunner: wiring a started child that throws resolves -1 and kills it, never rejects", async () => {
  const child = fakeChild()
  child.on = () => {
    throw new Error("wiring broke")
  }
  const { run } = rig(() => child)
  const r: any = await run("PreToolUse", "{}")
  assert.equal(r.code, -1)
  assert.match(r.why, /wiring broke/)
  assert.deepEqual(child.killed, ["SIGKILL"])
})

test("log: each distinct line once; the set holds 256 lines, the oldest dropped", async () => {
  const { onceLog } = await import("../src/log.ts")
  const out: string[] = []
  const log = onceLog((s: string) => void out.push(s), () => assert.fail("fallback used"))
  log("a")
  log("a")
  log("b")
  assert.deepEqual(out, ["a", "b"])
  for (let i = 0; i < 255; i++) log(`l${i}`)
  out.length = 0
  log("b") // still held: 256 lines remembered
  log("a") // dropped as the oldest when l254 came in
  assert.deepEqual(out, ["a"])
})

test("log: a sink that throws, rejects or answers an error falls back", async () => {
  const { onceLog } = await import("../src/log.ts")
  const fell: string[] = []
  const fb = (s: string) => void fell.push(s)
  onceLog(() => {
    throw new Error("down")
  }, fb)("t")
  onceLog(() => Promise.reject(new Error("down")), fb)("r")
  onceLog(() => Promise.resolve({ error: { status: 500 } }), fb)("e")
  onceLog(() => Promise.resolve({ data: true }), fb)("ok")
  await new Promise((r) => setImmediate(r))
  assert.deepEqual(fell, ["t", "r", "e"])
})

test("log: clientSink sends to client.app.log as service chatlog; no client gives null", async () => {
  const { clientSink } = await import("../src/log.ts")
  let got: any
  const sink = clientSink({
    app: {
      log(o: any) {
        got = o
        return Promise.resolve({})
      },
    },
  })
  assert.ok(sink)
  sink("hello")
  assert.deepEqual(got, { body: { service: "chatlog", level: "warn", message: "hello" } })
  assert.equal(clientSink(undefined), null)
  assert.equal(clientSink({ app: {} }), null)
})

test("log: forget makes a failure line new again; an answer's own line stays once", async () => {
  const { onceLog } = await import("../src/log.ts")
  const out: string[] = []
  const log = onceLog((s: string) => void out.push(s), () => assert.fail("fallback used"))
  log.fail("timed out")
  log.fail("timed out")
  log("answer is not one JSON object")
  log.forget() // chatlog answered with exit 0
  log.fail("timed out")
  log("answer is not one JSON object")
  assert.deepEqual(out, ["timed out", "answer is not one JSON object", "timed out"])
})

test("realRunner: the bound from CHATLOG_OPENCODE_TIMEOUT_MS, and the default 5000 for a value a timer cannot hold", async () => {
  for (const [value, want] of [["2500", 2500], ["3000000000", 5000], ["abc", 5000], ["0", 5000], ["-1", 5000]] as const) {
    const child = fakeChild()
    const clock = fakeClock()
    const run = realRunner({ bin: BIN, env: { CHATLOG_OPENCODE_TIMEOUT_MS: value }, spawn: () => child, setTimeout: clock.setTimeout, clearTimeout: clock.clearTimeout } as any)
    const p = run("PreToolUse", "{}")
    clock.fire(want)
    const r: any = await p
    assert.equal(r.code, -2, `${value} -> a ${want} ms bound`)
  }
})

test("realRunner: a non-zero exit carries the first line chatlog wrote to stderr (why it exited)", async () => {
  const { child, run } = rig()
  const p = run("PreCompact", "{}")
  child.stderr.emit("data", "\nhooks.compact is clear: compaction blocked\nmore\n")
  child.emit("exit", 2, null)
  child.emit("close", 2, null)
  const r: any = await p
  assert.equal(r.code, 2)
  assert.equal(r.why, "exited 2: hooks.compact is clear: compaction blocked")
})

test("realRunner: the timeout line names the variable that sets the bound", async () => {
  const { clock, run } = rig()
  const p = run("PreToolUse", "{}")
  clock.fire(5000)
  const r: any = await p
  assert.match(r.why, /CHATLOG_OPENCODE_TIMEOUT_MS/)
})

test("timeoutFrom: a junk bound takes 5000 and says so; unset or a good bound says nothing", async () => {
  const { timeoutFrom } = await import("../src/run.ts")
  assert.deepEqual(timeoutFrom({}), { ms: 5000, warn: "" })
  assert.deepEqual(timeoutFrom({ CHATLOG_OPENCODE_TIMEOUT_MS: "2500" }), { ms: 2500, warn: "" })
  const junk = timeoutFrom({ CHATLOG_OPENCODE_TIMEOUT_MS: "5s" })
  assert.equal(junk.ms, 5000)
  assert.match(junk.warn, /CHATLOG_OPENCODE_TIMEOUT_MS="5s"/)
})
