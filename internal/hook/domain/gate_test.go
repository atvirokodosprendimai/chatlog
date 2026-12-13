// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
)

func TestActor(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ActorIn
		want ActorOut
	}{
		{"the main thread", ActorIn{TranscriptPath: "/s/a.jsonl"}, ActorOut{Path: "/s/a.jsonl"}},
		{"a subagent that was given its own transcript", ActorIn{AgentID: "a1", TranscriptPath: "/s/a.jsonl", AgentTranscriptPath: "/s/own.jsonl"}, ActorOut{"/s/own.jsonl", true}},
		{"a subagent's transcript is named from the main one", ActorIn{AgentID: "a1", TranscriptPath: "/s/a.jsonl"}, ActorOut{"/s/a/subagents/agent-a1.jsonl", true}},
		{"no main transcript to name it from", ActorIn{AgentID: "a1"}, ActorOut{Agent: true}},
		{"an id that could climb out is refused", ActorIn{AgentID: "../x", TranscriptPath: "/s/a.jsonl"}, ActorOut{Agent: true}},
		{"an id over 64 bytes is refused", ActorIn{AgentID: strings.Repeat("a", 65), TranscriptPath: "/s/a.jsonl"}, ActorOut{Agent: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Actor(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestUsedPct(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UsedPctIn
		want UsedPctOut
	}{
		{"a quarter", UsedPctIn{250, 1000}, UsedPctOut{25}},
		{"rounds down", UsedPctIn{999, 1000}, UsedPctOut{99}},
		{"no usage yet", UsedPctIn{0, 1000}, UsedPctOut{-1}},
		{"no window", UsedPctIn{5, 0}, UsedPctOut{-1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := UsedPct(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRecallPrefixes(t *testing.T) {
	know := []string{"known/", "rule/"}
	for _, c := range []struct {
		name string
		in   RecallPrefixesIn
		want RecallPrefixesOut
	}{
		{"knowledge and tools", RecallPrefixesIn{know, "tool/"}, RecallPrefixesOut{[]string{"known/", "rule/", "tool/"}}},
		{"knowledge only", RecallPrefixesIn{know, ""}, RecallPrefixesOut{[]string{"known/", "rule/"}}},
		{"none: every shelf", RecallPrefixesIn{}, RecallPrefixesOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RecallPrefixes(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRecallLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RecallLineIn
		want string
	}{
		{"nothing answered, no reason", RecallLineIn{}, ActRecallLine + "not searched (no words in the action)"},
		{"nothing answered, the first reason", RecallLineIn{Reasons: []string{"words: boom", "meaning: x"}}, ActRecallLine + "not searched (words: boom)"},
		{"the reason is cut at 100 bytes", RecallLineIn{Reasons: []string{strings.Repeat("r", 150)}}, ActRecallLine + "not searched (" + strings.Repeat("r", 100) + ")"},
		{"answered, none picked", RecallLineIn{Answered: true}, ActRecallLine + "none found for this action"},
		{"answered, keys", RecallLineIn{Answered: true, Keys: []string{"a/1", "b/2"}}, ActRecallLine + "a/1 b/2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RecallLine(c.in).Line; got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}
