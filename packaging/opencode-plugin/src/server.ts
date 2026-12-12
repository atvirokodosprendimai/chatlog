// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// The opencode 2.x entry: `default { id, setup }`. setup registers the tool and session hooks and sends each one
// through `chatlog hook EVENT` (fire in run.ts). It keeps per-session context that a hook cannot place itself and
// drains it at the next session.context (before every model step) or, for a tool call, at that call's after hook.

import type { Ctx } from "./types.ts"
import { fire, realRunner, timeoutFrom, type Deps, type Fired } from "./run.ts"
import { MAX_KEYS, callKey, capped, heldStore } from "./state.ts"
import { onceLog, stderr } from "./log.ts"

export function makeSetup(deps: Deps) {
  return async function setup(ctx: any) {
    const c: Ctx = { directory: ctx.location?.directory ?? process.cwd() }
    const starts = capped<Promise<void>>(MAX_KEYS) // one start promise per session id
    const bySession = heldStore()
    const byCall = heldStore()

    const done = (session: string, r: Fired) => {
      bySession.add(session, r.hold)
      if (r.throw) throw new Error(r.throw)
    }
    // start is the session's one start: the first prompt or tool hook of a session id creates it (SessionStart, its
    // context held for the next session.context); every later hook of that session awaits the same promise, so no
    // event of the session reaches chatlog before SessionStart. It never rejects.
    const start = (session: string): Promise<void> => {
      if (!session) return Promise.resolve()
      const p =
        starts.get(session) ??
        fire(deps, "v2", "session.start", { sessionID: session }, c, "", true)
          .then((r) => bySession.add(session, r.hold))
          .catch((e) => deps.log(`chatlog: session start failed: ${e instanceof Error ? e.message : String(e)}`))
      starts.set(session, p) // new, or refreshed: a session in use is the last one evicted
      return p
    }
    // started awaits a start in flight but never creates one: context and compaction do not start a session
    const started = (session: string): Promise<void> => starts.get(session) ?? Promise.resolve()
    const sid = (arg: any): string => String(arg?.sessionID ?? "")
    const call = (arg: any): string => callKey(sid(arg), String(arg?.id ?? ""))
    // reg registers one hook; a hook this opencode does not offer is logged and the others still load
    const regs: any[] = []
    const reg = async (kind: "tool" | "session", name: string, fn: (arg: any) => Promise<void>) => {
      try {
        regs.push(await ctx[kind].hook(name, fn))
      } catch (e) {
        deps.log(`chatlog: ${kind}.hook("${name}") not registered: ${e instanceof Error ? e.message : String(e)}`)
      }
    }

    await reg("tool", "execute.before", async (arg) => {
      await start(sid(arg))
      const r = await fire(deps, "v2", "tool.execute.before", arg, c)
      byCall.add(call(arg), r.hold)
      done(sid(arg), { ...r, hold: "" })
    })
    await reg("tool", "execute.after", async (arg) => {
      await start(sid(arg))
      done(sid(arg), await fire(deps, "v2", "tool.execute.after", arg, c, byCall.drain(call(arg))))
    })
    await reg("session", "prompt", async (arg) => {
      await start(sid(arg))
      done(sid(arg), await fire(deps, "v2", "session.prompt", arg, c))
    })
    await reg("session", "context", async (arg) => {
      await started(sid(arg))
      const held = bySession.drain(sid(arg))
      if (held) done(sid(arg), await fire(deps, "v2", "session.context", arg, c, held))
    })
    await reg("session", "compaction", async (arg) => {
      await started(sid(arg))
      done(sid(arg), await fire(deps, "v2", "session.compaction", arg, c))
    })
    return () => {
      for (const r of regs) {
        try {
          r?.dispose?.()
        } catch (e) {
          deps.log(`chatlog: dispose failed: ${e instanceof Error ? e.message : String(e)}`)
        }
      }
    }
  }
}

// Each load gets its own deps, so its log prints a line once per load. opencode 2.x gives a plugin no logger (the
// setup ctx has none): stderr.
export const setup = (ctx: any) => {
  const log = onceLog(stderr, stderr)
  const bound = timeoutFrom(process.env)
  if (bound.warn) log(bound.warn) // a junk bound is said once at load, not found at the first slow hook
  return makeSetup({ run: realRunner(), log, fail: log.fail, ok: log.forget })(ctx)
}

export default { id: "chatlog", setup }
