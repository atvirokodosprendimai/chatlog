// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/knowpush"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// knowRig is a session the knowledge lines are on for, with every other piece off, so a prompt prints only them.
func knowRig(t *testing.T) *rig {
	r := newRig(t)
	r.d.EventsPath = filepath.Join(r.dir, kvq.EventsFile)
	r.d.CursorDir = KnowCursorDir(r.dir)
	r.d.KnowHook = KnowOn
	for _, p := range config.Pieces {
		if p != config.PieceKnowledge {
			r.d.Config.Hooks.Off = append(r.d.Config.Hooks.Off, p)
		}
	}
	return r
}

// appendEvents appends raw text to the events file, as the server's notifier does.
func (r *rig) appendEvents(s string) {
	r.t.Helper()
	f, err := os.OpenFile(r.d.EventsPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		r.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		r.t.Fatal(err)
	}
}

// knowLine is the events-file line of one piece of global knowledge.
func knowLine(t *testing.T, key string, at time.Time, islands ...string) string {
	t.Helper()
	b, err := json.Marshal(kvq.Event{Project: store.GlobalProject, Prefix: knowpush.Prefix, Key: key,
		Item: knowpush.Line(key, "head of "+key), Kind: knowpush.KindRule, Islands: islands, At: at})
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

func (r *rig) know(key string, islands ...string) { r.appendEvents(knowLine(r.t, key, r.now, islands...)) }

func shown(keys ...string) string {
	s := KnowHeader
	for _, k := range keys {
		s += "\nknowledge: " + k + " - head of " + k
	}
	return s
}

func TestKnowledgeAfterTheStartIsPrintedOnce(t *testing.T) {
	r := knowRig(t)
	r.know("rule/before")
	r.start("/u/a", "startup")
	if got := r.promptIn("/u/a", "x"); got != "" {
		t.Fatalf("a line written before the start is not shown: %q", got)
	}
	r.know("rule/after")
	if got := r.promptIn("/u/a", "x"); got != shown("rule/after") {
		t.Fatalf("got %q, want %q", got, shown("rule/after"))
	}
	if got := r.promptIn("/u/a", "x"); got != "" {
		t.Fatalf("printed again: %q", got)
	}
}

func TestKnowledgeKeepsEachKeyOnceAndNoOtherLine(t *testing.T) {
	r := knowRig(t)
	r.start("/u/a", "startup")
	r.know("rule/a")
	r.appendEvents(`{"project":"p","prefix":"agent/x","seq":1,"key":"agent/x/000001","item":"step","at":"2026-11-08T09:00:00Z"}` + "\n")
	r.appendEvents("not json\n")
	r.know("rule/a")
	r.know("lesson/b")
	if got := r.promptIn("/u/a", "x"); got != shown("rule/a", "lesson/b") {
		t.Fatalf("got %q", got)
	}
}

func TestKnowledgeWaitsForAnUnfinishedLine(t *testing.T) {
	r := knowRig(t)
	r.start("/u/a", "startup")
	line := knowLine(t, "rule/half", r.now)
	r.appendEvents(line[:20])
	if got := r.promptIn("/u/a", "x"); got != "" {
		t.Fatalf("half a line: %q", got)
	}
	r.appendEvents(line[20:])
	if got := r.promptIn("/u/a", "x"); got != shown("rule/half") {
		t.Fatalf("the finished line: %q", got)
	}
}

func TestIslandKnowledgeOnlyToAWakeThatFollowsIt(t *testing.T) {
	for _, c := range []struct {
		name    string
		project string // "" no follow line
		key     string
		want    bool
	}{
		{"global follow line", store.GlobalProject, wake.ListPrefix + "follow/01", true},
		{"project follow line", "path:/u/a", wake.ProjectListPrefix + "follow/01", true},
		{"another island followed", "", "", false},
		{"no follow line", "", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := knowRig(t)
			if c.project != "" {
				r.kvIn(c.project, map[string]string{c.key: "island/island_a 1"})
			} else if c.name == "another island followed" {
				r.kvIn(store.GlobalProject, map[string]string{wake.ListPrefix + "follow/01": "island/other 1"})
			}
			r.start("/u/a", "startup")
			r.know("known/island_a-x", "island_a")
			got := r.promptIn("/u/a", "x")
			if want := shown("known/island_a-x"); (got == want) != c.want || (!c.want && got != "") {
				t.Fatalf("got %q, printed want %v", got, c.want)
			}
		})
	}
}

func TestKnowledgeOverTenIsCountedWithTheReadThatListsIt(t *testing.T) {
	r := knowRig(t)
	r.start("/u/a", "startup")
	first := r.now.Add(-time.Minute)
	var keys []string
	for i := range 12 {
		k := fmt.Sprintf("rule/n%02d", i)
		keys = append(keys, k)
		r.appendEvents(knowLine(t, k, first.Add(time.Duration(i)*time.Second)))
	}
	want := shown(keys[:KnowMax]...) + "\nand 2 more: kv_read changed_since " + first.UTC().Format(time.RFC3339)
	if got := r.promptIn("/u/a", "x"); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestKnowledgeSwitch(t *testing.T) {
	for _, c := range []struct {
		word, entry string
		pieceOff    bool
		want        bool
		wantErr     bool
	}{
		{word: "", entry: "sdk-cli", want: true},
		{word: "auto", entry: "sdk-ts", want: true},
		{word: "auto", entry: "cli"},
		{word: "", entry: ""},
		{word: "on", entry: "cli", want: true},
		{word: "off", entry: "sdk-cli"},
		{word: "0", entry: "sdk-cli"},
		{word: "false", entry: "sdk-cli"},
		{word: "no", entry: "sdk-cli"},
		{word: "on", entry: "sdk-cli", pieceOff: true},
		{word: "maybe", entry: "sdk-cli", wantErr: true},
	} {
		t.Run(fmt.Sprintf("%q/%q/off=%v", c.word, c.entry, c.pieceOff), func(t *testing.T) {
			r := knowRig(t)
			r.d.KnowHook, r.d.Entrypoint = c.word, c.entry
			if c.pieceOff {
				r.d.Config.Hooks.Off = config.Pieces
			}
			if _, err := r.run("SessionStart", `{"session_id":"s1","cwd":"/u/a","source":"startup"}`); (err != nil) != c.wantErr {
				t.Fatalf("start: %v", err)
			}
			r.know("rule/x")
			r.know("rule/y") // a prompt that finds no cursor sets it and prints nothing: two prompts, the second reads
			if _, err := r.run("UserPromptSubmit", `{"session_id":"s1","cwd":"/u/a","prompt":"x"}`); (err != nil) != c.wantErr {
				t.Fatalf("prompt: %v", err)
			}
			got, err := r.run("UserPromptSubmit", `{"session_id":"s1","cwd":"/u/a","prompt":"x"}`)
			if c.wantErr && (err == nil || !strings.Contains(err.Error(), `CHATLOG_KNOW_HOOK="maybe"`)) {
				t.Fatalf("an unknown word is said in the log: %v", err)
			}
			if (got == shown("rule/x", "rule/y")) != c.want || (!c.want && got != "") {
				t.Fatalf("got %q, printed want %v", got, c.want)
			}
		})
	}
}

func TestKnowledgeCursorLifecycle(t *testing.T) {
	r := knowRig(t)
	cur := filepath.Join(r.d.CursorDir, "s1")
	r.know("rule/old")
	if got := r.promptIn("/u/a", "x"); got != "" {
		t.Fatalf("a prompt without a cursor prints nothing: %q", got)
	}
	fi, serr := os.Stat(r.d.EventsPath)
	if b, err := os.ReadFile(cur); err != nil || serr != nil || strings.TrimSpace(string(b)) != fmt.Sprint(fi.Size()) {
		t.Fatalf("the cursor is set to the file's end: %q %v %v", b, err, serr)
	}
	r.know("rule/new")
	r.start("/u/a", "compact") // a session with its cursor keeps it
	if got := r.promptIn("/u/a", "x"); got != shown("rule/new") {
		t.Fatalf("got %q", got)
	}
	if _, err := r.run("SessionEnd", `{"session_id":"s1","reason":"exit"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cur); !os.IsNotExist(err) {
		t.Fatalf("SessionEnd removes the cursor: %v", err)
	}
	if err := os.WriteFile(cur, []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.run("UserPromptSubmit", `{"session_id":"s1","cwd":"/u/a","prompt":"x"}`); err == nil {
		t.Fatal("a cursor that holds no offset is said")
	}
	r.know("rule/later")
	if got := r.promptIn("/u/a", "x"); got != shown("rule/later") {
		t.Fatalf("set again to the end, then read: %q", got)
	}
}

func TestKnowledgeNeedsASessionIDThatNamesAFile(t *testing.T) {
	r := knowRig(t)
	for _, id := range []string{"", "../x", "a/b", "a.b"} {
		if _, err := r.run("SessionStart", fmt.Sprintf(`{"session_id":%q,"source":"startup"}`, id)); err != nil {
			t.Fatalf("%q: %v", id, err)
		}
	}
	if _, err := os.Stat(r.d.CursorDir); !os.IsNotExist(err) {
		t.Fatalf("no cursor for an id that is not letters, digits and '-': %v", err)
	}
}
