// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "encoding/json"

// The one turn reader for every hook verdict: turnsrc_words.md holds the rule, the promise and what is deferred.

// Row is one of a session's hook rows as the store holds it, the fields a turn needs.
type Row struct {
	Event     string // the hook event: UserPromptSubmit, Stop, PreToolUse, PostToolUse, PostToolUseFailure, PermissionDenied, others passed over
	Tool      string // a tool row's tool name
	ToolUseID string // a tool row's tool_use_id
	Input     string // a prompt row's prompt; a tool row's input as stored (JSON text, maybe cut)
	Blocked   bool   // a Stop row of a stop a hook blocked: the turn goes on, so it ends no turn
	Injected  bool   // a prompt row whose text the harness put in the person's role (transcript.Injected): not typed by the person
}

// StopBlockedMark is the output of a Stop row whose stop a hook blocked (Row.Blocked): such a stop ends no turn.
const StopBlockedMark = "[stop blocked]"

// TurnSource says where a turn was read.
type TurnSource string

const (
	SourceNone       TurnSource = "none"
	SourceStore      TurnSource = "store"
	SourceTranscript TurnSource = "transcript"
)

// TurnFromIn is what is known of the turn: the session's latest hook rows (oldest first, RowsRead when they were read)
// and the transcript's last turn. PreferRows: the rows win over a transcript that holds a turn (a stop note's tools);
// else the transcript wins and the rows stand in when it holds none (gates, deny notes).
type TurnFromIn struct {
	Session             string
	Rows                []Row
	RowsRead            bool
	Transcript          TurnOut
	PreferRows          bool
	TranscriptPromptRow string // the transcript's prompt as the hook stores a prompt row (redacted, cut): equal to the last typed prompt row when the transcript is at this turn
}

// TurnFromOut is the turn a verdict judges: Prompt the turn's last prompt and Uses its calls in order; Prompts every
// prompt row of a store turn; Answer the transcript's; Source where it was read, OK when it was; Note why the rows were
// not used, for the log ("" none).
type TurnFromOut struct {
	Turn    Turn
	Prompts []string
	Answer  string
	Source  TurnSource
	OK      bool
	Note    string
}

// TurnFrom picks and builds the turn (turnsrc_words.md): the store turn or the transcript's, by PreferRows and what is
// usable; Answer is always the transcript's.
func TurnFrom(in TurnFromIn) TurnFromOut {
	usable := in.Session != "" && in.RowsRead && len(in.Rows) > 0
	var out TurnFromOut
	switch {
	case in.PreferRows && usable, !in.PreferRows && !in.Transcript.OK && usable:
		out = storeTurn(in.Rows, in.Transcript)
	case in.Transcript.OK:
		out = TurnFromOut{Turn: in.Transcript.Turn, Source: SourceTranscript, OK: true}
	default:
		out = TurnFromOut{Source: SourceNone}
	}
	out.Answer = in.Transcript.Answer
	if in.Session == "" {
		out.Note = "no session id"
	}
	return out
}

// storeTurn is the session's rows after its last unblocked Stop row (a blocked stop ends no turn): every prompt row in
// order, every tool row as a use. Its Prompt is the transcript's when it holds a turn (it passes over harness-injected
// entries, a row prompt is the raw text), else the last prompt row.
func storeTurn(rows []Row, tr TurnOut) TurnFromOut {
	start := 0
	for i, r := range rows {
		if r.Event == "Stop" && !r.Blocked {
			start = i + 1
		}
	}
	out := TurnFromOut{Source: SourceStore, OK: true}
	for _, r := range rows[start:] {
		switch r.Event {
		case "UserPromptSubmit":
			out.Prompts = append(out.Prompts, r.Input)
			out.Turn.Prompt = r.Input
		case "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionDenied":
			if r.Tool != "" {
				out.Turn.Uses = append(out.Turn.Uses, Use{Name: r.Tool, ID: r.ToolUseID, Input: storedInput(r.Input)})
			}
		}
	}
	if tr.OK {
		out.Turn.Prompt = tr.Turn.Prompt
	}
	return out
}

// storedInput keeps a valid JSON input as is; a cut or empty one becomes that text as a JSON string.
func storedInput(s string) json.RawMessage {
	if json.Valid([]byte(s)) {
		return json.RawMessage(s)
	}
	b, _ := json.Marshal(s) // a string always marshals
	return b
}
