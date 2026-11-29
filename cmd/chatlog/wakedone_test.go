// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The whole of the script's wake through chatlog: the config's command and the chat in the dump, then done refuses a dump
// that is not whole and finishes one that is.
func TestWakeDumpCarriesTheConfigsPartsAndDoneFinishesIt(t *testing.T) {
	h, d := wakeHome(t)
	h.write(".config/chatlog/config.json", `{"wake":{"chat_bytes":50000,"commands":[{"name":"adr-state","argv":["sh","-c","echo governs-what"]}]}}`)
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
	if err != nil || !strings.Contains(out, " runs=1/1 chat=") {
		t.Fatalf("dump: %v\n%s", err, out)
	}
	var all strings.Builder
	pages, _ := filepath.Glob(filepath.Join(dir, "page-*.txt"))
	for _, p := range pages {
		b, _ := os.ReadFile(p)
		all.Write(b)
	}
	for _, w := range []string{"=== RUN adr-state (", "governs-what", "=== CHAT ("} {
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
	if out, err := h.chatlog(d, "", "wake", "done", "--dir", dir, "LOADED files=1/2"); err != nil || !strings.Contains(out, "wake cleared (kv sit/醒/done): LOADED files=1/2") {
		t.Fatalf("done: %v\n%s", err, out)
	}
	if out := hook("UserPromptSubmit", in(`,"prompt":"after done"`)); strings.Contains(out, "WAKE NOT DONE") {
		t.Fatalf("done ends the reminder: %s", out)
	}
	if out, err := h.chatlog(d, "", "wake", "done", "--dir", dir, "LOADED again"); err != nil || !strings.Contains(out, "no wake is owed") {
		t.Fatalf("nothing owed: nothing written: %v\n%s", err, out)
	}
}

// With no wake section the dump is what it was: no command runs, no chat, the same LOADED line.
func TestWakeDumpWithoutAWakeSectionIsAsBefore(t *testing.T) {
	h, d := wakeHome(t)
	h.chatlog(d, "", "wake", "load", h.path("list.txt"))
	out, err := h.chatlog(d, "", "wake", "--dump", h.path("dump"))
	if err != nil || strings.Contains(out, "runs=") || strings.Contains(out, "chat=") {
		t.Fatalf("%v\n%s", err, out)
	}
	pages, _ := filepath.Glob(filepath.Join(h.path("dump"), "page-*.txt"))
	for _, p := range pages {
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "=== RUN ") || strings.Contains(string(b), "=== CHAT ") {
			t.Fatalf("%s holds a part nobody asked for", p)
		}
	}
}
