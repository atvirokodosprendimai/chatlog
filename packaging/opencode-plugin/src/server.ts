// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// The opencode 2.x entry: `default { id, setup }`. setup registers the tool and session hooks and sends each one
// through `chatlog hook EVENT` (fire in run.ts). It keeps per-session context that a hook cannot place itself and
// drains it at the next session.context (before every model step) or, for a tool call, at that call's after hook.

import type { Ctx } from "./types.ts"
import { fire, heldStore, realRunner, type Deps, type Fired } from "./run.ts"

export function makeSetup(deps: Deps) {
  return async function setup(ctx: any) {
    const c: Ctx = { directory: ctx.location?.directory ?? process.cwd() }
    const seen = new Set<string>()
    const bySession = heldStore()
    const byCall = heldStore()

    const done = (session: string, r: Fired) => {
      bySession.add(session, r.hold)
      if (r.throw) throw new Error(r.throw)
    }
    // start runs SessionStart the first time a session is seen; its context waits for the next session.context.
    const start = async (session: string) => {
      if (!session || seen.has(session)) return
      seen.add(session)
      done(session, await fire(deps, "v2", "session.start", { sessionID: session }, c, "", true))
    }
    const sid = (arg: any): string => String(arg?.sessionID ?? "")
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
      byCall.add(String(arg?.id ?? ""), r.hold)
      done(sid(arg), { ...r, hold: "" })
    })
    await reg("tool", "execute.after", async (arg) => {
      await start(sid(arg))
      done(sid(arg), await fire(deps, "v2", "tool.execute.after", arg, c, byCall.drain(String(arg?.id ?? ""))))
    })
    await reg("session", "prompt", async (arg) => {
      await start(sid(arg))
      done(sid(arg), await fire(deps, "v2", "session.prompt", arg, c))
    })
    await reg("session", "context", async (arg) => {
      const held = bySession.drain(sid(arg))
      if (held) done(sid(arg), await fire(deps, "v2", "session.context", arg, c, held))
    })
    await reg("session", "compaction", async (arg) => {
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

export const setup = makeSetup({ run: realRunner(), log: (s) => console.error(s) })

export default { id: "chatlog", setup }
