// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// apply places one effect into the opencode hook's argument. Pure: the input arg is never changed; a changed deep
// copy is returned. A deny on tool.execute.before is an Error to throw (the arg then stays as it was); context goes
// where the hook lets the plugin put it, and what this hook cannot place is held for the shell's next injection point.

import type { Api, Applied, Effect } from "./types.ts"

export function apply(api: Api, hook: string, effect: Effect, arg: any): Applied {
  const out: any = structuredClone(arg)
  const done: Applied = { arg: out, throw: "", hold: "" }
  if (hook === "tool.execute.before" && effect.deny !== "") {
    done.throw = effect.deny
    return done
  }
  const text = effect.context
  if (text === "") return done
  if (api === "v2") {
    switch (hook) {
      case "tool.execute.after":
        out.result.content.push({ type: "text", text })
        return done
      case "session.context":
        out.system.push({ type: "text", text })
        return done
      case "session.compaction":
        if (Array.isArray(out.context)) {
          out.context.push(text)
          return done
        }
        break
    }
  } else {
    switch (hook) {
      case "tool.execute.after":
        out.output.output = (typeof out.output.output === "string" ? out.output.output : "") + "\n\n" + text
        return done
      case "chat.message":
        out.output.parts.push(textPart(out, text))
        return done
      case "experimental.session.compacting":
        out.output.context.push(text)
        return done
      case "experimental.chat.system.transform":
        out.output.system.push(text)
        return done
    }
  }
  // tool.execute.before (appended at the call's after hook), session.prompt, event, and any hook not placed above.
  done.hold = text
  return done
}
// textPart is the part chat.message adds, with the fields a 1.x TextPart requires (id, sessionID, messageID, type,
// text: @opencode-ai/sdk 1.19.4 types.gen.d.ts:142), each taken from the hook's own data so apply stays pure.
// sessionID and messageID: the message's own, else the hook input's. id: the last existing part's id plus
// "_chatlog": opencode's part ids start with "prt" and sort by creation, and an id that extends the last one sorts
// right after it and before any part made later, so the added part stays last; the same input gives the same id
// (no clock, no random). A field with no source (no part id, no session or message id) is left out, not invented.
function textPart(out: any, text: string): Record<string, unknown> {
  const part: Record<string, unknown> = {}
  const parts: any[] = out.output.parts
  const last = parts.findLast((p) => typeof p?.id === "string" && p.id !== "")
  if (last) part.id = `${last.id}_chatlog`
  const sessionID = out.output.message?.sessionID ?? out.input?.sessionID
  if (typeof sessionID === "string") part.sessionID = sessionID
  const messageID = out.output.message?.id ?? out.input?.messageID
  if (typeof messageID === "string") part.messageID = messageID
  return { ...part, type: "text", text, synthetic: true }
}
