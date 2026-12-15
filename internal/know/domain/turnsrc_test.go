// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"reflect"
	"testing"
)

const tsTracker = "mcp__tracker__issue_get"

func tsPrompt(s string) Row { return Row{Event: "UserPromptSubmit", Input: s} }
func tsStop() Row           { return Row{Event: "Stop"} }
func tsBlocked() Row        { return Row{Event: "Stop", Blocked: true} }
func tsTool(event, tool, id, in string) Row {
	return Row{Event: event, Tool: tool, ToolUseID: id, Input: in}
}

func tsUse(name, id, in string) Use { return Use{Name: name, ID: id, Input: json.RawMessage(in)} }

// tsLag is a transcript that lags: the prompt is written, the calls are not.
var tsLag = TurnOut{OK: true, Turn: Turn{Prompt: "do it"}, Answer: "old answer"}

// tsFull is a transcript holding a whole turn.
var tsFull = TurnOut{OK: true, Turn: Turn{Prompt: "from file", Uses: []Use{tsUse("Bash", "tb1", `{"command":"ls"}`)}}, Answer: "file answer"}

func TestTurnFrom(t *testing.T) {
	trackerRow := tsTool("PreToolUse", tsTracker, "t1", `{"id":"X-1"}`)
	trackerUse := tsUse(tsTracker, "t1", `{"id":"X-1"}`)
	tests := []struct {
		name string
		in   TurnFromIn
		want TurnFromOut
	}{
		{
			name: "F2a no prompt row at all, transcript lags, rows win",
			in:   TurnFromIn{Session: "s1", Rows: []Row{trackerRow}, RowsRead: true, Transcript: tsLag, PreferRows: true},
			want: TurnFromOut{Turn: Turn{Prompt: "do it", Uses: []Use{trackerUse}}, Answer: "old answer", Source: SourceStore, OK: true},
		},
		{
			name: "F2b own rows hold the call but no prompt row",
			in: TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsLag, PreferRows: true,
				Rows: []Row{{Event: "SessionStart"}, tsTool("PostToolUse", tsTracker, "t1", `{"id":"X-1"}`)}},
			want: TurnFromOut{Turn: Turn{Prompt: "do it", Uses: []Use{trackerUse}}, Answer: "old answer", Source: SourceStore, OK: true},
		},
		{
			name: "F2d tools piece off, transcript lags: the transcript is the limit",
			in:   TurnFromIn{Session: "s1", RowsRead: false, Transcript: tsLag, PreferRows: true},
			want: TurnFromOut{Turn: tsLag.Turn, Answer: "old answer", Source: SourceTranscript, OK: true},
		},
		{
			name: "F3 queued second prompt row after the tracker row, no Stop between",
			in: TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsLag, PreferRows: true,
				Rows: []Row{tsPrompt("first"), trackerRow, tsPrompt("second")}},
			want: TurnFromOut{Turn: Turn{Prompt: "second", Uses: []Use{trackerUse}}, Prompts: []string{"first", "second"},
				Answer: "old answer", Source: SourceStore, OK: true},
		},
		{
			name: "F4 turn 2 prompt row never written, only the Edit of turn 2",
			in: TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsLag, PreferRows: true,
				Rows: []Row{tsPrompt("one"), trackerRow, tsStop(), tsTool("PreToolUse", "Edit", "e1", `{"file_path":"a.go"}`)}},
			want: TurnFromOut{Turn: Turn{Prompt: "do it", Uses: []Use{tsUse("Edit", "e1", `{"file_path":"a.go"}`)}},
				Answer: "old answer", Source: SourceStore, OK: true},
		},
		{
			name: "the last row is a Stop: the turn is empty, still a store turn",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: true,
				Rows: []Row{tsPrompt("one"), trackerRow, tsStop()}},
			want: TurnFromOut{Source: SourceStore, OK: true},
		},
		{
			name: "the last row is a blocked Stop: the turn goes on, it keeps its rows",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: true,
				Rows: []Row{tsPrompt("one"), trackerRow, tsBlocked()}},
			want: TurnFromOut{Turn: Turn{Prompt: "one", Uses: []Use{trackerUse}}, Prompts: []string{"one"}, Source: SourceStore, OK: true},
		},
		{
			name: "a blocked Stop between the tracker call and an Edit ends no turn: both uses and the prompt stay",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: true,
				Rows: []Row{tsPrompt("one"), trackerRow, tsBlocked(), tsTool("PreToolUse", "Edit", "e1", `{"file_path":"a.go"}`)}},
			want: TurnFromOut{Turn: Turn{Prompt: "one", Uses: []Use{trackerUse, tsUse("Edit", "e1", `{"file_path":"a.go"}`)}},
				Prompts: []string{"one"}, Source: SourceStore, OK: true},
		},
		{
			name: "a blocked Stop after an unblocked one: only what follows the unblocked one stays",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: true,
				Rows: []Row{tsPrompt("old"), trackerRow, tsStop(), tsPrompt("new"), tsTool("PreToolUse", "Edit", "e1", `{"file_path":"a.go"}`),
					tsBlocked(), tsTool("PreToolUse", "Bash", "b1", `{"command":"ls"}`)}},
			want: TurnFromOut{Turn: Turn{Prompt: "new", Uses: []Use{tsUse("Edit", "e1", `{"file_path":"a.go"}`), tsUse("Bash", "b1", `{"command":"ls"}`)}},
				Prompts: []string{"new"}, Source: SourceStore, OK: true},
		},
		{
			name: "rows win and the transcript holds a turn: Prompt from the transcript, Uses from the rows",
			in: TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsFull, PreferRows: true,
				Rows: []Row{{Event: "UserPromptSubmit", Input: "<task-notification>raw frame</task-notification>", Injected: true}, trackerRow}},
			want: TurnFromOut{Turn: Turn{Prompt: "from file", Uses: []Use{trackerUse}},
				Prompts: []string{"<task-notification>raw frame</task-notification>"}, Answer: "file answer", Source: SourceStore, OK: true},
		},
		{
			name: "F9a empty session id, no transcript",
			in:   TurnFromIn{Session: "", Rows: []Row{trackerRow}, RowsRead: true, PreferRows: true},
			want: TurnFromOut{Source: SourceNone, Note: "no session id"},
		},
		{
			name: "F9b empty session id, transcript turn: the transcript, rows never used",
			in:   TurnFromIn{Session: "", Rows: []Row{trackerRow}, RowsRead: true, Transcript: tsFull, PreferRows: true},
			want: TurnFromOut{Turn: tsFull.Turn, Answer: "file answer", Source: SourceTranscript, OK: true, Note: "no session id"},
		},
		{
			name: "opencode: no transcript, rows not preferred, rows usable",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: false,
				Rows: []Row{tsPrompt("hi"), tsTool("PreToolUse", "Bash", "b1", `{"command":"ls"}`)}},
			want: TurnFromOut{Turn: Turn{Prompt: "hi", Uses: []Use{tsUse("Bash", "b1", `{"command":"ls"}`)}}, Prompts: []string{"hi"},
				Source: SourceStore, OK: true},
		},
		{
			name: "a typed prompt row makes the rows win though they are not preferred: Prompt is the row's, the transcript's is not at this turn",
			in:   TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsFull, PreferRows: false, Rows: []Row{tsPrompt("row prompt")}},
			want: TurnFromOut{Turn: Turn{Prompt: "row prompt"}, Prompts: []string{"row prompt"}, Answer: "file answer", Source: SourceStore, OK: true},
		},
		{
			name: "transcript wins when rows are not preferred, hold no typed prompt row and it holds a turn",
			in:   TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsFull, PreferRows: false, Rows: []Row{trackerRow}},
			want: TurnFromOut{Turn: tsFull.Turn, Answer: "file answer", Source: SourceTranscript, OK: true},
		},
		{
			name: "rows win when preferred even if the transcript holds a turn: the typed prompt row is the Prompt",
			in:   TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsFull, PreferRows: true, Rows: []Row{tsPrompt("row prompt")}},
			want: TurnFromOut{Turn: Turn{Prompt: "row prompt"}, Prompts: []string{"row prompt"}, Answer: "file answer", Source: SourceStore, OK: true},
		},
		{
			name: "a session with no rows: the transcript",
			in:   TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsFull, PreferRows: true},
			want: TurnFromOut{Turn: tsFull.Turn, Answer: "file answer", Source: SourceTranscript, OK: true},
		},
		{
			name: "rows not read and no transcript: none, no note",
			in:   TurnFromIn{Session: "s1", Rows: []Row{tsPrompt("x")}, PreferRows: false},
			want: TurnFromOut{Source: SourceNone},
		},
		{
			name: "a cut input becomes a JSON string, a valid input stays as is",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: true,
				Rows: []Row{
					tsTool("PreToolUse", "Bash", "b1", "{\"command\":\"go te"),
					tsTool("PreToolUse", "Edit", "e1", `{"file_path":"a.go"}`),
				}},
			want: TurnFromOut{Turn: Turn{Uses: []Use{
				tsUse("Bash", "b1", `"{\"command\":\"go te"`),
				tsUse("Edit", "e1", `{"file_path":"a.go"}`),
			}}, Source: SourceStore, OK: true},
		},
		{
			name: "other events and a tool row with no tool are passed over",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: true,
				Rows: []Row{
					{Event: "SessionStart"},
					{Event: "HookOnPop", Tool: "Bash", Input: `{}`},
					tsTool("PreToolUse", "", "x1", `{}`),
					tsPrompt("go"),
				}},
			want: TurnFromOut{Turn: Turn{Prompt: "go"}, Prompts: []string{"go"}, Source: SourceStore, OK: true},
		},
		{
			name: "PostToolUse, PostToolUseFailure and PermissionDenied rows are each one use",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: true,
				Rows: []Row{
					tsTool("PostToolUse", "Bash", "b1", `{"command":"a"}`),
					tsTool("PostToolUseFailure", "Bash", "b2", `{"command":"b"}`),
					tsTool("PermissionDenied", "Edit", "e1", `{"file_path":"c"}`),
				}},
			want: TurnFromOut{Turn: Turn{Uses: []Use{
				tsUse("Bash", "b1", `{"command":"a"}`),
				tsUse("Bash", "b2", `{"command":"b"}`),
				tsUse("Edit", "e1", `{"file_path":"c"}`),
			}}, Source: SourceStore, OK: true},
		},
		{
			name: "the answer is the transcript's when the store turn wins",
			in:   TurnFromIn{Session: "s1", RowsRead: true, PreferRows: false, Rows: []Row{tsPrompt("a")}, Transcript: TurnOut{Answer: "only an answer"}},
			want: TurnFromOut{Turn: Turn{Prompt: "a"}, Prompts: []string{"a"}, Answer: "only an answer", Source: SourceStore, OK: true},
		},
		{
			name: "order check: a gate's typed prompt row wins over a transcript behind holding the previous turn's recall",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: false, TranscriptPromptRow: "take issue 7",
				Rows: []Row{tsPrompt("rename the file")},
				Transcript: TurnOut{OK: true, Answer: "old",
					Turn: Turn{Prompt: "take issue 7", Uses: []Use{tsUse("kv_search", "k1", `{"query":"issue 7"}`)}}}},
			want: TurnFromOut{Turn: Turn{Prompt: "rename the file"}, Prompts: []string{"rename the file"}, Answer: "old", Source: SourceStore, OK: true},
		},
		{
			name: "a gate with the transcript at this turn keeps its full prompt and reads the rows' calls",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: false, TranscriptPromptRow: "do it",
				Rows: []Row{tsPrompt("do it"), tsTool("PreToolUse", "Edit", "e1", `{"file_path":"a.go"}`)},
				Transcript: TurnOut{OK: true, Answer: "file answer",
					Turn: Turn{Prompt: "do it and then tidy the rest", Uses: []Use{tsUse("Bash", "tb1", `{"command":"ls"}`)}}}},
			want: TurnFromOut{Turn: Turn{Prompt: "do it and then tidy the rest", Uses: []Use{tsUse("Edit", "e1", `{"file_path":"a.go"}`)}},
				Prompts: []string{"do it"}, Answer: "file answer", Source: SourceStore, OK: true},
		},
		{
			name: "a turn begun by a harness frame alone reads the transcript first (gate)",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: false, Transcript: tsFull,
				Rows: []Row{{Event: "UserPromptSubmit", Input: "<task-notification>frame</task-notification>", Injected: true}}},
			want: TurnFromOut{Turn: tsFull.Turn, Answer: "file answer", Source: SourceTranscript, OK: true},
		},
		{
			name: "a stop note with a transcript behind takes the typed prompt row, not the previous prompt",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: true, Transcript: tsLag, TranscriptPromptRow: "do it",
				Rows: []Row{tsPrompt("new ask"), trackerRow}},
			want: TurnFromOut{Turn: Turn{Prompt: "new ask", Uses: []Use{trackerUse}}, Prompts: []string{"new ask"},
				Answer: "old answer", Source: SourceStore, OK: true},
		},
		{
			name: "the transcript differs from the stored row (whitespace): Prompt is the stored row",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: false, TranscriptPromptRow: "do it ",
				Rows:       []Row{tsPrompt("do it")},
				Transcript: TurnOut{OK: true, Turn: Turn{Prompt: "do it "}}},
			want: TurnFromOut{Turn: Turn{Prompt: "do it"}, Prompts: []string{"do it"}, Source: SourceStore, OK: true},
		},
		{
			name: "an injected row after the typed one: the typed row is still the prompt",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: false, TranscriptPromptRow: "old",
				Rows: []Row{tsPrompt("fix the bug"), trackerRow,
					{Event: "UserPromptSubmit", Input: "<task-notification>done</task-notification>", Injected: true}},
				Transcript: TurnOut{OK: true, Turn: Turn{Prompt: "old"}}},
			want: TurnFromOut{Turn: Turn{Prompt: "fix the bug", Uses: []Use{trackerUse}},
				Prompts: []string{"fix the bug", "<task-notification>done</task-notification>"}, Source: SourceStore, OK: true},
		},
		{
			name: "a Stop between typed rows: only the rows after it count",
			in: TurnFromIn{Session: "s1", RowsRead: true, PreferRows: false, TranscriptPromptRow: "old",
				Rows: []Row{tsPrompt("first"), tsTool("PreToolUse", "Edit", "a1", `{"file_path":"a.go"}`), tsStop(),
					tsPrompt("second"), tsTool("PreToolUse", "Bash", "b1", `{"command":"ls"}`)},
				Transcript: TurnOut{OK: true, Turn: Turn{Prompt: "old"}}},
			want: TurnFromOut{Turn: Turn{Prompt: "second", Uses: []Use{tsUse("Bash", "b1", `{"command":"ls"}`)}},
				Prompts: []string{"second"}, Source: SourceStore, OK: true},
		},
		{
			name: "limit F2d tools piece off: no rows read, a lagging transcript still answers",
			in:   TurnFromIn{Session: "s1", RowsRead: false, Transcript: tsLag, PreferRows: true, TranscriptPromptRow: "do it"},
			want: TurnFromOut{Turn: tsLag.Turn, Answer: "old answer", Source: SourceTranscript, OK: true},
		},
		{
			name: "limit F9 variant: no session id and a lagging transcript",
			in:   TurnFromIn{Session: "", Rows: []Row{tsPrompt("new ask"), trackerRow}, RowsRead: true, Transcript: tsLag, TranscriptPromptRow: "do it"},
			want: TurnFromOut{Turn: tsLag.Turn, Answer: "old answer", Source: SourceTranscript, OK: true, Note: "no session id"},
		},
		{
			name: "limit opencode no rows no transcript: none, the caller passes",
			in:   TurnFromIn{Session: "s1", RowsRead: false, PreferRows: false},
			want: TurnFromOut{Source: SourceNone},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := TurnFrom(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("TurnFrom:\n got  %#v\n want %#v", got, tc.want)
			}
		})
	}
}
