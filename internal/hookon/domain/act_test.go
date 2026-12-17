// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strings"
	"testing"
)

type firedRow struct {
	name, action string
	count        int64
}

func TestAct(t *testing.T) {
	say := []string{"hook/on/posttool/failsay", "on", "hook/on/posttool/failsay/counter", "fail", "hook/on/posttool/failsay/count", "2",
		"hook/on/posttool/failsay/action", "say fail x{count}: {key}", "hook/on/posttool/b", "on", "hook/on/posttool/b/action", "say second"}
	deny := []string{"hook/on/pretool/fail", "on", "hook/on/pretool/fail/tool", "Bash", "hook/on/pretool/fail/count", "3",
		"hook/on/pretool/fail/action", "deny fail x{count}: recall first"}
	never := []string{"hook/on/pretool/all", "on", "hook/on/pretool/all/action", "deny no", "hook/on/pretool/all/lift", "never"}
	rag := []string{"hook/on/posttool/r", "on", "hook/on/posttool/r/err", "yes", "hook/on/posttool/r/key", "similar", "hook/on/posttool/r/count", "4",
		"hook/on/posttool/r/action", "rag known/", "hook/on/posttool/r/miss", "you keep failing here ({count} times)"}
	denyRag := []string{"hook/on/pretool/r", "on", "hook/on/pretool/r/action", "rag known/", "hook/on/pretool/r/deny", "yes"}
	maxDeny := []string{"hook/on/pretool/mx", "on", "hook/on/pretool/mx/action", "deny no", "hook/on/pretool/mx/max", "1"}
	maxRag := []string{"hook/on/posttool/mx", "on", "hook/on/posttool/mx/err", "yes", "hook/on/posttool/mx/key", "similar", "hook/on/posttool/mx/max", "1", "hook/on/posttool/mx/action", "rag known/"}
	maxFound := map[string][]Found{"mx": {{"known/bind", 0.8, ""}}}
	post := MatchIn{Event: "posttool", Tool: "Bash", Text: "go test ./x", Failed: true, Session: "s1"}
	pre := MatchIn{Event: "pretool", Tool: "Bash", Text: "go test ./x", Session: "s1"}
	same := Call{ID: "t1", Tool: "Bash", Text: "go  test ./x"}
	recall := Call{ID: "t2", Tool: "mcp__chatlog__kv_search", Text: "{}", Recall: true}
	turn := func(cs ...Call) ActIn { return ActIn{Turn: cs, HasTurn: true, ToolUseID: "this"} }
	found := map[string][]Found{"r": {{"known/bind", 0.8, ""}, {"lesson/x", 0.99, ""}, {"known/low", 0.5, ""}}}
	attn := &Attention{Attention: "attention: 5 x", Neglected: "neglected: none", Top: 2, Missing: []string{"attention:", "x"}}
	for _, c := range []struct {
		name    string
		notes   []string
		in      MatchIn
		act     ActIn
		counts  map[string]int64 // by the note's counter name
		context string
		deny    string
		block   string
		fired   []firedRow
		found   map[string]int
		pushes  int
	}{
		{"count below the threshold: nothing", say[:8], post, ActIn{}, map[string]int64{"fail": 1}, "", "", "", nil, nil, 0},
		{"at the threshold: said, with the count and the key, in name order", say, post, ActIn{}, map[string]int64{"fail": 2},
			"second\nfail x2: go test ./x", "", "", []firedRow{{"b", "say", 0}, {"failsay", "say", 2}}, nil, 0},
		{"deny with no recall in the turn", deny, pre, turn(same), map[string]int64{"fail": 3}, "", "chatlog hook/on/pretool/fail: fail x3: recall first", "", []firedRow{{"fail", "deny", 3}}, nil, 0},
		{"deny passes after a recall made after the last same call", deny, pre, turn(same, recall), map[string]int64{"fail": 3}, "", "", "", nil, nil, 0},
		{"a recall before the last same call does not count", deny, pre, turn(recall, same), map[string]int64{"fail": 3}, "", "chatlog hook/on/pretool/fail: fail x3: recall first", "", []firedRow{{"fail", "deny", 3}}, nil, 0},
		{"no same call in the turn: any recall passes", deny, pre, turn(Call{Tool: "Edit", Text: "{}"}, recall), map[string]int64{"fail": 3}, "", "", "", nil, nil, 0},
		{"this call itself in the transcript is not the last same call", deny, pre, turn(same, recall, Call{ID: "this", Tool: "Bash", Text: "go test ./x"}), map[string]int64{"fail": 3}, "", "", "", nil, nil, 0},
		{"no turn read: the deny passes", deny, pre, ActIn{}, map[string]int64{"fail": 3}, "", "", "", nil, nil, 0},
		{"lift never: a recall in the turn does not pass it", never, pre, turn(same, recall), nil, "", "chatlog hook/on/pretool/all: no", "", []firedRow{{"all", "deny", 0}}, nil, 0},
		{"a recall call is no same call, so a note on every call passes after it", []string{"hook/on/pretool/d", "on", "hook/on/pretool/d/key", "none", "hook/on/pretool/d/action", "deny stop"},
			pre, turn(Call{ID: "t1", Tool: "Bash", Text: "x"}, recall), nil, "", "", "", nil, nil, 0},
		{"the first deny by name wins", []string{"hook/on/pretool/b", "on", "hook/on/pretool/b/action", "deny b", "hook/on/pretool/a", "on", "hook/on/pretool/a/action", "deny a"},
			pre, turn(), nil, "", "chatlog hook/on/pretool/a: a", "", []firedRow{{"a", "deny", 0}}, nil, 0},
		{"a move is a row with the count after it", []string{"hook/on/posttool/fail", "on", "hook/on/posttool/fail/action", "inc"}, post, ActIn{}, map[string]int64{"fail": 4},
			"", "", "", []firedRow{{"fail", "inc", 4}}, nil, 0},
		{"a block at stop refuses the turn's end", []string{"hook/on/stop/b", "on", "hook/on/stop/b/action", "block say it first"}, MatchIn{Event: "stop", Text: "go", Session: "s1"}, ActIn{}, nil,
			"", "", "chatlog hook/on/stop/b: say it first", []firedRow{{"b", "block", 0}}, nil, 0},
		{"no block when a Stop hook already blocked this turn", []string{"hook/on/stop/b", "on", "hook/on/stop/b/action", "block say it first"}, MatchIn{Event: "stop", Text: "go", Session: "s1"},
			ActIn{StopHookActive: true}, nil, "", "", "", nil, nil, 0},
		{"rag below its count: nothing, no search used", rag, post, ActIn{Found: found}, map[string]int64{"r": 3}, "", "", "", nil, nil, 0},
		{"rag with keys found: one line", rag, post, ActIn{Found: found}, map[string]int64{"r": 4}, "memory x4: known/bind", "", "", []firedRow{{"r", "rag", 4}}, map[string]int{"r": 1}, 0},
		{"rag with none found: the miss", rag, post, ActIn{Found: map[string][]Found{"r": {{"known/low", 0.5, ""}}}}, map[string]int64{"r": 5},
			"you keep failing here (5 times)", "", "", []firedRow{{"r", "miss", 5}}, map[string]int{"r": 0}, 0},
		{"rag with no search for it says nothing", rag, post, ActIn{Found: map[string][]Found{"other": {{"known/x", 0.9, ""}}}}, map[string]int64{"r": 5}, "", "", "", nil, nil, 0},
		{"a rag with no counter says no count", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag"}, MatchIn{Event: "prompt", Text: "rv unbound", Session: "s1"},
			ActIn{Found: map[string][]Found{"r": {{"known/x", 0.9, ""}}}}, nil, "memory: known/x", "", "", []firedRow{{"r", "rag", 0}}, map[string]int{"r": 1}, 0},
		{"a rag says its solved keys first, then the rest open", []string{"hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag"}, MatchIn{Event: "prompt", Text: "rv unbound", Session: "s1"},
			ActIn{Found: map[string][]Found{"r": {{"known/a", 0.9, ""}, {"known/b", 0.95, ""}}},
				Solved: map[string]map[string][]Solution{"r": {"known/b": {{"rule/1", "one"}, {"chat:7", ""}, {"rule/3", "three"}, {"rule/4", "past the cap"}}}}},
			nil, "SOLVED: known/b -> rule/1: one\nSOLVED: known/b -> chat:7\nSOLVED: known/b -> rule/3: three\nmemory open: known/a", "", "", []firedRow{{"r", "rag", 0}}, map[string]int{"r": 2}, 0},
		{"a deny rag refuses a call a tool exists for", denyRag, pre, ActIn{HasTurn: true, Found: map[string][]Found{"r": {{"known/tool", 0.9, "head one\nsecond"}}}}, nil,
			"", "chatlog hook/on/pretool/r: a tool for this exists: known/tool: head one: use it, or read a key named (kv_read) and run the call again", "", []firedRow{{"r", "deny", 0}}, map[string]int{"r": 1}, 0},
		{"a deny rag is silent after a recall", denyRag, pre, ActIn{HasTurn: true, Turn: []Call{recall}, Found: map[string][]Found{"r": {{"known/tool", 0.9, ""}}}}, nil, "", "", "", []firedRow{}, nil, 0},
		{"attention at a prompt says the lines", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention"}, MatchIn{Event: "prompt", Text: "hi", Session: "s1"},
			ActIn{Attention: attn}, nil, "attention: 5 x\nneglected: none", "", "", []firedRow{{"a", "attention", 2}}, nil, 0},
		{"attention not read says nothing", []string{"hook/on/prompt/a", "on", "hook/on/prompt/a/action", "attention"}, MatchIn{Event: "prompt", Text: "hi", Session: "s1"}, ActIn{}, nil, "", "", "", nil, nil, 0},
		{"attention at stop in log mode: the row is the verdict", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention"}, MatchIn{Event: "stop", Text: "hi", Session: "s1"},
			ActIn{Attention: attn}, nil, "", "", "", []firedRow{{"a", "attention-miss", 2}}, nil, 0},
		{"attention at stop in block mode refuses the end", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention", "hook/on/stop/a/mode", "block"}, MatchIn{Event: "stop", Text: "hi", Session: "s1"},
			ActIn{Attention: attn}, nil, "", "", "chatlog hook/on/stop/a: attention lines missing or wrong: attention:, x. Expected:\nattention: 5 x\nneglected: none", []firedRow{{"a", "block", 2}}, nil, 0},
		{"attention at stop with nothing missing passes", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "attention", "hook/on/stop/a/mode", "block"}, MatchIn{Event: "stop", Text: "hi", Session: "s1"},
			ActIn{Attention: &Attention{Attention: "attention: none from hook", Neglected: "neglected: none"}}, nil, "", "", "", []firedRow{{"a", "attention", 0}}, nil, 0},
		{"kind not judged says nothing", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind"}, MatchIn{Event: "stop", Text: "hi", Session: "s1"}, ActIn{}, nil, "", "", "", nil, nil, 0},
		{"kind with no finding is a row with count 0", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/mode", "block"}, MatchIn{Event: "stop", Text: "hi", Session: "s1"},
			ActIn{Kind: &Kind{}}, nil, "", "", "", []firedRow{{"a", "kind", 0}}, nil, 0},
		{"kind at stop in log mode: the row is the verdict", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind"}, MatchIn{Event: "stop", Text: "hi", Session: "s1"},
			ActIn{Kind: &Kind{Reason: "answer blocks: block 1: no kind", Count: 1}}, nil, "", "", "", []firedRow{{"a", "kind-miss", 1}}, nil, 0},
		{"kind at stop in block mode refuses the end", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/mode", "block"}, MatchIn{Event: "stop", Text: "hi", Session: "s1"},
			ActIn{Kind: &Kind{Reason: "answer blocks: block 1: no kind", Count: 1}}, nil, "", "", "chatlog hook/on/stop/a: answer blocks: block 1: no kind", []firedRow{{"a", "block", 1}}, nil, 0},
		{"no kind block when a Stop hook already blocked this turn", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/mode", "block"}, MatchIn{Event: "stop", Text: "hi", Session: "s1"},
			ActIn{Kind: &Kind{Reason: "answer blocks: block 1: no kind", Count: 1}, StopHookActive: true}, nil, "", "", "", nil, nil, 0},
		{"a block note by name wins over a kind block: the kind is a miss", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "block first", "hook/on/stop/b", "on", "hook/on/stop/b/action", "kind", "hook/on/stop/b/mode", "block"},
			MatchIn{Event: "stop", Text: "hi", Session: "s1"}, ActIn{Kind: &Kind{Reason: "answer blocks: block 1: no kind", Count: 1}}, nil, "", "", "chatlog hook/on/stop/a: first", []firedRow{{"a", "block", 0}, {"b", "kind-miss", 1}}, nil, 0},
		{"a kind block by name wins over a block note: the block note is silent, no row", []string{"hook/on/stop/a", "on", "hook/on/stop/a/action", "kind", "hook/on/stop/a/mode", "block", "hook/on/stop/b", "on", "hook/on/stop/b/action", "block second"},
			MatchIn{Event: "stop", Text: "hi", Session: "s1"}, ActIn{Kind: &Kind{Reason: "answer blocks: block 1: no kind", Count: 1}}, nil, "", "", "chatlog hook/on/stop/a: answer blocks: block 1: no kind", []firedRow{{"a", "block", 1}}, nil, 0},
		{"a push that acts is queued and is a row", []string{"hook/on/posttool/pend", "on", "hook/on/posttool/pend/key", "none", "hook/on/posttool/pend/action", "push memo/pending"}, post, ActIn{}, nil,
			"", "", "", []firedRow{{"pend", "push", 0}}, nil, 1},
		{"a say's line ends with its seen count by the fixed text before its first var", []string{"hook/on/posttool/tell", "on", "hook/on/posttool/tell/action", "say careful with {key} at {count}"}, post,
			ActIn{Seen: seenCount}, nil, "careful with go test ./x at 0 (seen careful with )", "", "", []firedRow{{"tell", "say", 0}}, nil, 0},
		{"a deny's line ends with its seen count by its head", deny, pre, func() ActIn { a := turn(same); a.Seen = seenCount; return a }(), map[string]int64{"fail": 3}, "",
			"chatlog hook/on/pretool/fail: fail x3: recall first (seen chatlog hook/on/pretool/fail:)", "", []firedRow{{"fail", "deny", 3}}, nil, 0},
		{"the key text in a say is cut at 200 bytes", []string{"hook/on/prompt/k", "on", "hook/on/prompt/k/action", "say {key}"}, MatchIn{Event: "prompt", Text: strings.Repeat("a", 300), Session: "s1"},
			ActIn{}, nil, strings.Repeat("a", 200), "", "", []firedRow{{"k", "say", 0}}, nil, 0},
		{"a deny with max 1 at count 2 is not chosen", maxDeny, pre, turn(same), map[string]int64{"mx": 2}, "", "", "", nil, nil, 0},
		{"the same deny at count 1 is chosen", maxDeny, pre, turn(same), map[string]int64{"mx": 1}, "", "chatlog hook/on/pretool/mx: no", "", []firedRow{{"mx", "deny", 1}}, nil, 0},
		{"a rag with max 1 at count 2 says nothing and has no found entry", maxRag, post, ActIn{Found: maxFound}, map[string]int64{"mx": 2}, "", "", "", nil, nil, 0},
		{"the same rag at count 1 says its keys", maxRag, post, ActIn{Found: maxFound}, map[string]int64{"mx": 1}, "memory x1: known/bind", "", "", []firedRow{{"mx", "rag", 1}}, map[string]int{"mx": 1}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.Notes = notesOf(t, c.notes...)
			m := Match(c.in)
			a := c.act
			a.Hits, a.Counts, a.Prefix, a.Global, a.Fill, a.SeenHead = m.Hits, map[string]int64{}, "hook/on/", "global/", fillText, seenHead
			for _, h := range m.Hits {
				a.Counts[h.Key] = c.counts[h.Note.Counter]
			}
			got := Act(a)
			fired := []firedRow{}
			for _, f := range got.Fired {
				fired = append(fired, firedRow{f.Name, f.Action, f.Count})
			}
			if got.Context != c.context || got.Deny != c.deny || got.Block != c.block || len(got.Pushes) != c.pushes || !slices.Equal(fired, orEmpty(c.fired)) {
				t.Fatalf("context %q deny %q block %q pushes %d fired %v\nwant %q %q %q %d %v", got.Context, got.Deny, got.Block, len(got.Pushes), fired, c.context, c.deny, c.block, c.pushes, c.fired)
			}
			if len(got.Found) != len(c.found) || c.found != nil && got.Found["r"] != c.found["r"] {
				t.Fatalf("found %v, want %v", got.Found, c.found)
			}
		})
	}
}

func orEmpty(f []firedRow) []firedRow {
	if f == nil {
		return []firedRow{}
	}
	return f
}

// A hit's count: its window's, else the count before the write, else the whole total; a when gate must be 1 or more.
func TestHitCountAndActs(t *testing.T) {
	hit := func(n Note, key, when string) Hit { return Hit{Note: n, Key: key, When: when} }
	w := Read{Key: "k", Window: 3}
	counts := map[string]int64{"k": 9, "g": 1, "j": 1}
	windowed := map[Read]int64{w: 4, {Key: "j", Window: 3}: 4}
	before := map[string]int64{"k": 7}
	for _, c := range []struct {
		name  string
		h     Hit
		count int64
		acts  bool
	}{
		{"the whole total", hit(Note{Count: 9}, "k", ""), 9, true},
		{"the total under the threshold", hit(Note{Count: 10}, "k", ""), 9, false},
		{"a window's count", hit(Note{Count: 4, Window: 3}, "k", ""), 4, true},
		{"the count before the write", hit(Note{Count: 7, Before: true}, "k", ""), 7, true},
		{"no threshold always acts", hit(Note{}, "k", ""), 9, true},
		{"a when gate at 1 lets it act", hit(Note{}, "k", "g"), 9, true},
		{"a when gate at 0 stops it", hit(Note{}, "k", "none"), 9, false},
		{"a max at the count", hit(Note{Max: 9}, "k", ""), 9, true},
		{"a max under the count", hit(Note{Max: 8}, "k", ""), 9, false},
		{"a max reads the count before the write", hit(Note{Max: 8, Before: true}, "k", ""), 7, true},
		{"a max reads the window's count", hit(Note{Max: 5, Window: 3}, "k", ""), 4, true},
		{"a max under the window's count, the whole total under it", hit(Note{Max: 3, Window: 3}, "j", ""), 4, false},
		{"a when gate at 0 stops a max too", hit(Note{Max: 9}, "k", "none"), 9, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.h.CountIn(counts, windowed, before); got != c.count {
				t.Errorf("count %d, want %d", got, c.count)
			}
			if got := c.h.Acts(counts, windowed, before); got != c.acts {
				t.Errorf("acts %v, want %v", got, c.acts)
			}
		})
	}
}

// A hit acts between its threshold and its max, both ends held; no max is no upper bound.
func TestHitActsBetweenCountAndMax(t *testing.T) {
	for _, c := range []struct {
		name  string
		n     Note
		count int64
		acts  bool
	}{
		{"max alone: at its max", Note{Max: 1}, 1, true},
		{"max alone: over its max", Note{Max: 1}, 2, false},
		{"max alone: a count of 0 is under it", Note{Max: 1}, 0, true},
		{"count 2 max 3: below the count", Note{Count: 2, Max: 3}, 1, false},
		{"count 2 max 3: at the count", Note{Count: 2, Max: 3}, 2, true},
		{"count 2 max 3: at the max", Note{Count: 2, Max: 3}, 3, true},
		{"count 2 max 3: over the max", Note{Count: 2, Max: 3}, 4, false},
		{"no max: no upper bound", Note{Count: 2}, maxCount, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := Hit{Note: c.n, Key: "k"}
			if got := h.Acts(map[string]int64{"k": c.count}, nil, nil); got != c.acts {
				t.Errorf("acts %v at count %d, want %v", got, c.count, c.acts)
			}
		})
	}
}

// The first-mention pair: an inc note and a say note with count 1 and max 1 on the same counter. Over three events that
// name the word the say acts on the first only (the inc moves first, so the say reads 1, 2, 3).
func TestFirstMentionSaysOnTheFirstEventOnly(t *testing.T) {
	notes := notesOf(t, "hook/on/prompt/firstinc", "on", "hook/on/prompt/firstinc/in", "zebrafoo", "hook/on/prompt/firstinc/key", "none", "hook/on/prompt/firstinc/action", "inc",
		"hook/on/prompt/firstsay", "on", "hook/on/prompt/firstsay/in", "zebrafoo", "hook/on/prompt/firstsay/key", "none", "hook/on/prompt/firstsay/counter", "firstinc",
		"hook/on/prompt/firstsay/count", "1", "hook/on/prompt/firstsay/max", "1", "hook/on/prompt/firstsay/action", "say load it")
	for i, want := range []string{"load it", "", ""} {
		m := Match(MatchIn{Event: "prompt", Text: "about zebrafoo", Session: "s1", Notes: notes})
		a := ActIn{Hits: m.Hits, Counts: map[string]int64{}, Prefix: "hook/on/", Global: "global/", Fill: fillText, SeenHead: seenHead}
		for _, h := range m.Hits {
			a.Counts[h.Key] = int64(i + 1)
		}
		if got := Act(a).Context; got != want {
			t.Errorf("event %d: said %q, want %q", i+1, got, want)
		}
	}
}

func TestSayMarkerNeedsEnoughFixedText(t *testing.T) {
	for _, c := range []struct{ note, line, want string }{
		{"careful with {key}", "careful with ls", "careful with "},
		{"{count} fails: {key}", "3 fails: ls", "3 fails:"},
		{"x{count}: rerun of {key} is refused", "x2: rerun of ls is refused", " is refused"},
		{"no {key}", "no ls", "no ls"},
	} {
		t.Run(c.note, func(t *testing.T) {
			if got := sayMarker(c.note, c.line, seenHead); got != c.want {
				t.Errorf("sayMarker(%q, %q) = %q, want %q", c.note, c.line, got, c.want)
			}
		})
	}
}
