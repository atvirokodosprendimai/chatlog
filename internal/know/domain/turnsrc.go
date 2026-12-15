// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

// The one turn reader for every hook verdict: turnsrc_words.md holds the rule, the promise and what is deferred.

// Row is one of a session's hook rows as the store holds it, the fields a turn needs.
type Row struct {
	Event     string // the hook event: UserPromptSubmit, Stop, PreToolUse, PostToolUse, PostToolUseFailure, PermissionDenied, others passed over
	Tool      string // a tool row's tool name
	ToolUseID string // a tool row's tool_use_id
	Input     string // a prompt row's prompt; a tool row's input as stored (JSON text, maybe cut)
}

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
	Session    string
	Rows       []Row
	RowsRead   bool
	Transcript TurnOut
	PreferRows bool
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

// TurnFrom picks and builds the turn (turnsrc_words.md).
func TurnFrom(in TurnFromIn) TurnFromOut {
	return TurnFromOut{Source: SourceNone}
}
