// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/redact"
	"github.com/atvirokodosprendimai/chatlog/internal/sqldb"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// counter is the value of one counter key in the hook's project, 0 when absent.
func (r *rig) counter(key string) int64 {
	r.t.Helper()
	s, err := r.d.Store.KVSum(context.Background(), store.KVSumIn{Project: r.d.project(Input{}), Paths: []string{key}})
	if err != nil {
		r.t.Fatal(err)
	}
	return s.Sums[key].Total
}

func sha16(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:16]
}

// hookOnRows are the HookOn rows, oldest first, as "tool | input".
func (r *rig) hookOnRows() []string {
	var out []string
	for _, e := range r.events() {
		if e.Event == "HookOn" {
			out = append(out, e.Tool+" | "+e.Input)
		}
	}
	return out
}

func bashCall(id, cmd string) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":%q,"name":"Bash","input":{"command":%q}}]}}`, id, cmd)
}

const recallLine = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"r1","name":"mcp__chatlog__kv_search","input":{"query":"x"}}]}}`

func TestPostToolUseFailureClosesTheCallsRowWithTheError(t *testing.T) {
	if !slices.Contains(Events, "PostToolUseFailure") || !slices.Contains(ToolEvents, "PostToolUseFailure") {
		t.Fatalf("not wired: %v %v", Events, ToolEvents)
	}
	r := newRig(t)
	r.raw("PreToolUse", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"false"}}`)
	r.raw("PostToolUseFailure", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"false"},"error":"Exit code 1","is_interrupt":false,"duration_ms":3}`)
	evs := r.events()
	if len(evs) != 1 || evs[0].Event != "PreToolUse" || evs[0].DurationMs == nil || evs[0].Output != "[failed] Exit code 1" {
		t.Fatalf("the call's row is closed with the error: %+v", evs)
	}
}

// A Stop row keeps the turn's last answer as its input: the attention T reads it as the points the answer named.
func TestAStopRowKeepsTheTurnsAnswer(t *testing.T) {
	r := newRig(t)
	r.raw("Stop", `{"session_id":"s1","last_assistant_message":"done; cut-output kept"}`)
	var stops []string
	for _, e := range r.events() {
		if e.Event == "Stop" {
			stops = append(stops, e.Input)
		}
	}
	if len(stops) != 1 || stops[0] != "done; cut-output kept" {
		t.Fatalf("the stop row's input is the answer: %q", stops)
	}
}

// An interrupt (the person pressed Esc) is no failure of the command: no posttool note sees it.
func TestAnInterruptIsNoFailureForTheNotes(t *testing.T) {
	r := newRig(t)
	r.kv("hook/on/posttool/fail", "on", "hook/on/posttool/fail/tool", "Bash", "hook/on/posttool/fail/err", "yes", "hook/on/posttool/fail/action", "inc")
	r.raw("PostToolUseFailure", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"go test ./x"},"error":"Interrupted by user","is_interrupt":true}`)
	if n := r.counter("counter/hook/fail/s1/" + sha16("go test ./x")); n != 0 || len(r.hookOnRows()) != 0 {
		t.Fatalf("an interrupt counted: %d %v", n, r.hookOnRows())
	}
}

// A reset of a counter that is 0 or absent writes nothing and logs nothing: every successful Bash call would else add a
// kv row and an events row.
func TestAResetOfAnIdleCounterWritesNothing(t *testing.T) {
	r := newRig(t)
	r.kv("hook/on/posttool/ok", "on", "hook/on/posttool/ok/tool", "Bash", "hook/on/posttool/ok/err", "no", "hook/on/posttool/ok/counter", "fail", "hook/on/posttool/ok/action", "reset")
	r.raw("PostToolUse", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"ls"},"tool_response":{"stdout":"a"}}`)
	key := "counter/hook/fail/s1/" + sha16("ls")
	kv, err := r.d.Store.KVReadFull(context.Background(), r.d.project(Input{}), []string{key}, nil, time.Time{}, true, false)
	if err != nil || len(kv) != 0 || len(r.hookOnRows()) != 0 {
		t.Fatalf("an idle reset wrote: %v %v %v", kv, r.hookOnRows(), err)
	}
}

// With no hook/on note on, every event answers what it did: a rig with notes that are off answers byte for byte as one
// with none.
func TestNoHookOnNoteLeavesEveryEventAsItWas(t *testing.T) {
	plain, off := newRig(t), newRig(t)
	off.kv("hook/on/pretool/x", "off", "hook/on/pretool/x/action", "deny no", "hook/on/prompt/y", "off", "hook/on/prompt/y/action", "say y",
		"hook/on/posttool/z", "off", "hook/on/posttool/z/action", "say z", "hook/on/stop/w", "off", "hook/on/stop/w/action", "say w")
	for _, r := range []*rig{plain, off} {
		r.d.Config.Hooks.Off = []string{"ingest"}
	}
	tp := plain.transcript(userLine, editLine)
	tp2 := off.transcript(userLine, editLine)
	calls := []struct{ event, js string }{
		{"UserPromptSubmit", `{"session_id":"s1","prompt":"fix it","transcript_path":%q}`},
		{"PreToolUse", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"go test"},"transcript_path":%q}`},
		{"PostToolUse", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"go test"},"tool_response":{"stdout":"ok"},"transcript_path":%q}`},
		{"PostToolUseFailure", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u2","tool_input":{"command":"go test"},"error":"Exit code 1","transcript_path":%q}`},
		{"Stop", `{"session_id":"s1","transcript_path":%q}`},
		{"SubagentStop", `{"session_id":"s1","transcript_path":%q}`},
	}
	for _, c := range calls {
		a, b := plain.raw(c.event, fmt.Sprintf(c.js, tp)), off.raw(c.event, fmt.Sprintf(c.js, tp2))
		if a != b {
			t.Fatalf("%s: notes that are off changed the answer:\n%q\n%q", c.event, a, b)
		}
	}
	if rows := off.hookOnRows(); len(rows) != 0 {
		t.Fatalf("no note acted: %v", rows)
	}
}

// One row per event and per action, through Run: the hook's JSON in, the decision JSON out.
func TestHookNotesAnswerEachEventAndAction(t *testing.T) {
	pre := `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u9","tool_input":{"command":"go test ./x"},"transcript_path":%q}`
	post := `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u9","tool_input":{"command":"go test ./x"},"tool_response":{"stdout":"PASS"},"transcript_path":%q}`
	fail := `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u9","tool_input":{"command":"go test ./x"},"error":"Exit code 2","transcript_path":%q}`
	key := func(counter string) string { return "counter/hook/" + counter + "/s1/" + sha16("go test ./x") }
	for _, c := range []struct {
		name      string
		notes     []string
		counters  map[string]string
		lines     []string // the transcript
		event, js string
		want, not []string
		after     map[string]int64 // counters after the event
		rows      []string
	}{
		{name: "prompt say, after the other context", notes: []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/action", "say hello {count}"},
			event: "UserPromptSubmit", js: `{"session_id":"s1","prompt":"go on","transcript_path":%q}`,
			want: []string{`first prompt of this session`, `\nhello 0` + x1() + `"`}, rows: []string{"prompt/hi | say key=" + sha16("go on") + " count=0"}},
		{name: "pretool say", notes: []string{"hook/on/pretool/tell", "on", "hook/on/pretool/tell/tool", "Bash", "hook/on/pretool/tell/action", "say careful with {key}"},
			event: "PreToolUse", js: pre, want: []string{`"additionalContext":"careful with go test ./x` + x1() + `"`}, not: []string{"deny"}},
		{name: "posttool say on success, err no", notes: []string{"hook/on/posttool/ok", "on", "hook/on/posttool/ok/err", "no", "hook/on/posttool/ok/out", "PASS", "hook/on/posttool/ok/action", "say passed"},
			event: "PostToolUse", js: post, want: []string{`\npassed` + x1() + `"`}},
		{name: "posttool err no: a failure says nothing", notes: []string{"hook/on/posttool/ok", "on", "hook/on/posttool/ok/err", "no", "hook/on/posttool/ok/action", "say passed"},
			event: "PostToolUseFailure", js: fail, not: []string{"passed"}},
		{name: "posttool err yes on a failure, out over the error", notes: []string{"hook/on/posttool/bad", "on", "hook/on/posttool/bad/err", "yes", "hook/on/posttool/bad/out", "exit code 2", "hook/on/posttool/bad/action", "say failed"},
			event: "PostToolUseFailure", js: fail, want: []string{`"hookEventName":"PostToolUseFailure"`, `\nfailed` + x1() + `"`}},
		{name: "posttool err yes: a success says nothing", notes: []string{"hook/on/posttool/bad", "on", "hook/on/posttool/bad/err", "yes", "hook/on/posttool/bad/action", "say failed"},
			event: "PostToolUse", js: post, not: []string{"failed"}},
		{name: "stop say over the turn's prompt", notes: []string{"hook/on/stop/s", "on", "hook/on/stop/s/in", "build", "hook/on/stop/s/action", "say stop-said"},
			lines: []string{userLine}, event: "Stop", js: `{"session_id":"s1","transcript_path":%q}`, want: []string{`"additionalContext":"stop-said` + x1() + `","hookEventName":"Stop"`}},
		{name: "substop say", notes: []string{"hook/on/substop/s", "on", "hook/on/substop/s/action", "say sub-said"},
			lines: []string{userLine}, event: "SubagentStop", js: `{"session_id":"s1","transcript_path":%q}`, want: []string{`"additionalContext":"sub-said` + x1() + `"`}},
		{name: "deny, in the shape a gate's has", notes: []string{"hook/on/pretool/no", "on", "hook/on/pretool/no/tool", "Bash", "hook/on/pretool/no/action", "deny not {key}"},
			lines: []string{userLine}, event: "PreToolUse", js: pre,
			want: []string{`"permissionDecision":"deny"`, `"permissionDecisionReason":"chatlog hook/on/pretool/no: not go test ./x` + x1() + `"`},
			rows: []string{"pretool/no | deny key=" + sha16("go test ./x") + " count=0"}},
		{name: "deny passes after a recall", notes: []string{"hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny not now"},
			lines: []string{userLine, recallLine}, event: "PreToolUse", js: pre, not: []string{"deny"}},
		{name: "a write that turns the note off is never denied", notes: []string{"hook/on/pretool/no", "on", "hook/on/pretool/no/action", "deny not now"},
			lines: []string{userLine}, event: "PreToolUse",
			js:  `{"session_id":"s1","tool_name":"mcp__chatlog__kv_write","tool_use_id":"u9","tool_input":{"set":{"hook/on/pretool/no":"off"}},"transcript_path":%q}`,
			not: []string{"deny"}},
		{name: "inc", notes: []string{"hook/on/posttool/fail", "on", "hook/on/posttool/fail/err", "yes", "hook/on/posttool/fail/action", "inc"},
			counters: map[string]string{key("fail"): "4"}, event: "PostToolUseFailure", js: fail,
			after: map[string]int64{key("fail"): 5}, rows: []string{"posttool/fail | inc key=" + sha16("go test ./x") + " count=5"}},
		{name: "dec of a named key", notes: []string{"hook/on/posttool/n", "on", "hook/on/posttool/n/action", "dec a/b/c"},
			event: "PostToolUse", js: post, after: map[string]int64{"a/b/c": -1}},
		{name: "reset", notes: []string{"hook/on/posttool/ok", "on", "hook/on/posttool/ok/err", "no", "hook/on/posttool/ok/counter", "fail", "hook/on/posttool/ok/action", "reset"},
			counters: map[string]string{key("fail"): "7"}, event: "PostToolUse", js: post, after: map[string]int64{key("fail"): 0}},
		{name: "count below the threshold: nothing", notes: []string{"hook/on/pretool/c", "on", "hook/on/pretool/c/count", "3", "hook/on/pretool/c/action", "say at {count}"},
			counters: map[string]string{key("c"): "2"}, event: "PreToolUse", js: pre, not: []string{"at 2"}},
		{name: "count at the threshold: said", notes: []string{"hook/on/pretool/c", "on", "hook/on/pretool/c/count", "3", "hook/on/pretool/c/action", "say at {count}"},
			counters: map[string]string{key("c"): "3"}, event: "PreToolUse", js: pre, want: []string{"at 3"}},
		{name: "a bad note is off and named at the prompt", notes: []string{"hook/on/prompt/hi", "on", "hook/on/prompt/hi/count", "zero", "hook/on/prompt/hi/action", "say hello"},
			event: "UserPromptSubmit", js: `{"session_id":"s1","prompt":"go on","transcript_path":%q}`,
			want: []string{"kv rules NOT read", "hook/on/prompt/hi/count"}, not: []string{"hello"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.off("ingest")
			r.kv(c.notes...)
			for k, v := range c.counters {
				r.kv(k, v)
			}
			lines := c.lines
			if lines == nil {
				lines = []string{userLine}
			}
			got := r.raw(c.event, fmt.Sprintf(c.js, r.transcript(lines...)))
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Fatalf("want %q in %s", w, got)
				}
			}
			for _, n := range c.not {
				if strings.Contains(got, n) {
					t.Fatalf("%q must not be in %s", n, got)
				}
			}
			for k, v := range c.after {
				if n := r.counter(k); n != v {
					t.Fatalf("%s = %d, want %d", k, n, v)
				}
			}
			if c.rows != nil && !slices.Equal(r.hookOnRows(), c.rows) {
				t.Fatalf("rows %v, want %v", r.hookOnRows(), c.rows)
			}
		})
	}
}

// The fail rule (rule/fail-counter-gate-2113) as the four notes of docs/hooks.md, end to end.
func TestTheFailRuleAsNotes(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv("hook/on/posttool/fail", "on", "hook/on/posttool/fail/tool", "Bash", "hook/on/posttool/fail/err", "yes", "hook/on/posttool/fail/action", "inc",
		"hook/on/posttool/failsay", "on", "hook/on/posttool/failsay/tool", "Bash", "hook/on/posttool/failsay/err", "yes", "hook/on/posttool/failsay/counter", "fail",
		"hook/on/posttool/failsay/count", "2", "hook/on/posttool/failsay/action", "say fail x{count}: problems_and_solutions step 1: recall this error before the next try",
		"hook/on/posttool/failok", "on", "hook/on/posttool/failok/tool", "Bash", "hook/on/posttool/failok/err", "no", "hook/on/posttool/failok/counter", "fail",
		"hook/on/posttool/failok/action", "reset",
		"hook/on/pretool/fail", "on", "hook/on/pretool/fail/tool", "Bash", "hook/on/pretool/fail/count", "3",
		"hook/on/pretool/fail/action", "deny fail x{count}: this command failed {count} times; recall (kv_search the error, chat_search) or start a helper first")
	cmd := "go test ./internal/x"
	failed := func(id string) string {
		return r.raw("PostToolUseFailure", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":%q},"error":"Exit code 1"}`, id, cmd))
	}
	pre := func(id string, lines ...string) string {
		return r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":%q},"transcript_path":%q}`, id, cmd, r.transcript(lines...)))
	}
	if got := failed("t1"); strings.Contains(got, "fail x") {
		t.Fatalf("fail 1: nothing said: %s", got)
	}
	if got := failed("t2"); !strings.Contains(got, "fail x2: problems_and_solutions step 1") {
		t.Fatalf("fail 2: said: %s", got)
	}
	failed("t3")
	turn := []string{userLine, bashCall("t1", cmd), bashCall("t2", cmd), bashCall("t3", cmd)}
	got := pre("t4", turn...)
	if !strings.Contains(got, `"permissionDecision":"deny"`) || !strings.Contains(got, "fail x3: this command failed 3 times") {
		t.Fatalf("fail 3, the same command again: refused: %s", got)
	}
	for _, e := range r.events() {
		if e.ToolUseID == "t4" && (e.DurationMs == nil || e.Output != "[refused by chatlog hook/on/pretool/fail]") {
			t.Fatalf("the refused call's row is closed, saying why: %+v", e)
		}
	}
	if got := pre("t5", append(turn, recallLine)...); strings.Contains(got, "deny") {
		t.Fatalf("after a recall: passes: %s", got)
	}
	r.raw("PostToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":"t5","tool_input":{"command":%q},"tool_response":{"stdout":"ok"}}`, cmd))
	if n := r.counter("counter/hook/fail/s1/" + sha16(cmd)); n != 0 {
		t.Fatalf("a success resets the counter: %d", n)
	}
	if got := pre("t6", turn...); strings.Contains(got, "deny") {
		t.Fatalf("after the reset: passes: %s", got)
	}
	h := sha16(cmd)
	want := []string{"posttool/fail | inc key=" + h + " count=1", "posttool/fail | inc key=" + h + " count=2", "posttool/failsay | say key=" + h + " count=2",
		"posttool/fail | inc key=" + h + " count=3", "posttool/failsay | say key=" + h + " count=3", "pretool/fail | deny key=" + h + " count=3", "posttool/failok | reset key=" + h + " count=0"}
	if rows := r.hookOnRows(); !slices.Equal(rows, want) {
		t.Fatalf("rows:\n%s\nwant:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
}

// PermissionDenied (auto mode's classifier refused the call): the call never runs, so its row is closed here with the
// reason; nothing is printed (2.1.309 reads only retry at this event, and chatlog never asks for one).
func TestPermissionDeniedClosesTheCallsRowWithTheReason(t *testing.T) {
	if !slices.Contains(Events, "PermissionDenied") || !slices.Contains(ToolEvents, "PermissionDenied") {
		t.Fatalf("not wired: %v %v", Events, ToolEvents)
	}
	r := newRig(t)
	r.raw("PreToolUse", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"rm -rf /tmp/x"}}`)
	got := r.raw("PermissionDenied", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"rm -rf /tmp/x"},"reason":"[Irreversible Local Destruction] removes a tree"}`)
	evs := r.events()
	if got != "" || len(evs) != 1 || evs[0].DurationMs == nil || evs[0].Output != "[denied: [Irreversible Local Destruction] removes a tree]" {
		t.Fatalf("the call's row is closed with the reason, nothing printed: %q %+v", got, evs)
	}
	// no PreToolUse row: the call gets a row of its own
	r.raw("PermissionDenied", `{"session_id":"s1","tool_name":"mcp__x__drop","tool_use_id":"u2","tool_input":{"t":"a"},"reason":"[Data Loss] drops","mcp_server":"x"}`)
	evs = r.events()
	if len(evs) != 2 || evs[1].Tool != "mcp__x__drop" || evs[1].ToolUseID != "u2" || evs[1].Output != "[denied: [Data Loss] drops]" {
		t.Fatalf("a call with no open row gets its own: %+v", evs)
	}
	// a shape it does not know: logged (an error for the log), still recorded, nothing printed
	ctx, err := r.run("PermissionDenied", `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"x"}}`)
	evs = r.events()
	if ctx != "" || err == nil || !strings.Contains(err.Error(), "PermissionDenied") || len(evs) != 3 || evs[2].Output != "[denied]" {
		t.Fatalf("unknown shape: %q %v %+v", ctx, err, evs)
	}
	// a call that names a dotenv file: the row keeps the dotenv marker, never the reason's text (rv-tests-design)
	r.raw("PermissionDenied", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u4","tool_input":{"command":"cat .env"},"reason":"[Credential Exposure] reads X=othervalue7"}`)
	evs = r.events()
	if len(evs) != 4 || evs[3].Output != "[denied: "+redact.DotenvOutput+"]" {
		t.Fatalf("a dotenv call keeps the marker: %+v", evs)
	}
}

// A denied note: out over the reason, its counter moves, and its say (which the event cannot inject) is printed at the
// session's next PreToolUse, once. err and deny are not the denied event's: those notes are named bad at the prompt.
func TestADeniedNoteSaysAtTheNextHookOnce(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv("hook/on/denied/n", "on", "hook/on/denied/n/tool", "Bash", "hook/on/denied/n/out", "irreversible", "hook/on/denied/n/action", "inc",
		"hook/on/denied/s", "on", "hook/on/denied/s/tool", "Bash", "hook/on/denied/s/counter", "n", "hook/on/denied/s/count", "1",
		"hook/on/denied/s/action", "say denied x{count}: ask the owner about {key}",
		"hook/on/denied/e", "on", "hook/on/denied/e/err", "yes", "hook/on/denied/e/action", "inc",
		"hook/on/denied/d", "on", "hook/on/denied/d/action", "deny no")
	cmd := "rm -rf /tmp/x"
	denied := fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":%q},"reason":"[Irreversible Local Destruction] removes a tree"}`, cmd)
	if got := r.raw("PermissionDenied", denied); got != "" {
		t.Fatalf("the event prints nothing: %q", got)
	}
	if n := r.counter("counter/hook/n/s1/" + sha16(cmd)); n != 1 {
		t.Fatalf("the counter moved: %d", n)
	}
	pre := `{"session_id":"s1","tool_name":"Read","tool_use_id":"u2","tool_input":{"file_path":"a"}}`
	if got := r.raw("PreToolUse", pre); !strings.Contains(got, `"additionalContext":"denied at 2026-11-08T09:00:00Z: denied x1: ask the owner about rm -rf /tmp/x`+x1()+`"`) {
		t.Fatalf("the owed say at the next PreToolUse: %s", got)
	}
	if got := r.raw("PreToolUse", strings.Replace(pre, "u2", "u3", 1)); got != "" {
		t.Fatalf("printed once: %s", got)
	}
	h := sha16(cmd)
	if rows, want := r.hookOnRows(), []string{"denied/n | inc key=" + h + " count=1", "denied/s | say key=" + h + " count=1"}; !slices.Equal(rows, want) {
		t.Fatalf("rows %v, want %v", rows, want)
	}
	got, err := r.prompt("s1", "go on", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "hook/on/denied/e/err") || !strings.Contains(got, "hook/on/denied/d/action") {
		t.Fatalf("err and deny on denied are named bad: %s", got)
	}
}

// Past the cap the oldest owed texts go, whole lines first: the newest denial's text is kept.
func TestOwedTextKeepsTheNewest(t *testing.T) {
	for _, c := range []struct {
		prev, text string
		max        int
		want       string
	}{
		{"", "new", 10, "new"},
		{"old", "new", 10, "old\nnew"},
		{"older\nold", "newest", 12, "old\nnewest"},
		{"old", "0123456789", 10, "0123456789"},
	} {
		if got := owedJoin(c.prev, c.text, c.max); got != c.want {
			t.Errorf("%q + %q at %d = %q, want %q", c.prev, c.text, c.max, got, c.want)
		}
	}
}

// With a denied note on and nothing owed, a hook takes no write lock for the owed text: it reads first. The database
// is held locked; a PreToolUse that writes nothing else passes without an error.
func TestNothingOwedTakesNoWriteLock(t *testing.T) {
	r := newRig(t)
	r.off("tools", "ingest")
	r.kv("hook/on/denied/s", "on", "hook/on/denied/s/action", "say x")
	st, err := store.OpenWith(filepath.Join(r.dir, "c.db"), 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r.d.Store = st
	lock, err := sqldb.Open(sqldb.OpenIn{Path: filepath.Join(r.dir, "c.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	tx, err := lock.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO meta(key, value) VALUES('lock', 'held')`); err != nil { // takes the write lock
		t.Fatal(err)
	}
	if _, err := r.run("PreToolUse", `{"session_id":"s1","tool_name":"Read","tool_use_id":"u1","tool_input":{"file_path":"a"}}`); err != nil {
		t.Fatalf("nothing owed, no write: %v", err)
	}
}

// A denied call that names a dotenv file: a say's {key} would carry the command, values and all; the owed text keeps
// only the file names, and no row of the events table holds the value.
func TestADeniedDotenvCallOwesNoValue(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv("hook/on/denied/s", "on", "hook/on/denied/s/action", "say denied: {key}")
	r.raw("PermissionDenied", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"printf X=othervalue7 >> .env.local"},"reason":"[Credential Exposure] writes a dotenv file"}`)
	for _, e := range r.events() {
		if strings.Contains(e.Input+e.Output, "othervalue7") {
			t.Fatalf("a row holds the value: %+v", e)
		}
	}
	got := r.raw("PreToolUse", `{"session_id":"s1","tool_name":"Read","tool_use_id":"u2","tool_input":{"file_path":"a"}}`)
	if strings.Contains(got, "othervalue7") || !strings.Contains(got, ".env.local") {
		t.Fatalf("the owed text names the file, not the value: %s", got)
	}
}

// An owed text says when the call was denied, and one older than 12 h is dropped when taken (logged), so a resumed
// session hears no stale denial as if it were now. The clock is the rig's.
func TestAnOwedTextCarriesItsTimeAndAges(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv("hook/on/denied/s", "on", "hook/on/denied/s/action", "say ask first")
	denied := `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"rm -rf /x"},"reason":"[Irreversible Local Destruction] x"}`
	pre := `{"session_id":"s1","tool_name":"Read","tool_use_id":"u2","tool_input":{"file_path":"a"}}`
	r.raw("PermissionDenied", denied)
	r.now = r.now.Add(time.Minute)
	if got := r.raw("PreToolUse", pre); !strings.Contains(got, `"additionalContext":"denied at 2026-11-08T09:00:00Z: ask first`+x1()+`"`) {
		t.Fatalf("the owed text with its time: %s", got)
	}
	r.raw("PermissionDenied", denied)
	r.now = r.now.Add(13 * time.Hour)
	ctx, err := r.run("PreToolUse", pre)
	if ctx != "" || err == nil || !strings.Contains(err.Error(), "older than 12h") {
		t.Fatalf("a text 13 h old is dropped and logged: %q %v", ctx, err)
	}
	if ctx, err := r.run("PreToolUse", pre); ctx != "" || err != nil {
		t.Fatalf("and taken: %q %v", ctx, err)
	}
}

// A Stop and a SubagentStop after a denial neither print nor pay the owed text (a Stop's context makes the turn go on);
// the next PreToolUse prints it.
func TestStopsDoNotTakeTheOwedText(t *testing.T) {
	r := newRig(t)
	r.off("ingest", "check")
	r.kv("hook/on/denied/s", "on", "hook/on/denied/s/action", "say ask first")
	r.raw("PermissionDenied", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"rm -rf /x"},"reason":"[Irreversible Local Destruction] x"}`)
	tp := r.transcript(userLine)
	for _, ev := range []string{"Stop", "SubagentStop"} {
		if got := r.raw(ev, fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, tp)); strings.Contains(got, "ask first") {
			t.Fatalf("%s printed the owed text: %s", ev, got)
		}
	}
	if got := r.raw("PreToolUse", `{"session_id":"s1","tool_name":"Read","tool_use_id":"u2","tool_input":{"file_path":"a"}}`); !strings.Contains(got, ": ask first") {
		t.Fatalf("still owed at the next PreToolUse: %s", got)
	}
}
