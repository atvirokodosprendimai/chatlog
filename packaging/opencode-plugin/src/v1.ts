// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// The opencode 1.x entry: named hooks, each sent through `chatlog hook EVENT` (fire in run.ts). Context a hook cannot
// place (an event's: SessionStart, Stop) waits for the session's next experimental.chat.system.transform; a
// PreToolUse context waits for that call's tool.execute.after.
// Not wired: PostToolUseFailure (opencode's session.next.tool.failed event); its shape was not captured, so a failed
// tool call reaches chatlog as its tool.execute.after only. Not run live: no 1.x binary on the test host.

import type { Ctx } from "./types.ts"
import { fire, realRunner, timeoutFrom, type Deps, type Fired } from "./run.ts"
import { MAX_KEYS, callKey, capped, heldStore, inSession } from "./state.ts"
import { clientSink, onceLog, stderr } from "./log.ts"

export function makePlugin(deps: Deps) {
  return async (input: any) => {
    const c: Ctx = { directory: input?.directory ?? process.cwd() }
    const children = capped<true>(MAX_KEYS) // subagent session ids: session.created with a parentID
    const bySession = heldStore()
    const byCall = heldStore()
    const done = (session: string, r: Fired) => {
      bySession.add(session, r.hold)
      if (r.throw) throw new Error(r.throw)
    }
    const sid = (inp: any): string => String(inp?.sessionID ?? "")
    const call = (inp: any): string => callKey(sid(inp), String(inp?.callID ?? ""))

    return {
      event: async ({ event }: any) => {
        const props = event?.properties ?? {}
        const id = String(props.info?.id ?? props.sessionID ?? "")
        if (event?.type === "session.created" && props.info?.parentID) children.set(id, true)
        const child = children.has(id)
        if (child) children.set(id, true) // refreshed: a subagent still sending events is the last one evicted
        // translate stays pure over Ctx.children: it is told of this event's session alone, when that is a subagent
        const r = await fire(deps, "v1", "event", { event }, { ...c, children: child ? [id] : [] })
        if (event?.type !== "session.deleted") return done(id, r)
        // a deleted session places nothing more: drop its held context, its calls' and its subagent id
        bySession.drain(id)
        byCall.dropWhere(inSession(id))
        children.delete(id)
        if (r.throw) throw new Error(r.throw)
      },
      "chat.message": async (inp: any, output: any) => {
        done(sid(inp), await fire(deps, "v1", "chat.message", { input: inp, output }, c))
      },
      "tool.execute.before": async (inp: any, output: any) => {
        const r = await fire(deps, "v1", "tool.execute.before", { input: inp, output }, c)
        byCall.add(call(inp), r.hold)
        done(sid(inp), { ...r, hold: "" })
      },
      "tool.execute.after": async (inp: any, output: any) => {
        done(sid(inp), await fire(deps, "v1", "tool.execute.after", { input: inp, output }, c, byCall.drain(call(inp))))
      },
      "experimental.session.compacting": async (inp: any, output: any) => {
        done(sid(inp), await fire(deps, "v1", "experimental.session.compacting", { input: inp, output }, c))
      },
      "experimental.chat.system.transform": async (inp: any, output: any) => {
        const held = bySession.drain(sid(inp))
        if (held) done(sid(inp), await fire(deps, "v1", "experimental.chat.system.transform", { input: inp, output }, c, held))
      },
    }
  }
}

// Each load gets its own deps, so its log prints a line once per load, to opencode's log through the input's client
// when it has one, else to stderr.
export const ChatlogPlugin = (input: any) => {
  const log = onceLog(clientSink(input?.client) ?? stderr, stderr)
  const bound = timeoutFrom(process.env)
  if (bound.warn) log(bound.warn) // a junk bound is said once at load, not found at the first slow hook
  return makePlugin({ run: realRunner(), log, fail: log.fail, ok: log.forget })(input)
}
