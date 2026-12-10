// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package hookon reads the hook notes, hook/on/<event>/<name> (docs/hooks.md, "Hook notes"): a note that says what a
// hook does at an event (say a text, refuse a call, move a counter), written with kv_write instead of a script. It is
// pure over the notes, the event and the counts: the hook package reads them, writes the counters and the rows.
// internal/hookon/hookon_words.md says each branch in words.
package hookon

import (
	"encoding/json"
	"regexp"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Prefix is where the hook notes live: hook/on/<event>/<name> turns one on, hook/on/<event>/<name>/<param> tunes it.
const Prefix = "hook/on/"

// Events maps a Claude Code hook event to the event word of the notes; an event not in it reads no hook note.
var Events = map[string]string{
	"UserPromptSubmit":   "prompt",
	"PreToolUse":         "pretool",
	"PostToolUse":        "posttool",
	"PostToolUseFailure": "posttool",
	"Stop":               "stop",
	"SubagentStop":       "substop",
}

// Note is one hook note that is on, read.
type Note struct {
	Event, Name   string
	Tool, In, Out *regexp.Regexp // nil: any
	Err           string         // posttool: "yes" (the call failed), "no", or "" (any)
	Key           string         // what the counter is kept by: input, tool or none
	Counter       string         // the counter's name: the note's own unless set
	Count         int64          // the note acts only when its counter is this or more; 0: no threshold
	Action        string         // say, deny, inc, dec or reset
	Text          string         // say and deny: the text; inc, dec, reset: the kv key named, "" for the note's own counter
}

// ParseIn is the notes a hook read (any keys; only hook/on/ ones are looked at).
type ParseIn struct {
	KVs []store.KV
}

// ParseOut is the notes on, by event and name, and the keys that do not read, to be named at the next prompt.
type ParseOut struct {
	Notes []Note
	Bad   []string
}

// Parse reads the hook notes. A note with a key that does not read stays off and the key is named in Bad.
func Parse(in ParseIn) ParseOut { return ParseOut{} }

// MatchIn is one event: its note word (Events), the call or the prompt, and the notes on.
type MatchIn struct {
	Event   string
	Tool    string          // tool events: the tool name
	Input   json.RawMessage // tool events: the tool's input
	Prompt  string          // prompt: the prompt; stop, substop: the turn's prompt
	Result  string          // posttool: the result text, or the failure's error
	Failed  bool            // posttool: the call failed (PostToolUseFailure)
	Session string
	Notes   []Note
}

// Hit is one note that matched: its key text, the text's hash and the kv key it reads or moves ("" none).
type Hit struct {
	Note    Note
	KeyText string
	Hash    string
	Key     string
}

// MatchOut is what one event's notes ask: the hits by name, the counter moves and resets for the one write, and the
// keys whose counts to read after it.
type MatchOut struct {
	Hits   []Hit
	Moves  map[string]int64
	Resets []string
	Keys   []string
}

// Match finds the notes that match one event.
func Match(in MatchIn) MatchOut { return MatchOut{} }

// ActIn is the hits, the counts read after the write, and the turn so far (for a deny).
type ActIn struct {
	Hits      []Hit
	Counts    map[string]int64
	Turn      know.Turn
	HasTurn   bool
	ToolUseID string
}

// Fired is one note that acted: one row in chatlog events.
type Fired struct {
	Event, Name, Action, Hash string
	Count                     int64
}

// ActOut is what the hits answer: the say texts joined, the first deny, the notes that acted.
type ActOut struct {
	Context, Deny string
	Fired         []Fired
}

// Act answers the hits.
func Act(in ActIn) ActOut { return ActOut{} }
