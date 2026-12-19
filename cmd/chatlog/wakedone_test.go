// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"strconv"
	"time"

	"fmt"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The whole of the script's wake through chatlog: the config's command and the chat in the dump, then done refuses a dump
// that is not whole and finishes one that is.
func TestWakeDumpCarriesTheConfigsPartsAndDoneFinishesIt(t *testing.T) {
	h, d := wakeHome(t)
	h.write(".config/chatlog/wake.json", `{"wake":{"chat_bytes":50000,"commands":[{"name":"adr-state","argv":["sh","-c","echo governs-what"]}]}}`)
	if out, err := h.chatlog(d, "", "wake", "load", h.path("list.txt")); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	hook := func(event, js string) string {
		out, err := h.chatlog(d, js, "hook", event)
		if err != nil {
			t.Fatalf("%s: %v\n%s", event, err, out)
		}
		return out
	}
	in := func(extra string) string { return fmt.Sprintf(`{"session_id":"s1","cwd":%q%s}`, h.dir, extra) }
	hook("SessionStart", in(`,"source":"compact"`))
	dir := h.path("dump")
	if out, err := h.chatlog(d, "", "wake", "done", "--dir", dir, "LOADED early"); err == nil || !strings.Contains(out, "NO DUMP") {
		t.Fatalf("done before any dump is refused: %v\n%s", err, out)
	}
	out, err := h.chatlog(d, "", "wake", "--dump", dir)
	if err != nil || !strings.Contains(out, " recent=") || !strings.Contains(out, " runs=1/1 chat=") {
		t.Fatalf("dump: %v\n%s", err, out)
	}
	var all strings.Builder
	pages, _ := filepath.Glob(filepath.Join(dir, "page-*.txt"))
	for _, p := range pages {
		b, _ := os.ReadFile(p)
		all.Write(b)
	}
	// the list just loaded is a write of the last minutes: its keys are in the recent part, by the default window and count
	for _, w := range []string{"=== KV recent (the 200 newest keys, or every key edited in the 20 min before ", "global/wake/prefix/01: ", "=== RUN adr-state (", "governs-what", "=== CHAT ("} {
		if !strings.Contains(all.String(), w) {
			t.Fatalf("%q missing from the pages:\n%s", w, all.String())
		}
	}
	os.WriteFile(pages[0], []byte("changed"), 0o600)
	if out, err := h.chatlog(d, "", "wake", "done", "--dir", dir, "LOADED x"); err == nil || !strings.Contains(out, "DUMP NOT WHOLE") {
		t.Fatalf("a changed page is refused: %v\n%s", err, out)
	}
	if out, err := h.chatlog(d, "", "wake", "--dump", dir); err != nil {
		t.Fatalf("dump again: %v\n%s", err, out)
	}
	if out := hook("UserPromptSubmit", in(`,"prompt":"before done"`)); !strings.Contains(out, "WAKE NOT DONE") {
		t.Fatalf("owed before done: %s", out)
	}
	if out, err := h.chatlog(d, "", "wake", "--project", strings.Repeat("e1", 20), "--dump", h.path("other")); err != nil { // another project: a made-up key
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := h.chatlog(d, "", "wake", "done", "--dir", h.path("other"), "LOADED x"); err == nil || !strings.Contains(out, "is of project") {
		t.Fatalf("a dump of another project is refused: %v\n%s", err, out)
	}
	// a LOADED line of the form before recent= is taken as it is
	if out, err := h.chatlog(d, "", "wake", "done", "--dir", dir, "LOADED files=1/2"); err != nil || !strings.Contains(out, "wake cleared (kv sit/example/done): LOADED files=1/2") {
		t.Fatalf("done: %v\n%s", err, out)
	}
	if out := hook("UserPromptSubmit", in(`,"prompt":"after done"`)); strings.Contains(out, "WAKE NOT DONE") {
		t.Fatalf("done ends the reminder: %s", out)
	}
	if out, err := h.chatlog(d, "", "wake", "done", "--dir", dir, "LOADED again"); err != nil || !strings.Contains(out, "no wake is owed") {
		t.Fatalf("nothing owed: nothing written: %v\n%s", err, out)
	}
	st, err := store.Open(h.path("d/chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	kvs, err := st.KVRead(context.Background(), project.Resolve(h.dir, st).Key, []string{"sit/example/done"}, nil, time.Time{})
	if err != nil || len(kvs) != 1 || kvs[0].Value != "LOADED files=1/2" {
		t.Fatalf("the second done wrote nothing: %v %+v", err, kvs)
	}
}

// With the wake section's parts off (recent_minutes 0, the one on by default) the dump is what it was: no command runs, no
// chat, no recent keys, the same LOADED line.
func TestWakeDumpWithoutAWakeSectionIsAsBefore(t *testing.T) {
	h, d := wakeHome(t)
	h.write(".config/chatlog/wake.json", `{"wake":{"recent_minutes":0}}`)
	if out, err := h.chatlog(d, "", "wake", "load", h.path("list.txt")); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := h.chatlog(d, "", "wake", "--dump", h.path("dump"))
	if err != nil || strings.Contains(out, "runs=") || strings.Contains(out, "chat=") || strings.Contains(out, "recent=") {
		t.Fatalf("%v\n%s", err, out)
	}
	pages, _ := filepath.Glob(filepath.Join(h.path("dump"), "page-*.txt"))
	var all strings.Builder
	for _, p := range pages {
		b, _ := os.ReadFile(p)
		all.Write(b)
	}
	// the pages are the list's content, byte for byte, as a dump wrote it before the wake section existed
	st, err := store.Open(h.path("d/chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	key := project.Resolve(h.dir, st).Key
	ctx := store.WithOwn(context.Background(), key) // the directory's own project, read before the store has seen it
	l, err := wake.ReadList(ctx, wake.ReadListIn{Store: st, Project: key})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := wake.Build(ctx, st, wake.BuildIn{Project: key, Layered: &l, Home: h.dir, Pwd: h.dir, Now: time.Now()})
	if !strings.HasPrefix(all.String(), "== GLOBAL: the wake list every project shares\n") || !strings.Contains(all.String(), "\n== PROJECT "+key+": ") {
		t.Fatalf("the pages are the two layers, global first:\n%.400s", all.String())
	}
	if err != nil || all.String() != rep.Content() {
		t.Fatalf("%v: the pages are not the list's content:\n%q\nwant\n%q", err, all.String(), rep.Content())
	}
}

// The real runner: no shell, its own directory, its time bound, its output kept to one byte past the cap. A real process
// and a real 1 s bound: what is tested is exactly the process and the clock the dump meets.
func TestRunWakeCommandRunsTheProgramBounded(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	out, err := runWakeCommand(ctx, config.WakeCommand{Name: "a", Argv: []string{"sh", "-c", "pwd; echo '$HOME'"}, Dir: dir})
	if real, _ := filepath.EvalSymlinks(dir); err != nil || string(out) != real+"\n$HOME\n" && string(out) != dir+"\n$HOME\n" {
		t.Fatalf("dir and output: %v %q", err, out)
	}
	if out, err := runWakeCommand(ctx, config.WakeCommand{Name: "a", Argv: []string{"echo", "$HOME", "a b"}}); err != nil || string(out) != "$HOME a b\n" {
		t.Fatalf("no shell between: %v %q", err, out)
	}
	if out, _ := runWakeCommand(ctx, config.WakeCommand{Name: "a", Argv: []string{"head", "-c", strconv.Itoa(wake.RunMax + 10), "/dev/zero"}}); len(out) != wake.RunMax+1 {
		t.Fatalf("kept %d bytes, want the cap and one", len(out))
	}
	if _, err := runWakeCommand(ctx, config.WakeCommand{Name: "a", Argv: []string{"sleep", "30"}, Timeout: 1}); err == nil || !strings.Contains(err.Error(), "timed out after 1 s") {
		t.Fatalf("bounded: %v", err)
	}
	if _, err := runWakeCommand(ctx, config.WakeCommand{Name: "a", Argv: []string{"false"}}); err == nil || strings.Contains(err.Error(), "timed out") {
		t.Fatalf("a failure is not a time-out: %v", err)
	}
}
