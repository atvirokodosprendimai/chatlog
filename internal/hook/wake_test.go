// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// wakeRig has the wake situation as a user's notes would hold it: global, so every project has it.
func wakeRig(t *testing.T) *rig {
	r := newRig(t)
	r.kvIn("global", map[string]string{"situation/boot": "wake | load the whole list", "situation/boot/on/1": "startup|compact|clear"})
	return r
}

func (r *rig) start(cwd, source string) string {
	r.t.Helper()
	out, err := r.run("SessionStart", fmt.Sprintf(`{"session_id":"s1","cwd":%q,"source":%q}`, cwd, source))
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *rig) done(project, line string) {
	r.t.Helper()
	r.kvIn(project, map[string]string{"situation/boot/done": line})
}

func TestAWakeEventArmsAndEveryPromptCarriesTheReminderUntilDone(t *testing.T) {
	r := wakeRig(t)
	if got := r.promptIn("/u/a", "hello there"); strings.Contains(got, "WAKE") {
		t.Fatalf("nothing armed, nothing said: %q", got)
	}
	r.start("/u/a", "compact")
	for _, p := range []string{"a person's prompt", "a cron tick", "/loop 5m check"} {
		got := r.promptIn("/u/a", p)
		for _, w := range []string{"WAKE NOT DONE", "chatlog wake --dump", "kv_write situation/boot/done", "situation situation/boot wake | load the whole list"} {
			if !strings.Contains(got, w) {
				t.Fatalf("prompt %q: %q missing from\n%s", p, w, got)
			}
		}
	}
	r.done("path:/u/a", "LOADED files=9/9")
	if got := r.promptIn("/u/a", "after done"); strings.Contains(got, "WAKE") || strings.Contains(got, "situation situation/boot") {
		t.Fatalf("done stops it: %q", got)
	}
	r.start("/u/a", "clear") // a second event owes it again
	if got := r.promptIn("/u/a", "after clear"); !strings.Contains(got, "WAKE NOT DONE (clear") {
		t.Fatalf("re-armed: %q", got)
	}
}

func TestOnlyTheEventsThePatternNamesArm(t *testing.T) {
	r := wakeRig(t)
	r.start("/u/a", "resume")
	if got := r.promptIn("/u/a", "x"); strings.Contains(got, "WAKE") {
		t.Fatalf("resume does not match startup|compact|clear: %q", got)
	}
	r.start("/u/a", "startup")
	if got := r.promptIn("/u/a", "x"); !strings.Contains(got, "WAKE NOT DONE (startup") {
		t.Fatalf("startup: %q", got)
	}
}

func TestTheReminderIsOneProjectsOwn(t *testing.T) {
	r := wakeRig(t)
	r.start("/u/a", "compact")
	if got := r.promptIn("/u/b", "x"); strings.Contains(got, "WAKE") {
		t.Fatalf("armed for a, said in b: %q", got)
	}
	if got := r.promptIn("/u/a", "x"); !strings.Contains(got, "WAKE NOT DONE") {
		t.Fatalf("a: %q", got)
	}
}

func TestASituationWithoutOnKeysIsNeverArmedAndStaysPerMatch(t *testing.T) {
	r := newRig(t)
	r.kv("situation/rel", "release | gate first", "situation/rel/words/1", "release")
	r.startAs(sessA, "compact") // a hex id: the key it would arm is <sit><g>/armed/<A8>, not the legacy one
	got, err := r.d.Store.KVRead(context.Background(), "unknown", nil, []string{"situation/"}, r.now)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		if isArmedKey(e.Key) {
			t.Fatalf("armed a situation with no on/: %s", e.Key)
		}
	}
	if out, _ := r.prompt("s1", "release it", ""); !strings.Contains(out, "situation situation/rel") {
		t.Fatalf("per match: %q", out)
	}
	if out, _ := r.prompt("s1", "something else", ""); strings.Contains(out, "situation situation/rel") {
		t.Fatalf("not sticky: %q", out)
	}
}

func TestTheReminderFitsAndTheSessionStartDigestStays(t *testing.T) {
	r := wakeRig(t)
	if out := r.start("/u/a", "compact"); !strings.Contains(out, "CHATLOG") {
		t.Fatalf("the digest is still the SessionStart text: %q", out)
	}
	out := r.promptIn("/u/a", "x")
	i := strings.Index(out, "WAKE NOT DONE")
	if i < 0 {
		t.Fatalf("no reminder: %q", out)
	}
	line, _, _ := strings.Cut(out[i:], "\n")
	if len(line) > 400 {
		t.Fatalf("the reminder is %d bytes", len(line))
	}
}

func TestAnEventPatternThatDoesNotCompileIsSaidNotRaised(t *testing.T) {
	r := newRig(t)
	r.kv("situation/w", "wake | x", "situation/w/on/1", "(")
	r.start("", "compact")
	if out, _ := r.prompt("s1", "x", ""); !strings.Contains(out, "situation/w/on/1") {
		t.Fatalf("the bad key is named: %q", out)
	}
}

func TestPromptPieceOffSilencesTheWake(t *testing.T) {
	r := wakeRig(t)
	r.off("prompt")
	r.start("/u/a", "compact")
	if out := r.promptIn("/u/a", "x"); strings.Contains(out, "WAKE") {
		t.Fatalf("prompt piece off: %q", out)
	}
	r.off()
	if out := r.promptIn("/u/a", "x"); strings.Contains(out, "WAKE") {
		t.Fatalf("armed while the piece was off? the event came while it was off: %q", out)
	}
}

// review: an owed situation the prompt's words name is printed once, not twice
func TestAnOwedSituationTheWordsNameIsPrintedOnce(t *testing.T) {
	r := wakeRig(t)
	r.kvIn("global", map[string]string{"situation/boot/words/1": "wake"})
	r.start("/u/a", "compact")
	if got := r.promptIn("/u/a", "please wake up"); strings.Count(got, "situation situation/boot") != 1 {
		t.Fatalf("%q", got)
	}
}

// review: only the situations the reminder prints whole are skipped by the words; the 4th and later still print when named
func TestOwedBeyondThePrintedThreeStillPrintWhenTheWordsNameThem(t *testing.T) {
	r := newRig(t)
	set := map[string]string{}
	for _, g := range []string{"a", "b", "c", "d"} {
		set["situation/"+g] = g + " | move"
		set["situation/"+g+"/on/1"] = "compact"
		set["situation/"+g+"/words/1"] = "word" + g
	}
	r.kv("situation/a", "a | move")
	r.kvIn("global", set)
	r.start("", "compact")
	got, _ := r.prompt("s1", "wordd please", "")
	if strings.Count(got, "WAKE NOT DONE") != 3 || !strings.Contains(got, "(+1 more owed") || !strings.Contains(got, "situation situation/d d | move") {
		t.Fatalf("%q", got)
	}
	if strings.Count(got, "situation situation/") != 4 {
		t.Fatalf("three owed whole and the named fourth: %q", got)
	}
}

// review: a done written to the global notes (global/situation/<g>/done) after a project's own older done finishes the wake
func TestAGlobalDoneFinishesWhatTheProjectsOlderDoneDoesNot(t *testing.T) {
	r := wakeRig(t)
	r.kvIn("path:/u/a", map[string]string{"situation/boot/done": "old"})
	r.start("/u/a", "compact")
	if got := r.promptIn("/u/a", "x"); !strings.Contains(got, "WAKE NOT DONE") {
		t.Fatalf("an older done does not finish a later arm: %q", got)
	}
	r.kvIn("global", map[string]string{"situation/boot/done": "LOADED"})
	if got := r.promptIn("/u/a", "x"); strings.Contains(got, "WAKE") {
		t.Fatalf("%q", got)
	}
}

// review: the same source twice is two events: the arm value carries the time, so the second is a new row
func TestTheSameSourceTwiceArmsAgain(t *testing.T) {
	r := wakeRig(t)
	r.start("/u/a", "compact")
	r.done("path:/u/a", "LOADED")
	r.now = r.now.Add(time.Minute)
	r.start("/u/a", "compact")
	if got := r.promptIn("/u/a", "x"); !strings.Contains(got, "WAKE NOT DONE (compact") {
		t.Fatalf("%q", got)
	}
}

// Two sessions of one project, as the harness names them (hex ids): the startup of one arms its own wake only.
const (
	sessA = "0a1b2c3d-1111-2222-3333-444455556666"
	sessB = "9f8e7d6c-aaaa-bbbb-cccc-ddddeeeeffff"
)

func (r *rig) startAs(session, source string) {
	r.t.Helper()
	if _, err := r.run("SessionStart", fmt.Sprintf(`{"session_id":%q,"source":%q}`, session, source)); err != nil {
		r.t.Fatal(err)
	}
}

func TestAStartupArmsTheStartingSessionAloneAndItsOwnDoneEndsIt(t *testing.T) {
	r := wakeRig(t)
	key := strings.Repeat("c9", 20) // a made-up project key, the project of both sessions
	r.d.Project = key
	r.startAs(sessA, "startup")

	// (a) the arm is <sit><g>/armed/<A8>, with an expiry, and no legacy armed key
	rows, err := r.d.Store.KVRead(own(key), key, nil, []string{"situation/boot"}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	var armed []string
	for _, e := range rows {
		if !isArmedKey(e.Key) {
			continue
		}
		armed = append(armed, e.Key)
		if e.ExpiresAt == nil {
			t.Fatalf("%s has no expiry", e.Key)
		}
		if d := e.ExpiresAt.Sub(e.Time); d < 7*24*time.Hour-time.Minute || d > 7*24*time.Hour+time.Minute {
			t.Fatalf("%s expires %v after it was written, want 7 d", e.Key, d)
		}
	}
	if len(armed) != 1 || armed[0] != "situation/boot/armed/0a1b2c3d" {
		t.Fatalf("armed keys %v, want only situation/boot/armed/0a1b2c3d (no legacy key)", armed)
	}

	// (b) another session of the same project is not told
	if got, err := r.prompt(sessB, "hello", ""); err != nil || strings.Contains(got, "WAKE NOT DONE") {
		t.Fatalf("session B was told A's wake is owed: %v %q", err, got)
	}
	// (c) the starting session is, and the line names its own done key
	got, err := r.prompt(sessA, "hello", "")
	if err != nil || !strings.Contains(got, "WAKE NOT DONE") || !strings.Contains(got, "kv_write situation/boot/done/0a1b2c3d") {
		t.Fatalf("session A: %v %q", err, got)
	}
	// B's done is not A's
	r.kvIn(key, map[string]string{"situation/boot/done/9f8e7d6c": "LOADED"})
	if got, _ := r.prompt(sessA, "again", ""); !strings.Contains(got, "WAKE NOT DONE") {
		t.Fatalf("B's done finished A's wake: %q", got)
	}
	// (d) A's own done, written later, ends it
	r.kvIn(key, map[string]string{"situation/boot/done/0a1b2c3d": "LOADED"})
	if got, err := r.prompt(sessA, "after done", ""); err != nil || strings.Contains(got, "WAKE") {
		t.Fatalf("A's done does not end it: %v %q", err, got)
	}
}

// isArmedKey is a key that arms a wake: `/armed` at its end (the legacy per-project key) or `/armed/` inside it (the
// per-session key <sit><g>/armed/<S>).
func isArmedKey(key string) bool {
	return strings.HasSuffix(key, "/armed") || strings.Contains(key, "/armed/")
}
