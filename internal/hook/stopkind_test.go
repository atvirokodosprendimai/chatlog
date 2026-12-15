// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/stopkind"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// kindNotes turns the kind action on at stop, in mode (docs/hooks.md, "kind"); every key below is made up.
func (r *rig) kindNotes(mode string) {
	r.t.Helper()
	r.kv("hook/on/stop/kind", "on", "hook/on/stop/kind/action", "kind", "hook/on/stop/kind/mode", mode)
}

// kindCall is a transcript line: one call of the turn.
func kindCall(id, tool, input string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":%q,"name":%q,"input":%s}]}}`, id, tool, input)
}

// kindText is a transcript line: the assistant's answer.
func kindText(text string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"text","text":%q}]}}`, text)
}

// kindEvent is a Stop event whose turn is the transcript at tp and whose last answer is answer.
func (r *rig) kindEvent(tp, answer string, active bool) string {
	r.t.Helper()
	js, err := json.Marshal(map[string]any{"session_id": "s1", "transcript_path": tp, "last_assistant_message": answer, "stop_hook_active": active})
	if err != nil {
		r.t.Fatal(err)
	}
	return string(js)
}

// kindStop is a Stop event whose transcript at tp has caught up: it ends with the answer.
func (r *rig) kindStop(tp, answer string, active bool) string {
	r.t.Helper()
	if tp != "" {
		f, err := os.OpenFile(tp, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			r.t.Fatal(err)
		}
		if _, err := fmt.Fprintln(f, kindText(answer)); err != nil {
			r.t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			r.t.Fatal(err)
		}
	}
	return r.raw("Stop", r.kindEvent(tp, answer, active))
}

// kindSeed is a problem with two solutions, one linked solved_by out of it and one solved_by written backwards into it.
func (r *rig) kindSeed() {
	r.t.Helper()
	r.kv("known/made-up-a", "the made-up problem", "rule/fix-b", "fix b: the first line", "rule/fix-c", "fix c written backwards")
	if err := r.d.Store.KVLink(own("unknown"), "unknown", []store.Link{
		{S: "known/made-up-a", P: "solved_by", O: "rule/fix-b"},
		{S: "rule/fix-c", P: "solved_by", O: "known/made-up-a"},
	}, nil); err != nil {
		r.t.Fatal(err)
	}
}

// (i) A block with no kind: the stop is blocked, naming the block.
func TestKindBlocksABlockWithNoKind(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	tp := r.transcript(userLine)
	got := r.kindStop(tp, "a plain answer with no kind line", false)
	for _, want := range []string{`"decision":"block"`, "block 1"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the stop lacks %q: %s", want, got)
		}
	}
}

// (ii) A problem key with two known solutions, one linked each way: the block's reason carries both.
func TestKindCarriesTheSolutionsOfBothDirections(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	r.kindSeed()
	tp := r.transcript(userLine)
	got := r.kindStop(tp, "problem: known/made-up-a it fails again", false)
	for _, want := range []string{`"decision":"block"`, "rule/fix-b", "rule/fix-c", "fix b: the first line"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the stop lacks %q: %s", want, got)
		}
	}
}

// (iii) A problem key the turn read passes; the same answer with no such call is blocked.
func TestKindPassesAProblemTheTurnRead(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	answer := "problem: known/made-up-z nothing is known of it"
	tp := r.transcript(userLine, kindCall("k1", "mcp__chatlog__kv_read", `{"keys":["known/made-up-z"]}`))
	if got := r.kindStop(tp, answer, false); strings.Contains(got, "block") {
		t.Fatalf("a problem the turn kv_read was blocked: %s", got)
	}
	tp = r.transcript(userLine, kindCall("k2", "Bash", `{"command":"ls"}`))
	if got := r.kindStop(tp, answer, false); !strings.Contains(got, "known/made-up-z") || !strings.Contains(got, `"decision":"block"`) {
		t.Fatalf("a problem the turn never looked at passed: %s", got)
	}
}

// (iv) End to end: the first Stop of a turn with a no-kind answer blocks; the second Stop of the same turn, which the
// harness marks stop_hook_active, passes with the same answer: it is not judged twice.
func TestKindJudgesOncePerTurn(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	const answer = "a plain answer with no kind line"
	tp := r.transcript(userLine)
	first := r.kindStop(tp, answer, false) // the transcript now ends with the answer, as it does at the second Stop
	for _, want := range []string{`"decision":"block"`, "block 1"} {
		if !strings.Contains(first, want) {
			t.Fatalf("the first stop lacks %q: %s", want, first)
		}
	}
	if second := r.raw("Stop", r.kindEvent(tp, answer, true)); second != "" {
		t.Fatalf("blocked twice: %s", second)
	}
}

// With stop_hook_active the turn is not read for the kind check, and nothing is said: Act would discard the verdict, so
// the read is not made. A read of a lagging transcript is observable: it returns the log's error, which a stop with
// stop_hook_active must not (the same stop without it does).
func TestKindDoesNotReadTheTurnOnAStopAHookBlocked(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	tp := r.transcript(userLine, kindText("an older answer"))
	ev := func(active bool) string { return r.kindEvent(tp, "a plain answer with no kind line", active) }
	if _, err := r.run("Stop", ev(false)); err == nil || !strings.Contains(err.Error(), "lags") {
		t.Fatalf("the stop with no stop_hook_active reads the turn (a lagging transcript says so), err=%v", err)
	}
	got, err := r.run("Stop", ev(true))
	if err != nil || strings.Contains(got, "block") {
		t.Fatalf("a stop a hook already blocked read the turn or blocked: %q, err=%v", got, err)
	}
	if rows := rowsOf(r, "stop/kind"); len(rows) != 0 {
		t.Fatalf("rows on a stop a hook already blocked: %q", rows)
	}
}

// (v) In mode log the stop passes and the verdict is the HookOn row.
func TestKindInModeLogRecordsAndPasses(t *testing.T) {
	r := newRig(t)
	r.kindNotes("log")
	tp := r.transcript(userLine)
	if got := r.kindStop(tp, "a plain answer with no kind line", false); strings.Contains(got, "block") {
		t.Fatalf("mode log blocked: %s", got)
	}
	rows := rowsOf(r, "stop/kind")
	if len(rows) != 1 || !strings.HasPrefix(rows[0], "kind-miss key=") || !strings.HasSuffix(rows[0], "count=1") {
		t.Fatalf("stop rows: %q", rows)
	}
}

// A turn that was not read says nothing: no transcript, no block and no row, in mode block too.
func TestKindSaysNothingOnATurnNotRead(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	if got := r.kindStop("", "a plain answer with no kind line", false); strings.Contains(got, "block") {
		t.Fatalf("blocked on a turn not read: %s", got)
	}
	if rows := rowsOf(r, "stop/kind"); len(rows) != 0 {
		t.Fatalf("rows on a turn not read: %q", rows)
	}
}

// An answer that is empty or only spaces is not judged: no block and no row, in mode block too.
func TestKindDoesNotJudgeAnEmptyAnswer(t *testing.T) {
	for _, answer := range []string{"", "   ", "\n \t\n"} {
		t.Run(fmt.Sprintf("%q", answer), func(t *testing.T) {
			r := newRig(t)
			r.kindNotes("block")
			tp := r.transcript(userLine)
			if got := r.kindStop(tp, answer, false); strings.Contains(got, "block") {
				t.Fatalf("blocked on an empty answer: %s", got)
			}
			if rows := rowsOf(r, "stop/kind"); len(rows) != 0 {
				t.Fatalf("rows on an empty answer: %q", rows)
			}
		})
	}
}

// A transcript that has not caught up with the answer says nothing: its turn is an older one, in mode block too.
func TestKindSaysNothingOnALaggingTranscript(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	tp := r.transcript(userLine, kindText("an older answer"))
	if got := r.raw("Stop", r.kindEvent(tp, "a plain answer with no kind line", false)); strings.Contains(got, "block") {
		t.Fatalf("blocked on a transcript that lags: %s", got)
	}
	if rows := rowsOf(r, "stop/kind"); len(rows) != 0 {
		t.Fatalf("rows on a transcript that lags: %q", rows)
	}
}

// The transcript's answer is compared with the stop's last message with every run of whitespace collapsed to one space:
// the same text with other line breaks or spaces, a text split in parts (the turn's text entries are joined with a line
// break, know.TurnOf), or a part of the message is the answer and is judged (a no-kind answer blocks, in mode block);
// an older, different answer, or no answer after the turn's last call, lags and says nothing.
func TestKindComparesTheAnswerWithWhitespaceCollapsed(t *testing.T) {
	const msg = "a plain answer\n\n  with no   kind line"
	for _, c := range []struct {
		name   string
		lines  []string
		judged bool
	}{
		{"the same text with other line breaks and spaces", []string{kindText("a plain  answer with no kind\nline")}, true},
		{"the same text split in two entries", []string{kindText("a plain answer"), kindText("with no kind line")}, true},
		{"only the text after the turn's last call is the answer", []string{kindText("an older answer"), kindCall("k1", "Bash", `{"command":"ls"}`), kindText("a plain answer"), kindText("with no kind line")}, true},
		{"the transcript holds the last part of the message", []string{kindText("with no kind line")}, true},
		{"an older, different answer", []string{kindText("an older  answer")}, false},
		{"an older, different answer with the same words in another order", []string{kindText("kind line no with answer plain a")}, false},
		{"no answer after the turn's last call", []string{kindCall("k1", "Bash", `{"command":"ls"}`)}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.kindNotes("block")
			tp := r.transcript(append([]string{userLine}, c.lines...)...)
			got := r.raw("Stop", r.kindEvent(tp, msg, false))
			if blocked := strings.Contains(got, `"decision":"block"`); blocked != c.judged {
				t.Fatalf("blocked=%v, want %v: %s", blocked, c.judged, got)
			}
			if c.judged && !strings.Contains(got, "block 1") {
				t.Fatalf("the block does not name the block: %s", got)
			}
			if rows := rowsOf(r, "stop/kind"); !c.judged && len(rows) != 0 {
				t.Fatalf("rows on a transcript that lags: %q", rows)
			}
		})
	}
}

// kindCalls reads the three kv tools' inputs; any other tool, or an input that does not parse, is its name only.
func TestKindCallsTranslatesTheKvTools(t *testing.T) {
	use := func(name, input string) know.Use { return know.Use{Name: name, Input: json.RawMessage(input)} }
	for _, c := range []struct {
		name string
		in   know.Use
		want stopkind.Call
	}{
		{"kv_read keys", use("mcp__chatlog__kv_read", `{"keys":["known/a","rule/b"],"full":1}`), stopkind.Call{Tool: "mcp__chatlog__kv_read", Read: []string{"known/a", "rule/b"}}},
		{"kv_read prefixes only", use("mcp__chatlog__kv_read", `{"prefixes":["known/"]}`), stopkind.Call{Tool: "mcp__chatlog__kv_read"}},
		{"kv_write set and del", use("mcp__chatlog__kv_write", `{"set":{"rule/b":"x","known/a":"y"},"del":["lesson/c"]}`), stopkind.Call{Tool: "mcp__chatlog__kv_write", Wrote: []string{"known/a", "rule/b", "lesson/c"}}},
		{"kv_write del only", use("mcp__chatlog__kv_write", `{"del":["lesson/c"]}`), stopkind.Call{Tool: "mcp__chatlog__kv_write", Wrote: []string{"lesson/c"}}},
		{"kv_write set that does not parse keeps the del", use("mcp__chatlog__kv_write", `{"set":["x"],"del":["lesson/c"]}`), stopkind.Call{Tool: "mcp__chatlog__kv_write", Wrote: []string{"lesson/c"}}},
		{"kv_write del that does not parse keeps the set", use("mcp__chatlog__kv_write", `{"set":{"rule/b":"x"},"del":"lesson/c"}`), stopkind.Call{Tool: "mcp__chatlog__kv_write", Wrote: []string{"rule/b"}}},
		{"kv_read with one underscore", use("chatlog_kv_read", `{"keys":["known/a"]}`), stopkind.Call{Tool: "chatlog_kv_read", Read: []string{"known/a"}}},
		{"kv_write with one underscore", use("chatlog_kv_write", `{"set":{"rule/b":"x"},"del":["lesson/c"]}`), stopkind.Call{Tool: "chatlog_kv_write", Wrote: []string{"rule/b", "lesson/c"}}},
		{"kv_link with one underscore", use("chatlog_kv_link", `{"add":[{"s":"known/a","p":"solved_by","o":"rule/b"}]}`), stopkind.Call{Tool: "chatlog_kv_link", Links: []stopkind.Link{{S: "known/a", P: "solved_by", O: "rule/b"}}}},
		{"kv_link add", use("mcp__chatlog__kv_link", `{"add":[{"s":"known/a","p":"solved_by","o":"rule/b","by":"me"},{"s":"x/y","p":"see_also","o":"x/z"}]}`),
			stopkind.Call{Tool: "mcp__chatlog__kv_link", Links: []stopkind.Link{{S: "known/a", P: "solved_by", O: "rule/b"}, {S: "x/y", P: "see_also", O: "x/z"}}}},
		{"another server's kv_read by the suffix", use("mcp__other__kv_read", `{"keys":["known/a"]}`), stopkind.Call{Tool: "mcp__other__kv_read", Read: []string{"known/a"}}},
		{"another tool", use("Bash", `{"command":"ls"}`), stopkind.Call{Tool: "Bash"}},
		{"kv_read input that does not parse", use("mcp__chatlog__kv_read", `{"keys":`), stopkind.Call{Tool: "mcp__chatlog__kv_read"}},
		{"kv_read keys of the wrong type", use("mcp__chatlog__kv_read", `{"keys":"known/a"}`), stopkind.Call{Tool: "mcp__chatlog__kv_read"}},
		{"kv_link with no input", use("mcp__chatlog__kv_link", ``), stopkind.Call{Tool: "mcp__chatlog__kv_link"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := kindCalls([]know.Use{c.in})
			if len(got) != 1 || got[0].Tool != c.want.Tool || !slices.Equal(got[0].Read, c.want.Read) || !slices.Equal(got[0].Wrote, c.want.Wrote) || !slices.Equal(got[0].Links, c.want.Links) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
	if got := kindCalls(nil); len(got) != 0 {
		t.Fatalf("no calls: %+v", got)
	}
}

// A problem key with more solutions than the bound has the first kindMaxSolutions read and ranked: a proven one past the
// bound is not read, so the top 3 are the best of the bound, and a proven one inside it (at 50, past the old bound of 20)
// is read and ranks first. "The first kindMaxSolutions" relies only on what the store promises: a key's solved_by edges
// come ordered by the object's name (liveLinks orders by s, p, o and KVEdges' stable sort by predicate keeps that order
// within one predicate); the names are zero-padded to three digits so that name order is number order.
func TestKindReadsAtMostKindMaxSolutions(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	kvs := []string{"known/made-many", "the made-up problem"}
	var links []store.Link
	for i := 1; i <= kindMaxSolutions+5; i++ {
		head := fmt.Sprintf("fix %03d: the first line", i)
		if i == 50 || i > kindMaxSolutions {
			head += ", proven in abc1234" // past the bound: it would rank first, but it is not read
		}
		key := fmt.Sprintf("rule/sol-%03d", i)
		kvs = append(kvs, key, head)
		links = append(links, store.Link{S: "known/made-many", P: "solved_by", O: key})
	}
	r.kv(kvs...)
	if err := r.d.Store.KVLink(own("unknown"), "unknown", links, nil); err != nil {
		t.Fatal(err)
	}
	tp := r.transcript(userLine)
	got := r.kindStop(tp, "problem: known/made-many it fails again", false)
	if !strings.Contains(got, "rule/sol-050") || strings.Contains(got, fmt.Sprintf("rule/sol-%03d", kindMaxSolutions+1)) {
		t.Fatalf("the solutions said are not the first %d ranked: %s", kindMaxSolutions, got)
	}
}

// A solution linked both ways (the problem solved_by it and it solved_by the problem) is said once.
func TestKindSaysASolutionLinkedBothWaysOnce(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	r.kv("known/made-both", "the made-up problem", "rule/fix-both", "fix both: the first line")
	if err := r.d.Store.KVLink(own("unknown"), "unknown", []store.Link{
		{S: "known/made-both", P: "solved_by", O: "rule/fix-both"},
		{S: "rule/fix-both", P: "solved_by", O: "known/made-both"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	tp := r.transcript(userLine)
	got := r.kindStop(tp, "problem: known/made-both it fails again", false)
	if n := strings.Count(got, "rule/fix-both"); n != 1 || !strings.Contains(got, `"decision":"block"`) {
		t.Fatalf("the solution is said %d times, want 1: %s", n, got)
	}
}

// A fixed_by edge is a solution, as solved_by is.
func TestKindCountsAFixedByEdgeAsASolution(t *testing.T) {
	r := newRig(t)
	r.kindNotes("block")
	r.kv("known/made-fixed", "the made-up problem", "rule/fix-d", "fix d: the first line")
	if err := r.d.Store.KVLink(own("unknown"), "unknown", []store.Link{{S: "known/made-fixed", P: "fixed_by", O: "rule/fix-d"}}, nil); err != nil {
		t.Fatal(err)
	}
	tp := r.transcript(userLine)
	got := r.kindStop(tp, "problem: known/made-fixed it fails again", false)
	for _, want := range []string{`"decision":"block"`, "rule/fix-d", "fix d: the first line"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the stop lacks %q: %s", want, got)
		}
	}
}
