// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"slices"
	"strings"
	"testing"
)

// The note parameter entry (docs/hooks.md): cli acts only when the session's CLAUDE_CODE_ENTRYPOINT starts with "cli",
// sdk only when it starts with "sdk"; an empty or other entrypoint is unknown and neither acts. A note skipped by entry
// is as a note that did not match: no counter move, no say, no deny, no HookOn row.

const preDeny = `{"session_id":"s1","tool_name":"Bash","tool_use_id":"t1","tool_input":{"command":"ls x"}}`

func TestHookEntryIncAtUserPromptSubmit(t *testing.T) {
	notes := []string{"hook/on/prompt/n", "on", "hook/on/prompt/n/action", "inc", "hook/on/prompt/n/key", "none", "hook/on/prompt/n/entry", "cli"}
	key := "counter/hook/n/s1/" + sha16("")
	for _, c := range []struct {
		entrypoint string
		want       int64
	}{{"cli", 1}, {"sdk-cli", 0}, {"", 0}} {
		r := newRig(t)
		r.off("ingest")
		r.d.Entrypoint = c.entrypoint
		r.kv(notes...)
		if _, err := r.prompt("s1", "go on", ""); err != nil {
			t.Fatal(err)
		}
		if n := r.counter(key); n != c.want {
			t.Fatalf("entry=cli at entrypoint %q: counter %d, want %d", c.entrypoint, n, c.want)
		}
		rows := r.hookOnRows()
		if c.want == 1 && !slices.Equal(rows, []string{"prompt/n | inc key=" + sha16("") + " count=1"}) || c.want == 0 && len(rows) != 0 {
			t.Fatalf("entry=cli at entrypoint %q: rows %v", c.entrypoint, rows)
		}
	}
}

// preDenyAt reports whether an entry=<entry> deny note refuses the call at the entrypoint, and the HookOn rows.
func preDenyAt(t *testing.T, entry, entrypoint string) (bool, []string) {
	t.Helper()
	r := newRig(t)
	r.off("ingest")
	r.d.Entrypoint = entrypoint
	r.kv("hook/on/pretool/d", "on", "hook/on/pretool/d/tool", "Bash", "hook/on/pretool/d/action", "deny no way",
		"hook/on/pretool/d/lift", "never", "hook/on/pretool/d/entry", entry)
	got := r.raw("PreToolUse", preDeny)
	denied := strings.Contains(got, `"permissionDecision":"deny"`) && strings.Contains(got, "no way")
	if !denied && (strings.Contains(got, "deny") || strings.Contains(got, "no way")) {
		t.Fatalf("entry=%s at %q: half a deny: %s", entry, entrypoint, got)
	}
	return denied, r.hookOnRows()
}

func TestHookEntryCliDenyAtPreToolUse(t *testing.T) {
	denied, rows := preDenyAt(t, "cli", "cli")
	if want := []string{"pretool/d | deny key=" + sha16("ls x") + " count=0"}; !denied || !slices.Equal(rows, want) {
		t.Fatalf("entry=cli at cli: denied %v rows %v, want a deny and %v", denied, rows, want)
	}
	for _, ep := range []string{"sdk-cli", ""} {
		if denied, rows := preDenyAt(t, "cli", ep); denied || len(rows) != 0 {
			t.Fatalf("entry=cli at %q: denied %v rows %v, want a pass and no row", ep, denied, rows)
		}
	}
}

func TestHookEntrySdkDenyAtPreToolUse(t *testing.T) {
	denied, rows := preDenyAt(t, "sdk", "sdk-cli")
	if want := []string{"pretool/d | deny key=" + sha16("ls x") + " count=0"}; !denied || !slices.Equal(rows, want) {
		t.Fatalf("entry=sdk at sdk-cli: denied %v rows %v, want a deny and %v", denied, rows, want)
	}
	for _, ep := range []string{"cli", ""} {
		if denied, rows := preDenyAt(t, "sdk", ep); denied || len(rows) != 0 {
			t.Fatalf("entry=sdk at %q: denied %v rows %v, want a pass and no row", ep, denied, rows)
		}
	}
}
