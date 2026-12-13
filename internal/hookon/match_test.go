// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
)

// matchIn is one call against the notes its kvs turn on, and the turn a deny looks back at.
type matchIn struct {
	KVs     []string // key, value, key, value, ...
	Event   string
	Tool    string
	Command string          // a Bash call's command
	Input   json.RawMessage // a call's input when it is not {"command": Command}
	Turn    []know.Use
	HasTurn bool
}

// matchOut is what Match and then Act answer: the notes that hit, each hit's key text, and the deny.
type matchOut struct {
	Hits     []string
	KeyTexts []string
	Deny     string
}

// matchAct runs one case through Parse, Match and Act: pure, no store, no clock.
func matchAct(t *testing.T, in matchIn) matchOut {
	t.Helper()
	input := in.Input
	if input == nil {
		input = bash(in.Command)
	}
	m := Match(MatchIn{Event: in.Event, Tool: in.Tool, Input: input, Session: "s1", Notes: notes(t, in.KVs...)})
	var out matchOut
	for _, h := range m.Hits {
		out.Hits, out.KeyTexts = append(out.Hits, h.Note.Name), append(out.KeyTexts, h.KeyText)
	}
	out.Deny = Act(ActIn{Hits: m.Hits, Turn: know.Turn{Uses: in.Turn}, HasTurn: in.HasTurn, ToolUseID: "this"}).Deny
	return out
}

// The sleep note of hookon_words.md, "match command": refuse a sleep the shell runs, not a sleep the command only carries.
var sleepNote = []string{"hook/on/pretool/nap", "on", "hook/on/pretool/nap/match", "command",
	"hook/on/pretool/nap/in", `(^|[;&|(\s])sleep\b`, "hook/on/pretool/nap/action", "deny no sleep"}

// with is the kvs with more pairs after them.
func with(kvs []string, more ...string) []string { return slices.Concat(kvs, more) }

// The match command and lift notes, one matchIn in and one matchOut out per case.
func TestMatchCommandAndLift(t *testing.T) {
	const napDeny, allDeny = "chatlog hook/on/pretool/nap: no sleep", "chatlog hook/on/pretool/all: no"
	sayNote := func(ev string) []string {
		return []string{"hook/on/" + ev + "/nap", "on", "hook/on/" + ev + "/nap/match", "command",
			"hook/on/" + ev + "/nap/in", `(^|[;&|(\s])sleep\b`, "hook/on/" + ev + "/nap/action", "say x"}
	}
	rawNote := []string{"hook/on/pretool/nap", "on", "hook/on/pretool/nap/in", `(^|[;&|(\s'])sleep\b`, "hook/on/pretool/nap/action", "deny no sleep"}
	anyNote := []string{"hook/on/pretool/all", "on", "hook/on/pretool/all/match", "command", "hook/on/pretool/all/action", "say x"}
	neverNote := []string{"hook/on/pretool/all", "on", "hook/on/pretool/all/action", "deny no", "hook/on/pretool/all/lift", "never"}
	recall := use("mcp__chatlog__kv_search", `{}`)
	run := know.Use{Name: "Bash", Input: bash("sleep 2"), ID: "t1"}
	readInput := json.RawMessage(`{"command":"sleep 2","file_path":"sleep 2"}`)
	for _, c := range []struct {
		name string
		in   matchIn
		want matchOut
	}{
		{"a sleep run is refused", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Bash", Command: "sleep 2", HasTurn: true},
			matchOut{[]string{"nap"}, []string{"sleep 2"}, napDeny}},
		{"a sleep after && is refused", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Bash", Command: "x && sleep 2", HasTurn: true},
			matchOut{[]string{"nap"}, []string{"x && sleep 2"}, napDeny}},
		{"a sleep in bash -c is refused, the key text the raw command", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Bash", Command: "bash -c 'sleep 2'", HasTurn: true},
			matchOut{[]string{"nap"}, []string{"bash -c 'sleep 2'"}, napDeny}},
		{"a quoted sleep passes", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Bash", Command: "echo 'sleep'", HasTurn: true}, matchOut{}},
		{"a sleep in a heredoc body passes", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Bash", Command: "cat > f <<'X'\nsleep 2\nX", HasTurn: true}, matchOut{}},
		{"a sleep in a commit body passes", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Bash", Command: "git commit -m \"a\n\nsleep later\"", HasTurn: true}, matchOut{}},
		{"a Read call never matches a command note", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Read", Input: readInput, HasTurn: true}, matchOut{}},
		{"a Bash call with no command never matches", matchIn{KVs: anyNote, Event: "pretool", Tool: "Bash", Input: json.RawMessage(`{}`)}, matchOut{}},
		{"a Read call never matches a note with no in", matchIn{KVs: anyNote, Event: "pretool", Tool: "Read", Input: readInput}, matchOut{}},
		{"a Bash call matches a note with no in", matchIn{KVs: anyNote, Event: "pretool", Tool: "Bash", Command: "pwd"},
			matchOut{[]string{"all"}, []string{"pwd"}, ""}},
		{"without match a quoted sleep hits as before", matchIn{KVs: rawNote, Event: "pretool", Tool: "Bash", Command: "echo 'sleep'", HasTurn: true},
			matchOut{[]string{"nap"}, []string{"echo 'sleep'"}, napDeny}},
		{"match input hits as before", matchIn{KVs: with(rawNote, "hook/on/pretool/nap/match", "input"), Event: "pretool", Tool: "Bash", Command: "echo 'sleep'", HasTurn: true},
			matchOut{[]string{"nap"}, []string{"echo 'sleep'"}, napDeny}},
		{"look back: an earlier quoted sleep is not the last same call", matchIn{KVs: with(sleepNote, "hook/on/pretool/nap/key", "none"), Event: "pretool", Tool: "Bash", Command: "sleep 2",
			Turn: []know.Use{recall, {Name: "Bash", Input: bash("echo 'sleep'"), ID: "t1"}}, HasTurn: true}, matchOut{[]string{"nap"}, []string{""}, ""}},
		{"look back: an earlier sleep run is the last same call", matchIn{KVs: with(sleepNote, "hook/on/pretool/nap/key", "none"), Event: "pretool", Tool: "Bash", Command: "sleep 2",
			Turn: []know.Use{recall, run}, HasTurn: true}, matchOut{[]string{"nap"}, []string{""}, napDeny}},
		{"posttool: a sleep run hits", matchIn{KVs: sayNote("posttool"), Event: "posttool", Tool: "Bash", Command: "x && sleep 2"},
			matchOut{[]string{"nap"}, []string{"x && sleep 2"}, ""}},
		{"posttool: a quoted sleep does not", matchIn{KVs: sayNote("posttool"), Event: "posttool", Tool: "Bash", Command: "echo 'sleep'"}, matchOut{}},
		{"denied: a sleep run hits", matchIn{KVs: sayNote("denied"), Event: "denied", Tool: "Bash", Command: "x && sleep 2"},
			matchOut{[]string{"nap"}, []string{"x && sleep 2"}, ""}},
		{"denied: a quoted sleep does not", matchIn{KVs: sayNote("denied"), Event: "denied", Tool: "Bash", Command: "echo 'sleep'"}, matchOut{}},
		{"lift unset, no recall: refused (the control)", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Bash", Command: "sleep 2", Turn: []know.Use{run}, HasTurn: true},
			matchOut{[]string{"nap"}, []string{"sleep 2"}, napDeny}},
		{"lift unset, a recall after: passes", matchIn{KVs: sleepNote, Event: "pretool", Tool: "Bash", Command: "sleep 2", Turn: []know.Use{run, recall}, HasTurn: true},
			matchOut{[]string{"nap"}, []string{"sleep 2"}, ""}},
		{"lift recall, a recall after: passes", matchIn{KVs: with(sleepNote, "hook/on/pretool/nap/lift", "recall"), Event: "pretool", Tool: "Bash", Command: "sleep 2", Turn: []know.Use{run, recall}, HasTurn: true},
			matchOut{[]string{"nap"}, []string{"sleep 2"}, ""}},
		{"lift recall, no turn read: passes", matchIn{KVs: with(sleepNote, "hook/on/pretool/nap/lift", "recall"), Event: "pretool", Tool: "Bash", Command: "sleep 2", Turn: []know.Use{run, recall}},
			matchOut{[]string{"nap"}, []string{"sleep 2"}, ""}},
		{"lift never, a recall after: refused", matchIn{KVs: with(sleepNote, "hook/on/pretool/nap/lift", "never"), Event: "pretool", Tool: "Bash", Command: "sleep 2", Turn: []know.Use{run, recall}, HasTurn: true},
			matchOut{[]string{"nap"}, []string{"sleep 2"}, napDeny}},
		{"lift never, no turn read: refused", matchIn{KVs: with(sleepNote, "hook/on/pretool/nap/lift", "never"), Event: "pretool", Tool: "Bash", Command: "sleep 2", Turn: []know.Use{run, recall}},
			matchOut{[]string{"nap"}, []string{"sleep 2"}, napDeny}},
		{"free check: a recall call itself passes a lift never note", matchIn{KVs: neverNote, Event: "pretool", Tool: "mcp__chatlog__kv_search", Input: json.RawMessage(`{}`), HasTurn: true}, matchOut{}},
		{"free check: a write that turns the note off passes a lift never note", matchIn{KVs: neverNote, Event: "pretool", Tool: "mcp__chatlog__kv_write",
			Input: json.RawMessage(`{"set":{"hook/on/pretool/all":"off"}}`), HasTurn: true}, matchOut{}},
		{"lift never: another call is refused", matchIn{KVs: neverNote, Event: "pretool", Tool: "Bash", Command: "pwd", HasTurn: true},
			matchOut{[]string{"all"}, []string{"pwd"}, allDeny}},
		{"lift never: a write of another key is refused", matchIn{KVs: neverNote, Event: "pretool", Tool: "mcp__chatlog__kv_write",
			Input: json.RawMessage(`{"set":{"note/x":"y"}}`), HasTurn: true}, matchOut{[]string{"all"}, []string{`{"set":{"note/x":"y"}}`}, allDeny}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := matchAct(t, c.in)
			if !slices.Equal(got.Hits, c.want.Hits) || !slices.Equal(got.KeyTexts, c.want.KeyTexts) || got.Deny != c.want.Deny {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestParseMatch(t *testing.T) {
	for _, c := range []struct {
		name    string
		pairs   []string
		on, bad []string
	}{
		{"command on pretool", []string{"hook/on/pretool/m", "on", "hook/on/pretool/m/match", "command", "hook/on/pretool/m/action", "say x"}, []string{"pretool/m"}, nil},
		{"input on posttool", []string{"hook/on/posttool/m", "on", "hook/on/posttool/m/match", "input", "hook/on/posttool/m/action", "say x"}, []string{"posttool/m"}, nil},
		{"command on denied", []string{"hook/on/denied/m", "on", "hook/on/denied/m/match", "command", "hook/on/denied/m/action", "say x"}, []string{"denied/m"}, nil},
		{"bogus value", []string{"hook/on/pretool/m", "on", "hook/on/pretool/m/match", "bogus", "hook/on/pretool/m/action", "say x"}, nil, []string{"hook/on/pretool/m/match"}},
		{"command on prompt", []string{"hook/on/prompt/m", "on", "hook/on/prompt/m/match", "command", "hook/on/prompt/m/action", "say x"}, nil, []string{"hook/on/prompt/m/match"}},
		{"command on stop", []string{"hook/on/stop/m", "on", "hook/on/stop/m/match", "command", "hook/on/stop/m/action", "say x"}, nil, []string{"hook/on/stop/m/match"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Parse(ParseIn{KVs: kvs(c.pairs...)})
			if !slices.Equal(names(got.Notes), c.on) || !slices.Equal(got.Bad, c.bad) {
				t.Fatalf("on %v bad %v, want on %v bad %v", names(got.Notes), got.Bad, c.on, c.bad)
			}
		})
	}
}
