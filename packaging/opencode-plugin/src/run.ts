// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// run is the shell both entries share. realRunner is the one place the plugin touches a process: it runs
// `chatlog hook EVENT` with the Claude hook JSON on stdin and collects what it prints (socket discovery, project
// naming, fallback and the 3 s budget are chatlog's own). fire is one hook call: translate, run, answer, apply.

import { spawn } from "node:child_process"
import { translate } from "./translate.ts"
import type { Api, Applied, Ctx, Effect } from "./types.ts"

// Runner runs one chatlog hook event; code -1 means it did not run to an exit (no binary, killed at the bound).
export type Runner = (event: string, stdin: string) => Promise<{ code: number; stdout: string }>

// realRunner spawns `${bin} hook EVENT`. bin defaults to CHATLOG_BIN, else "chatlog"; the bound to
// CHATLOG_OPENCODE_TIMEOUT_MS, else 5000. It never throws or rejects.
export function realRunner(opts: { bin?: string; timeoutMs?: number; env?: NodeJS.ProcessEnv } = {}): Runner {
  const env = opts.env ?? process.env
  const bin = opts.bin ?? (env.CHATLOG_BIN || "chatlog")
  const fromEnv = Number(env.CHATLOG_OPENCODE_TIMEOUT_MS)
  // a bound past what a timer holds (2^31-1 ms) would fire at once and kill every call: such a value takes the default
  const timeoutMs = opts.timeoutMs ?? (Number.isFinite(fromEnv) && fromEnv > 0 && fromEnv <= 2_147_483_647 ? fromEnv : 5000)
  return (event, stdin) =>
    new Promise((resolve) => {
      let done = false
      let stdout = ""
      const finish = (code: number) => {
        if (done) return
        done = true
        clearTimeout(timer)
        resolve({ code, stdout })
      }
      let child: ReturnType<typeof spawn>
      try {
        child = spawn(bin, ["hook", event], { env, stdio: ["pipe", "pipe", "ignore"] })
      } catch {
        resolve({ code: -1, stdout: "" })
        return
      }
      const timer = setTimeout(() => {
        child.kill("SIGKILL")
        finish(-1)
      }, timeoutMs)
      child.on("error", () => finish(-1))
      child.on("close", (code) => finish(code ?? -1))
      child.stdout?.setEncoding("utf8")
      child.stdout?.on("data", (s: string) => {
        stdout += s
      })
      child.stdin?.on("error", () => {}) // a child that exits before reading its stdin: EPIPE is not ours to report
      child.stdin?.end(stdin)
    })
}

// The sibling's pure functions: chatlog's stdout -> an effect, and an effect placed into an opencode hook's argument.
export type Answer = (event: string, out: string) => Effect
export type Apply = (api: Api, hook: string, effect: Effect, arg: any) => Applied

// Deps is what an entry's factory takes: a test passes a fake runner and fake answer/apply.
export type Deps = { run: Runner; log: (s: string) => void; answer?: Answer; apply?: Apply }

async function placers(deps: Deps): Promise<{ answer: Answer; apply: Apply }> {
  const answer = deps.answer ?? (await import("./answer.ts")).answer
  const apply = deps.apply ?? (await import("./apply.ts")).apply
  return { answer, apply }
}

// writeBack copies what apply returned into the object opencode holds, keeping its objects, arrays and array elements
// in place: opencode may hold on to a part or a system entry itself, so an existing element is never swapped for a copy.
function writeBack(target: any, src: any): void {
  if (target === src || !target || !src || typeof target !== "object" || typeof src !== "object") return
  for (const [k, v] of Object.entries(src)) {
    const t = target[k]
    if (Array.isArray(t) && Array.isArray(v)) {
      // apply only appends: push the new tail. A shorter v (apply never makes one) leaves t as it is, never truncated.
      if (t !== v && v.length > t.length) t.push(...v.slice(t.length))
    } else if (t && v && typeof t === "object" && typeof v === "object" && !Array.isArray(t) && !Array.isArray(v)) {
      writeBack(t, v)
    } else {
      target[k] = v
    }
  }
}

export type Fired = { throw: string; hold: string }
const NONE: Fired = { throw: "", hold: "" }

// fire is one opencode hook call through chatlog: translate, run `chatlog hook EVENT`, answer, apply, written back
// into arg. held is context kept earlier for this point, placed before the answer's own. holdOnly: the hook has no
// place of its own (a synthesized session start), so the context is only held. Fail-open: a non-zero exit or any
// exception logs one line and leaves arg unchanged; the caller throws Fired.throw itself.
export async function fire(deps: Deps, api: Api, hook: string, arg: any, ctx: Ctx, held = "", holdOnly = false): Promise<Fired> {
  try {
    const { answer, apply } = await placers(deps)
    const t = translate(api, hook, arg, ctx)
    let effect: Effect | null = null
    if (t) {
      const r = await deps.run(t.event, JSON.stringify(t.input))
      if (r.code !== 0) deps.log(`chatlog: hook ${t.event} exited ${r.code}; opencode left unchanged`)
      else effect = answer(t.event, r.stdout)
    }
    if (held) {
      effect = effect ?? { context: "", deny: "", log: [] }
      effect = { ...effect, context: [held, effect.context].filter(Boolean).join("\n\n") }
    }
    if (!effect) return NONE
    for (const line of effect.log) deps.log(line)
    if (holdOnly) return { throw: "", hold: effect.context }
    // a refusal is decided before apply may fail on the argument: fail-open never lets a refused call run
    if (hook === "tool.execute.before" && effect.deny !== "") return { throw: effect.deny, hold: "" }
    const applied = apply(api, hook, effect, arg)
    writeBack(arg, applied.arg)
    return { throw: applied.throw, hold: applied.hold }
  } catch (e) {
    deps.log(`chatlog: ${hook} failed: ${e instanceof Error ? e.message : String(e)}; opencode left unchanged`)
    return { throw: "", hold: held } // context drained for this point is kept for the next one, not lost
  }
}

// heldStore keeps context by key (a session, a call) until the point that can place it drains it.
export function heldStore() {
  const m = new Map<string, string[]>()
  return {
    add(key: string, text: string) {
      if (!key || !text) return
      m.set(key, [...(m.get(key) ?? []), text])
    },
    drain(key: string): string {
      const v = m.get(key) ?? []
      m.delete(key)
      return v.join("\n\n")
    },
  }
}
