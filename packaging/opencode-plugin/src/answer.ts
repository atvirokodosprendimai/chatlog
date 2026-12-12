// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// answer turns what `chatlog hook EVENT` printed into the effect the plugin applies. Pure: no I/O.
// chatlog prints nothing or one JSON object in Claude Code's hook output shape
// (internal/hook/hook.go Run): {"decision":"block","reason"}, or {"hookSpecificOutput":{hookEventName,
// permissionDecision:"deny", permissionDecisionReason, [additionalContext]}}, or {"hookSpecificOutput":{hookEventName,
// additionalContext}}. Only PreToolUse can refuse in opencode; elsewhere a refusal's reason becomes context and a log line.
// Anything else (plain text, an array, a truncated object, an error line) is not chatlog's answer: it is not injected,
// and one log line names the event and the first HEAD characters printed.

import type { Effect } from "./types.ts"

export function answer(event: string, out: string): Effect {
  const effect: Effect = { context: "", deny: "", log: [] }
  const text = out.trim()
  if (text === "") return effect
  let obj: unknown
  try {
    obj = JSON.parse(text)
  } catch {
    obj = undefined
  }
  if (obj === null || typeof obj !== "object" || Array.isArray(obj)) {
    const head = text.length > HEAD ? text.slice(0, HEAD) + "..." : text
    effect.log.push(`chatlog: ${event} answer is not one JSON object, ignored: ${JSON.stringify(head)}`)
    return effect
  }
  const o = obj as Record<string, unknown>
  const hso = (o.hookSpecificOutput && typeof o.hookSpecificOutput === "object" ? o.hookSpecificOutput : {}) as Record<string, unknown>
  const parts: string[] = []
  if (typeof hso.additionalContext === "string" && hso.additionalContext !== "") parts.push(hso.additionalContext)
  const canRefuse = event === "PreToolUse"
  if (hso.permissionDecision === "deny") {
    const reason = str(hso.permissionDecisionReason)
    if (canRefuse) effect.deny = reason || NO_REASON
    else {
      if (reason !== "") parts.push(reason)
      effect.log.push(`chatlog asked to deny at ${event} (only PreToolUse can): ${reason}`)
    }
  }
  if (o.decision === "block") {
    const reason = str(o.reason)
    if (canRefuse) effect.deny ||= reason || NO_REASON
    else {
      if (reason !== "") parts.push(reason)
      effect.log.push(`chatlog asked to block ${event} (opencode cannot): ${reason}`)
    }
  }
  if (typeof o.systemMessage === "string" && o.systemMessage !== "") effect.log.push(`chatlog systemMessage: ${o.systemMessage}`)
  effect.context = parts.join("\n")
  return effect
}

// NO_REASON stands for a refusal chatlog sent without a reason: an empty deny would read as "no refusal" and let the call run.
const NO_REASON = "refused by chatlog (no reason given)"
// HEAD bounds how much of a non-JSON answer reaches the log line.
const HEAD = 80

function str(v: unknown): string {
  return typeof v === "string" ? v : ""
}
