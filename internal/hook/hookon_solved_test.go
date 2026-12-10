// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The solution reminder through hookOn (internal/hookon/hookon_words.md, "before, when"): the say reads the command's
// counter before the success's own reset, and only while the session's pending counter is 1 or more.
func TestTheSolutionReminderAsNotes(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv("hook/on/posttool/pendinc", "on", "hook/on/posttool/pendinc/tool", "Bash", "hook/on/posttool/pendinc/err", "yes",
		"hook/on/posttool/pendinc/key", "none", "hook/on/posttool/pendinc/counter", "pending", "hook/on/posttool/pendinc/action", "inc",
		"hook/on/posttool/fixinc", "on", "hook/on/posttool/fixinc/tool", "Bash", "hook/on/posttool/fixinc/err", "yes",
		"hook/on/posttool/fixinc/counter", "fixed", "hook/on/posttool/fixinc/action", "inc",
		"hook/on/posttool/fixsay", "on", "hook/on/posttool/fixsay/tool", "Bash", "hook/on/posttool/fixsay/err", "no",
		"hook/on/posttool/fixsay/counter", "fixed", "hook/on/posttool/fixsay/count", "1", "hook/on/posttool/fixsay/before", "yes",
		"hook/on/posttool/fixsay/when", "pending", "hook/on/posttool/fixsay/action", "say fixed? write the solution + solved_by",
		"hook/on/posttool/fixok", "on", "hook/on/posttool/fixok/tool", "Bash", "hook/on/posttool/fixok/err", "no",
		"hook/on/posttool/fixok/counter", "fixed", "hook/on/posttool/fixok/action", "reset")
	cmd := "go test ./x"
	failed := func(id string) string {
		return r.raw("PostToolUseFailure", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":%q},"error":"Exit code 1"}`, id, cmd))
	}
	ok := func(id, c string) string {
		return r.raw("PostToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":%q},"tool_response":{"stdout":"ok"}}`, id, c))
	}
	const said = "fixed? write the solution + solved_by"
	if got := failed("t1"); strings.Contains(got, said) {
		t.Fatalf("the failure: nothing said: %s", got)
	}
	if n := r.counter("counter/hook/pending/s1/" + sha16("")); n != 1 {
		t.Fatalf("pending %d, want 1", n)
	}
	if got := ok("t2", "go vet ./y"); strings.Contains(got, said) {
		t.Fatalf("another command's success: nothing said: %s", got)
	}
	if got := ok("t3", cmd); !strings.Contains(got, said) {
		t.Fatalf("the same command succeeds: said once: %q", got)
	}
	if got := ok("t4", cmd); strings.Contains(got, said) {
		t.Fatalf("a second success: nothing said: %s", got)
	}
	h := sha16(cmd)
	want := []string{"posttool/fixinc | inc key=" + h + " count=1", "posttool/pendinc | inc key=" + sha16("") + " count=1",
		"posttool/fixok | reset key=" + h + " count=0", "posttool/fixsay | say key=" + h + " count=1"}
	if rows := r.hookOnRows(); !slices.Equal(rows, want) {
		t.Fatalf("rows:\n%s\nwant:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
}
