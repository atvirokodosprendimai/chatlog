// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"reflect"
	"slices"
	"testing"
)

// The cut note of docs/hooks.md, "notin": tail or head after a pipe, except in a pipeline run over ssh.
var cutNote = []string{"hook/on/pretool/cut", "on", "hook/on/pretool/cut/tool", "Bash",
	"hook/on/pretool/cut/in", `(^|[|;&]\s*)(tail|head)\b`, "hook/on/pretool/cut/notin", `^\s*(timeout\s+\d+\s+)?(ssh|\S*ssh\.sh)\b`}

// in matches and notin does not: the note acts (a deny refuses, an inc moves); both match: it is skipped as a note
// that did not match, no hit and no move.
func TestNotinSkipsACallItMatches(t *testing.T) {
	inc := notes(t, append(slices.Clone(cutNote), "hook/on/pretool/cut/action", "inc")...)
	local, remote := "cat f | tail -5", "ssh host 'cat f | tail -5'"
	m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: bash(local), Session: "s1", Notes: inc})
	if key := "counter/hook/cut/s1/" + sha16(local); len(m.Hits) != 1 || !reflect.DeepEqual(m.Moves, map[string]int64{key: 1}) {
		t.Fatalf("local cut: hits %+v moves %v", m.Hits, m.Moves)
	}
	if m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: bash(remote), Session: "s1", Notes: inc}); len(m.Hits) != 0 || len(m.Moves) != 0 || len(m.Keys) != 0 {
		t.Fatalf("remote cut: skipped, got hits %+v moves %v keys %v", m.Hits, m.Moves, m.Keys)
	}
	deny := notes(t, append(slices.Clone(cutNote), "hook/on/pretool/cut/action", "deny cut")...)
	m = Match(MatchIn{Event: "pretool", Tool: "Bash", Input: bash(local), Session: "s1", Notes: deny})
	if got := Act(ActIn{Hits: m.Hits, HasTurn: true}); got.Deny != "chatlog hook/on/pretool/cut: cut" {
		t.Fatalf("local cut refused: %+v", got)
	}
}

// notin alone: the note acts on every call but the ones it matches.
func TestNotinAloneActsOnEveryOtherCall(t *testing.T) {
	ns := notes(t, "hook/on/pretool/n", "on", "hook/on/pretool/n/notin", `^ls\b`, "hook/on/pretool/n/action", "say x")
	for cmd, hit := range map[string]bool{"ls -la": false, "pwd": true, "echo ls": true} {
		if m := Match(MatchIn{Event: "pretool", Tool: "Bash", Input: bash(cmd), Session: "s1", Notes: ns}); (len(m.Hits) == 1) != hit {
			t.Fatalf("%q: hits %+v, want hit %v", cmd, m.Hits, hit)
		}
	}
}

// A notin that does not compile keeps its note off and is named bad.
func TestABadNotinKeepsTheNoteOff(t *testing.T) {
	got := Parse(ParseIn{KVs: kvs("hook/on/pretool/n", "on", "hook/on/pretool/n/notin", "(", "hook/on/pretool/n/action", "say x")})
	if len(got.Notes) != 0 || !slices.Equal(got.Bad, []string{"hook/on/pretool/n/notin"}) {
		t.Fatalf("notes %+v bad %v", got.Notes, got.Bad)
	}
}
