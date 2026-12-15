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
			want: TurnFromOut{Turn: Turn{Prompt: "do it", Uses: []Use{trackerUse}}, Prompts: []string{"first", "second"},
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
				Rows: []Row{tsPrompt("<task-notification>raw frame</task-notification>"), trackerRow}},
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
			name: "transcript wins when rows are not preferred and it holds a turn",
			in:   TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsFull, PreferRows: false, Rows: []Row{tsPrompt("row prompt")}},
			want: TurnFromOut{Turn: tsFull.Turn, Answer: "file answer", Source: SourceTranscript, OK: true},
		},
		{
			name: "rows win when preferred even if the transcript holds a turn",
			in:   TurnFromIn{Session: "s1", RowsRead: true, Transcript: tsFull, PreferRows: true, Rows: []Row{tsPrompt("row prompt")}},
			want: TurnFromOut{Turn: Turn{Prompt: "from file"}, Prompts: []string{"row prompt"}, Answer: "file answer", Source: SourceStore, OK: true},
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
