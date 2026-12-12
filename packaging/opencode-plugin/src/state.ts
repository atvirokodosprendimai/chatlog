// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// state is all the plugin keeps between hook calls. Every store is bounded, so the plugin's memory stays flat however
// long opencode runs: at most maxKeys keys (the oldest-written key is evicted), and held text at most maxBytes per key.

// Capped is a Map-like store of at most maxKeys keys.
export type Capped<V> = {
  get(key: string): V | undefined
  set(key: string, value: V): void
  has(key: string): boolean
  delete(key: string): boolean
  keys(): IterableIterator<string>
  readonly size: number
}

// capped keeps at most maxKeys keys (at least 1). set of a new key past the cap evicts the oldest-written key; set of
// an existing key moves it to the newest place, so a key written often is the last to go.
export function capped<V>(maxKeys: number): Capped<V> {
  const cap = Math.max(1, Math.floor(maxKeys) || 1)
  const m = new Map<string, V>()
  return {
    get: (key) => m.get(key),
    set(key, value) {
      m.delete(key) // a Map keeps insertion order: delete then set makes the key the newest
      m.set(key, value)
      while (m.size > cap) m.delete(m.keys().next().value as string)
    },
    has: (key) => m.has(key),
    delete: (key) => m.delete(key),
    keys: () => m.keys(),
    get size() {
      return m.size
    },
  }
}

const SEP = "\u0000" // cannot appear in an opencode session or call id

// callKey is the held-context key of one tool call: its session and its call id. No call id, no key ("").
export function callKey(session: string, id: string): string {
  return id ? `${session}${SEP}${id}` : ""
}

// inSession is true for every callKey of that session; an empty session matches nothing (callKey of an empty session
// still keys a call, and a delete without an id must not drop every such call).
export function inSession(session: string): (key: string) => boolean {
  if (!session) return () => false
  const prefix = `${session}${SEP}`
  return (key) => key.startsWith(prefix)
}

const SEP_BYTES = 2 // the "\n\n" drain puts between two pieces

// tail is the last maxBytes UTF-8 bytes of text, cut forward to a character boundary.
function tail(text: string, maxBytes: number): string {
  const b = Buffer.from(text, "utf8")
  if (b.length <= maxBytes) return text
  let start = b.length - maxBytes
  while (start < b.length && (b[start] & 0xc0) === 0x80) start++ // a continuation byte: not a character's start
  return b.subarray(start).toString("utf8")
}

type Held = { pieces: string[]; bytes: number }

// heldStore keeps context by key (a session, a call) until the point that can place it drains it. A key's held text
// (pieces joined by "\n\n") stays within maxBytes UTF-8 bytes, keeping the newest: the oldest pieces are dropped first,
// and a single piece longer than the cap keeps its last maxBytes bytes.
// MAX_KEYS and MAX_HELD_BYTES are the plugin's bounds (README promise 6): keys per store, held bytes per key.
export const MAX_KEYS = 1000
export const MAX_HELD_BYTES = 65536

export function heldStore({ maxKeys = MAX_KEYS, maxBytes = MAX_HELD_BYTES }: { maxKeys?: number; maxBytes?: number } = {}) {
  const m = capped<Held>(maxKeys)
  const cap = Math.max(1, Math.floor(maxBytes) || 1) // at least one byte: a NaN or 0 cap would bound nothing or keep ""
  return {
    add(key: string, text: string) {
      if (!key || !text) return
      const h = m.get(key) ?? { pieces: [], bytes: 0 }
      m.set(key, h) // new or refreshed to newest
      h.bytes += (h.pieces.length ? SEP_BYTES : 0) + Buffer.byteLength(text, "utf8")
      h.pieces.push(text)
      while (h.bytes > cap && h.pieces.length > 1) {
        h.bytes -= Buffer.byteLength(h.pieces.shift() as string, "utf8") + SEP_BYTES
      }
      if (h.bytes > cap) {
        h.pieces[0] = tail(h.pieces[0], cap)
        h.bytes = Buffer.byteLength(h.pieces[0], "utf8")
        if (h.bytes === 0) m.delete(key) // the cut left no whole character: hold nothing rather than an empty slot
      }
    },
    drain(key: string): string {
      const h = m.get(key)
      m.delete(key)
      return h ? h.pieces.join("\n\n") : ""
    },
    // dropWhere deletes every key pred is true for (a deleted session's entries).
    dropWhere(pred: (key: string) => boolean) {
      for (const k of [...m.keys()]) if (pred(k)) m.delete(k)
    },
  }
}
