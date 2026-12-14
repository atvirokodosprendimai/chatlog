// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"reflect"
	"slices"
	"testing"
)

// A block note at stop (docs/hooks.md, "block at stop"): every name and text below is made up.
func TestParseReadsABlockNoteAtStopOnly(t *testing.T) {
	for _, c := range []struct {
		name    string
		pairs   []string
		on, bad []string
	}{
		{"block at stop with tool and notanswer", []string{"hook/on/stop/f", "on", "hook/on/stop/f/action", "block write it", "hook/on/stop/f/tool", "mcp__.*tracker.*",
			"hook/on/stop/f/notanswer", `^\s*need:`}, []string{"stop/f"}, nil},
		{"answer at stop", []string{"hook/on/stop/f", "on", "hook/on/stop/f/action", "block x", "hook/on/stop/f/answer", "^done$"}, []string{"stop/f"}, nil},
		{"say at stop with tool", []string{"hook/on/stop/f", "on", "hook/on/stop/f/action", "say x", "hook/on/stop/f/tool", "Bash"}, []string{"stop/f"}, nil},
		{"block at prompt", []string{"hook/on/prompt/f", "on", "hook/on/prompt/f/action", "block x"}, nil, []string{"hook/on/prompt/f/action"}},
		{"block at pretool", []string{"hook/on/pretool/f", "on", "hook/on/pretool/f/action", "block x"}, nil, []string{"hook/on/pretool/f/action"}},
		{"block at substop", []string{"hook/on/substop/f", "on", "hook/on/substop/f/action", "block x"}, nil, []string{"hook/on/substop/f/action"}},
		{"block without text", []string{"hook/on/stop/f", "on", "hook/on/stop/f/action", "block "}, nil, []string{"hook/on/stop/f/action"}},
		{"answer at pretool", []string{"hook/on/pretool/f", "on", "hook/on/pretool/f/action", "say x", "hook/on/pretool/f/answer", "a"}, nil, []string{"hook/on/pretool/f/answer"}},
		{"notanswer at substop", []string{"hook/on/substop/f", "on", "hook/on/substop/f/action", "say x", "hook/on/substop/f/notanswer", "a"}, nil, []string{"hook/on/substop/f/notanswer"}},
		{"tool at substop", []string{"hook/on/substop/f", "on", "hook/on/substop/f/action", "say x", "hook/on/substop/f/tool", "Bash"}, nil, []string{"hook/on/substop/f/tool"}},
		{"answer that does not compile", []string{"hook/on/stop/f", "on", "hook/on/stop/f/action", "block x", "hook/on/stop/f/answer", "(a"}, nil, []string{"hook/on/stop/f/answer"}},
		{"notanswer that does not compile", []string{"hook/on/stop/f", "on", "hook/on/stop/f/action", "block x", "hook/on/stop/f/notanswer", "a)|(b"}, nil, []string{"hook/on/stop/f/notanswer"}},
		{"tool that does not compile at stop", []string{"hook/on/stop/f", "on", "hook/on/stop/f/action", "block x", "hook/on/stop/f/tool", "(a"}, nil, []string{"hook/on/stop/f/tool"}},
		{"match is still a call's own", []string{"hook/on/stop/f", "on", "hook/on/stop/f/action", "block x", "hook/on/stop/f/match", "command"}, nil, []string{"hook/on/stop/f/match"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Parse(ParseIn{KVs: kvs(c.pairs...)})
			if !slices.Equal(names(got.Notes), c.on) || !slices.Equal(got.Bad, c.bad) {
				t.Fatalf("on %v bad %v, want on %v bad %v", names(got.Notes), got.Bad, c.on, c.bad)
			}
		})
	}
}

// stopIn is one stop: the turn's prompt, the names of the tools it called, the last answer, and whether a Stop hook
// already blocked this turn.
type stopIn struct {
	prompt, answer string
	tools          []string
	active         bool
}

// stop runs the T the hook runs at Stop: the notes read, matched against the stop, acted on with no counter.
func stop(t *testing.T, pairs []string, s stopIn) ActOut {
	t.Helper()
	m := Match(MatchIn{Event: "stop", Prompt: s.prompt, Tools: s.tools, Answer: s.answer, Session: "s1", Notes: notes(t, pairs...)})
	return Act(ActIn{Hits: m.Hits, StopHookActive: s.active})
}

func TestABlockNoteRefusesTheStopOnceWhenItsConditionsHold(t *testing.T) {
	filter := []string{"hook/on/stop/intentfilter", "on", "hook/on/stop/intentfilter/tool", "mcp__.*(tracker|board).*",
		"hook/on/stop/intentfilter/notanswer", `^\s*(need|spec|how):`, "hook/on/stop/intentfilter/action", "block intent missing: write need:, spec:, how:"}
	done := []string{"hook/on/stop/done", "on", "hook/on/stop/done/answer", `^all done\.?$`, "hook/on/stop/done/action", "block show the proof first"}
	asked := []string{"hook/on/stop/asked", "on", "hook/on/stop/asked/in", `\?`, "hook/on/stop/asked/notin", `^op\b`, "hook/on/stop/asked/action", "block answer the question"}
	blocked := "chatlog hook/on/stop/intentfilter: intent missing: write need:, spec:, how:"
	tracker := []string{"Bash", "mcp__tracker__issue_get", "Edit"}
	for _, c := range []struct {
		name  string
		pairs []string
		in    stopIn
		block string
		fired []Fired
	}{
		{"tool called and the answer lacks the lines: blocked", filter, stopIn{prompt: "take issue 7", tools: tracker, answer: "I fixed it."}, blocked,
			[]Fired{fired("stop", "intentfilter", "block", sha16("take issue 7"), 0)}},
		{"tool not called: passes", filter, stopIn{prompt: "take issue 7", tools: []string{"Bash", "Edit"}, answer: "I fixed it."}, "", nil},
		{"no tool called at all: passes", filter, stopIn{prompt: "hi", answer: "hello"}, "", nil},
		{"a tool whose name only holds the pattern inside: the whole name must match", filter, stopIn{prompt: "x", tools: []string{"Xmcp__tracker__get"}, answer: "ok"}, "", nil},
		{"the answer has the lines: passes", filter, stopIn{prompt: "take issue 7", tools: tracker, answer: "Done.\nneed: a fix\nspec: in/out\n  how: theirs is a claim"}, "", nil},
		{"one of the lines is enough for notanswer (per line)", filter, stopIn{prompt: "take issue 7", tools: tracker, answer: "Need: a fix"}, "", nil},
		{"stop_hook_active: passes, never twice in a row", filter, stopIn{prompt: "take issue 7", tools: tracker, answer: "I fixed it.", active: true}, "", nil},
		{"answer matches: blocked", done, stopIn{prompt: "go", answer: "Working.\nAll done."}, "chatlog hook/on/stop/done: show the proof first",
			[]Fired{fired("stop", "done", "block", sha16("go"), 0)}},
		{"answer does not match: passes", done, stopIn{prompt: "go", answer: "All done, proof: rc=0"}, "", nil},
		{"in over the turn's prompt: blocked", asked, stopIn{prompt: "why did it fail?", answer: "x"}, "chatlog hook/on/stop/asked: answer the question",
			[]Fired{fired("stop", "asked", "block", sha16("why did it fail?"), 0)}},
		{"notin over the turn's prompt: passes", asked, stopIn{prompt: "op why?", answer: "x"}, "", nil},
		{"two block notes: the first by name", append(slices.Clone(done), filter...), stopIn{prompt: "p", tools: tracker, answer: "all done"},
			"chatlog hook/on/stop/done: show the proof first", []Fired{fired("stop", "done", "block", sha16("p"), 0)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := stop(t, c.pairs, c.in)
			if got.Block != c.block || got.Deny != "" || got.Context != "" || !reflect.DeepEqual(got.Fired, c.fired) {
				t.Fatalf("block %q deny %q context %q fired %+v\nwant block %q fired %+v", got.Block, got.Deny, got.Context, got.Fired, c.block, c.fired)
			}
		})
	}
}

func TestASayAtStopReadsTheTurnsToolsAndAnswerToo(t *testing.T) {
	say := []string{"hook/on/stop/s", "on", "hook/on/stop/s/tool", "Bash", "hook/on/stop/s/notanswer", "proof", "hook/on/stop/s/action", "say no proof"}
	if got := stop(t, say, stopIn{prompt: "p", tools: []string{"Bash"}, answer: "done"}); got.Context != "no proof" || got.Block != "" {
		t.Fatalf("%+v", got)
	}
	if got := stop(t, say, stopIn{prompt: "p", tools: []string{"Bash"}, answer: "done, proof below"}); got.Context != "" {
		t.Fatalf("%+v", got)
	}
}

func TestNoStopNoteLeavesTheStopAsItWas(t *testing.T) {
	prompt := []string{"hook/on/prompt/p", "on", "hook/on/prompt/p/action", "say hi"}
	if got := stop(t, prompt, stopIn{prompt: "p", tools: []string{"Bash"}, answer: "a"}); !reflect.DeepEqual(got, ActOut{}) {
		t.Fatalf("another event's note acts at stop: %+v", got)
	}
	if got := stop(t, nil, stopIn{prompt: "p", answer: "a"}); !reflect.DeepEqual(got, ActOut{}) {
		t.Fatalf("no note: %+v", got)
	}
}

// The stop fields reach no other event: a call's tool is its own name, whatever Tools holds; and at stop the call's own
// name (empty there) is never what tool reads (review of the block commit).
func TestTheStopFieldsLeaveOtherEventsAsTheyWere(t *testing.T) {
	for _, event := range []string{"pretool", "posttool"} {
		n := notes(t, "hook/on/"+event+"/b", "on", "hook/on/"+event+"/b/tool", "Bash", "hook/on/"+event+"/b/action", "say hi")
		if got := Match(MatchIn{Event: event, Tool: "Bash", Input: bash("ls"), Tools: []string{"Edit"}, Answer: "x", Session: "s1", Notes: n}); len(got.Hits) != 1 {
			t.Fatalf("%s: the call's own name decides: %+v", event, got.Hits)
		}
		if got := Match(MatchIn{Event: event, Tool: "Edit", Input: bash("ls"), Tools: []string{"Bash"}, Session: "s1", Notes: n}); len(got.Hits) != 0 {
			t.Fatalf("%s: the turn's tools are not the call's: %+v", event, got.Hits)
		}
	}
	n := notes(t, "hook/on/stop/b", "on", "hook/on/stop/b/tool", "Bash", "hook/on/stop/b/action", "block x")
	if got := Match(MatchIn{Event: "stop", Tool: "Bash", Prompt: "p", Session: "s1", Notes: n}); len(got.Hits) != 0 {
		t.Fatalf("stop: no call in the turn, no hit: %+v", got.Hits)
	}
}

// A block note counts as any reading note does: its count is read from its counter, and with no session it passes.
func TestABlockNoteObeysItsCountAndNeedsASessionForIt(t *testing.T) {
	n := notes(t, "hook/on/stop/b", "on", "hook/on/stop/b/counter", "c", "hook/on/stop/b/count", "2", "hook/on/stop/b/action", "block x{count}")
	m := Match(MatchIn{Event: "stop", Prompt: "p", Session: "s1", Notes: n})
	key := "counter/hook/c/s1/" + sha16("p")
	if got := Act(ActIn{Hits: m.Hits, Counts: map[string]int64{key: 1}}).Block; got != "" {
		t.Fatalf("below the count: %q", got)
	}
	if got := Act(ActIn{Hits: m.Hits, Counts: map[string]int64{key: 2}}).Block; got != "chatlog hook/on/stop/b: x2" {
		t.Fatalf("at the count: %q", got)
	}
	if got := Match(MatchIn{Event: "stop", Prompt: "p", Notes: n}); len(got.Hits) != 0 {
		t.Fatalf("no session, no counter: it passes: %+v", got.Hits)
	}
}

// notanswer alone acts on an empty answer (a turn that ends on a tool call, or one whose text is not flushed yet):
// pinned, and said in docs/hooks.md.
func TestNotanswerAloneActsOnAnEmptyAnswer(t *testing.T) {
	n := []string{"hook/on/stop/b", "on", "hook/on/stop/b/notanswer", "proof", "hook/on/stop/b/action", "block x"}
	if got := stop(t, n, stopIn{prompt: "p"}); got.Block != "chatlog hook/on/stop/b: x" {
		t.Fatalf("%+v", got)
	}
}

// The documented intent_filter patterns (docs/hooks.md, "block at stop") take the markdown an answer wears; the strict
// form needs all three lines, the loose one any one.
func TestTheDocumentedIntentPatternsTakeMarkdown(t *testing.T) {
	word := func(w string) []string {
		return []string{"hook/on/stop/intent" + w, "on", "hook/on/stop/intent" + w + "/notanswer", `^\s*([-*]\s+)?(\*\*)?` + w + `(\*\*)?:`,
			"hook/on/stop/intent" + w + "/action", "block missing " + w}
	}
	strict := slices.Concat(word("need"), word("spec"), word("how"))
	loose := []string{"hook/on/stop/intent", "on", "hook/on/stop/intent/notanswer", `^\s*([-*]\s+)?(\*\*)?(need|spec|how)(\*\*)?:`, "hook/on/stop/intent/action", "block missing"}
	for _, c := range []struct {
		answer, strict, loose string
	}{
		{"**need:** a fix\n- spec: in/out\n**How**: theirs is a claim", "", ""},
		{"need: a\n* spec: b\n  how: c", "", ""},
		{"**need:** a fix\n- spec: in/out", "chatlog hook/on/stop/intenthow: missing how", ""},
		{"I fixed it.", "chatlog hook/on/stop/intenthow: missing how", "chatlog hook/on/stop/intent: missing"},
		{"the need: is clear", "chatlog hook/on/stop/intenthow: missing how", "chatlog hook/on/stop/intent: missing"},
	} {
		if got := stop(t, strict, stopIn{prompt: "p", answer: c.answer}).Block; got != c.strict {
			t.Errorf("strict %q: %q, want %q", c.answer, got, c.strict)
		}
		if got := stop(t, loose, stopIn{prompt: "p", answer: c.answer}).Block; got != c.loose {
			t.Errorf("loose %q: %q, want %q", c.answer, got, c.loose)
		}
	}
}
