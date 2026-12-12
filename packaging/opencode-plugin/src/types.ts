// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// The shapes the plugin's pure parts agree on. Only erasable TypeScript (types, no enums), so Node runs the files as they are.

// Api is the opencode plugin API a hook call came from: "v2" (opencode 2.x, default {id, setup}), "v1" (1.x named hooks).
export type Api = "v1" | "v2"

// Ctx is what the shell knows beside the hook's own argument.
export type Ctx = {
  directory: string // the session's directory: the cwd chatlog names the project by
  children?: string[] // sessions known to be subagents (v1: session.created with parentID)
  call?: { tool: string; args: unknown } // v1 failure events: the call remembered from its before hook
}

// Translated is one chatlog event: its name and the Claude-shaped hook JSON `chatlog hook EVENT` reads on stdin.
export type Translated = { event: string; input: Record<string, unknown> } | null

// Effect is what one chatlog answer asks for: context for the model, a refusal of the tool call, lines for the log.
export type Effect = { context: string; deny: string; log: string[] }

// Applied is the hook's argument as the plugin leaves it; throw (not "") is the Error to throw (a refused call);
// hold (not "") is context this hook cannot place, kept by the shell for the session's next injection point.
export type Applied = { arg: unknown; throw: string; hold: string }
