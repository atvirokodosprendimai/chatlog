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

    const regs = [
      await ctx.tool.hook("execute.before", async (arg: any) => {
        await start(arg.sessionID)
        const r = await fire(deps, "v2", "tool.execute.before", arg, c)
        byCall.add(arg.id, r.hold)
        done(arg.sessionID, { ...r, hold: "" })
      }),
      await ctx.tool.hook("execute.after", async (arg: any) => {
        await start(arg.sessionID)
        done(arg.sessionID, await fire(deps, "v2", "tool.execute.after", arg, c, byCall.drain(arg.id)))
      }),
      await ctx.session.hook("prompt", async (arg: any) => {
        await start(arg.sessionID)
        done(arg.sessionID, await fire(deps, "v2", "session.prompt", arg, c))
      }),
      await ctx.session.hook("context", async (arg: any) => {
        const held = bySession.drain(arg.sessionID)
        if (held) done(arg.sessionID, await fire(deps, "v2", "session.context", arg, c, held))
      }),
      await ctx.session.hook("compaction", async (arg: any) => {
        done(arg.sessionID, await fire(deps, "v2", "session.compaction", arg, c))
      }),
    ]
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
