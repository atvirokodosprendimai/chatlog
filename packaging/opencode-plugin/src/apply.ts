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
      case "chat.message": {
        const part = textPart(out, text)
        if (!part) break // no id to derive: hold it for the session's next system prompt, never push a malformed part
        out.output.parts.push(part)
        return done
      }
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
// sessionID and messageID: the first string of the message's own and the hook input's. id: the greatest existing
// part id plus "_chatlog": opencode's part ids start with "prt" and sort by creation, and an id that extends the
// greatest one sorts right after it and before any part made later, so the added part stays last; the same input
// gives the same id (no clock, no random). null when a required field has no source: the caller holds the text.
function textPart(out: any, text: string): Record<string, unknown> | null {
  const parts: any[] = Array.isArray(out.output?.parts) ? out.output.parts : []
  let top = ""
  for (const p of parts) if (typeof p?.id === "string" && p.id > top) top = p.id
  const sessionID = firstString(out.output?.message?.sessionID, out.input?.sessionID)
  const messageID = firstString(out.output?.message?.id, out.input?.messageID)
  if (top === "" || sessionID === "" || messageID === "") return null
  return { id: `${top}_chatlog`, sessionID, messageID, type: "text", text, synthetic: true }
}

function firstString(...vs: unknown[]): string {
  for (const v of vs) if (typeof v === "string" && v !== "") return v
  return ""
}
