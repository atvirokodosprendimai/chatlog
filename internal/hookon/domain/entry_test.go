// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"testing"
)

func TestEntryActsTable(t *testing.T) {
	// every want is a literal: the prefix rule is spelled out per entrypoint, never computed
	for _, c := range []struct {
		entrypoint string
		cli, sdk   bool
	}{
		{"cli", true, false},
		{"cli-ext", true, false},
		{"xcli", false, false},
		{"sdk-cli", false, true},
		{"sdk-ts", false, true},
		{"sdkx", false, true},
		{"", false, false},
		{"odd", false, false},
		{"CLI", false, false},
	} {
		for entry, want := range map[string]bool{"": true, "any": true, "cli": c.cli, "sdk": c.sdk, "bogus": false} {
			if got := EntryActs(EntryActsIn{Entry: entry, Entrypoint: c.entrypoint}).Acts; got != want {
				t.Errorf("entry %q entrypoint %q: Acts %v, want %v", entry, c.entrypoint, got, want)
			}
		}
	}
}

func TestEntryParseEntry(t *testing.T) {
	for _, c := range []struct {
		word string
		ok   bool
	}{{"any", true}, {"cli", true}, {"sdk", true}, {"", false}, {"Cli", false}, {"both", false}, {"sdk-cli", false}} {
		got := ParseEntry(ParseEntryIn{Word: c.word})
		if got.OK != c.ok || c.ok && got.Entry != c.word || !c.ok && got.Entry != "" {
			t.Errorf("%q: got %+v, want ok %v", c.word, got, c.ok)
		}
	}
}

func TestEntryParsesOnEveryEvent(t *testing.T) {
	for _, event := range []string{"prompt", "pretool", "posttool", "denied", "stop", "substop"} {
		for _, entry := range []string{"any", "cli", "sdk"} {
			base := "hook/on/" + event + "/a"
			ns := notesOf(t, base, "on", base+"/action", "say x", base+"/entry", entry)
			if len(ns) != 1 || ns[0].Entry != entry {
				t.Errorf("%s entry=%s: notes %+v", event, entry, ns)
			}
		}
	}
}

func TestEntryParseBadWordsKeepTheNoteOff(t *testing.T) {
	for _, event := range []string{"prompt", "pretool", "stop"} {
		for _, word := range []string{"", "Cli", "both", "sdk-cli"} {
			base := "hook/on/" + event + "/a"
			p := parse(base, "on", base+"/action", "say x", base+"/entry", word)
			if len(p.Notes) != 0 || !slices.Equal(p.Bad, []string{base + "/entry"}) {
				t.Errorf("%s entry=%q: notes %v bad %v", event, word, names(p.Notes), p.Bad)
			}
		}
	}
}

func TestEntryMatchSkipsByEntrypoint(t *testing.T) {
	notes := notesOf(t, "hook/on/pretool/d", "on", "hook/on/pretool/d/tool", "Bash", "hook/on/pretool/d/action", "deny no", "hook/on/pretool/d/entry", "cli")
	hit := func(entrypoint string) bool {
		in := MatchIn{Event: "pretool", Tool: "Bash", Text: "ls", Session: "s1", Entrypoint: entrypoint, Notes: notes}
		return len(Match(in).Hits) == 1
	}
	if hit("sdk-cli") || hit("") {
		t.Errorf("a cli note acted on sdk-cli or on an unknown entrypoint")
	}
	if !hit("cli") {
		t.Errorf("a cli note did not act on cli")
	}
}

func TestEntrySkippedNoteMovesNothing(t *testing.T) {
	notes := notesOf(t, "hook/on/posttool/i", "on", "hook/on/posttool/i/action", "inc", "hook/on/posttool/i/entry", "cli")
	in := MatchIn{Event: "posttool", Tool: "Bash", Text: "x", Session: "s1", Entrypoint: "sdk-cli", Notes: notes}
	out := Match(in)
	if len(out.Hits) != 0 || len(out.Moves) != 0 || len(out.Keys) != 0 || len(out.Resets) != 0 {
		t.Errorf("skipped by entry: %+v", out)
	}
	in.Entrypoint = "cli"
	if out := Match(in); len(out.Hits) != 1 || out.Moves[ckey("i", "s1", "x")] != 1 {
		t.Errorf("cli call: %+v", out)
	}
}

func TestEntryAndActorCombine(t *testing.T) {
	// one deny note carrying both parameters acts only when the actor and the entry both let the call through
	for _, c := range []struct {
		actor, agent, entrypoint string
		hit                      bool
	}{
		{"main", "", "cli", true},
		{"main", "", "sdk-cli", false},
		{"main", "a1", "cli", false},
		{"main", "a1", "sdk-cli", false},
		{"sub", "", "cli", false},
		{"sub", "", "sdk-cli", false},
		{"sub", "a1", "cli", true},
		{"sub", "a1", "sdk-cli", false},
	} {
		notes := notesOf(t, "hook/on/pretool/d", "on", "hook/on/pretool/d/tool", "Bash", "hook/on/pretool/d/action", "deny no",
			"hook/on/pretool/d/actor", c.actor, "hook/on/pretool/d/entry", "cli")
		in := MatchIn{Event: "pretool", Tool: "Bash", Text: "ls", Session: "s1", AgentID: c.agent, Entrypoint: c.entrypoint, Notes: notes}
		if got := len(Match(in).Hits) == 1; got != c.hit {
			t.Errorf("actor %q agent %q entrypoint %q: hit %v, want %v", c.actor, c.agent, c.entrypoint, got, c.hit)
		}
	}
}

func TestEntryStopNoteActsByEntrypoint(t *testing.T) {
	notes := notesOf(t, "hook/on/stop/s", "on", "hook/on/stop/s/action", "say x", "hook/on/stop/s/entry", "cli")
	for _, c := range []struct {
		entrypoint string
		hit        bool
	}{{"cli", true}, {"sdk-cli", false}} {
		in := MatchIn{Event: "stop", Text: "go", Session: "s1", Entrypoint: c.entrypoint, Notes: notes}
		if got := len(Match(in).Hits) == 1; got != c.hit {
			t.Errorf("stop note, entrypoint %q: hit %v, want %v", c.entrypoint, got, c.hit)
		}
	}
}
