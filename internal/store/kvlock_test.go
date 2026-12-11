// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// heldPrefix is the head of every held refusal (docs/kv-lock.md, Refusal texts).
const heldPrefix = "refused: held, nothing written: "

func mustWrite(t *testing.T, s *Store, p KVPlan) {
	t.Helper()
	if _, err := s.KVWritePlan(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

// liveKeys is what project reads now, its global notes included.
func liveKeys(t *testing.T, s *Store, project string) map[string]string {
	t.Helper()
	got, err := s.KVRead(context.Background(), project, nil, []string{""}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return values(got)
}

// refusedAs checks that err is the held refusal with exactly this text after the head, and wraps both errors.
func refusedAs(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("passed, want refused: %s", want)
	}
	if !errors.Is(err, ErrRefused) || !errors.Is(err, ErrHeld) {
		t.Fatalf("wraps ErrRefused and ErrHeld: %v", err)
	}
	if err.Error() != heldPrefix+want {
		t.Fatalf("text:\n got %s\nwant %s", err.Error(), heldPrefix+want)
	}
}

func parentText(key string, n int, names string) string {
	return "del \"" + key + "\": it heads " + itoa(n) + " live key(s) left after this write: " + names + "; delete them in the same write or first, or keep it"
}

func lockText(key, lock, unlock string) string {
	return "del \"" + key + "\": under lock \"" + lock + "\" (append-only: set, inc and dec pass, del does not); remove the lock with: " + unlock
}

func itoa(n int) string { return string(rune('0' + n)) } // the tests count under 10

func TestKVHeldDelOfALeafPasses(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"a/x": "v", "a/x/c": "child"}})
	if _, err := s.KVWrite(ctx, "p", nil, []string{"a/x/c"}); err != nil {
		t.Fatalf("a leaf: %v", err)
	}
	if m := liveKeys(t, s, "p"); len(m) != 1 || m["a/x"] != "v" {
		t.Fatalf("the leaf went, the parent stays: %v", m)
	}
}

func TestKVHeldParentWithALiveChildIsRefusedAndNothingOfTheWriteLands(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"a/x": "v", "a/x/c": "child", "b": "w", "b/c": "child"}})
	_, err := s.KVWritePlan(ctx, KVPlan{Project: "p", Set: map[string]string{"other": "1"}, Del: []string{"b", "a/x"}, Inc: map[string]int64{"n": 1}})
	refusedAs(t, err, parentText("a/x", 1, "a/x/c")+"; "+parentText("b", 1, "b/c"))
	if m := liveKeys(t, s, "p"); len(m) != 4 || m["a/x"] != "v" || m["b"] != "w" {
		t.Fatalf("a refused write lands nothing, its set and inc neither: %v", m)
	}
}

func TestKVHeldSoftDeletedChildDoesNotCount(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"a/x": "v", "a/x/c": "child"}})
	mustWrite(t, s, KVPlan{Project: "p", Del: []string{"a/x/c"}})
	if _, err := s.KVWrite(ctx, "p", nil, []string{"a/x"}); err != nil {
		t.Fatalf("a deleted child holds nothing: %v", err)
	}
}

func TestKVHeldParentAndEveryChildInOneWritePass(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"hook/on/x": "v", "hook/on/x/action": "a", "hook/on/x/tool": "t", "hook/on/xy": "sibling"}})
	if _, err := s.KVWrite(ctx, "p", nil, []string{"hook/on/x", "hook/on/x/action", "hook/on/x/tool"}); err != nil {
		t.Fatalf("a whole tree in one write: %v", err)
	}
	if m := liveKeys(t, s, "p"); len(m) != 1 || m["hook/on/xy"] == "" {
		t.Fatalf("the tree went, a key that only shares the letters stays: %v", m)
	}
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"t": "v", "t/a": "1", "t/b": "2"}})
	_, err := s.KVWrite(ctx, "p", nil, []string{"t", "t/a"})
	refusedAs(t, err, parentText("t", 1, "t/b"))
}

func TestKVHeldOverThreeChildrenNamesThreeAndTheCount(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"a/x": "v", "a/x/5": "5", "a/x/2": "2", "a/x/1": "1", "a/x/4": "4", "a/x/3/d": "3"}})
	_, err := s.KVWrite(ctx, "p", nil, []string{"a/x"})
	refusedAs(t, err, parentText("a/x", 5, "a/x/1, a/x/2, a/x/3/d, ... (5 in all)"))
}

func TestKVHeldGlobalLockOnGlobalRefusesAGlobalDel(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/global": "append", "global/rule/x": "v"}})
	_, err := s.KVWrite(ctx, "p", nil, []string{"global/rule/x"})
	refusedAs(t, err, lockText("global/rule/x", "global/lock/global", "chatlog kv unlock global"))
	_, err = s.KVWrite(ctx, GlobalProject, nil, []string{"rule/x"})
	refusedAs(t, err, lockText("rule/x", "global/lock/global", "chatlog kv unlock global"))
}

func TestKVHeldGlobalLockCoversThePrefixInEveryProject(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/island": "append", "island/x": "v", "island/x/y": "c", "island": "root", "islands": "other"}})
	_, err := s.KVWrite(ctx, "p", nil, []string{"island/x"})
	refusedAs(t, err, lockText("island/x", "global/lock/island", "chatlog kv unlock island"))
	_, err = s.KVWrite(ctx, "p", nil, []string{"island"})
	refusedAs(t, err, lockText("island", "global/lock/island", "chatlog kv unlock island"))
	if _, err := s.KVWrite(ctx, "p", nil, []string{"islands"}); err != nil {
		t.Fatalf("islands is not under island: %v", err)
	}
	mustWrite(t, s, KVPlan{Project: "q", Set: map[string]string{"island/z": "v"}})
	_, err = s.KVWrite(ctx, "q", nil, []string{"island/z"})
	refusedAs(t, err, lockText("island/z", "global/lock/island", "chatlog kv unlock island"))
}

func TestKVHeldProjectLockCoversOnlyThatProject(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"lock/island": "append", "island/x": "v"}})
	mustWrite(t, s, KVPlan{Project: "q", Set: map[string]string{"island/x": "v"}})
	_, err := s.KVWrite(ctx, "p", nil, []string{"island/x"})
	refusedAs(t, err, lockText("island/x", "lock/island", "chatlog kv unlock --project p island"))
	if _, err := s.KVWrite(ctx, "q", nil, []string{"island/x"}); err != nil {
		t.Fatalf("another project's key is not under p's lock: %v", err)
	}
	if err := s.AddAlias(ctx, "p", "pal"); err != nil {
		t.Fatal(err)
	}
	_, err = s.KVWrite(ctx, "p", nil, []string{"island/x"})
	refusedAs(t, err, lockText("island/x", "lock/island", "chatlog kv unlock --project pal island"))
}

func TestKVHeldSetAndIncUnderALockPass(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/island": "append", "island/x": "v"}})
	if _, err := s.KVWritePlan(ctx, KVPlan{Project: "p", Set: map[string]string{"island/x": "w", "island/new": "n"}, Inc: map[string]int64{"island/n": 2}}); err != nil {
		t.Fatalf("set and inc under a lock: %v", err)
	}
	if m := liveKeys(t, s, "p"); m["island/x"] != "w" || m["island/new"] != "n" || m["island/n"] != "2" {
		t.Fatalf("landed: %v", m)
	}
}

func TestKVHeldALockKeyNotAppendLocksNothing(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/island": "off", "lock/island": "appended", "island/x": "v"}})
	if _, err := s.KVWrite(ctx, "p", nil, []string{"island/x"}); err != nil {
		t.Fatalf("a lock key not exactly append: %v", err)
	}
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/island": "append", "island/y": "v"}})
	mustWrite(t, s, KVPlan{Project: "p", Del: []string{"global/lock/island"}})
	if _, err := s.KVWrite(ctx, "p", nil, []string{"island/y"}); err != nil {
		t.Fatalf("a deleted lock locks nothing: %v", err)
	}
}

func TestKVHeldDelOfALockKeyPassesUnlessItHasALiveChild(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/island": "append", "global/lock/island/x": "append", "lock/island": "append"}})
	if _, err := s.KVWrite(ctx, "p", nil, []string{"lock/island"}); err != nil {
		t.Fatalf("a project unlock: %v", err)
	}
	_, err := s.KVWrite(ctx, "p", nil, []string{"global/lock/island"})
	refusedAs(t, err, parentText("global/lock/island", 1, "global/lock/island/x"))
	if _, err := s.KVWrite(ctx, "p", nil, []string{"global/lock/island/x"}); err != nil {
		t.Fatalf("the inner lock first: %v", err)
	}
	if _, err := s.KVWrite(ctx, "p", nil, []string{"global/lock/island"}); err != nil {
		t.Fatalf("then the outer: %v", err)
	}
}

func TestKVHeldJudgesADelByTheChildrenOfItsOwnScope(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"a/x/c": "child of p", "global/g/c": "global child", "b/c": "child of p"}})
	mustWrite(t, s, KVPlan{Project: "q", Set: map[string]string{"a/x": "q's", "g": "q's", "global/b": "global"}})
	if _, err := s.KVWrite(ctx, "q", nil, []string{"a/x"}); err != nil {
		t.Fatalf("a child in p does not hold q's key: %v", err)
	}
	if _, err := s.KVWrite(ctx, "q", nil, []string{"g"}); err != nil {
		t.Fatalf("a global child does not hold a project key: %v", err)
	}
	if _, err := s.KVWrite(ctx, "p", nil, []string{"global/b"}); err != nil {
		t.Fatalf("a project child does not hold a global key: %v", err)
	}
}

func TestKVHeldKVDelHeldNamesTheSameTextsAndWritesNothing(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/island": "append", "island/x": "v", "a": "v", "a/b": "c", "leaf": "v"}})
	got, err := s.KVDelHeld(ctx, "p", []string{"island/x", "a", "leaf"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"island/x": lockText("island/x", "global/lock/island", "chatlog kv unlock island"),
		"a":        parentText("a", 1, "a/b"),
	}
	if len(got) != len(want) || got["island/x"] != want["island/x"] || got["a"] != want["a"] {
		t.Fatalf("held:\n got %q\nwant %q", got, want)
	}
	if m := liveKeys(t, s, "p"); len(m) != 5 {
		t.Fatalf("a question writes nothing: %v", m)
	}
	_, err = s.KVWrite(ctx, "p", nil, []string{"island/x", "a", "leaf"})
	refusedAs(t, err, want["a"]+"; "+want["island/x"])
	if got, err := s.KVDelHeld(ctx, "p", []string{"leaf"}); err != nil || len(got) != 0 {
		t.Fatalf("none held is an empty map: %v %v", got, err)
	}
}

// A write that deletes K and in the same breath sets or counts a key under K would leave a live child behind.
func TestKVHeldAChildTheSameWriteSetsOrCountsIsLive(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"a": "v", "b": "v"}})
	_, err := s.KVWritePlan(ctx, KVPlan{Project: "p", Set: map[string]string{"a/new": "v"}, Del: []string{"a"}})
	refusedAs(t, err, parentText("a", 1, "a/new"))
	_, err = s.KVWritePlan(ctx, KVPlan{Project: "p", Inc: map[string]int64{"b/n": 1}, Del: []string{"b"}})
	refusedAs(t, err, parentText("b", 1, "b/n"))
	if m := liveKeys(t, s, "p"); len(m) != 2 {
		t.Fatalf("nothing of either write lands: %v", m)
	}
}

// A lock the same write sets holds the dels under it, as one already live would.
func TestKVHeldALockTheSameWriteSetsHolds(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"island/x": "v"}})
	_, err := s.KVWritePlan(ctx, KVPlan{Project: "p", Set: map[string]string{"global/lock/island": "append"}, Del: []string{"island/x"}})
	refusedAs(t, err, lockText("island/x", "global/lock/island", "chatlog kv unlock island"))
}

// A project key named exactly global is not one of the global notes: the lock on them does not cover it.
func TestKVHeldABareProjectKeyGlobalIsNotUnderTheGlobalNotesLock(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/global": "append", "global": "a project note"}})
	if _, err := s.KVWrite(ctx, "p", nil, []string{"global"}); err != nil {
		t.Fatalf("the project's own key: %v", err)
	}
}

// A lock note never goes stale, so nothing that deletes stale notes can remove it; and a caller that asks first (the
// sweep) is told a lock note is held: only the CLI's unlock removes one.
func TestKVHeldALockNoteTakesNoExpiresAndIsHeldForAsking(t *testing.T) {
	ctx, s := context.Background(), open(t)
	_, err := s.KVWritePlan(ctx, KVPlan{Project: "p", Set: map[string]string{"global/lock/now": "append"}, Expires: map[string]string{"global/lock/now": "1h"}})
	if err == nil || !errors.Is(err, ErrRefused) {
		t.Fatalf("a lock note with an expiry: %v", err)
	}
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"global/lock/now": "append", "lock/x": "append"}})
	got, err := s.KVDelHeld(ctx, "p", []string{"global/lock/now", "lock/x"})
	if err != nil || len(got) != 2 || got["global/lock/now"] != `del "global/lock/now": a lock note; remove it with: chatlog kv unlock now` ||
		!strings.HasPrefix(got["lock/x"], `del "lock/x": a lock note; remove it with: chatlog kv unlock --project `) {
		t.Fatalf("held for asking: %q %v", got, err)
	}
}

// Exactly 3 children are named without a count; a lock on a folder of the global notes covers only that folder; a key
// that is both under a lock and a parent is named for the lock.
func TestKVHeldThreeChildrenGlobalFolderLockAndLockBeforeParent(t *testing.T) {
	ctx, s := context.Background(), open(t)
	mustWrite(t, s, KVPlan{Project: "p", Set: map[string]string{"a": "v", "a/1": "v", "a/2": "v", "a/3": "v",
		"global/lock/global/rule": "append", "global/rule/x": "v", "global/other": "v",
		"global/lock/island": "append", "island/y": "v", "island/y/c": "v"}})
	_, err := s.KVWrite(ctx, "p", nil, []string{"a"})
	refusedAs(t, err, parentText("a", 3, "a/1, a/2, a/3"))
	_, err = s.KVWrite(ctx, "p", nil, []string{"global/rule/x"})
	refusedAs(t, err, lockText("global/rule/x", "global/lock/global/rule", "chatlog kv unlock global/rule"))
	if _, err := s.KVWrite(ctx, "p", nil, []string{"global/other"}); err != nil {
		t.Fatalf("a global note outside the locked folder: %v", err)
	}
	_, err = s.KVWrite(ctx, "p", nil, []string{"island/y"})
	refusedAs(t, err, lockText("island/y", "global/lock/island", "chatlog kv unlock island"))
}
