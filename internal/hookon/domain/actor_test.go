// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"testing"
)

func TestActorActsTable(t *testing.T) {
	for _, actor := range []string{"", "any", "main", "sub", "bogus"} {
		for _, agent := range []string{"", "a1"} {
			want := map[string]bool{
				"":      true,
				"any":   true,
				"main":  agent == "",
				"sub":   agent != "",
				"bogus": false,
			}[actor]
			if got := ActorActs(ActorActsIn{Actor: actor, AgentID: agent}).Acts; got != want {
				t.Errorf("actor %q agent %q: Acts %v, want %v", actor, agent, got, want)
			}
		}
	}
}

func TestActorParseActor(t *testing.T) {
	for _, c := range []struct {
		word string
		ok   bool
	}{{"any", true}, {"main", true}, {"sub", true}, {"", false}, {"Main", false}, {"both", false}} {
		got := ParseActor(ParseActorIn{Word: c.word})
		if got.OK != c.ok || c.ok && got.Actor != c.word || !c.ok && got.Actor != "" {
			t.Errorf("%q: got %+v, want ok %v", c.word, got, c.ok)
		}
	}
}

func TestActorParseReadsOnEveryEvent(t *testing.T) {
	for _, c := range []struct{ event, extra string }{
		{"prompt", "say x"}, {"pretool", "say x"}, {"stop", "say x"}, {"posttool", "say x"}, {"denied", "say x"}, {"substop", "say x"},
	} {
		for _, actor := range []string{"any", "main", "sub"} {
			base := "hook/on/" + c.event + "/a"
			ns := notesOf(t, base, "on", base+"/action", c.extra, base+"/actor", actor)
			if len(ns) != 1 || ns[0].Actor != actor {
				t.Errorf("%s actor=%s: notes %+v", c.event, actor, ns)
			}
		}
	}
}

func TestActorParseBadWordsKeepTheNoteOff(t *testing.T) {
	for _, event := range []string{"prompt", "pretool", "stop"} {
		for _, word := range []string{"", "Main", "both"} {
			base := "hook/on/" + event + "/a"
			p := parse(base, "on", base+"/action", "say x", base+"/actor", word)
			if len(p.Notes) != 0 || !slices.Equal(p.Bad, []string{base + "/actor"}) {
				t.Errorf("%s actor=%q: notes %v bad %v", event, word, names(p.Notes), p.Bad)
			}
		}
	}
}

func TestActorMatchSkipsByAgentID(t *testing.T) {
	deny := func(actor string) []string {
		p := []string{"hook/on/pretool/d", "on", "hook/on/pretool/d/tool", "Bash", "hook/on/pretool/d/action", "deny no"}
		if actor != "" {
			p = append(p, "hook/on/pretool/d/actor", actor)
		}
		return p
	}
	hits := func(notes []string, in MatchIn) []string {
		in.Notes = notesOf(t, notes...)
		var out []string
		for _, h := range Match(in).Hits {
			out = append(out, h.Note.Name)
		}
		return out
	}
	pre := MatchIn{Event: "pretool", Tool: "Bash", Text: "ls", Session: "s1"}
	main, sub := pre, pre
	sub.AgentID = "a1"
	if got := hits(deny("main"), main); !slices.Equal(got, []string{"d"}) {
		t.Errorf("main note, main call: %v", got)
	}
	if got := hits(deny("main"), sub); got != nil {
		t.Errorf("main note, subagent call: %v", got)
	}
	if got := hits(deny("sub"), main); got != nil {
		t.Errorf("sub note, main call: %v", got)
	}
	if got := hits(deny("sub"), sub); !slices.Equal(got, []string{"d"}) {
		t.Errorf("sub note, subagent call: %v", got)
	}
	for _, in := range []MatchIn{main, sub} {
		if got := hits(deny(""), in); !slices.Equal(got, []string{"d"}) {
			t.Errorf("no actor, agent %q: %v", in.AgentID, got)
		}
	}
	prompt := MatchIn{Event: "prompt", Text: "hi", Session: "s1"}
	if got := hits([]string{"hook/on/prompt/p", "on", "hook/on/prompt/p/action", "say x", "hook/on/prompt/p/actor", "sub"}, prompt); got != nil {
		t.Errorf("sub note at a prompt: %v", got)
	}
}

func TestActorSkippedNoteMovesNothing(t *testing.T) {
	notes := notesOf(t, "hook/on/posttool/i", "on", "hook/on/posttool/i/action", "inc", "hook/on/posttool/i/actor", "main")
	in := MatchIn{Event: "posttool", Tool: "Bash", Text: "x", Session: "s1", AgentID: "a1", Notes: notes}
	out := Match(in)
	if len(out.Hits) != 0 || len(out.Moves) != 0 || len(out.Keys) != 0 || len(out.Resets) != 0 {
		t.Errorf("skipped by actor: %+v", out)
	}
	in.AgentID = ""
	if out := Match(in); len(out.Hits) != 1 || out.Moves[ckey("i", "s1", "x")] != 1 {
		t.Errorf("main call: %+v", out)
	}
}
