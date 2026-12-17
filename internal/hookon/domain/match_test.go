// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	fail := []string{"hook/on/posttool/fail", "on", "hook/on/posttool/fail/tool", "Bash", "hook/on/posttool/fail/err", "yes", "hook/on/posttool/fail/action", "inc",
		"hook/on/posttool/failok", "on", "hook/on/posttool/failok/tool", "Bash", "hook/on/posttool/failok/err", "no", "hook/on/posttool/failok/counter", "fail", "hook/on/posttool/failok/action", "reset"}
	key := ckey("fail", "s1", "go test ./x")
	sleep := []string{"hook/on/pretool/nap", "on", "hook/on/pretool/nap/match", "command", "hook/on/pretool/nap/in", `(^|[;&|(\s])sleep\b`, "hook/on/pretool/nap/action", "say x"}
	for _, c := range []struct {
		name   string
		notes  []string
		in     MatchIn
		hits   []string
		moves  map[string]int64
		resets []string
		keys   []string
	}{
		{"a failed Bash call: inc, its key from the command, whitespace made one", fail,
			MatchIn{Event: "posttool", Tool: "Bash", Text: "  go  test\n\t./x ", Failed: true, Session: "s1"}, []string{"fail"}, map[string]int64{key: 1}, nil, []string{key}},
		{"a call that did not fail: the reset", fail,
			MatchIn{Event: "posttool", Tool: "Bash", Text: "go test ./x", Session: "s1"}, []string{"failok"}, nil, []string{key}, []string{key}},
		{"another tool: nothing", fail, MatchIn{Event: "posttool", Tool: "Edit", Text: "{}", Failed: true, Session: "s1"}, nil, nil, nil, nil},
		{"another event: nothing", fail, MatchIn{Event: "pretool", Tool: "Bash", Text: "go test ./x", Session: "s1"}, nil, nil, nil, nil},
		{"a session that cannot name a key: no own counter", fail, MatchIn{Event: "posttool", Tool: "Bash", Text: "go test ./x", Failed: true, Session: "a/b"}, nil, nil, nil, nil},
		{"a named KEY moves without a session", []string{"hook/on/posttool/n", "on", "hook/on/posttool/n/action", "dec a/b/c"},
			MatchIn{Event: "posttool", Tool: "Bash", Text: "x"}, []string{"n"}, map[string]int64{"a/b/c": -1}, nil, []string{"a/b/c"}},
		{"a reset wins over a move of the same key; inc and dec cancel", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "inc k/1", "hook/on/prompt/b", "on", "hook/on/prompt/b/action", "reset k/1",
			"hook/on/prompt/c", "on", "hook/on/prompt/c/action", "inc k/2", "hook/on/prompt/d", "on", "hook/on/prompt/d/action", "dec k/2"},
			MatchIn{Event: "prompt", Text: "hi", Session: "s1"}, []string{"a", "b", "c", "d"}, nil, []string{"k/1"}, []string{"k/1", "k/2"}},
		{"out over the error text", []string{"hook/on/posttool/perm", "on", "hook/on/posttool/perm/out", "permission denied", "hook/on/posttool/perm/key", "tool", "hook/on/posttool/perm/action", "inc"},
			MatchIn{Event: "posttool", Tool: "Bash", Text: "ls /root", Result: "ls: Permission Denied", Failed: true, Session: "s1"},
			[]string{"perm"}, map[string]int64{ckey("perm", "s1", "Bash"): 1}, nil, []string{ckey("perm", "s1", "Bash")}},
		{"in over the prompt, a line start, key none", []string{"hook/on/prompt/w", "on", "hook/on/prompt/w/in", `^deploy\b`, "hook/on/prompt/w/key", "none", "hook/on/prompt/w/action", "inc"},
			MatchIn{Event: "prompt", Text: "please\nDeploy now", Session: "s1"}, []string{"w"}, map[string]int64{ckey("w", "s1", ""): 1}, nil, []string{ckey("w", "s1", "")}},
		{"in that does not match", []string{"hook/on/prompt/w", "on", "hook/on/prompt/w/in", `^deploy\b`, "hook/on/prompt/w/action", "say x"},
			MatchIn{Event: "prompt", Text: "redeploy", Session: "s1"}, nil, nil, nil, nil},
		{"a deny never hits a call that is free; a say still does", []string{"hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny no", "hook/on/pretool/tell", "on", "hook/on/pretool/tell/action", "say hi"},
			MatchIn{Event: "pretool", Tool: "mcp__x", Text: "{}", Session: "s1", Free: true}, []string{"tell"}, nil, nil, []string{ckey("tell", "s1", "{}")}},
		{"a deny hits a call that is not free", []string{"hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny no"},
			MatchIn{Event: "pretool", Tool: "mcp__x", Text: "{}", Session: "s1"}, []string{"no"}, nil, nil, []string{ckey("no", "s1", "{}")}},
		{"a command note reads the command words, not the raw text", sleep,
			MatchIn{Event: "pretool", Tool: "Bash", Text: "echo 'sleep'", Command: "echo 'sleep'", Words: "echo", Session: "s1"}, nil, nil, nil, nil},
		{"a command note hits a sleep the shell runs, the key text the raw command", sleep,
			MatchIn{Event: "pretool", Tool: "Bash", Text: "x && sleep 2", Command: "x && sleep 2", Words: "x\nsleep 2", Session: "s1"}, []string{"nap"}, nil, nil, []string{ckey("nap", "s1", "x && sleep 2")}},
		{"a command note never matches a call with no command", sleep, MatchIn{Event: "pretool", Tool: "Read", Text: "{}", Words: "sleep 2", Session: "s1"}, nil, nil, nil, nil},
		{"a note with when needs a session", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/when", "pending"},
			MatchIn{Event: "posttool", Tool: "Bash", Text: "ls"}, nil, nil, nil, nil},
		{"a note with when reads its gate after the write", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/when", "pending"},
			MatchIn{Event: "posttool", Tool: "Bash", Text: "ls", Session: "s1"}, []string{"hi"}, nil, nil, []string{ckey("hi", "s1", "ls"), ckey("pending", "s1", "")}},
		{"a note with a count and no session passes", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/count", "2"},
			MatchIn{Event: "posttool", Tool: "Bash", Text: "ls"}, nil, nil, nil, nil},
		{"a note with a max and no session passes", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/max", "2"},
			MatchIn{Event: "posttool", Tool: "Bash", Text: "ls"}, nil, nil, nil, nil},
		{"a stop note's tool is one the turn called", []string{"hook/on/stop/s", "on", "hook/on/stop/s/tool", "Edit", "hook/on/stop/s/action", "say x"},
			MatchIn{Event: "stop", Text: "go", Tools: []string{"Bash", "Edit"}, Session: "s1"}, []string{"s"}, nil, nil, []string{ckey("s", "s1", "go")}},
		{"a stop note's tool the turn did not call", []string{"hook/on/stop/s", "on", "hook/on/stop/s/tool", "Edit", "hook/on/stop/s/action", "say x"},
			MatchIn{Event: "stop", Text: "go", Tools: []string{"Bash"}, Session: "s1"}, nil, nil, nil, nil},
		{"a stop note's tool holds when the turn could not be read: a verdict, never a silent pass", []string{"hook/on/stop/s", "on", "hook/on/stop/s/tool", "Edit", "hook/on/stop/s/action", "say x"},
			MatchIn{Event: "stop", Text: "go", ToolsUnknown: true, Session: "s1"}, []string{"s"}, nil, nil, []string{ckey("s", "s1", "go")}},
		{"a stop note's answer", []string{"hook/on/stop/s", "on", "hook/on/stop/s/notanswer", "^done", "hook/on/stop/s/action", "say x"},
			MatchIn{Event: "stop", Text: "go", Answer: "done: yes", Session: "s1"}, nil, nil, nil, nil},
		{"an intent note reads a Bash call's description", []string{"hook/on/pretool/i", "on", "hook/on/pretool/i/intent", "^run tests", "hook/on/pretool/i/action", "say x"},
			MatchIn{Event: "pretool", Tool: "Bash", Text: "go test", Description: "run tests", Session: "s1"}, []string{"i"}, nil, nil, []string{ckey("i", "s1", "go test")}},
		{"an intent note with no description never matches", []string{"hook/on/pretool/i", "on", "hook/on/pretool/i/intent", "^run tests", "hook/on/pretool/i/action", "say x"},
			MatchIn{Event: "pretool", Tool: "Bash", Text: "go test", Session: "s1"}, nil, nil, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.Notes = notesOf(t, c.notes...)
			got := Match(c.in)
			var hits []string
			for _, h := range got.Hits {
				hits = append(hits, h.Note.Name)
			}
			moves := got.Moves
			if len(moves) == 0 {
				moves = nil
			}
			if !slices.Equal(hits, c.hits) || !maps.Equal(moves, c.moves) || !slices.Equal(got.Resets, c.resets) || !slices.Equal(got.Keys, c.keys) {
				t.Fatalf("hits %v moves %v resets %v keys %v\nwant %v %v %v %v", hits, got.Moves, got.Resets, got.Keys, c.hits, c.moves, c.resets, c.keys)
			}
		})
	}
}

// The key and the query of a hit.
func TestMatchKeyTextAndQuery(t *testing.T) {
	similar := []string{"hook/on/posttool/r", "on", "hook/on/posttool/r/key", "similar", "hook/on/posttool/r/action", "rag"}
	long := strings.Repeat("é", MaxQuery)
	for _, c := range []struct {
		name         string
		notes        []string
		in           MatchIn
		keyText, qry string
	}{
		{"a failure: the query is the error, the key its similar text", similar,
			MatchIn{Event: "posttool", Tool: "Bash", Text: "go test ./sim", Result: sample(t, "bind1.txt"), Failed: true, Session: "s1"},
			Similar(sample(t, "bind1.txt")), Similar(sample(t, "bind1.txt"))},
		{"no failure: the query is the matched text", similar, MatchIn{Event: "posttool", Tool: "Bash", Text: "go  test ./sim", Result: "PASS", Session: "s1"}, "go test sim", "go test sim"},
		{"an empty error falls back to the input", similar, MatchIn{Event: "posttool", Tool: "Bash", Text: "go test ./x", Result: " \n ", Failed: true, Session: "s1"}, "go test x", "go test x"},
		{"an error of only numbers falls back to the input", similar, MatchIn{Event: "posttool", Tool: "Bash", Text: "go test ./x", Result: "0xdeadbeef 42", Failed: true, Session: "s1"}, "go test x", "go test x"},
		{"the intent first, then the command, at pretool", []string{"hook/on/pretool/q", "on", "hook/on/pretool/q/action", "rag"},
			MatchIn{Event: "pretool", Tool: "Bash", Text: "go test", Description: "run tests", Session: "s1"}, "go test", "run tests go test"},
		{"a query is cut to MaxQuery bytes on a rune", []string{"hook/on/prompt/q", "on", "hook/on/prompt/q/action", "rag"},
			MatchIn{Event: "prompt", Text: long, Session: "s1"}, strings.Join(strings.Fields(long), " "), long[:MaxQuery]},
		{"the key text of key tool is the tool", []string{"hook/on/posttool/k", "on", "hook/on/posttool/k/key", "tool", "hook/on/posttool/k/action", "say x"},
			MatchIn{Event: "posttool", Tool: "Edit", Text: "{}", Session: "s1"}, "Edit", "{}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.Notes = notesOf(t, c.notes...)
			got := Match(c.in)
			if len(got.Hits) != 1 || got.Hits[0].KeyText != c.keyText || got.Hits[0].Query != c.qry {
				t.Fatalf("%+v, want key text %q query %q", got.Hits, c.keyText, c.qry)
			}
		})
	}
	// two errors alike in their first 64 KB are one key, and the key is no longer than that
	head := strings.Repeat("panic: boom ", MaxSimilar/12+1)
	n := notesOf(t, similar...)
	key := func(tail string) string {
		return Match(MatchIn{Event: "posttool", Tool: "Bash", Text: "x", Result: head + tail, Failed: true, Session: "s1", Notes: n}).Hits[0].KeyText
	}
	if a, b := key(" tail one"), key(" another tail"); a != b || len(a) > MaxSimilar {
		t.Fatalf("keys differ past %d bytes or too long: %d %d", MaxSimilar, len(a), len(b))
	}
}
