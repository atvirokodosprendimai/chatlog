// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
	"time"
)

func TestExpandHome(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ExpandHomeIn
		want ExpandHomeOut
	}{
		{"home prefix is replaced", ExpandHomeIn{Word: "~/x", Home: "/h"}, ExpandHomeOut{Word: "/h/x"}},
		{"the path is cleaned", ExpandHomeIn{Word: "~/a/../b", Home: "/h"}, ExpandHomeOut{Word: "/h/b"}},
		{"unknown home leaves the word", ExpandHomeIn{Word: "~/x"}, ExpandHomeOut{Word: "~/x"}},
		{"a plain word stays", ExpandHomeIn{Word: "x", Home: "/h"}, ExpandHomeOut{Word: "x"}},
		{"a bare tilde stays", ExpandHomeIn{Word: "~", Home: "/h"}, ExpandHomeOut{Word: "~"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ExpandHome(c.in); got != c.want {
				t.Errorf("ExpandHome(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestKVLinkArgs(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KVLinkArgsIn
		want KVLinkArgsOut
	}{
		{"add", KVLinkArgsIn{Args: []string{"s", "p", "o"}, By: "me"}, KVLinkArgsOut{Edge: KVLinkEdge{S: "s", P: "p", O: "o", By: "me"}}},
		{"delete", KVLinkArgsIn{Args: []string{"s", "p", "o"}, Del: true}, KVLinkArgsOut{Edge: KVLinkEdge{S: "s", P: "p", O: "o"}, Del: true}},
		{"two arguments", KVLinkArgsIn{Args: []string{"s", "p"}}, KVLinkArgsOut{Err: "chatlog kv link S P O: 2 argument(s) given"}},
		{"four arguments", KVLinkArgsIn{Args: []string{"a", "b", "c", "d"}}, KVLinkArgsOut{Err: "chatlog kv link S P O: 4 argument(s) given"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := KVLinkArgs(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("KVLinkArgs(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestKVIncArgs(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KVIncArgsIn
		want KVIncArgsOut
	}{
		{"inc steps by one", KVIncArgsIn{Name: "inc", Args: []string{"k"}}, KVIncArgsOut{Key: "k", N: "1"}},
		{"dec with a step", KVIncArgsIn{Name: "dec", Args: []string{"k", "5"}}, KVIncArgsOut{Key: "k", N: "5", Dec: true}},
		{"no key", KVIncArgsIn{Name: "inc"}, KVIncArgsOut{Err: "chatlog kv inc KEY [N]: 0 argument(s) given"}},
		{"three arguments", KVIncArgsIn{Name: "dec", Args: []string{"k", "1", "2"}}, KVIncArgsOut{Err: "chatlog kv dec KEY [N]: 3 argument(s) given"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := KVIncArgs(c.in); got != c.want {
				t.Errorf("KVIncArgs(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestKVGetText(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KVGetTextIn
		want KVGetTextOut
	}{
		{"one path prints the number alone", KVGetTextIn{Paths: []string{"a/"}, Totals: map[string]int64{"a/": 7}}, KVGetTextOut{Text: "7\n"}},
		{"several paths print path tab number", KVGetTextIn{Paths: []string{"a", "b"}, Totals: map[string]int64{"a": 1, "b": 2}}, KVGetTextOut{Text: "a\t1\nb\t2\n"}},
		{"a zero total is a total", KVGetTextIn{Paths: []string{"a"}, Totals: map[string]int64{"a": 0}}, KVGetTextOut{Text: "0\n"}},
		{"no path", KVGetTextIn{}, KVGetTextOut{Err: "chatlog kv get PATH...: name a key or a prefix ending in /"}},
		{"a path the server did not answer", KVGetTextIn{Paths: []string{"a", "b"}, Totals: map[string]int64{"a": 1}},
			KVGetTextOut{Err: `the answer names no sum for "b": the chatlog server is older than this client, restart it with the new binary`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := KVGetText(c.in); got != c.want {
				t.Errorf("KVGetText(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestSessionArgs(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SessionArgsIn
		want SessionArgsOut
	}{
		{"nothing", SessionArgsIn{}, SessionArgsOut{}},
		{"a name", SessionArgsIn{Args: []string{"work"}}, SessionArgsOut{Name: "work"}},
		{"wake before and after the name", SessionArgsIn{Args: []string{"--wake", "work", "--wake"}}, SessionArgsOut{Wake: true, Name: "work"}},
		{"help", SessionArgsIn{Args: []string{"-h"}}, SessionArgsOut{Help: true}},
		{"long help", SessionArgsIn{Args: []string{"--help"}}, SessionArgsOut{Help: true}},
		{"claude arguments after the dashes", SessionArgsIn{Args: []string{"--wake", "n", "--", "a", "--wake"}}, SessionArgsOut{Wake: true, Name: "n", Extra: []string{"a", "--wake"}}},
		{"dashes first", SessionArgsIn{Args: []string{"--", "x"}}, SessionArgsOut{Extra: []string{"x"}}},
		{"two names", SessionArgsIn{Args: []string{"a", "b"}}, SessionArgsOut{Name: "a", Err: "one NAME at most (a, then b); claude's arguments go after --"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SessionArgs(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("SessionArgs(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestLoadLayer(t *testing.T) {
	for _, c := range []struct {
		name string
		in   LoadLayerIn
		want LoadLayerOut
	}{
		{"neither says global", LoadLayerIn{Global: "global", Project: "project"}, LoadLayerOut{Layer: "global"}},
		{"the flag", LoadLayerIn{Flag: "project", Global: "global", Project: "project"}, LoadLayerOut{Layer: "project"}},
		{"the file's line", LoadLayerIn{Line: "project", Global: "global", Project: "project"}, LoadLayerOut{Layer: "project"}},
		{"flag and line agree", LoadLayerIn{Flag: "global", Line: "global", Global: "global", Project: "project"}, LoadLayerOut{Layer: "global"}},
		{"unknown flag", LoadLayerIn{Flag: "x", Global: "global", Project: "project"}, LoadLayerOut{Err: `--layer: global or project, not "x"`}},
		{"flag and line differ", LoadLayerIn{Flag: "global", Line: "project", Global: "global", Project: "project"},
			LoadLayerOut{Err: "--layer global, but the file's layer line says project: the file is the other layer's"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LoadLayer(c.in); got != c.want {
				t.Errorf("LoadLayer(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

func TestDayEntry(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, c := range []struct {
		name string
		in   DayEntryIn
		want DayEntryOut
	}{
		{"prompt, a call with its clock and input, the answer",
			DayEntryIn{Time: at, End: at.Add(55 * time.Second), Session: "abcdef0123456789", Cwd: "/home/user/proj", Words: "hi",
				Text: "[tool Bash 09:00:01Z 2.5s]\nls -la\n[output]\nok", Answer: "done"},
			DayEntryOut{Head: "\n===== 03:04:05Z abcdef01 [proj] YOU =====\nhi\n",
				Tools: []string{"09:00:01Z abcdef01   tool Bash 09:00:01Z 2.5s ls -la"},
				Tail:  "----- 03:05:00Z abcdef01 CLAUDE -----\ndone\n"}},
		{"no text, no answer, a short session and a cwd with no slash",
			DayEntryIn{Time: at, Session: "ab", Cwd: "proj", Words: "w"},
			DayEntryOut{Head: "\n===== 03:04:05Z ab [proj] YOU =====\nw\n"}},
		{"a call with no clock and a label after it; the answer ends at the start",
			DayEntryIn{Time: at, Session: "ab", Cwd: "/p", Words: "w", Text: "[tool Read]\n[output]\nx", Answer: "a"},
			DayEntryOut{Head: "\n===== 03:04:05Z ab [p] YOU =====\nw\n", Tools: []string{"03:04:05Z ab   tool Read"},
				Tail: "----- 03:04:05Z ab CLAUDE -----\na\n"}},
		{"a tool line that is not closed is no call",
			DayEntryIn{Time: at, Session: "ab", Cwd: "/p", Words: "w", Text: "[tool Bash\nls"},
			DayEntryOut{Head: "\n===== 03:04:05Z ab [p] YOU =====\nw\n"}},
		{"two calls in a row: the first has no input",
			DayEntryIn{Time: at, Session: "ab", Cwd: "/p", Words: "w", Text: "[tool A 01:02:03Z]\n[tool B]\ninput b"},
			DayEntryOut{Head: "\n===== 03:04:05Z ab [p] YOU =====\nw\n", Tools: []string{"01:02:03Z ab   tool A 01:02:03Z", "03:04:05Z ab   tool B input b"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := DayEntry(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("DayEntry = %+v, want %+v", got, c.want)
			}
		})
	}
}
