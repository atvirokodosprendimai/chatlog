// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// A note with a window counts the events of its last DUR by the hook's clock (Deps.Now); a plain note on the same
// counter reads the whole total, and the total a kv get answers is the plain one. The rows carry the store's own stamp;
// the hook's clock is moved round them: the rig's (2026-11-08, before every row: all inside the hour), then 2100 (every
// row older than the hour). The store stamps a write with its own clock and has no hook to stamp it from outside its
// package, so this holds while the machine's date lies between the two; internal/store/kvrows_test.go and
// internal/hookon/window_test.go check the rule on rows stamped by hand.
func TestAWindowedNoteCountsTheEventsOfItsWindowOnly(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv("hook/on/posttool/fail", "on", "hook/on/posttool/fail/err", "yes", "hook/on/posttool/fail/action", "inc",
		"hook/on/posttool/all", "on", "hook/on/posttool/all/err", "yes", "hook/on/posttool/all/counter", "fail", "hook/on/posttool/all/action", "say all x{count}",
		"hook/on/posttool/hour", "on", "hook/on/posttool/hour/err", "yes", "hook/on/posttool/hour/counter", "fail", "hook/on/posttool/hour/window", "1h",
		"hook/on/posttool/hour/action", "say hour x{count}")
	fail := func(id string) string {
		return r.raw("PostToolUseFailure", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":%q,"tool_input":{"command":"go test ./x"},"error":"Exit code 1"}`, id))
	}
	key := "counter/hook/fail/s1/" + sha16("go test ./x")
	fail("t1")
	if got := fail("t2"); !strings.Contains(got, `all x2`+x1()+`\nhour x2`+x1()) {
		t.Fatalf("every row inside the hour: both read 2: %s", got)
	}
	r.now = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := fail("t3"); !strings.Contains(got, `all x3`+x1()+`\nhour x0`+x1()) {
		t.Fatalf("every row older than the hour: the window reads 0, the plain note 3: %s", got)
	}
	if n := r.counter(key); n != 3 {
		t.Fatalf("the plain total a kv get reads is untouched by the window: %d", n)
	}
	h := sha16("go test ./x")
	if want := "posttool/hour | say key=" + h + " count=0"; !slices.Contains(r.hookOnRows(), want) {
		t.Fatalf("the row says the windowed count: %v", r.hookOnRows())
	}
}
