// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/redact"
)

// failIn is a PostToolUseFailure as Claude Code sends it for a Bash exit not 0, as a push note reads it.
func failIn(result string) pushIn {
	return pushIn{Now: time.Date(2026, 11, 8, 9, 0, 5, 0, time.UTC), Tool: "Bash", Failed: true, Result: result,
		Input: json.RawMessage(`{"command":"ls x"}`), Session: "abcdef12-3456", ToolUseID: "toolu_1", Prefix: "memo/pending"}
}

// The item is one line under kvq's cap; the body holds time, tool, error, input, session and tool_use_id, one a line.
func TestPushItemKeepsTheFailureAndItsCall(t *testing.T) {
	got := pushItem(failIn("Exit code 1\nls: cannot access 'x': No such file or directory"))
	errText := "Exit code 1 ls: cannot access 'x': No such file or directory"
	body := "time: 2026-11-08T09:00:05Z\ntool: Bash\nerror: " + errText + "\ninput: ls x\nsession: abcdef12-3456\ntool_use_id: toolu_1"
	if got.Prefix != "memo/pending/abcdef12" || got.Item != "Bash failed at 09:00:05Z: "+errText || got.Body != body {
		t.Fatalf("got %+v", got)
	}
	ok := pushItem(pushIn{Now: time.Date(2026, 11, 8, 9, 0, 5, 0, time.UTC), Tool: "Bash", Result: "a | b", Input: json.RawMessage(`{"command":"ls"}`), Session: "s1", Prefix: "q"})
	if ok.Prefix != "q/s1" || ok.Item != "Bash at 09:00:05Z: a / b" || strings.Contains(ok.Body, "tool_use_id") || !strings.Contains(ok.Body, "\nresult: a | b\n") {
		t.Fatalf("a call that did not fail: %+v", ok)
	}
}

// A secret in the error is redacted before anything is stored; a long error is cut with its marker, the item to the cap.
func TestPushItemRedactsAndCuts(t *testing.T) {
	got := pushItem(failIn("auth failed token=abcd1234efgh"))
	if strings.Contains(got.Item+got.Body, "abcd1234efgh") || !strings.Contains(got.Item, redact.Marker) || !strings.Contains(got.Body, redact.Marker) {
		t.Fatalf("not redacted: %+v", got)
	}
	got = pushItem(failIn(strings.Repeat("e", 1000)))
	if !strings.Contains(got.Body, "\nerror: "+strings.Repeat("e", 300)+"…[+700 bytes]\n") {
		t.Fatalf("the error field is cut at 300 with its marker: %q", got.Body)
	}
	if len(got.Item) > kvq.ItemMax || strings.ContainsAny(got.Item, "\r\n") {
		t.Fatalf("the item: %d bytes %q", len(got.Item), got.Item)
	}
}

// A push note on a temp store: a failure pushes one item under memo/pending/<session8>, with its body and its event; a
// success, the note off, and an event with no session id push none.
func TestAPushNoteQueuesTheFailure(t *testing.T) {
	note := func(onOff string) []string {
		return []string{"hook/on/posttool/pendpush", onOff, "hook/on/posttool/pendpush/tool", "Bash", "hook/on/posttool/pendpush/err", "yes",
			"hook/on/posttool/pendpush/key", "none", "hook/on/posttool/pendpush/action", "push memo/pending"}
	}
	fail := `{"session_id":"abcdef12-3456","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"ls x"},"error":"Exit code 1\nls: cannot access 'x': No such file or directory"}`
	post := `{"session_id":"abcdef12-3456","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"ls x"},"tool_response":{"stdout":"x"}}`
	for _, c := range []struct {
		name, onOff, event, js string
		items                  int
	}{
		{"a failure pushes one item", "on", "PostToolUseFailure", fail, 1},
		{"a success pushes none", "on", "PostToolUse", post, 0},
		{"the note off pushes none", "off", "PostToolUseFailure", fail, 0},
		{"no session id pushes none", "on", "PostToolUseFailure", strings.Replace(fail, `"session_id":"abcdef12-3456",`, "", 1), 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.off("ingest")
			r.d.EventsPath = filepath.Join(r.dir, kvq.EventsFile)
			r.kv(note(c.onOff)...)
			if _, err := r.run(c.event, c.js); err != nil {
				t.Fatalf("the hook logged: %v", err)
			}
			kvs, err := r.d.Store.KVReadFull(context.Background(), r.d.project(Input{}), nil, []string{"memo/"}, time.Time{}, true, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(kvs) != c.items {
				t.Fatalf("%d items, want %d: %+v", len(kvs), c.items, kvs)
			}
			if c.items == 0 {
				return
			}
			e := kvs[0]
			want := []string{"time: 2026-11-08T09:00:00Z\n", "tool: Bash\n", "error: Exit code 1 ls: cannot access 'x': No such file or directory\n", "input: ls x\n"}
			for _, w := range want {
				if !strings.Contains(e.Body, w) {
					t.Fatalf("body lacks %q: %q", w, e.Body)
				}
			}
			if e.Key != "memo/pending/abcdef12/000001" || e.Value != "[ ] Bash failed at 09:00:00Z: Exit code 1 ls: cannot access 'x': No such file or directory" {
				t.Fatalf("item %s = %q", e.Key, e.Value)
			}
			events, err := os.ReadFile(r.d.EventsPath)
			if err != nil || strings.Count(string(events), "\n") != 1 || !strings.Contains(string(events), `"prefix":"memo/pending/abcdef12"`) {
				t.Fatalf("one push event: %q %v", events, err)
			}
			if rows := r.hookOnRows(); len(rows) != 1 || rows[0] != "posttool/pendpush | push key="+sha16("")+" count=0" {
				t.Fatalf("rows %v", rows)
			}
		})
	}
}

// deniedIn is a PermissionDenied as auto mode's classifier sends it, as a push note reads it.
func deniedIn(reason, cmd string) pushIn {
	input, _ := json.Marshal(map[string]string{"command": cmd})
	return pushIn{Now: time.Date(2026, 11, 8, 9, 0, 5, 0, time.UTC), Tool: "Bash", Denied: true, Reason: reason, Result: reason,
		Input: input, Session: "abcdef12-3456", ToolUseID: "toolu_2", Prefix: "memo/denied"}
}

// A denial keeps its rule (the reason's bracketed head), the rest of the reason and the command; a reason without a
// closed leading bracket has no rule and is all reason; a secret in the command is redacted in the input.
func TestPushItemKeepsADenial(t *testing.T) {
	got := pushItem(deniedIn("[Irreversible Local Destruction] removes a tree", "rm -rf build"))
	body := "time: 2026-11-08T09:00:05Z\ntool: Bash\nrule: Irreversible Local Destruction\nreason: removes a tree\ninput: rm -rf build\nsession: abcdef12-3456\ntool_use_id: toolu_2"
	if got.Prefix != "memo/denied/abcdef12" || got.Item != "Bash denied at 09:00:05Z [Irreversible Local Destruction]: removes a tree" || got.Body != body {
		t.Fatalf("got %+v", got)
	}
	for _, reason := range []string{"removes a tree", "[unclosed removes a tree"} {
		got := pushItem(deniedIn(reason, "rm -rf build"))
		if got.Item != "Bash denied at 09:00:05Z: "+reason || strings.Contains(got.Body, "rule:") || !strings.Contains(got.Body, "\nreason: "+reason+"\n") {
			t.Fatalf("%q: no rule, all reason: %+v", reason, got)
		}
	}
	got = pushItem(deniedIn("[Credential Exposure] sends a token", "curl -H 'Authorization: Bearer abcdefghijklmnop123' x"))
	if strings.Contains(got.Item+got.Body, "abcdefghijklmnop123") || !strings.Contains(got.Body, "\ninput: curl -H 'Authorization: ") {
		t.Fatalf("the command's secret is redacted: %+v", got)
	}
}

// A denied push note on a temp store: the denial is one item under memo/denied/<session8>; the note off pushes none.
func TestADeniedPushNoteQueuesTheDenial(t *testing.T) {
	denied := `{"session_id":"abcdef12-3456","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"rm -rf build"},"reason":"[Irreversible Local Destruction] removes a tree"}`
	for _, c := range []struct {
		onOff string
		items int
	}{{"on", 1}, {"off", 0}} {
		t.Run(c.onOff, func(t *testing.T) {
			r := newRig(t)
			r.off("ingest")
			r.kv("hook/on/denied/denypush", c.onOff, "hook/on/denied/denypush/key", "none", "hook/on/denied/denypush/action", "push memo/denied")
			if _, err := r.run("PermissionDenied", denied); err != nil {
				t.Fatalf("the hook logged: %v", err)
			}
			kvs, err := r.d.Store.KVReadFull(context.Background(), r.d.project(Input{}), nil, []string{"memo/"}, time.Time{}, true, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(kvs) != c.items {
				t.Fatalf("%d items, want %d: %+v", len(kvs), c.items, kvs)
			}
			if c.items == 0 {
				return
			}
			e := kvs[0]
			if e.Key != "memo/denied/abcdef12/000001" || e.Value != "[ ] Bash denied at 09:00:00Z [Irreversible Local Destruction]: removes a tree" {
				t.Fatalf("item %s = %q", e.Key, e.Value)
			}
			for _, w := range []string{"rule: Irreversible Local Destruction\n", "reason: removes a tree\n", "input: rm -rf build\n"} {
				if !strings.Contains(e.Body, w) {
					t.Fatalf("body lacks %q: %q", w, e.Body)
				}
			}
		})
	}
}
