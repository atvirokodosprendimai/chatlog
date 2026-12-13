// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// sys writes role and text notes (system/<name> = value) in the global scope, as a user's setup does.
func (r *rig) sys(pairs ...string) {
	r.t.Helper()
	set := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		set[store.GlobalPrefix+"system/"+pairs[i]] = pairs[i+1]
	}
	if _, err := r.d.Store.KVWrite(context.Background(), "unknown", set, nil); err != nil {
		r.t.Fatal(err)
	}
}

// checkTexts gives the two check lines made-up words: by default neither is said.
func (r *rig) checkTexts() {
	r.t.Helper()
	r.sys("text/check-unwritten", "changed state ({tools}) with no note written", "text/check-unrecalled", "a short prompt went unrecalled")
}

// TestTheHookReadsItsShelvesAndTextsFromTheRoles: a tool call that fits a situation is said with the situation-call
// text, under the situations shelf, its linked notes printed whole only under the knowledge shelves, its row named
// Situation; a fresh store (no note) reads the general defaults.
func TestTheHookReadsItsShelvesAndTextsFromTheRoles(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles []string
		sit   string
		want  string
	}{
		{"made up", []string{"situations", "case/", "knowledge", "note/", "text/situation-call", "SEEN {situations}"}, "case/",
			"SEEN case/push a push | ask first | rules: note/ask || linked notes, whole (each once a session while its value stands):\nnote/ask: ask before a push"},
		{"defaults", nil, "situation/",
			"situation recognised (its move, then its rules by key): situation/push a push | ask first | rules: note/ask"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			if c.roles != nil {
				r.sys(c.roles...)
			}
			r.kv(c.sit+"push", "a push | ask first", c.sit+"push/sig/1", `Bash :: git +push`, "note/ask", "ask before a push")
			r.link("note/ask", c.sit+"push")
			got, err := r.pre("s1", "Bash", `{"command":"git push"}`)
			if err != nil || got != c.want {
				t.Fatalf("%v\n got %q\nwant %q", err, got, c.want)
			}
			if n := r.count(EventSituation); n != 1 {
				t.Fatalf("one %s row, got %d", EventSituation, n)
			}
		})
	}
}

// TestTheContextCheckpointIsAText: past the sleep share the meter line is said inside the context-checkpoint text.
func TestTheContextCheckpointIsAText(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles []string
		want  string
	}{
		{"made up", []string{"text/context-checkpoint", "MADE UP {meter}"}, "MADE UP context: 50k of ~100k (50%)"},
		{"defaults", nil, "CHECKPOINT: context: 50k of ~100k (50%)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			if c.roles != nil {
				r.sys(c.roles...)
			}
			r.d.Config.Hooks.ContextWindow, r.d.Config.Hooks.Sleep = 100_000, 0.5
			tp := r.transcript(userLine, strings.Replace(editLine, "129000", "49000", 1))
			if got, _ := r.prompt("s1", "how full are we", tp); !strings.Contains(got, c.want) {
				t.Fatalf("%q missing from %q", c.want, got)
			}
		})
	}
}

// TestActRecallSearchesTheKnowledgeShelves: the act gate's recall says keys under the knowledge (and tools) shelves;
// with none set it searches every shelf.
func TestActRecallSearchesTheKnowledgeShelves(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles []string
		want  string
	}{
		{"made up", []string{"knowledge", "note/", "tools", "howto/"}, "memory (act gate recall): howto/deploy-conf note/deploy-conf"},
		{"defaults: every shelf", nil, "memory (act gate recall): howto/deploy-conf note/deploy-conf other/deploy-conf"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			if c.roles != nil {
				r.sys(c.roles...)
			}
			r.kv("hook/gate/act", "on", "note/deploy-conf", "deploy: copy the app conf first", "howto/deploy-conf", "deploy: copy the app conf first",
				"other/deploy-conf", "deploy: copy the app conf first")
			agent := `{"session_id":"s1","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"deploy app conf","prompt":"copy the conf first","subagent_type":"general-purpose"},"transcript_path":%q}`
			got := r.raw("PreToolUse", fmt.Sprintf(agent, r.transcript(userLine)))
			if !strings.Contains(got, `"additionalContext":"`+c.want+`"`) {
				t.Fatalf("want %q in %s", c.want, got)
			}
		})
	}
}

// TestABadSystemNoteIsLoggedOnce: a system note the roles cannot use comes back once in the event's error (what the
// hook logs) and the event still answers; good notes give no error.
func TestABadSystemNoteIsLoggedOnce(t *testing.T) {
	for _, c := range []struct {
		name  string
		roles []string
		want  string // a line of the error; "" none
	}{
		{"bad duration", []string{"stale_after", "soon"}, "system note: system/stale_after: "},
		{"no such role", []string{"made_up_role", "a0/"}, "system note: system/made_up_role: no such role"},
		{"good notes", []string{"stale", "a0/", "stale_after", "2h"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.sys(c.roles...)
			got, err := r.run("UserPromptSubmit", `{"session_id":"s1","cwd":"/u/app","prompt":"hello there"}`)
			if got == "" {
				t.Fatalf("the event must still answer: %v", err)
			}
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			if c.want == "" && err != nil || c.want != "" && strings.Count(msg, c.want) != 1 {
				t.Fatalf("error %q, want %q once", msg, c.want)
			}
		})
	}
}
