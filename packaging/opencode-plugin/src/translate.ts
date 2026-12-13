// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// translate turns one opencode hook call into the chatlog event and the Claude-shaped JSON `chatlog hook EVENT`
// reads on stdin. Pure: no I/O, no clock, no env; the shell (server.ts, v1.ts) owns all of that.

import type { Api, Ctx, Translated } from "./types.ts"

// TOOLS maps opencode tool names to the Claude Code names chatlog's notes, gates and situation signatures match.
export const TOOLS: Record<string, string> = {
  shell: "Bash",
  bash: "Bash",
  read: "Read",
  write: "Write",
  edit: "Edit",
  multiedit: "MultiEdit",
  patch: "Edit",
  glob: "Glob",
  grep: "Grep",
  list: "LS",
  webfetch: "WebFetch",
  websearch: "WebSearch",
  task: "Agent",
  todowrite: "TodoWrite",
  todoread: "TodoRead",
}

// toolName is the Claude name of an opencode tool; any other tool (MCP, a plugin's) keeps its own name.
export function toolName(name: string): string {
  return Object.hasOwn(TOOLS, name) ? TOOLS[name] : name
}

const FILE_TOOLS = new Set(["Read", "Write", "Edit", "MultiEdit"])

// toolInput renames the top-level argument keys to Claude's: camelCase -> snake_case, and `path` -> `file_path` for
// the file tools. Values are left as they are.
function toolInput(claudeTool: string, args: unknown): unknown {
  if (!args || typeof args !== "object" || Array.isArray(args)) return args ?? {}
  const out: Record<string, unknown> = {}
  for (const [k, v] of Object.entries(args)) {
    let key = k.replace(/([a-z0-9])([A-Z])/g, "$1_$2").toLowerCase()
    if (key === "path" && FILE_TOOLS.has(claudeTool)) key = "file_path"
    out[key] = v
  }
  return out
}

// textParts joins the text parts of a message or a tool result with "\n".
export function textParts(parts: unknown): string {
  if (!Array.isArray(parts)) return ""
  return parts
    .filter((p) => p && p.type === "text" && typeof p.text === "string")
    .map((p) => p.text)
    .join("\n")
}

function ev(event: string, session: string, ctx: Ctx, fields: Record<string, unknown>): Translated {
  return {
    event,
    input: { hook_event_name: event, session_id: String(session ?? ""), transcript_path: "", cwd: ctx.directory, ...fields },
  }
}

function tool(event: string, session: string, ctx: Ctx, name: string, args: unknown, id: string, more: Record<string, unknown> = {}): Translated {
  const claude = toolName(name)
  return ev(event, session, ctx, { tool_name: claude, tool_input: toolInput(claude, args), tool_use_id: String(id ?? ""), ...more })
}

function v2(hook: string, a: any, ctx: Ctx): Translated {
  switch (hook) {
    case "session.start":
      return ev("SessionStart", a.sessionID, ctx, { source: "startup" })
    case "session.prompt":
      return ev("UserPromptSubmit", a.sessionID, ctx, { prompt: a.prompt?.text ?? "" })
    case "tool.execute.before":
      return tool("PreToolUse", a.sessionID, ctx, a.tool, a.input, a.id)
    case "tool.execute.after": {
      const output = a.result?.output
      const exit = output?.exit
      const shellFailed = (a.tool === "shell" || a.tool === "bash") && typeof exit === "number" && exit !== 0
      if (a.status !== "completed" || shellFailed) {
        return tool("PostToolUseFailure", a.sessionID, ctx, a.tool, a.input, a.id, {
          error: textParts(a.result?.content),
          is_interrupt: false,
        })
      }
      return tool("PostToolUse", a.sessionID, ctx, a.tool, a.input, a.id, { tool_response: output })
    }
    case "session.compaction":
      return ev("PreCompact", a.sessionID, ctx, { trigger: "auto" })
  }
  return null
}

function v1Event(e: any, ctx: Ctx): Translated {
  const props = e?.properties ?? {}
  switch (e?.type) {
    case "session.created":
      if (props.info?.parentID) return null // a subagent's session: the shell records it in ctx.children
      return ev("SessionStart", props.info?.id, ctx, { source: "startup" })
    case "session.deleted":
      return ev("SessionEnd", props.info?.id, ctx, { reason: "deleted" })
    case "session.idle": {
      const child = (ctx.children ?? []).includes(props.sessionID)
      return ev(child ? "SubagentStop" : "Stop", props.sessionID, ctx, { stop_hook_active: false })
    }
  }
  return null
}

function v1(hook: string, a: any, ctx: Ctx): Translated {
  const input = a.input ?? {}
  const output = a.output ?? {}
  switch (hook) {
    case "event":
      return v1Event(a.event, ctx)
    case "chat.message":
      return ev("UserPromptSubmit", input.sessionID, ctx, { prompt: textParts(output.parts) })
    case "tool.execute.before":
      return tool("PreToolUse", input.sessionID, ctx, input.tool, output.args, input.callID)
    case "tool.execute.after":
      return tool("PostToolUse", input.sessionID, ctx, input.tool, input.args, input.callID, { tool_response: output.output })
    case "experimental.session.compacting":
      return ev("PreCompact", input.sessionID, ctx, { trigger: "auto" })
  }
  return null
}

// translate is one opencode hook call -> one chatlog event, or null when chatlog has no event for it.
export function translate(api: Api, hook: string, arg: any, ctx: Ctx): Translated {
  return api === "v2" ? v2(hook, arg ?? {}, ctx) : v1(hook, arg ?? {}, ctx)
}
