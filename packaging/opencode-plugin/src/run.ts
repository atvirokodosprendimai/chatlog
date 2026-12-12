// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// run is the shell both entries share. realRunner is the one place the plugin touches a process: it runs
// `chatlog hook EVENT` with the Claude hook JSON on stdin and collects what it prints (socket discovery, project
// naming, fallback and the 3 s budget are chatlog's own). fire is one hook call: translate, run, answer, apply.

import { spawn } from "node:child_process"
import { translate } from "./translate.ts"
import type { Api, Applied, Ctx, Effect } from "./types.ts"

// Runner runs one chatlog hook event. code is the child's exit code, or a negative code when it did not run to an exit
// of its own (below); why then says so in words, for the log line.
export type Runner = (event: string, stdin: string) => Promise<{ code: number; stdout: string; why?: string }>

export const NOT_STARTED = -1 // no binary, or spawn refused
export const TIMED_OUT = -2 // killed at the bound
export const OVER_CAP = -3 // killed: stdout past STDOUT_CAP
export const KILLED = -4 // ended by a signal the plugin did not send

// DRAIN_MS is how long stdout may still flow after the child exits. A grandchild that inherited the pipe (a server
// `chatlog hook` autostarted) holds it open, so `close` may come only when the bound kills the call.
const DRAIN_MS = 100
// STDOUT_CAP bounds what one answer may print; chatlog prints one hook JSON object, far below it.
const STDOUT_CAP = 1 << 20

// Outside is what realRunner touches beyond its arguments, passed in so a test drives a fake child and clock.
type Outside = {
  spawn?: typeof spawn
  setTimeout?: (fn: () => void, ms: number) => unknown
  clearTimeout?: (t: any) => void
}

// timeoutFrom reads CHATLOG_OPENCODE_TIMEOUT_MS: a number of ms above 0 and at most 2^31-1 (what a timer holds; a
// larger bound would fire at once and kill every call). Anything else takes 5000, and warn says so for the log.
export function timeoutFrom(env: NodeJS.ProcessEnv): { ms: number; warn: string } {
  const raw = env.CHATLOG_OPENCODE_TIMEOUT_MS
  if (raw === undefined || raw === "") return { ms: 5000, warn: "" }
  const n = Number(raw)
  if (Number.isFinite(n) && n > 0 && n <= 2_147_483_647) return { ms: n, warn: "" }
  return { ms: 5000, warn: `chatlog: CHATLOG_OPENCODE_TIMEOUT_MS=${JSON.stringify(raw)} is not a bound in ms (1..2147483647); using 5000` }
}

// STDERR_CAP bounds what is kept of the child's stderr: its first line names why a non-zero exit happened.
const STDERR_CAP = 4096

// realRunner spawns `${bin} hook EVENT`. bin defaults to CHATLOG_BIN, else "chatlog"; the bound to timeoutFrom(env).
// spawn and the timers default to Node's. It never throws or rejects.
export function realRunner(opts: { bin?: string; timeoutMs?: number; env?: NodeJS.ProcessEnv } & Outside = {}): Runner {
  const env = opts.env ?? process.env
  const bin = opts.bin ?? (env.CHATLOG_BIN || "chatlog")
  const timeoutMs = opts.timeoutMs ?? timeoutFrom(env).ms
  const spawnFn = opts.spawn ?? spawn
  const setT = opts.setTimeout ?? setTimeout
  const clearT = opts.clearTimeout ?? clearTimeout
  const notStarted = (e: unknown) =>
    `could not start "${bin}" (${e instanceof Error ? e.message : String(e)}); CHATLOG_BIN or PATH names it`
  return (event, stdin) =>
    new Promise((resolve) => {
      let done = false
      let stdout = ""
      let stderr = ""
      let bytes = 0
      let timer: unknown
      let drain: unknown
      let child: ReturnType<typeof spawn> | undefined
      const finish = (code: number, why = "") => {
        if (done) return
        done = true
        clearT(timer)
        if (drain !== undefined) clearT(drain)
        resolve(why ? { code, stdout, why } : { code, stdout })
      }
      // release lets go of the child's output pipes, each on its own and never throwing (a grandchild may hold them)
      const release = () => {
        try {
          child?.stdout?.destroy()
        } catch {}
        try {
          child?.stderr?.destroy()
        } catch {}
      }
      // kill ends the child and lets go of its stdout, so a grandchild holding the pipe keeps no listener of ours alive
      const kill = () => {
        try {
          child?.kill("SIGKILL")
        } catch {}
        release()
      }
      // exited: an exit code of its own is the result (a non-zero one with the first line chatlog wrote to stderr, which
      // says why: e.g. PreCompact's exit 2); no code means a signal the plugin did not send
      const exited = (code: number | null, signal: string | null) => {
        if (code === null) return finish(KILLED, `was killed by ${signal ?? "a signal"}`)
        const line = stderr.split("\n").find((l) => l.trim() !== "") ?? ""
        finish(code, code !== 0 && line ? `exited ${code}: ${line.trim()}` : "")
      }
      try {
        child = spawnFn(bin, ["hook", event], { env, stdio: ["pipe", "pipe", "pipe"] })
      } catch (e) {
        finish(NOT_STARTED, notStarted(e))
        return
      }
      try {
        timer = setT(() => {
          kill()
          finish(TIMED_OUT, `timed out after ${timeoutMs} ms (killed; CHATLOG_OPENCODE_TIMEOUT_MS sets the bound)`)
        }, timeoutMs)
        child.on("error", (e) => finish(NOT_STARTED, notStarted(e)))
        // exit starts a short drain of stdout, then finishes with what came; close (stdio done) finishes at once
        child.on("exit", (code, signal) => {
          if (done || drain !== undefined) return
          drain = setT(() => {
            release()
            exited(code, signal)
          }, DRAIN_MS)
        })
        child.on("close", (code, signal) => exited(code, signal))
        child.stdout?.setEncoding("utf8")
        child.stdout?.on("data", (s: string) => {
          if (done) return
          bytes += Buffer.byteLength(s)
          if (bytes > STDOUT_CAP) {
            kill()
            stdout = ""
            finish(OVER_CAP, `printed over ${STDOUT_CAP} bytes (killed)`)
            return
          }
          stdout += s
        })
        child.stderr?.setEncoding("utf8")
        child.stderr?.on("data", (s: string) => {
          if (stderr.length < STDERR_CAP) stderr = (stderr + s).slice(0, STDERR_CAP)
        })
        child.stdin?.on("error", () => {}) // a child that exits before reading its stdin: EPIPE is not ours to report
        child.stdin?.end(stdin)
      } catch (e) {
        // wiring a started child failed: end it, and still resolve (never reject)
        kill()
        finish(NOT_STARTED, notStarted(e))
      }
    })
}

// The sibling's pure functions: chatlog's stdout -> an effect, and an effect placed into an opencode hook's argument.
export type Answer = (event: string, out: string) => Effect
export type Apply = (api: Api, hook: string, effect: Effect, arg: any) => Applied

// Deps is what an entry's factory takes: a test passes a fake runner and fake answer/apply. fail, when given, takes
// the line of a failed run (else log does); ok is told each time chatlog answered with exit 0, so the log forgets
// its failure lines and the next outage logs again.
export type Deps = { run: Runner; log: (s: string) => void; fail?: (s: string) => void; ok?: () => void; answer?: Answer; apply?: Apply }

async function placers(deps: Deps): Promise<{ answer: Answer; apply: Apply }> {
  const answer = deps.answer ?? (await import("./answer.ts")).answer
  const apply = deps.apply ?? (await import("./apply.ts")).apply
  return { answer, apply }
}

// writeBack copies what apply returned into the object opencode holds, keeping its objects, arrays and array elements
// in place: opencode may hold on to a part or a system entry itself, so an existing element is never swapped for a copy.
function writeBack(target: any, src: any, seen: WeakSet<object> = new WeakSet()): void {
  if (target === src || !target || !src || typeof target !== "object" || typeof src !== "object") return
  if (seen.has(src)) return // a cycle in the argument (structuredClone keeps cycles): each object is walked once
  seen.add(src)
  for (const [k, v] of Object.entries(src)) {
    const t = target[k]
    if (Array.isArray(t) && Array.isArray(v)) {
      // apply only appends: push the new tail. A shorter v (apply never makes one) leaves t as it is, never truncated.
      if (t !== v && v.length > t.length) t.push(...v.slice(t.length))
    } else if (t && v && typeof t === "object" && typeof v === "object" && !Array.isArray(t) && !Array.isArray(v)) {
      writeBack(t, v, seen)
    } else if (t !== v) {
      target[k] = v // only a changed leaf is written: a frozen or getter-only field opencode left alone is never touched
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
  // say logs and never throws: a log that fails must not turn a refusal into a pass, nor fail-open into a throw
  const say = (line: string, to: (s: string) => void = deps.log) => {
    try {
      to(line)
    } catch {}
  }
  let placing = false // set once writeBack starts: from then on held text may already sit in opencode's argument
  try {
    const { answer, apply } = await placers(deps)
    const t = translate(api, hook, arg, ctx)
    let effect: Effect | null = null
    if (t) {
      const r = await deps.run(t.event, JSON.stringify(t.input))
      if (r.code !== 0) say(`chatlog: hook ${t.event} ${r.why || `exited ${r.code}`}; opencode left unchanged`, deps.fail ?? deps.log)
      else {
        deps.ok?.()
        effect = answer(t.event, r.stdout)
      }
    }
    if (held) {
      effect = effect ?? { context: "", deny: "", log: [] }
      effect = { ...effect, context: [held, effect.context].filter(Boolean).join("\n\n") }
    }
    if (!effect) return NONE
    for (const line of effect.log) say(line)
    if (holdOnly) return { throw: "", hold: effect.context }
    // a refusal is decided before apply may fail on the argument: fail-open never lets a refused call run
    if (hook === "tool.execute.before" && effect.deny !== "") return { throw: effect.deny, hold: "" }
    const applied = apply(api, hook, effect, arg)
    placing = true
    writeBack(arg, applied.arg)
    return { throw: applied.throw, hold: applied.hold }
  } catch (e) {
    say(`chatlog: ${hook} failed: ${e instanceof Error ? e.message : String(e)}; opencode left unchanged`)
    // context drained for this point is kept for the next one, unless writeBack had started: it may be placed already,
    // and a text placed twice is worse than one lost
    return { throw: "", hold: placing ? "" : held }
  }
}
