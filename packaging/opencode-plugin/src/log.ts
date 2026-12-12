// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// The plugin's log port (Deps.log). onceLog prints each distinct line once until forget() (called when chatlog
// answers again), so a missing binary or an outage logs one line, not one per hook, and the next outage logs again;
// the lines it remembers are bounded. The sink is opencode's logger when it gives one (1.x: the plugin input's
// client.app.log, SDK 1.19.4); 2.x gives a plugin no logger, so its sink is stderr.

import { capped, type Capped } from "./state.ts"

// Sink takes one line; it may return a promise (opencode's client answers {data} or {error}).
export type Sink = (line: string) => unknown

// OnceLog is a log function for lines that stand (an answer's own notes: once per load) with fail() for lines of a
// failed run (once until forget(), called when chatlog answers again, so the next outage logs again).
export type OnceLog = ((line: string) => void) & { fail(line: string): void; forget(): void }

// onceLog: a line seen before is dropped; a new one is remembered (at most cap lines per kind, the oldest forgotten
// first, by the same capped store as every other piece of plugin state) and sent to sink. A sink that throws, rejects
// or answers {error} sends that line to fallback instead. forget() drops only the failure lines.
export function onceLog(sink: Sink, fallback: (line: string) => void, cap = 256): OnceLog {
  const seen = capped<true>(cap)
  let failed = capped<true>(cap)
  const send = (line: string) => {
    try {
      const r: any = sink(line)
      if (r && typeof r.then === "function") r.then((v: any) => v?.error && fallback(line), () => fallback(line))
    } catch {
      fallback(line)
    }
  }
  const once = (store: () => Capped<true>) => (line: string) => {
    const s = store()
    if (s.has(line)) return
    s.set(line, true)
    send(line)
  }
  return Object.assign(once(() => seen), {
    fail: once(() => failed),
    forget() {
      if (failed.size > 0) failed = capped<true>(cap)
    },
  })
}

// stderr is the last resort: it writes outside opencode's own log (and may show in its TUI), and never throws.
export function stderr(line: string): void {
  try {
    process.stderr.write(line + "\n")
  } catch {}
}

// clientSink is opencode 1.x's logger: client.app.log({ body: { service, level, message } }) (SDK 1.19.4
// dist/gen/sdk.gen.d.ts class App, types.gen.d.ts AppLogData). null when the client has none.
export function clientSink(client: any): Sink | null {
  if (typeof client?.app?.log !== "function") return null
  return (line) => client.app.log({ body: { service: "chatlog", level: "warn", message: line } })
}
