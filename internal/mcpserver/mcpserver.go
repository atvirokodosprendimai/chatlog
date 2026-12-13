// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package mcpserver is the stdio MCP server, behind which mcp-go sits. It only talks to the socket.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/kvlock"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/playbook"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

const what = "The record of what the user and the assistant said and did: each result is one exchange, the user's message, the assistant's actions with tool output, and its answer. "

func jsonResult(v any, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(string(b)), nil
}

// usesResult is jsonResult for an answer that is a JSON array: when the read also read the projects the reading one
// uses (store.UsesKey), one line `uses: [A, C]` comes before the JSON, and when names of the note name no project the
// line goes on ` unknown: [billng]` (with `uses: []` when none resolved); with neither the text is jsonResult's, byte
// for byte.
func usesResult(uses, unknown []string, v any, err error) (*mcp.CallToolResult, error) {
	if err != nil || len(uses)+len(unknown) == 0 {
		return jsonResult(v, err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	line := "uses: [" + strings.Join(uses, ", ") + "]"
	if len(unknown) > 0 {
		line += " unknown: [" + strings.Join(unknown, ", ") + "]"
	}
	return mcp.NewToolResultText(line + "\n" + string(b)), nil
}

// Core is the rules of use every session follows: printed by `chatlog instructions --core` and sent as the MCP
// server's instructions at initialize, so a session knows them before its first call.
const Core = playbook.Rule + `
How to use chatlog (rules):
  1. chat_* is the record, tool calls included; kv_* your own notes: kv_write set {"<key>": "<one line>"}, del [keys].
  2. A short or unclear message, or a correction: chat_search the user's own words first, say the #id or "nothing".
  3. After a compaction: kv_read prefixes [now/ waits/ rule/ fact/ tool/], then chat_tail back with next_before.
  4. A value is a pointer under 200 bytes ("WAIT user: notes draft -> chat:1234"); relate notes with kv_link.
  5. Keys: now/ state (stale in 12 h), waits/ what waits on the user, rule/ the user's rules, tool/, fact/ true until changed.
  6. Hook rules live in kv (hook/prompt/, sit/<g>, hook/check/rule/<n>); ` + "`chatlog instructions`" + ` has the shapes.
  7. chat_* read the user's own session; origin=subagent or all widens; archive=true adds the archive (chat_archive restores).
  8. kv_* act on this project's notes and global/; project= names another (alias, short sha, key; * all).
`

// newServer is the server with its tools, for the project of the directory it was started in (Claude Code starts the
// server in the project's directory); split from Serve so a test can read what a client would be told.
func newServer(c *api.Client, version string) *server.MCPServer {
	cwd, _ := os.Getwd()
	return newServerFor(c, version, hereOf(c, cwd)) // the one resolver: chat_tail's default and every kv call's
}

// hereOf is the project of the directory the MCP server runs in, keyed as the server's root cache keys it, so the
// MCP default is the key the hooks and the CLI use there. No client (a test) or no answer leaves the resolved key.
func hereOf(c *api.Client, cwd string) project.ID {
	id := project.Resolve(cwd, nil)
	if c == nil {
		return id
	}
	// wall time: the wait is an OS wait on the socket, and a server that does not answer must not hold the start
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return c.ProjectOf(ctx, id)
}

// newServerFor is newServer for a given project: its name is in the tool texts, so a test that measures them passes a
// fixed one instead of the checkout's directory (and CHATLOG_PROJECT) it happens to run in.
func newServerFor(c *api.Client, version string, here project.ID) *server.MCPServer {
	projDesc := "default " + here.Name + ": this project's notes and the global ones (a key under global/ is global); another project: its alias, short sha ([526abcd]) or key; \"*\" reads all, never writes"
	s := server.NewMCPServer("chatlog", version, server.WithInstructions(Core))
	s.AddTool(mcp.NewTool("chat_search",
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDescription(what+"Search it by meaning and exact words, in any language. Each hit has score, session, time, cwd, project, the user's words, the head of the answer, and how to fetch the whole. A `degraded` field says which step did not run. A hit is what was said then, not the state now."),
		mcp.WithString("query", mcp.Required(), mcp.Description("what to find, in the user's words if you have them")),
		mcp.WithNumber("limit", mcp.Description("results, default 10")),
		mcp.WithString("since", mcp.Description("YYYY-MM-DD or RFC3339, only exchanges from then on")),
		mcp.WithString("repo", mcp.Description("part of a cwd or a project name")),
		mcp.WithString("until", mcp.Description("YYYY-MM-DD or RFC3339, only exchanges before then (exclusive: since and until tile); a date is the start of that day")),
		mcp.WithString("role", mcp.Enum("user", "assistant", "any"), mcp.Description("user: the query must match the user's words only; assistant: the answer only; any (default): both. Matches by words in that role's text, not by meaning alone")),
		mcp.WithString("origin", mcp.Description("whose window: default the user's own session; subagent (what subagents did) or all")),
		mcp.WithBoolean("archive", mcp.Description("true: also search the archive, rows kept but hidden by default because they are old and maybe no longer true; a hit says archived: true")),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		q, err := r.RequireString("query")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return jsonResult(c.Search(ctx, search.Request{Query: q, Limit: r.GetInt("limit", 10), Since: r.GetString("since", ""), Until: r.GetString("until", ""), Role: r.GetString("role", ""), Repo: r.GetString("repo", ""), Origin: r.GetString("origin", ""), Archive: r.GetBool("archive", false)}))
	})
	s.AddTool(mcp.NewTool("chat_get",
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDescription(what+"Fetch one whole exchange by the id from chat_search, tool output included, or one byte range of it (offset + length, as a note points: chat:ID@FROM-TO is offset FROM, length TO-FROM). Bounded: when next_offset is present, call again with it."),
		mcp.WithNumber("id", mcp.Required(), mcp.Description("the exchange id")),
		mcp.WithNumber("offset", mcp.Description("byte offset: a previous next_offset, or the start of a range")),
		mcp.WithNumber("length", mcp.Description("bytes to return from offset; absent is a whole page")),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := r.RequireInt("id")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return jsonResult(c.Get(ctx, int64(id), r.GetInt("offset", 0), r.GetInt("length", 0)))
	})
	s.AddTool(mcp.NewTool("chat_archive",
		mcp.WithDescription("The one way to move a row in or out of the archive (rows kept but hidden from every read unless chat_search asks for archive: true). archived false restores row `id` ONLY: say in `why` what you checked that says it still holds. The answer lists its archived neighbours (the same source, the same entity of a fact, a replaced version) with id and one line, best linked first: read each, and restore the ones that still hold, one by one; nothing is restored for you. archived true puts a row back."),
		mcp.WithNumber("id", mcp.Required(), mcp.Description("the exchange id, from chat_search")),
		mcp.WithBoolean("archived", mcp.Required(), mcp.Description("false restores, true archives")),
		mcp.WithString("why", mcp.Description("required to restore: what you checked")),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := r.RequireInt("id")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		archived, err := r.RequireBool("archived")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return jsonResult(c.Archive(ctx, api.ArchiveRequest{ID: int64(id), Archived: archived, Why: r.GetString("why", "")}))
	})
	s.AddTool(mcp.NewTool("chat_status",
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDescription("State of the record of what the user and the assistant said and did: exchanges, cut ones, pending embeds, last ingest, time range, by project."),
	), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return jsonResult(c.Status(ctx))
	})
	s.AddTool(mcp.NewTool("chat_tail",
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDescription(what+"Read it back from the end: a project's latest exchanges, oldest first, about `bytes` of text per page. After a compaction or at the start of a session, page back with next_before until you have enough of the day before. An exchange larger than the page is cut; total_bytes says so and chat_get pages it."),
		mcp.WithString("project", mcp.Description("default "+here.Name+", the project this server was started in; an alias, a short sha ([526abcd]) or a key names another")),
		mcp.WithString("origin", mcp.Description("default the user's own session; subagent or all")),
		mcp.WithNumber("before", mcp.Description("next_before of the previous page; absent is now")),
		mcp.WithNumber("bytes", mcp.Description("text per page, default 30000, at most 200000")),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return jsonResult(c.Tail(ctx, r.GetString("project", here.Key), r.GetString("origin", ""), int64(r.GetInt("before", 0)), r.GetInt("bytes", api.TailDefault)))
	})
	s.AddTool(mcp.NewTool("kv_read",
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDescription("The session's own notes: one short line per key, a pointer (chat:<id>, file:line, sha, URL), never the payload. Read many in one call: each named key and every key under a prefix (\"\" is all), its last value, sorted by key. Each key has `age`; `stale: true` is a past expires_at, or a now/, waits/, task/, todo/ or promise/ key over 12h (fact/, known/, rule/, tool/ never): the state then: check, rewrite or delete. A long note shows `has_body`; its text comes with full 1. More in the parameters and `chatlog instructions`."),
		mcp.WithString("project", mcp.Description(projDesc)),
		mcp.WithArray("keys", mcp.WithStringItems(), mcp.Description("exact keys")),
		mcp.WithArray("prefixes", mcp.WithStringItems(), mcp.Description("key prefixes, e.g. now/; \"\" is every key")),
		mcp.WithString("at", mcp.Description("RFC3339: the notes as they stood then")),
		mcp.WithString("linked_to", mcp.Description("an object (key or pointer): also reads every key linked to it")),
		mcp.WithString("linked_to_project", mcp.Description("the project it lives in (o_project)")),
		mcp.WithNumber("follow", mcp.Description(fmt.Sprintf("depth 0..%d, %d recommended; 1: kv_link edges, out {p,o}, in {s,p}; 2+ walks them: heads only",
			store.KVWalkMaxDepth, api.FollowRecommended))),
		mcp.WithNumber("inverse", mcp.Description("1: in-edges add inverse (superseded_by); 2+ always")),
		mcp.WithString("context", mcp.Description("ranks the reached keys (follow 2+) by fit: score, ranked_by")),
		mcp.WithBoolean("rerank", mcp.Description(fmt.Sprintf("true: reranker orders best %d (needs context)", search.KVRerankPool))),
		mcp.WithNumber("limit", mcp.Description(fmt.Sprintf("ranked, default %d; else the first N", search.KVRankLimit))),
		mcp.WithNumber("with_deleted", mcp.Description("1 also returns deleted keys at their last value, with deleted_at")),
		mcp.WithNumber("stale", mcp.Description("1: only the stale keys")),
		mcp.WithNumber("full", mcp.Description("1: each note's body too")),
		mcp.WithNumber("keys_only", mcp.Description("1: key, time, age, bytes, stale, has_body and no value")),
		mcp.WithString("changed_since", mcp.Description("RFC3339 or a span back (1h, 7d): only keys written or deleted since; deleted ones need with_deleted 1")),
		mcp.WithNumber("sums", mcp.Description("1: {keys, sums}: integer sums per prefix and folder")),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		req, err := kvReadRequest(r, here.Key)
		if err != nil {
			return jsonResult(nil, err)
		}
		req.Uses = true     // the tool is the read people make: it also reads the projects this one uses (store.UsesKey)
		req.Cwd = here.Root // the server records this root and reads paths from its folder (store/projectpath_words.md)
		switch req.Shape() {
		case api.ShapeWalk:
			return jsonResult(c.KVReadWalk(ctx, req))
		case api.ShapePage:
			return jsonResult(c.KVReadPage(ctx, req))
		case api.ShapeSums:
			return jsonResult(c.KVReadSums(ctx, req))
		}
		out, err := c.KVReadWithUses(ctx, req)
		return usesResult(out.Uses, out.Unknown, out.Keys, err)
	})
	s.AddTool(mcp.NewTool("kv_search",
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDescription("Find the session's own notes by meaning, when the key is not known: each key at its last value, nearest first, with the cosine score (compare within one result only). Only the head (the set value) is indexed, never a body; a hit shows has_body. A note written in the last interval (30 s) may not have its vector yet. with_deleted 1 also finds deleted notes, at the value they had, marked deleted_at. mode fts finds them by their words instead (any word of the query in the key or head, best bm25 first, score larger is better): milliseconds, no embedder, a note found as soon as it is written."),
		mcp.WithString("project", mcp.Description(projDesc)),
		mcp.WithString("query", mcp.Required(), mcp.Description("what to find, a subject")),
		mcp.WithString("prefix", mcp.Description("only keys under it, e.g. fact/")),
		mcp.WithNumber("limit", mcp.Description("default 10")),
		mcp.WithNumber("with_deleted", mcp.Description("1 also finds deleted notes; default 0")),
		mcp.WithString("mode", mcp.Description("semantic (default: by meaning) or fts (by words, fast, no embedder)")),
		mcp.WithArray("queries", mcp.WithStringItems(), mcp.Description("other phrasings of query (with it at most 8); a key's best score wins")),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		q, err := r.RequireString("query")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		qs, err := stringList(r, "queries")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		out, err := c.KVSearchWithUses(ctx, api.KVSearchRequest{Project: r.GetString("project", here.Key), Cwd: here.Root, Query: q, Queries: qs, Prefix: r.GetString("prefix", ""), Limit: r.GetInt("limit", 10), WithDeleted: r.GetInt("with_deleted", 0) == 1, Mode: r.GetString("mode", ""), Uses: true})
		return usesResult(out.Uses, out.Unknown, out.Hits, err)
	})
	s.AddTool(mcp.NewTool("kv_write",
		mcp.WithDescription("Write the session's notes, many keys in one transaction: one bad entry writes nothing, and a write never changes an old row (kv_read at reads history). A value is ONE line, the head: an instruction and where its payload lies (\"WAIT user: notes draft -> chat:1234\"). Under 200 bytes; past that kept with a warning, past 500 refused. A key: at most 5 segments split by /, no spaces. expires {\"<key>\": \"12h\" | \"7d\" | RFC3339}: stale after that. A delete is soft: kv_read / kv_search with_deleted 1 find it. A del leaving live children or under a lock/ note is refused; only chatlog kv lock|unlock changes locks. if_absent [keys] / if_value {key: expected}: refused, whole, unless each key has no live value / holds exactly that value, checked in the same transaction; the refusal names each key's value, time and project (claim: if_absent [\"task/adr/7\"]). body {key: text}: a long text of at most "+fmt.Sprintf("%d KiB", store.KVBodyMax/1024)+" kept with the key, whose head stays required; a set without body keeps it, body {key: \"\"} drops it (warned; history kept)."),
		mcp.WithString("project", mcp.Description(projDesc)),
		mcp.WithObject("set", mcp.Description("key: value, both strings"), mcp.AdditionalProperties(map[string]any{"type": "string"})),
		mcp.WithArray("del", mcp.WithStringItems(), mcp.Description("keys to delete")),
		mcp.WithObject("expires", mcp.Description("key: span (12h, 7d) or RFC3339; key in set"), mcp.AdditionalProperties(map[string]any{"type": "string"})),
		mcp.WithArray("if_absent", mcp.WithStringItems(), mcp.Description("keys with no live value, else nothing written")),
		mcp.WithObject("if_value", mcp.Description("key: the value it must hold, else nothing written"), mcp.AdditionalProperties(map[string]any{"type": "string"})),
		mcp.WithObject("body", mcp.Description("key: long text (key in set); kv_read full 1 reads it"), mcp.AdditionalProperties(map[string]any{"type": "string"})),
		mcp.WithObject("inc", mcp.Description("key: N 1..1e9 to add; answers counters"), mcp.AdditionalProperties(map[string]any{"type": []string{"integer", "string"}})),
		mcp.WithObject("dec", mcp.Description("key: N to subtract"), mcp.AdditionalProperties(map[string]any{"type": []string{"integer", "string"}})),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		req, err := kvWriteRequest(r, here.Key)
		if err == nil {
			proj := r.GetString("project", here.Name)
			if proj == "" {
				proj = here.Key // a project with no name is named by its key, so a project lock's unlock never reads as the global one
			}
			err = lockRefusal(req, proj)
		}
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		req.Cwd = here.Root
		return jsonResult(c.KVWrite(ctx, req))
	})
	link := map[string]any{"type": "object", "required": []string{"s", "p", "o"}, "properties": map[string]any{
		"s":         map[string]any{"type": "string", "description": "a key that exists"},
		"p":         map[string]any{"type": "string", "enum": store.KVPredicates},
		"o":         map[string]any{"type": "string", "description": "a key or a pointer: <repo>@<sha>, chat:<id>, file:line, a URL"},
		"by":        map[string]any{"type": "string", "enum": store.KVBy, "description": "who stated it: m the user (cite chat:<id>), me your own claim, src read from a pointer; leave out if unknown"},
		"o_project": map[string]any{"type": "string", "description": "the project the object lives in: a path beside this project (projd, projd/island_a, ../billing) or an alias, short sha or key; absent: this project's notes and global, as today"},
	}}
	s.AddTool(mcp.NewTool("kv_link",
		mcp.WithDescription("Relate the session's notes, instead of writing \"-> X\" inside a value: many edges s -p-> o in one transaction, one bad edge writes nothing; an edge from a key to itself, or a supersedes edge that closes a cycle (A > B > A), is refused (its history keeps the old value); append-only like kv_write, a delete is a tombstone, so kv_read at sees edges as they stood. p is one of: "+store.KVPredicateHelp("; ")+". "+store.KVLinkAdvice+" by says who stated an edge (m the user, me you, src a pointer); it is read back with the edge. Read them back with kv_read follow 1 (both directions) or linked_to."),
		mcp.WithString("project", mcp.Description(projDesc)),
		mcp.WithArray("add", mcp.Description("edges to add"), mcp.Items(link)),
		mcp.WithArray("del", mcp.Description("edges to delete"), mcp.Items(link)),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		add, err := links(r.GetArguments()["add"])
		if err != nil {
			return mcp.NewToolResultError("add: " + err.Error()), nil
		}
		del, err := links(r.GetArguments()["del"])
		if err != nil {
			return mcp.NewToolResultError("del: " + err.Error()), nil
		}
		return jsonResult(c.KVLink(ctx, api.KVLinkRequest{Project: r.GetString("project", here.Key), Cwd: here.Root, Add: add, Del: del}))
	})
	s.AddTool(mcp.NewTool("kv_queue",
		mcp.WithDescription("A kv prefix as an append-only log with two readers: a queue that is a task list (claim takes an item atomically, two claimers never get the same one; done marks it and never deletes; ls counts open/claimed/done and progress k/N) and pub/sub (each subscriber reads after its own cursor, ack moves only that cursor). Items are plain notes <prefix>/<seq>, seq never reused, heads `[ ] item`, `[~] item | claimed by=..`, `[x] item | done ..`, so kv_read reads them too. Each push emits one event. archive soft-deletes a finished list (kv_read with_deleted 1 still reads it). Ops: "+kvq.Signatures()+". More: `chatlog q --help`."),
		mcp.WithString("op", mcp.Required(), mcp.Description("the method"), mcp.Enum(kvqOps()...)),
		mcp.WithString("project", mcp.Description(projDesc)),
		mcp.WithString("prefix", mcp.Required(), mcp.Description("the list, e.g. agent/chatq")),
		mcp.WithString("item", mcp.Description("push: one line, a pointer")),
		mcp.WithString("body", mcp.Description("push: long text kept with the item")),
		mcp.WithString("order", mcp.Description("claim: fifo (default) or lifo")),
		mcp.WithString("who", mcp.Description("claim: who takes it; done: default the claimer")),
		mcp.WithNumber("seq", mcp.Description("done, release, ack: the item")),
		mcp.WithString("note", mcp.Description("done: one line")),
		mcp.WithString("cursor", mcp.Description("read, ack: the subscriber's name")),
		mcp.WithNumber("limit", mcp.Description(fmt.Sprintf("read: items, default %d", kvq.ReadDefault))),
		mcp.WithBoolean("force", mcp.Description("archive while items are open")),
	), func(ctx context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		req, err := kvQueueRequest(r, here.Key)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return jsonResult(c.KVQueue(ctx, req))
	})
	return s
}

// kvWriteArgs are the arguments kv_write knows; any other is named in the refusal.
var kvWriteArgs = []string{"project", "set", "del", "expires", "if_absent", "if_value", "body", "inc", "dec"}

// kvqOps are the op names of kv_queue, from the one table in kvq.
func kvqOps() []string {
	out := make([]string, len(kvq.Ops))
	for i, o := range kvq.Ops {
		out[i] = o.Name
	}
	return out
}

// kvQueueArgs are the arguments kv_queue knows; any other is refused, so a misspelt force or order never runs as its default.
var kvQueueArgs = []string{"op", "project", "prefix", "item", "body", "order", "who", "seq", "note", "cursor", "limit", "force"}

// kvQueueRequest reads kv_queue's arguments strictly: a wrong type or an unknown argument is a refusal.
func kvQueueRequest(r mcp.CallToolRequest, here string) (kvq.Request, error) {
	req := kvq.Request{Project: here}
	for k, v := range r.GetArguments() {
		if !slices.Contains(kvQueueArgs, k) {
			return req, errors.New("kv_queue: unknown argument " + k + ": one of " + strings.Join(kvQueueArgs, ", "))
		}
		if v == nil {
			continue
		}
		var ok bool
		switch k {
		case "seq", "limit":
			var n int
			n, ok = whole(v)
			if k == "seq" {
				req.Seq = n
			} else {
				req.Limit = n
			}
		case "force":
			req.Force, ok = v.(bool)
		default:
			var s string
			s, ok = v.(string)
			switch k {
			case "op":
				req.Op = s
			case "project":
				req.Project = s
			case "prefix":
				req.Prefix = s
			case "item":
				req.Item = s
			case "body":
				req.Body = s
			case "order":
				req.Order = s
			case "who":
				req.Who = s
			case "note":
				req.Note = s
			case "cursor":
				req.Cursor = s
			}
		}
		if !ok {
			return req, fmt.Errorf("kv_queue: %s %v: seq and limit are whole numbers, force true or false, the rest strings", k, v)
		}
	}
	return req, nil
}

// whole reads a JSON number (a float64 from a client, an int from a Go caller) that holds a whole value.
func whole(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), n == float64(int(n))
	}
	return 0, false
}

// kvReadRequest reads kv_read's arguments; a follow that is not a whole depth in range is refused here, before it is
// converted, so 2.5 is not read as 2.
func kvReadRequest(r mcp.CallToolRequest, here string) (api.KVReadRequest, error) {
	follow := r.GetFloat("follow", 0)
	if err := api.CheckFollow(follow); err != nil {
		return api.KVReadRequest{}, err
	}
	// the rank's arguments are new: a wrong type is refused, never read as "no context" (a plain walk) or the default limit
	args := r.GetArguments()
	for name, ok := range map[string]func(any) bool{
		"context": func(v any) bool { _, s := v.(string); return s },
		"rerank":  func(v any) bool { _, b := v.(bool); n, w := whole(v); return b || (w && (n == 0 || n == 1)) },
		"limit":   func(v any) bool { _, w := whole(v); return w },
	} {
		if v, has := args[name]; has && !ok(v) {
			return api.KVReadRequest{}, fmt.Errorf("kv_read: %s %v: context is a string, rerank true or false, limit a whole number", name, v)
		}
	}
	return api.KVReadRequest{Project: r.GetString("project", here), Keys: r.GetStringSlice("keys", nil), Prefixes: r.GetStringSlice("prefixes", nil), At: r.GetString("at", ""), LinkedTo: r.GetString("linked_to", ""), LinkedToProject: r.GetString("linked_to_project", ""), Follow: int(follow), WithDeleted: r.GetInt("with_deleted", 0) == 1, Stale: r.GetInt("stale", 0),
		KeysOnly: r.GetInt("keys_only", 0) == 1, Full: r.GetInt("full", 0) == 1, ChangedSince: r.GetString("changed_since", ""), Inverse: r.GetInt("inverse", 0) == 1,
		Context: r.GetString("context", ""), Rerank: r.GetBool("rerank", false), Limit: r.GetInt("limit", 0), Sums: r.GetInt("sums", 0) == 1}, nil
}

// kvWriteRequest reads kv_write's arguments strictly: an argument of the wrong type is a refusal, never dropped. A condition
// that is not understood would otherwise turn a claim into an unconditional write.
func kvWriteRequest(r mcp.CallToolRequest, here string) (api.KVWriteRequest, error) {
	var req api.KVWriteRequest
	for k := range r.GetArguments() {
		if !slices.Contains(kvWriteArgs, k) {
			return req, errors.New("kv_write: unknown argument " + k + `: write set: {"<key>": "<value>"} (and del: [keys], expires, if_absent, if_value)`)
		}
	}
	var err error
	if req.Set, err = stringMap(r, "set"); err != nil {
		return req, err
	}
	if req.Expires, err = stringMap(r, "expires"); err != nil {
		return req, err
	}
	if req.Body, err = stringMap(r, "body"); err != nil {
		return req, err
	}
	if req.IfValue, err = stringMap(r, "if_value"); err != nil {
		return req, err
	}
	if req.Del, err = stringList(r, "del"); err != nil {
		return req, err
	}
	if req.IfAbsent, err = stringList(r, "if_absent"); err != nil {
		return req, err
	}
	if req.Inc, err = deltaMap(r, "inc"); err != nil {
		return req, err
	}
	if req.Dec, err = deltaMap(r, "dec"); err != nil {
		return req, err
	}
	if _, err := api.KVDeltas(req.Inc, req.Dec); err != nil {
		return req, err
	}
	req.Project = r.GetString("project", here)
	return req, nil
}

// lockRefusal refuses, before any write, a kv_write that would remove a lock or turn one into another value
// (docs/kv-lock.md section 3): a del of a lock key, or a set of one to anything but kvlock.Value. Only the CLI changes a
// lock, and each refusal names its command. project is the project as the caller named it (a plain lock/<p> key lives
// there); keys are judged in key order, so the first refusal is the same each time.
func lockRefusal(req api.KVWriteRequest, project string) error {
	keys := slices.Concat(req.Del, slices.Collect(maps.Keys(req.Set)))
	slices.Sort(keys)
	for _, k := range keys {
		p, isGlobal, ok := kvlock.PrefixOf(k)
		if !ok {
			continue
		}
		proj := project
		switch {
		case isGlobal:
			proj = ""
		case proj == "":
			proj = "<this project>" // never "", which Unlock reads as the global lock
		}
		if slices.Contains(req.Del, k) {
			return fmt.Errorf("kv_write: del %q: a lock is removed only through the CLI: %s", k, kvlock.Unlock(p, proj))
		}
		if v := req.Set[k]; v != kvlock.Value {
			return fmt.Errorf("kv_write: set %q: a lock key holds only %q, got %q; remove a lock through the CLI: %s", k, kvlock.Value, v, kvlock.Unlock(p, proj))
		}
	}
	return nil
}

// deltaMap reads an inc or dec argument: an object of key: N, N a JSON number (a float64 from a client, an int from a Go
// caller) or a string; absent is nil, any other type an error. api.KVDeltas judges the numbers.
func deltaMap(r mcp.CallToolRequest, name string) (map[string]json.Number, error) {
	v, present := r.GetArguments()[name]
	if !present || v == nil {
		return nil, nil
	}
	raw, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New(name + ": an object of key: N")
	}
	out := make(map[string]json.Number, len(raw))
	for k, v := range raw {
		switch n := v.(type) {
		case float64:
			out[k] = json.Number(strconv.FormatFloat(n, 'f', -1, 64))
		case int:
			out[k] = json.Number(strconv.Itoa(n))
		case string:
			out[k] = json.Number(n)
		default:
			return nil, errors.New(name + "." + k + ": N, a number or a numeric string")
		}
	}
	return out, nil
}

// stringMap reads an object argument whose values are all strings; absent is empty, any other type an error.
func stringMap(r mcp.CallToolRequest, name string) (map[string]string, error) {
	out := map[string]string{}
	v, present := r.GetArguments()[name]
	if !present || v == nil { // a null is an absent argument
		return out, nil
	}
	raw, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New(name + ": an object of key: string")
	}
	for k, v := range raw {
		s, ok := v.(string)
		if !ok {
			return nil, errors.New(name + "." + k + ": a string")
		}
		out[k] = s
	}
	return out, nil
}

// stringList reads an array argument of strings; absent is nil, any other type an error.
func stringList(r mcp.CallToolRequest, name string) ([]string, error) {
	v, present := r.GetArguments()[name]
	if !present || v == nil { // a null is an absent argument
		return nil, nil
	}
	raw, ok := v.([]any)
	if !ok {
		return nil, errors.New(name + ": an array of strings")
	}
	out := make([]string, len(raw))
	for i, e := range raw {
		if out[i], ok = e.(string); !ok {
			return nil, errors.New(name + ": an array of strings")
		}
	}
	return out, nil
}

// links reads an array of {s, p, o, by, o_project} objects, as the client sent them; by and o_project may be left out (an older client).
func links(v any) ([]store.Link, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out []store.Link
	return out, json.Unmarshal(b, &out)
}
