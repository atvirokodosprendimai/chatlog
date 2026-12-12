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
        out.output.parts.push({ type: "text", text, synthetic: true })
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
