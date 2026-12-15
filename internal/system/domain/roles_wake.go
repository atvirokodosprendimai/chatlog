// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "slices"

// The roles and texts of the wake part (see parts.go): a row a part needs beyond coreRoles goes here. The texts are
// kept in one list per package so the packages of the part change side by side.
var (
	wakeRoles = []Role{
		{Name: "knowledge_solved", Kind: KindPrefixes, Default: None, Reads: "knowledge prefixes pushed only once a solved_by edge leads out of the note"},
	}
	wakeTexts = slices.Concat(wakeListTexts, kvtoolTexts, mcpTexts, channelTexts)
)

// wakeListTexts are the texts internal/wake shows.
var wakeListTexts = []Text{
	{Name: "wake-done-reminder", Accepts: []Var{{Name: "done_key", Source: "the situations role, <g>, /done"}},
		Default: `== THEN: kv_write {done_key} = "<that LOADED line>" for the situation the reminder names; that ends the reminder`},
	{Name: "wake-not-done", Accepts: []Var{{Name: "source", Source: "the hook's input, cut and cleaned"}, {Name: "since", Source: "when the wake became owed, RFC 3339 UTC"}, {Name: "dir", Source: "the dump directory, shell-quoted"}, {Name: "done_key", Source: "the situations role, <g>, /done"}},
		Default: "WAKE NOT DONE ({source}, since {since}): run chatlog wake --dump {dir}, read EVERY page in ONE turn in parallel, then kv_write {done_key} = its LOADED line, tell the user."},
	{Name: "wake-more-owed", Accepts: []Var{{Name: "n", Source: "how many owed situations are not named"}, {Name: "prefix", Source: "the situations role"}},
		Default: "(+{n} more owed: kv_read prefix {prefix} and look for /armed)"},
}

// kvtoolTexts are the texts internal/kvtool shows.
var kvtoolTexts = []Text{}

// mcpTexts are the texts the MCP server shows: its instructions and one description per tool (mcp-<tool>).
var mcpTexts = []Text{
	{Name: "mcp-instructions", Default: MCPInstructions},
	{Name: "mcp-chat_search", Default: mcpRecord + "Search it by meaning and exact words, in any language. Each hit has score, session, time, cwd, project, the user's words, the head of the answer, and how to fetch the whole. A `degraded` field says which step did not run. A hit is what was said then, not the state now."},
	{Name: "mcp-chat_get", Default: mcpRecord + "Fetch one whole exchange by the id from chat_search, tool output included, or one byte range of it (offset + length, as a note points: chat:ID@FROM-TO is offset FROM, length TO-FROM). Bounded: when next_offset is present, call again with it."},
	{Name: "mcp-chat_archive", Default: "The one way to move a row in or out of the archive (rows kept but hidden from every read unless chat_search asks for archive: true). archived false restores row `id` ONLY: say in `why` what you checked that says it still holds. The answer lists its archived neighbours (the same source, the same entity of a fact, a replaced version) with id and one line, best linked first: read each, and restore the ones that still hold, one by one; nothing is restored for you. archived true puts a row back."},
	{Name: "mcp-chat_status", Default: "State of the record of what the user and the assistant said and did: exchanges, cut ones, pending embeds, last ingest, time range, by project."},
	{Name: "mcp-chat_tail", Default: mcpRecord + "Read it back from the end: a project's latest exchanges, oldest first, about `bytes` of text per page. After a compaction or at the start of a session, page back with next_before until you have enough of the day before. An exchange larger than the page is cut; total_bytes says so and chat_get pages it."},
	{Name: "mcp-kv_read", Accepts: []Var{{Name: "stale", Source: "the stale, records and stale_after roles"}},
		Default: "The session's own notes: one short line per key, a pointer (chat:<id>, file:line, sha, URL), never the payload. Read many in one call: each named key and every key under a prefix (\"\" is all), its last value, sorted by key. Each key has `age`; `stale: true` is {stale}: the state then: check, rewrite or delete. A long note shows `has_body`; its text comes with full 1. More in the parameters and `chatlog instructions`."},
	{Name: "mcp-kv_search", Default: "Find the session's own notes by meaning, when the key is not known. Give `queries` too: other phrasings of the subject (two recommended; with query at most 8), a key's best score wins. Each key at its last value, nearest first, with the cosine score (compare within one result only). Only the head (the set value) is indexed, never a body; a hit shows has_body. A note written in the last interval (30 s) may not have its vector yet. with_deleted 1 also finds deleted notes, at the value they had, marked deleted_at. mode fts finds them by their words instead (any word of the query in the key or head, best bm25 first, score larger is better): milliseconds, no embedder, a note found as soon as it is written."},
	{Name: "mcp-kv_write", Accepts: []Var{{Name: "body_max", Source: "the store's body limit"}},
		Default: "Write the session's notes, many keys in one transaction: one bad entry writes nothing; old rows never change. A value is ONE line, the head: what to do, where its payload is (\"draft ready for review -> chat:1234\"). Under 200 bytes; past that, or a set without global/ shadowing a live global note, kept with a warning; past 500 refused. A first write to an unknown CHATLOG_PROJECT word makes that project and warns. A key: up to 5 segments by /, no spaces. expires {\"<key>\": \"12h\" | \"7d\" | RFC3339}: stale after that. A del is soft (with_deleted 1 finds it), refused if it leaves live children or under a lock/ note; only chatlog kv lock|unlock changes locks. if_absent [keys] / if_value {{key: expected}}: refused whole unless each key has no live value / holds that value, in the same transaction; refusals name each key's value, time and project (claim: if_absent [\"job/7\"]). body {{key: text}}: long text up to {body_max} kept on the key (head still required); a set without body keeps it, body {{key: \"\"}} drops it (warned; history kept)."},
	{Name: "mcp-kv_link", Accepts: []Var{{Name: "predicates", Source: "the store's predicates"}, {Name: "advice", Source: "the store's link advice"}, {Name: "by", Source: "the store's by values"}},
		Default: "Relate the session's notes, instead of writing \"-> X\" inside a value: many edges s -p-> o in one transaction, one bad edge writes nothing; loops refused; append-only like kv_write, a delete is a tombstone, so kv_read at sees edges as they stood. p is one of: {predicates}. {advice} by says who stated an edge ({by}); it is read back with the edge. Read them back with kv_read follow 1 (both directions) or linked_to."},
	{Name: "mcp-kv_queue", Accepts: []Var{{Name: "ops", Source: "the queue's operations"}},
		Default: "A kv prefix as an append-only log with two readers: a queue that is a task list (claim takes an item atomically, two claimers never get the same one; done marks it and never deletes; ls counts open/claimed/done and progress k/N) and pub/sub (each subscriber reads after its own cursor, ack moves only that cursor). Items are plain notes <prefix>/<seq>, seq never reused, heads `[ ] item`, `[~] item | claimed by=..`, `[x] item | done ..`, so kv_read reads them too. Each push emits one event. archive soft-deletes a finished list (kv_read with_deleted 1 still reads it). Ops: {ops}. More: `chatlog q --help`."},
}

// mcpRecord opens the descriptions of the tools that read the record.
const mcpRecord = "The record of what the user and the assistant said and did: each result is one exchange, the user's message, the assistant's actions with tool output, and its answer. "

// MCPInstructions is the default of the text mcp-instructions, the rules of use the MCP server sends at initialize. It
// is a const so the CLI's own instructions, a const, can hold the default.
const MCPInstructions = `How to use chatlog (rules):
  1. chat_* is the record, tool calls included; kv_* your own notes: kv_write set {"<key>": "<one line>"}, del [keys].
  2. A short or unclear message, or a correction: chat_search the user's own words first, say the #id or "nothing".
  3. After a compaction: kv_read the prefixes that hold your state and rules, then chat_tail back with next_before.
  4. A value is a pointer under 200 bytes ("draft ready for review -> chat:1234"); relate notes with kv_link.
  5. Keys: one prefix per kind of note (state, what waits on the user, rules, checked facts); kv_read stale 1 lists old ones.
  6. Hook rules live in kv notes; ` + "`chatlog instructions`" + ` has the shapes.
  7. chat_* read the user's own session; origin=subagent or all widens; archive=true adds the archive (chat_archive restores).
  8. kv_* act on this project's notes and global/; project= names another (alias, short sha, key; * all).
`

// channelTexts are the texts internal/channel and internal/knowpush show.
var channelTexts = []Text{}
