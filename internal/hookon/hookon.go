// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package hookon reads the hook notes, <hooks>on/<event>/<name> (docs/hooks.md, "Hook notes"; hooks a role): a note that says what a
// hook does at an event (say a text, refuse a call, move a counter), written with kv_write instead of a script. The
// decisions over the notes, the event and the counts are pure and live in internal/hookon/domain; this package is the
// shell that keeps the API: it maps the kv, the roles, the call's input and the sibling packages into the domain's
// values (translate.go) and back. The hook package reads the notes, writes the counters and the rows.
// internal/hookon/hookon_words.md says each branch in words.
package hookon

import (
	"encoding/json"
	"slices"

	"github.com/atvirokodosprendimai/chatlog/internal/attention"
	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/stopkind"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// PrefixOf is where the hook notes live under the roles r: <hooks>on/<event>/<name> turns one on,
// <hooks>on/<event>/<name>/<param> tunes it.
func PrefixOf(r system.Roles) string { return r.Prefix("hooks") + domain.NotesDir }

// Prefix is PrefixOf the default roles, for callers that do not read the roles yet; they should move to PrefixOf.
var Prefix = PrefixOf(system.Roles{})

// Events maps a Claude Code hook event to the event word of the notes; an event not in it reads no hook note.
var Events = map[string]string{
	"UserPromptSubmit":   "prompt",
	"PreToolUse":         "pretool",
	"PostToolUse":        "posttool",
	"PostToolUseFailure": "posttool",
	"PermissionDenied":   "denied",
	"Stop":               "stop",
	"SubagentStop":       "substop",
}

// The domain's values, under the names callers use.
type (
	// Note is one hook note that is on, read.
	Note = domain.Note
	// ParseOut is the notes on, by event and name, and the keys that do not read, to be named at the next prompt.
	ParseOut = domain.ParseOut
	// Hit is one note that matched.
	Hit = domain.Hit
	// MatchOut is what one event's notes ask.
	MatchOut = domain.MatchOut
	// Fired is one note that acted: one row in chatlog events.
	Fired = domain.Fired
	// ActOut is what the hits answer.
	ActOut = domain.ActOut
	// PopItem is one item of a kv_queue list as the pop reads it.
	PopItem = domain.PopItem
	// PopList is one list: its prefix, its live items and the reader's cursor on it.
	PopList = domain.PopList
	// PopMark is where the list stood at a pop's block.
	PopMark = domain.PopMark
	// PopIn is the lists and the reader a pop decides over.
	PopIn = domain.PopIn
	// PopOut is what a pop answers.
	PopOut = domain.PopOut
)

// PopAgent is the word a pop's prefix may hold for the agent's name; the hook fills it from the event.
const PopAgent = domain.PopAgent

// Pop is the Stop pop over an agent's plan and urgent queues.
func Pop(in PopIn) PopOut { return domain.Pop(in) }

// ParseMark reads a PopMark from its text.
func ParseMark(s string) (PopMark, bool) { return domain.ParseMark(s) }

// ParseIn is the notes a hook read (any keys; only those under PrefixOf(Roles) are looked at) and the roles.
type ParseIn struct {
	KVs   []store.KV
	Roles system.Roles
}

// Parse reads the hook notes. A note with a key that does not read stays off and the key is named in Bad.
func Parse(in ParseIn) ParseOut {
	prefix := PrefixOf(in.Roles)
	return domain.Parse(domain.ParseIn{Prefix: prefix, KVs: kvsOf(in.KVs, prefix), Syntax: syntax})
}

// MatchIn is one event: its note word (Events), the call or the prompt, the notes on, and the roles they were read with.
type MatchIn struct {
	Event  string
	Tool   string          // tool events: the tool name
	Input  json.RawMessage // tool events: the tool's input
	Prompt string          // prompt: the prompt; stop, substop: the turn's prompt
	Result string          // posttool: the result text, or the failure's error; denied: the classifier's reason
	Failed bool            // posttool: the call failed (PostToolUseFailure)
	// Description is a Bash call's description (the few words Claude Code sends with it), "" none: an intent note
	// matches it, and at pretool it opens the rag's query.
	Description string
	// Tools are the names of the turn's calls (stop: every main-thread call since the person's last prompt, in order) and
	// Answer the turn's last answer (stop): what a stop note's tool, answer and notanswer read.
	Tools []string
	// ToolsUnknown (stop): the turn could not be read (no rows, no transcript); a stop note's tool then holds.
	ToolsUnknown bool
	Answer       string
	Session      string
	AgentID      string // the subagent that makes the call (the hook input's agent_id), "" for the main thread's
	Entrypoint   string // the session's CLAUDE_CODE_ENTRYPOINT ("cli", "sdk-cli", ...), "" unknown: what a note's entry reads
	Notes        []Note
	Roles        system.Roles
}

// Match finds the notes that match one event.
func Match(in MatchIn) MatchOut {
	text := in.Prompt
	if domain.ToolEvent(in.Event) {
		text = know.ToolText(in.Tool, in.Input)
	}
	// a write that only turns hook notes off, and a recall or a scout (the way a deny lets go), is never refused by a
	// note: a note cannot lock the session out of undoing it or of the recall it asks for
	act := gate.ActRecall(in.Roles)
	free := in.Event == "pretool" && (gate.Loosens(gate.LoosensIn{Tool: in.Tool, Input: in.Input, Prefix: PrefixOf(in.Roles), Segments: 2}) ||
		gate.Recalled(gate.RecalledIn{Turn: know.Turn{Uses: []know.Use{{Name: in.Tool, Input: in.Input}}}, Recall: act.Recall, Scouts: act.Scouts}))
	cmd := know.BashCommand(in.Tool, in.Input)
	return domain.Match(domain.MatchIn{Event: in.Event, Tool: in.Tool, Text: text, Result: in.Result, Failed: in.Failed,
		Description: in.Description, Tools: in.Tools, ToolsUnknown: in.ToolsUnknown, Answer: in.Answer, Command: cmd, Words: wordsOf(cmd, in.Notes, in.Event),
		Session: in.Session, AgentID: in.AgentID, Entrypoint: in.Entrypoint, Notes: in.Notes, Free: free})
}

// ActIn is the hits, the counts read after the write (whole by key, Windowed by key and window) and before it (Before,
// by key, for the notes with before), the turn so far (for a deny), what the hook found for each rag that acts, by
// the note's name, and the roles (the notes' prefix a deny names, the agent type a deny lets go after).
type ActIn struct {
	Hits      []Hit
	Counts    map[string]int64
	Windowed  map[Read]int64
	Turn      know.Turn
	Before    map[string]int64
	HasTurn   bool
	ToolUseID string
	Found     map[string][]Found
	// Solved is, per rag name, the solutions of each key it says (ragsolved_words.md); a rag absent here had its edges
	// not read and says its keys as found, never as open.
	Solved map[string]map[string][]Solution
	Roles  system.Roles
	// StopHookActive is stop's: a Stop hook already blocked this turn (Claude Code's stop_hook_active, or a gate that
	// blocks this event), so no block note acts: a turn is never refused twice in a row.
	StopHookActive bool
	// Transcript reads the session's transcript (nil bytes: none, or it could not be read, and the count starts at 1): each
	// line Act emits ends with its seen count from it (transcript.Seen; docs/hooks.md, "The seen count"). Act calls it at
	// most once, at its first line, so a call whose notes say nothing (a deny that passes, a block after a block) reads no
	// file. A nil port adds no count at all (the hook always gives one).
	Transcript func() []byte
	// Attention is the lines the hook made of the session's rows and the attention notes (attention.Lines); nil: they
	// were not read (the hook logged why), and an attention note says nothing. Answer is stop's: the turn's last answer,
	// which an attention note at stop checks against them.
	Attention *attention.LinesOut
	Answer    string
	// Kind is what the hook judged of Answer by its blocks' kinds (stopkind.Judge); nil: it did not judge (the hook logged
	// why), and a kind note says nothing.
	Kind *stopkind.Out
}

// Act answers the hits.
func Act(in ActIn) ActOut {
	d := domain.ActIn{Hits: in.Hits, Counts: in.Counts, Windowed: in.Windowed, Before: in.Before, HasTurn: in.HasTurn, ToolUseID: in.ToolUseID,
		Found: in.Found, Solved: in.Solved, Prefix: PrefixOf(in.Roles), Global: store.GlobalPrefix, StopHookActive: in.StopHookActive,
		Answer: in.Answer, Attention: attentionOf(in.Attention, in.Answer), Kind: kindOf(in.Kind), Fill: fill, Seen: seenOf(in.Transcript), SeenHead: seenHead}
	if in.HasTurn && slices.ContainsFunc(in.Hits, func(h Hit) bool { return h.Note.Action == "deny" || h.Note.DenyRag }) {
		d.Turn = callsOf(in.Turn, in.Roles, in.Hits)
	}
	return domain.Act(d)
}

// Description is a Bash call's description (the few words Claude Code sends with it), "" for another tool, for none, or
// for an input that does not parse (the notes then match the call as one with no description). The hook reads the
// call's with it, and the turn's calls are read with it too, so an intent note matches both alike.
func Description(tool string, input json.RawMessage) string {
	var v struct {
		Description string `json:"description"`
	}
	if tool != "Bash" || json.Unmarshal(input, &v) != nil {
		return ""
	}
	return v.Description
}
