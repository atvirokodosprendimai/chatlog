// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The cut notes of docs/hooks.md, "notin", on a temp store: a local cut is refused and counted; the same cut over ssh is
// skipped: no deny, no counter move, no HookOn row.
func TestANotinNoteLetsARemoteCutPass(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	in, notin := `(^|[|;&]\s*)(tail|head)\b`, `^\s*(timeout\s+\d+\s+)?(ssh|\S*ssh\.sh)\b`
	r.kv("hook/on/pretool/cut", "on", "hook/on/pretool/cut/tool", "Bash", "hook/on/pretool/cut/in", in, "hook/on/pretool/cut/notin", notin,
		"hook/on/pretool/cut/action", "deny a cut output hides lines",
		"hook/on/pretool/cutn", "on", "hook/on/pretool/cutn/tool", "Bash", "hook/on/pretool/cutn/in", in, "hook/on/pretool/cutn/notin", notin,
		"hook/on/pretool/cutn/action", "inc")
	pre := func(id, cmd string) string {
		return r.raw("PreToolUse", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":%q},"transcript_path":%q}`,
			id, cmd, r.transcript(userLine)))
	}
	remote := "ssh host 'cat f | tail'"
	if got := pre("t1", remote); strings.Contains(got, "deny") {
		t.Fatalf("a remote cut passes: %s", got)
	}
	if n := r.counter("counter/hook/cutn/s1/" + sha16(remote)); n != 0 || len(r.hookOnRows()) != 0 {
		t.Fatalf("a skipped note moved or logged: %d %v", n, r.hookOnRows())
	}
	local := "cat f | tail"
	if got := pre("t2", local); !strings.Contains(got, `"permissionDecision":"deny"`) {
		t.Fatalf("a local cut is refused: %s", got)
	}
	h := sha16(local)
	if want := []string{"pretool/cut | deny key=" + h + " count=0", "pretool/cutn | inc key=" + h + " count=1"}; !slices.Equal(r.hookOnRows(), want) {
		t.Fatalf("rows %v, want %v", r.hookOnRows(), want)
	}
}
