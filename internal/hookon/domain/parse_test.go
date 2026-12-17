// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"testing"
	"time"
)

func TestParseTurnsOnWhatReadsAndNamesWhatDoesNot(t *testing.T) {
	for _, c := range []struct {
		name    string
		pairs   []string
		on, bad []string
	}{
		{"say on", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say hello"}, []string{"prompt/hi"}, nil},
		{"off", []string{"hook/on/prompt/hi", "off", "hook/on/prompt/hi/action", "say hello"}, nil, nil},
		{"other keys ignored", []string{"hook/gate/act", "on", "sit/x", "y"}, nil, nil},
		{"neither on nor off", []string{"hook/on/prompt/hi", "yes", "hook/on/prompt/hi/action", "say hello"}, nil, []string{"hook/on/prompt/hi"}},
		{"unknown param keeps the note off", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/tol", "Bash"}, nil, []string{"hook/on/prompt/hi/tol"}},
		{"unknown event", []string{"hook/on/later/hi", "on"}, nil, []string{"hook/on/later/hi"}},
		{"bad name", []string{"hook/on/prompt/Hi_x", "on"}, nil, []string{"hook/on/prompt/Hi_x"}},
		{"too deep", []string{"hook/on/prompt/hi/action/x", "say"}, nil, []string{"hook/on/prompt/hi/action/x"}},
		{"tool on prompt", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/tool", "Bash"}, nil, []string{"hook/on/prompt/hi/tool"}},
		{"err on pretool", []string{"hook/on/pretool/hi", "on", "hook/on/pretool/hi/action", "say x", "hook/on/pretool/hi/err", "yes"}, nil, []string{"hook/on/pretool/hi/err"}},
		{"deny on posttool", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "deny no"}, nil, []string{"hook/on/posttool/hi/action"}},
		{"key tool on stop", []string{"hook/on/stop/hi", "on", "hook/on/stop/hi/action", "say x", "hook/on/stop/hi/key", "tool"}, nil, []string{"hook/on/stop/hi/key"}},
		{"count 0", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/count", "0"}, nil, []string{"hook/on/prompt/hi/count"}},
		{"count word", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/count", "two"}, nil, []string{"hook/on/prompt/hi/count"}},
		{"count on inc", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc", "hook/on/prompt/hi/count", "2"}, nil, []string{"hook/on/prompt/hi/count"}},
		{"pattern that does not compile", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/in", "(a"}, nil, []string{"hook/on/prompt/hi/in"}},
		{"tool pattern closing its group", []string{"hook/on/pretool/hi", "on", "hook/on/pretool/hi/action", "say x", "hook/on/pretool/hi/tool", "a)|(b"}, nil, []string{"hook/on/pretool/hi/tool"}},
		{"err word", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "inc", "hook/on/posttool/hi/err", "maybe"}, nil, []string{"hook/on/posttool/hi/err"}},
		{"no action", []string{"hook/on/prompt/hi", "on"}, nil, []string{"hook/on/prompt/hi/action"}},
		{"say without text", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say "}, nil, []string{"hook/on/prompt/hi/action"}},
		{"inc with two keys", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc a b"}, nil, []string{"hook/on/prompt/hi/action"}},
		{"inc of a key the kv refuses", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc a/b/c/d/e/f"}, nil, []string{"hook/on/prompt/hi/action"}},
		{"unknown action", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "shout x"}, nil, []string{"hook/on/prompt/hi/action"}},
		{"bad counter name", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc", "hook/on/prompt/hi/counter", "A/B"}, nil, []string{"hook/on/prompt/hi/counter"}},
		{"an off note's values are not read", []string{"hook/on/prompt/hi", "off", "hook/on/prompt/hi/in", "(a"}, nil, nil},
		{"sorted by event then name", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "say s", "hook/on/prompt/b", "on", "hook/on/prompt/b/action", "say p"}, []string{"prompt/b", "stop/a"}, nil},
		{"command on pretool", []string{"hook/on/pretool/m", "on", "hook/on/pretool/m/match", "command", "hook/on/pretool/m/action", "say x"}, []string{"pretool/m"}, nil},
		{"match input on posttool", []string{"hook/on/posttool/m", "on", "hook/on/posttool/m/match", "input", "hook/on/posttool/m/action", "say x"}, []string{"posttool/m"}, nil},
		{"match bogus", []string{"hook/on/pretool/m", "on", "hook/on/pretool/m/match", "bogus", "hook/on/pretool/m/action", "say x"}, nil, []string{"hook/on/pretool/m/match"}},
		{"command on prompt", []string{"hook/on/prompt/m", "on", "hook/on/prompt/m/match", "command", "hook/on/prompt/m/action", "say x"}, nil, []string{"hook/on/prompt/m/match"}},
		{"rag prefix without its slash", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag known"}, nil, []string{"hook/on/prompt/r/action"}},
		{"rag prefix with an empty segment", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag known//"}, nil, []string{"hook/on/prompt/r/action"}},
		{"rag prefix deeper than a key", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag a/b/c/d/e/f/"}, nil, []string{"hook/on/prompt/r/action"}},
		{"rag prefix under global/", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag known/ global/known/"}, nil, []string{"hook/on/prompt/r/action"}},
		{"minscore over 1", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag", "hook/on/prompt/r/minscore", "1.5"}, nil, []string{"hook/on/prompt/r/minscore"}},
		{"minscore NaN", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag", "hook/on/prompt/r/minscore", "NaN"}, nil, []string{"hook/on/prompt/r/minscore"}},
		{"minscore on a say note", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "say x", "hook/on/prompt/r/minscore", "0.8"}, nil, []string{"hook/on/prompt/r/minscore"}},
		{"miss on a say note", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "say x", "hook/on/prompt/r/miss", "y"}, nil, []string{"hook/on/prompt/r/miss"}},
		{"an empty miss", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag", "hook/on/prompt/r/miss", " "}, nil, []string{"hook/on/prompt/r/miss"}},
		{"before a word", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/before", "maybe"}, nil, []string{"hook/on/posttool/hi/before"}},
		{"before on inc", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "inc", "hook/on/posttool/hi/before", "yes"}, nil, []string{"hook/on/posttool/hi/before"}},
		{"before with a window", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/before", "yes", "hook/on/posttool/hi/window", "1h"}, nil, []string{"hook/on/posttool/hi/before"}},
		{"when a bad name", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/when", "A/B"}, nil, []string{"hook/on/posttool/hi/when"}},
		{"when on inc", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "inc", "hook/on/posttool/hi/when", "pending"}, nil, []string{"hook/on/posttool/hi/when"}},
		{"window under a second", []string{"hook/on/posttool/w", "on", "hook/on/posttool/w/action", "say x", "hook/on/posttool/w/window", "999ms"}, nil, []string{"hook/on/posttool/w/window"}},
		{"window over 720h", []string{"hook/on/posttool/w", "on", "hook/on/posttool/w/action", "say x", "hook/on/posttool/w/window", "721h"}, nil, []string{"hook/on/posttool/w/window"}},
		{"window on a move", []string{"hook/on/posttool/w", "on", "hook/on/posttool/w/action", "inc", "hook/on/posttool/w/window", "1h"}, nil, []string{"hook/on/posttool/w/window"}},
		{"window 720h", []string{"hook/on/posttool/w", "on", "hook/on/posttool/w/action", "say x", "hook/on/posttool/w/window", "720h"}, []string{"posttool/w"}, nil},
		{"push on posttool, a trailing slash dropped", []string{"hook/on/posttool/p", "on", "hook/on/posttool/p/action", "push memo/pending/"}, []string{"posttool/p"}, nil},
		{"push on pretool", []string{"hook/on/pretool/p", "on", "hook/on/pretool/p/action", "push memo/pending"}, nil, []string{"hook/on/pretool/p/action"}},
		{"push four segments", []string{"hook/on/posttool/p", "on", "hook/on/posttool/p/action", "push a/b/c/d"}, nil, []string{"hook/on/posttool/p/action"}},
		{"push global alone", []string{"hook/on/posttool/p", "on", "hook/on/posttool/p/action", "push global/"}, nil, []string{"hook/on/posttool/p/action"}},
		{"push two words", []string{"hook/on/posttool/p", "on", "hook/on/posttool/p/action", "push a b"}, nil, []string{"hook/on/posttool/p/action"}},
		{"attention with a count", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention", "hook/on/prompt/a/count", "2"}, nil, []string{"hook/on/prompt/a/action"}},
		{"attention on posttool", []string{"hook/on/posttool/a", "on", "hook/on/posttool/a/action", "attention"}, nil, []string{"hook/on/posttool/a/action"}},
		{"mode on a say", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "say x", "hook/on/stop/a/mode", "block"}, nil, []string{"hook/on/stop/a/mode"}},
		{"lift on a say", []string{"hook/on/pretool/a", "on", "hook/on/pretool/a/action", "say x", "hook/on/pretool/a/lift", "never"}, nil, []string{"hook/on/pretool/a/lift"}},
		{"deny rag on a prompt", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "rag", "hook/on/prompt/a/deny", "yes"}, nil, []string{"hook/on/prompt/a/deny"}},
		{"intent on posttool", []string{"hook/on/posttool/a", "on", "hook/on/posttool/a/action", "say x", "hook/on/posttool/a/intent", "x"}, nil, []string{"hook/on/posttool/a/intent"}},
		{"kind at prompt", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "kind"}, nil, []string{"hook/on/prompt/a/action"}},
		{"kind with a text", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind x"}, nil, []string{"hook/on/stop/a/action"}},
		{"kind with a count", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/count", "2"}, nil, []string{"hook/on/stop/a/action"}},
		{"kind with a window", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/window", "1h"}, nil, []string{"hook/on/stop/a/action"}},
		{"kind with a when", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/when", "w"}, nil, []string{"hook/on/stop/a/action"}},
		{"kind with before yes", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/before", "yes"}, nil, []string{"hook/on/stop/a/action"}},
		{"mode at prompt on a kind", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "kind", "hook/on/prompt/a/mode", "log"}, nil, []string{"hook/on/prompt/a/mode"}},
		{"max 0", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/max", "0"}, nil, []string{"hook/on/prompt/hi/max"}},
		{"max word", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/max", "one"}, nil, []string{"hook/on/prompt/hi/max"}},
		{"max over 1000000000", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/max", "1000000001"}, nil, []string{"hook/on/prompt/hi/max"}},
		{"max on inc", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "inc", "hook/on/prompt/hi/max", "2"}, nil, []string{"hook/on/prompt/hi/max"}},
		{"max on dec", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "dec", "hook/on/prompt/hi/max", "2"}, nil, []string{"hook/on/prompt/hi/max"}},
		{"max on reset", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "reset", "hook/on/prompt/hi/max", "2"}, nil, []string{"hook/on/prompt/hi/max"}},
		{"max on attention", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention", "hook/on/prompt/a/max", "2"}, nil, []string{"hook/on/prompt/a/action"}},
		{"max below count", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/count", "3", "hook/on/prompt/hi/max", "2"}, nil, []string{"hook/on/prompt/hi/max"}},
		{"max equal to count", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/count", "3", "hook/on/prompt/hi/max", "3"}, []string{"prompt/hi"}, nil},
		{"max 1", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/max", "1"}, []string{"prompt/hi"}, nil},
		{"max with before yes", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/before", "yes", "hook/on/posttool/hi/max", "1"}, []string{"posttool/hi"}, nil},
		{"max with a window", []string{"hook/on/posttool/hi", "on", "hook/on/posttool/hi/action", "say x", "hook/on/posttool/hi/window", "1h", "hook/on/posttool/hi/max", "2"}, []string{"posttool/hi"}, nil},
		{"max on pop", []string{"hook/on/stop/p", "on", "hook/on/stop/p/action", "pop task/{agent}", "hook/on/stop/p/max", "2"}, nil, []string{"hook/on/stop/p/max"}},
		{"max on kind", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/max", "2"}, nil, []string{"hook/on/stop/a/action"}},
		{"max on deny", []string{"hook/on/pretool/d", "on", "hook/on/pretool/d/action", "deny no", "hook/on/pretool/d/max", "2"}, []string{"pretool/d"}, nil},
		{"max on block", []string{"hook/on/stop/b", "on", "hook/on/stop/b/action", "block x", "hook/on/stop/b/max", "2"}, []string{"stop/b"}, nil},
		{"max on push", []string{"hook/on/posttool/p", "on", "hook/on/posttool/p/action", "push memo/pending", "hook/on/posttool/p/max", "2"}, []string{"posttool/p"}, nil},
		{"a bad max with a valid count", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/count", "2", "hook/on/prompt/hi/max", "x"}, nil, []string{"hook/on/prompt/hi/max"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := parse(c.pairs...)
			if !slices.Equal(names(got.Notes), c.on) || !slices.Equal(got.Bad, c.bad) {
				t.Fatalf("on %v bad %v, want on %v bad %v", names(got.Notes), got.Bad, c.on, c.bad)
			}
		})
	}
}

// What a note holds once it reads: its defaults and its parameters.
func TestParseReadsTheParameters(t *testing.T) {
	for _, c := range []struct {
		name  string
		pairs []string
		want  func(Note) bool
	}{
		{"say with its counter, count, err and text trimmed",
			[]string{"hook/on/posttool/failsay", " On ", "hook/on/posttool/failsay/tool", "Bash", "hook/on/posttool/failsay/err", "yes",
				"hook/on/posttool/failsay/counter", "fail", "hook/on/posttool/failsay/count", "2", "hook/on/posttool/failsay/action", "say  fail x{count} "},
			func(n Note) bool {
				return n.Err == "yes" && n.Counter == "fail" && n.Count == 2 && n.Action == "say" && n.Text == "fail x{count}" && n.Key == "input" &&
					n.Tool.MatchString("Bash") && !n.Tool.MatchString("Bashx")
			}},
		{"defaults: the counter is the note's name, err any is none", []string{"hook/on/posttool/fail", "on", "hook/on/posttool/fail/action", "inc", "hook/on/posttool/fail/err", "any"},
			func(n Note) bool { return n.Counter == "fail" && n.Err == "" && n.Text == "" }},
		{"a bare rag: every shelf, the default minscore, no miss", []string{"hook/on/prompt/all", "on", "hook/on/prompt/all/action", "rag"},
			func(n Note) bool {
				return n.Action == "rag" && n.Rag == nil && n.MinScore == DefaultMinScore && n.Text == ""
			}},
		{"a rag with prefixes, minscore, miss and similar key", []string{"hook/on/posttool/rag", "on", "hook/on/posttool/rag/key", "similar", "hook/on/posttool/rag/count", "4",
			"hook/on/posttool/rag/action", "rag known/ lesson/", "hook/on/posttool/rag/minscore", "0.9", "hook/on/posttool/rag/miss", " none x{count} "},
			func(n Note) bool {
				return slices.Equal(n.Rag, []string{"known/", "lesson/"}) && n.MinScore == 0.9 && n.Text == "none x{count}" && n.Key == "similar" && n.Count == 4
			}},
		{"minscore at its ends", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag", "hook/on/prompt/r/minscore", "1"},
			func(n Note) bool { return n.MinScore == 1 }},
		{"a window on a deny reads", []string{"hook/on/pretool/d", "on", "hook/on/pretool/d/count", "3", "hook/on/pretool/d/window", "1h", "hook/on/pretool/d/action", "deny no"},
			func(n Note) bool { return n.Window == time.Hour && n.Action == "deny" && n.Text == "no" }},
		{"a push names its queue without the slash", []string{"hook/on/posttool/p", "on", "hook/on/posttool/p/action", "push global/memo/pending/"},
			func(n Note) bool { return n.Action == "push" && n.Text == "global/memo/pending" }},
		{"attention at stop logs by default", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention"},
			func(n Note) bool { return n.Action == "attention" && n.Mode == "log" }},
		{"attention at stop in block mode", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention", "hook/on/stop/a/mode", "block"},
			func(n Note) bool { return n.Mode == "block" }},
		{"kind at stop logs by default", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind"},
			func(n Note) bool { return n.Action == "kind" && n.Mode == "log" && n.Text == "" }},
		{"kind at stop in block mode", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/mode", "block"},
			func(n Note) bool { return n.Action == "kind" && n.Mode == "block" }},
		{"lift never and match command", []string{"hook/on/pretool/a", "on", "hook/on/pretool/a/action", "deny no", "hook/on/pretool/a/lift", "never", "hook/on/pretool/a/match", "command"},
			func(n Note) bool { return n.LiftNever && n.Command }},
		{"a deny rag", []string{"hook/on/pretool/a", "on", "hook/on/pretool/a/action", "rag known/", "hook/on/pretool/a/deny", "yes"},
			func(n Note) bool { return n.DenyRag }},
		{"before and when", []string{"hook/on/posttool/a", "on", "hook/on/posttool/a/action", "say x", "hook/on/posttool/a/before", "yes", "hook/on/posttool/a/when", "pending"},
			func(n Note) bool { return n.Before && n.When == "pending" }},
		{"max alone", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/max", "1"},
			func(n Note) bool { return n.Max == 1 && n.Count == 0 }},
		{"count and max", []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say x", "hook/on/prompt/hi/count", "2", "hook/on/prompt/hi/max", "3"},
			func(n Note) bool { return n.Count == 2 && n.Max == 3 }},
		{"max on a deny", []string{"hook/on/pretool/d", "on", "hook/on/pretool/d/action", "deny no", "hook/on/pretool/d/max", "2"},
			func(n Note) bool { return n.Action == "deny" && n.Max == 2 }},
		{"max on a block", []string{"hook/on/stop/b", "on", "hook/on/stop/b/action", "block x", "hook/on/stop/b/max", "2"},
			func(n Note) bool { return n.Action == "block" && n.Max == 2 }},
		{"max on a push", []string{"hook/on/posttool/p", "on", "hook/on/posttool/p/action", "push memo/pending", "hook/on/posttool/p/max", "2"},
			func(n Note) bool { return n.Action == "push" && n.Max == 2 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := parse(c.pairs...)
			if len(p.Bad) != 0 || len(p.Notes) != 1 || !c.want(p.Notes[0]) {
				t.Fatalf("%+v", p)
			}
		})
	}
}

// A minscore that does not read is not kept on the note (the note is off and named; its value stays the default).
func TestReadKeepsNoBadMinscore(t *testing.T) {
	for _, c := range []struct {
		name    string
		params  map[string]string
		score   float64
		text    string
		wantBad int
	}{
		{"a minscore over 1", map[string]string{"action": "rag", "minscore": "1.5"}, DefaultMinScore, "", 1},
		{"a say keeps no minscore and no miss", map[string]string{"action": "say x", "minscore": "0.8", "miss": "y"}, 0, "x", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			n, bad := read("hook/on/", "prompt", "r", c.params, testSyntax)
			if n.MinScore != c.score || n.Text != c.text || len(bad) != c.wantBad {
				t.Fatalf("score %v text %q bad %v", n.MinScore, n.Text, bad)
			}
		})
	}
}
