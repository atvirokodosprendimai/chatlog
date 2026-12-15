// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
	"time"
)

func at(s int) time.Time { return time.Unix(int64(1_800_000_000+s), 0).UTC() }

func TestBuild(t *testing.T) {
	const dotenvOut = "[dotenv out]"
	for _, c := range []struct {
		name string
		in   BuildIn
		want BuildOut
	}{
		{
			name: "cuts at each user message and leaves the last open",
			in: BuildIn{Source: "src", Session: Session{ID: "s1", Cwd: "/w"}, Messages: []Message{
				{ID: 3, Role: "assistant", Content: "a greeting before any user message", Time: at(0)},
				{ID: 4, Role: "user", Content: "list the files", UID: "u4", Time: at(1)},
				{ID: 5, Role: "assistant", Calls: []Call{{ID: "c1", Name: "terminal", Input: "ls -la"}}, Time: at(2)},
				{ID: 6, Role: "tool", ToolCallID: "c1", Content: "a.txt", Time: at(5)},
				{ID: 7, Role: "assistant", Content: "one file: a.txt", Time: at(6)},
				{ID: 8, Role: "user", Content: "thanks", Time: at(7)},
			}},
			want: BuildOut{
				Closed: []Exchange{{UUID: "hermes:u4", Session: "s1", Cwd: "/w", Source: "src", Offset: 4, Time: at(1), End: at(6), Words: "list the files", Closed: true,
					Parts: []Part{
						{Kind: ToolCall, Name: "terminal", Text: "ls -la", ID: "c1", Time: at(2), Took: 3 * time.Second},
						{Kind: ToolOutput, Text: "a.txt", ID: "c1"},
						{Kind: Text, Text: "one file: a.txt"},
					}}},
				Open: &Exchange{UUID: "hermes:s1:8", Session: "s1", Cwd: "/w", Source: "src", Offset: 8, Time: at(7), End: at(7), Words: "thanks"},
				Next: 8,
			},
		},
		{
			name: "an ended session closes its last exchange and keeps the cursor at it",
			in: BuildIn{Session: Session{ID: "s", Ended: true}, From: 10, Messages: []Message{
				{ID: 10, Role: "user", Content: "q", Time: at(1)}, {ID: 11, Role: "assistant", Content: "a", Time: at(2)},
			}},
			want: BuildOut{
				Open: &Exchange{UUID: "hermes:s:10", Session: "s", Offset: 10, Time: at(1), End: at(2), Words: "q", Closed: true,
					Parts: []Part{{Kind: Text, Text: "a"}}},
				Next: 10,
			},
		},
		{
			name: "no messages leaves the cursor where it was",
			in:   BuildIn{From: 42},
			want: BuildOut{Next: 42},
		},
		{
			name: "a tool row before any user message is skipped and the cursor passes it",
			in:   BuildIn{Messages: []Message{{ID: 5, Role: "tool", Content: "x", Time: at(1)}}},
			want: BuildOut{Next: 6},
		},
		{
			name: "a system row adds nothing",
			in: BuildIn{Session: Session{ID: "s"}, Messages: []Message{
				{ID: 1, Role: "user", Content: "q", Time: at(1)}, {ID: 2, Role: "system", Content: "rules", Time: at(2)},
			}},
			want: BuildOut{Open: &Exchange{UUID: "hermes:s:1", Session: "s", Offset: 1, Time: at(1), End: at(1), Words: "q"}, Next: 1},
		},
		{
			name: "words are trimmed and a blank assistant text adds no step",
			in: BuildIn{Session: Session{ID: "s"}, Messages: []Message{
				{ID: 1, Role: "user", Content: "  hi\n", Time: at(1)}, {ID: 2, Role: "assistant", Content: " \n", Time: at(2)},
			}},
			want: BuildOut{Open: &Exchange{UUID: "hermes:s:1", Session: "s", Offset: 1, Time: at(1), End: at(1), Words: "hi"}, Next: 1},
		},
		{
			name: "a dotenv call keeps its replacement and its output is replaced; a summary is a machine step",
			in: BuildIn{Session: Session{ID: "s"}, DotenvOutput: dotenvOut, Messages: []Message{
				{ID: 1, Role: "user", Content: "q", Time: at(1)},
				{ID: 2, Role: "assistant", Calls: []Call{{ID: "c", Name: "read_file", Input: `{"path":"app/.env"}`, Dotenv: "[touches]"}}, Time: at(2)},
				{ID: 3, Role: "tool", ToolCallID: "c", Content: "DB_URL=postgres://x", Time: at(3)},
				{ID: 4, Role: "user", Content: "[summary of earlier turns]", Summary: true, Time: at(4)},
				{ID: 5, Role: "assistant", Content: "set it in the vault", Time: at(5)},
			}},
			want: BuildOut{Open: &Exchange{UUID: "hermes:s:1", Session: "s", Offset: 1, Time: at(1), End: at(5), Words: "q",
				Parts: []Part{
					{Kind: ToolCall, Name: "read_file", Text: "[touches]", ID: "c", Time: at(2), Took: time.Second},
					{Kind: ToolOutput, Text: dotenvOut, ID: "c"},
					{Kind: Machine, Text: "[summary of earlier turns]"},
					{Kind: Text, Text: "set it in the vault"},
				}}, Next: 1},
		},
		{
			name: "a dotenv call without an id drops no other output",
			in: BuildIn{Session: Session{ID: "s"}, DotenvOutput: dotenvOut, Messages: []Message{
				{ID: 1, Role: "user", Content: "q", Time: at(1)},
				{ID: 2, Role: "assistant", Calls: []Call{{Name: "read_file", Input: ".env", Dotenv: "[touches]"}}, Time: at(2)},
				{ID: 3, Role: "tool", Content: "the build log", Time: at(3)},
			}},
			want: BuildOut{Open: &Exchange{UUID: "hermes:s:1", Session: "s", Offset: 1, Time: at(1), End: at(3), Words: "q",
				Parts: []Part{
					{Kind: ToolCall, Name: "read_file", Text: "[touches]", Time: at(2)},
					{Kind: ToolOutput, Text: "the build log"},
				}}, Next: 1},
		},
		{
			name: "a result stamped before its call sets no duration",
			in: BuildIn{Session: Session{ID: "s"}, Messages: []Message{
				{ID: 1, Role: "user", Content: "q", Time: at(1)},
				{ID: 2, Role: "assistant", Calls: []Call{{ID: "c", Name: "t", Input: "x"}}, Time: at(5)},
				{ID: 3, Role: "tool", ToolCallID: "c", Content: "y", Time: at(2)},
			}},
			want: BuildOut{Open: &Exchange{UUID: "hermes:s:1", Session: "s", Offset: 1, Time: at(1), End: at(2), Words: "q",
				Parts: []Part{
					{Kind: ToolCall, Name: "t", Text: "x", ID: "c", Time: at(5)},
					{Kind: ToolOutput, Text: "y", ID: "c"},
				}}, Next: 1},
		},
		{
			name: "content given as a list of parts is read",
			in: BuildIn{Session: Session{ID: "s"}, Messages: []Message{
				{ID: 1, Role: "user", Content: `[{"type":"text","text":"what is "},{"type":"image_url"},{"type":"input_text","text":"this"}]`, Time: at(1)},
			}},
			want: BuildOut{Open: &Exchange{UUID: "hermes:s:1", Session: "s", Offset: 1, Time: at(1), End: at(1), Words: "what is [image]this"}, Next: 1},
		},
		{
			name: "a bracketed text that is no JSON stays as it is",
			in: BuildIn{Session: Session{ID: "s"}, Messages: []Message{
				{ID: 1, Role: "user", Content: "[not json", Time: at(1)},
			}},
			want: BuildOut{Open: &Exchange{UUID: "hermes:s:1", Session: "s", Offset: 1, Time: at(1), End: at(1), Words: "[not json"}, Next: 1},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Build(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %+v (open %+v)\nwant %+v (open %+v)", got, got.Open, c.want, c.want.Open)
			}
		})
	}
}

func TestCalls(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CallsIn
		want CallsOut
	}{
		{"an empty column has no calls", CallsIn{Raw: ""}, CallsOut{}},
		{"a blank column has no calls", CallsIn{Raw: " \n"}, CallsOut{}},
		{"an empty list has no calls", CallsIn{Raw: "[]"}, CallsOut{Calls: []Call{}}},
		{"the OpenAI shape with a command in a JSON string",
			CallsIn{Raw: `[{"id":"c1","type":"function","function":{"name":"terminal","arguments":"{\"command\":\"ls -la\"}"}}]`},
			CallsOut{Calls: []Call{{ID: "c1", Name: "terminal", Input: "ls -la"}}}},
		{"the flat shape with an object keeps its JSON",
			CallsIn{Raw: `[{"id":"c","name":"read_file","arguments":{"path":"app/.env"}}]`},
			CallsOut{Calls: []Call{{ID: "c", Name: "read_file", Input: `{"path":"app/.env"}`}}}},
		{"a command in an object is shown as itself",
			CallsIn{Raw: `[{"id":"c","name":"sh","arguments":{"command":"echo hi"}}]`},
			CallsOut{Calls: []Call{{ID: "c", Name: "sh", Input: "echo hi"}}}},
		{"arguments that are a plain JSON string are kept",
			CallsIn{Raw: `[{"id":"c","name":"n","arguments":"plain"}]`},
			CallsOut{Calls: []Call{{ID: "c", Name: "n", Input: "plain"}}}},
		{"a call without arguments has an empty input",
			CallsIn{Raw: `[{"id":"x","name":"n"}]`},
			CallsOut{Calls: []Call{{ID: "x", Name: "n"}}}},
		{"two calls keep their order",
			CallsIn{Raw: `[{"id":"a","name":"one","arguments":{}},{"id":"b","function":{"name":"two","arguments":"{}"}}]`},
			CallsOut{Calls: []Call{{ID: "a", Name: "one", Input: "{}"}, {ID: "b", Name: "two", Input: "{}"}}}},
		{"a list that does not parse is one call's input",
			CallsIn{Raw: `[{"id":`},
			CallsOut{Calls: []Call{{Input: `[{"id":`}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Calls(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestProject(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ProjectIn
		want ProjectOut
	}{
		{"the project of chatlog.json wins", ProjectIn{Config: []byte(`{"project":"ops"}`), Base: "work", Suffix: "-x"}, ProjectOut{Name: "ops"}},
		{"a chatlog.json without a project falls to the profile name", ProjectIn{Config: []byte(`{"other":1}`), Base: "agent"}, ProjectOut{Name: "agent"}},
		{"a chatlog.json that is no JSON falls to the profile name", ProjectIn{Config: []byte(`{`), Base: "agent"}, ProjectOut{Name: "agent"}},
		{"no chatlog.json", ProjectIn{Base: "work"}, ProjectOut{Name: "work"}},
		{"the suffix follows a profile name", ProjectIn{Base: "agent", Suffix: "-made"}, ProjectOut{Name: "agent-made"}},
		{"the default home is hermes", ProjectIn{Base: ".hermes"}, ProjectOut{Name: "hermes"}},
		{"the default home takes the suffix", ProjectIn{Base: ".hermes", Suffix: "-made"}, ProjectOut{Name: "hermes-made"}},
		{"the root is hermes", ProjectIn{Base: "/"}, ProjectOut{Name: "hermes"}},
		{"the current directory is hermes", ProjectIn{Base: "."}, ProjectOut{Name: "hermes"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Project(c.in); got != c.want {
				t.Errorf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestGlobEscape(t *testing.T) {
	for _, c := range []struct {
		name string
		in   GlobEscapeIn
		want GlobEscapeOut
	}{
		{"a plain path is unchanged", GlobEscapeIn{Path: "h/.hermes"}, GlobEscapeOut{Path: "h/.hermes"}},
		{"an empty path is empty", GlobEscapeIn{}, GlobEscapeOut{}},
		{"each glob character is quoted", GlobEscapeIn{Path: `a*b?c[d]\e`}, GlobEscapeOut{Path: `a\*b\?c\[d]\\e`}},
		{"a multi-byte name is kept", GlobEscapeIn{Path: "namai/ąž*"}, GlobEscapeOut{Path: `namai/ąž\*`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := GlobEscape(c.in); got != c.want {
				t.Errorf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestUnix(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UnixIn
		want UnixOut
	}{
		{"zero is the epoch", UnixIn{}, UnixOut{Time: time.Unix(0, 0).UTC()}},
		{"a quarter second", UnixIn{Seconds: 1.25}, UnixOut{Time: time.Unix(1, 250_000_000).UTC()}},
		{"under half a microsecond rounds down", UnixIn{Seconds: 1.0000004}, UnixOut{Time: time.Unix(1, 0).UTC()}},
		{"over half a microsecond rounds up", UnixIn{Seconds: 1.0000006}, UnixOut{Time: time.Unix(1, 1000).UTC()}},
		{"a fraction that rounds to a whole second carries", UnixIn{Seconds: 2.9999996}, UnixOut{Time: time.Unix(3, 0).UTC()}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Unix(c.in); !got.Time.Equal(c.want.Time) {
				t.Errorf("got %v want %v", got.Time, c.want.Time)
			}
		})
	}
}
