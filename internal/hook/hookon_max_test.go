// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The note parameter max (docs/hooks.md): a reading note acts only when its count is max or less (with count too:
// count <= c <= max). PROMISE: a note with max N never acts on an event whose count is over N. Here the motivating pair:
// firstinc counts a word per session, firstsay says only on its first mention.

const (
	maxSaid = "load the zebrafoo examples first"
	maxWord = "the zebrafoo is here"
)

// firstMention is the pair of notes: firstinc moves the session's counter on every prompt with the word, firstsay reads it
// at count 1 and no more (max 1).
func firstMention() []string {
	return []string{
		"hook/on/prompt/firstinc", "on", "hook/on/prompt/firstinc/in", `\bzebrafoo\b`, "hook/on/prompt/firstinc/key", "none", "hook/on/prompt/firstinc/action", "inc",
		"hook/on/prompt/firstsay", "on", "hook/on/prompt/firstsay/in", `\bzebrafoo\b`, "hook/on/prompt/firstsay/key", "none", "hook/on/prompt/firstsay/counter", "firstinc",
		"hook/on/prompt/firstsay/count", "1", "hook/on/prompt/firstsay/max", "1", "hook/on/prompt/firstsay/action", "say " + maxSaid,
	}
}

// firstRows are the HookOn rows after the mentions numbered c: every one moves firstinc, only the first is said.
func firstRows(c ...int) []string {
	h := sha16("")
	var out []string
	for _, n := range c {
		out = append(out, fmt.Sprintf("prompt/firstinc | inc key=%s count=%d", h, n))
		if n == 1 {
			out = append(out, "prompt/firstsay | say key="+h+" count=1")
		}
	}
	return out
}

func TestHookMaxSaysOnTheFirstMentionOnly(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv(firstMention()...)

	steps := []struct {
		name, prompt string
		said         bool
		rows         []string
	}{
		{"no word before the first mention", "go on", false, nil},
		{"the first mention", maxWord, true, firstRows(1)},
		{"no word between", "carry on", false, firstRows(1)},
		{"the second mention", maxWord + " again", false, firstRows(1, 2)},
		{"the third mention", maxWord + " once more", false, firstRows(1, 2, 3)},
	}
	for _, s := range steps {
		got, err := r.prompt("s1", s.prompt, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, maxSaid) != s.said {
			t.Fatalf("%s: said=%v, want %v: %q", s.name, strings.Contains(got, maxSaid), s.said, got)
		}
		if rows := r.hookOnRows(); !slices.Equal(rows, s.rows) {
			t.Fatalf("%s: rows %v, want %v", s.name, rows, s.rows)
		}
	}
	if n := r.counter("counter/hook/firstinc/s1/" + sha16("")); n != 3 {
		t.Fatalf("the counter after three mentions: %d, want 3", n)
	}
}

// The counter is per session: a second session says again on its own first mention, and not on its second.
func TestHookMaxCounterIsPerSession(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv(firstMention()...)

	for _, s := range []struct {
		session string
		said    bool
	}{{"s1", true}, {"s2", true}, {"s1", false}, {"s2", false}} {
		got, err := r.prompt(s.session, maxWord, "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, maxSaid) != s.said {
			t.Fatalf("session %s: said=%v, want %v: %q", s.session, strings.Contains(got, maxSaid), s.said, got)
		}
	}
	for _, session := range []string{"s1", "s2"} {
		if n := r.counter("counter/hook/firstinc/" + session + "/" + sha16("")); n != 2 {
			t.Fatalf("session %s counter %d, want 2", session, n)
		}
	}
	says := 0
	for _, row := range r.hookOnRows() {
		if strings.HasPrefix(row, "prompt/firstsay | say ") {
			says++
		}
	}
	if says != 2 {
		t.Fatalf("firstsay rows %d, want 2 (one per session): %v", says, r.hookOnRows())
	}
}
