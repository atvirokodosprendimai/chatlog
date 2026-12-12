// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// The plugin's log port (Deps.log). onceLog prints each distinct line once per plugin load, so a missing binary does
// not log one line per hook; the lines it remembers are bounded. The sink is opencode's logger when it gives one
// (1.x: the plugin input's client.app.log, SDK 1.19.4); 2.x gives a plugin no logger, so its sink is stderr.

import { capped } from "./state.ts"

// Sink takes one line; it may return a promise (opencode's client answers {data} or {error}).
export type Sink = (line: string) => unknown

// onceLog: a line seen before is dropped; a new one is remembered (at most cap lines, the oldest forgotten first,
// by the same capped store as every other piece of plugin state) and sent to sink. A sink that throws, rejects or
// answers {error} sends that line to fallback instead.
export function onceLog(sink: Sink, fallback: (line: string) => void, cap = 256): (line: string) => void {
  const seen = capped<true>(cap)
  return (line) => {
    if (seen.has(line)) return
    seen.set(line, true)
    try {
      const r: any = sink(line)
      if (r && typeof r.then === "function") r.then((v: any) => v?.error && fallback(line), () => fallback(line))
    } catch {
      fallback(line)
    }
  }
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
