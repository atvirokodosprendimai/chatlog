// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// run is the one place the plugin touches a process: it runs `chatlog hook EVENT` with the Claude hook JSON on stdin
// and collects what it prints. Socket discovery, project naming, fallback and the 3 s budget are chatlog's own.

import { spawn } from "node:child_process"

// Runner runs one chatlog hook event; code -1 means it did not run to an exit (no binary, killed at the bound).
export type Runner = (event: string, stdin: string) => Promise<{ code: number; stdout: string }>

// realRunner spawns `${bin} hook EVENT`. bin defaults to CHATLOG_BIN, else "chatlog"; the bound to
// CHATLOG_OPENCODE_TIMEOUT_MS, else 5000. It never throws or rejects.
export function realRunner(opts: { bin?: string; timeoutMs?: number; env?: NodeJS.ProcessEnv } = {}): Runner {
  const env = opts.env ?? process.env
  const bin = opts.bin ?? (env.CHATLOG_BIN || "chatlog")
  const fromEnv = Number(env.CHATLOG_OPENCODE_TIMEOUT_MS)
  const timeoutMs = opts.timeoutMs ?? (fromEnv > 0 ? fromEnv : 5000)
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
