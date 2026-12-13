// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// The Hermes homes live in hermes.json, beside config.json: a chatlog from before refuses an unknown key of
// config.json, and never reads this file. With or without a config.json, ~ is expanded; another key is refused.
func TestLoadReadsHermesFromItsOwnFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CHATLOG_CONFIG", filepath.Join(dir, "config.json"))
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("hermes.json", `{"homes":["~/.hermes","/srv/agent/state.db"]}`)
	h, herr := os.UserHomeDir()
	if herr != nil {
		t.Fatal(herr)
	}
	for _, cfg := range []string{"", `{"tei":"http://e:1"}`} {
		if cfg != "" {
			write("config.json", cfg)
		}
		f, err := Load()
		if err != nil || len(f.Hermes) != 2 || f.Hermes[0] != filepath.Join(h, ".hermes") || f.Hermes[1] != "/srv/agent/state.db" {
			t.Fatalf("config %q: %+v %v", cfg, f.Hermes, err)
		}
	}
	write("config.json", `{"hermes":["~/.hermes"]}`)
	if _, err := Load(); err == nil {
		t.Fatal("config.json with hermes: an older chatlog refuses it, so this one does too")
	}
	write("config.json", `{}`)
	write("hermes.json", `{"home":"x"}`)
	if _, err := Load(); err != nil {
		t.Fatalf("an unknown key of hermes.json is a warning (a newer chatlog may have written it): %v", err)
	}
}
func TestLoad(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	t.Setenv("CHATLOG_CONFIG", p)
	if f, err := Load(); err != nil || f.Hooks.Max() != DefaultMaxField || !f.Hooks.On("time") {
		t.Fatalf("a missing file is the defaults: %+v %v", f, err)
	}
	cases := map[string]string{
		`{"hooks":{"off":["tools"],"max_field_bytes":50},"tei":"http://e:1"}`: "",
		`{"hook":{}}`:                 "the keys it may hold: sources",
		`{"hooks":{"off":["clock"]}}`: "not a piece; the pieces: time",
		`{"timezone":"Mars/Olympus"}`: "not a zone this system knows",
		`{"sources":["/a"],`:          "fix or move the file",
	}
	for body, want := range cases {
		os.WriteFile(p, []byte(body), 0o600)
		f, err := Load()
		if want == "" {
			if err != nil || f.Hooks.On("tools") || !f.Hooks.On("time") || f.Hooks.Max() != 50 || f.TEI != "http://e:1" {
				t.Fatalf("%s: %+v %v", body, f, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: error %v, want %q", body, err, want)
		}
	}
}

func TestMeterAndKnowledgePieces(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("CHATLOG_CONFIG", p)
	if h := (Hooks{}); h.Window() != DefaultContextWindow || h.SleepShare() != DefaultSleep || !h.On("notes") || !h.On("context") {
		t.Fatalf("defaults: %d %v", h.Window(), h.SleepShare())
	}
	os.WriteFile(p, []byte(`{"hooks":{"context_window":1000000,"sleep":0.5,"off":["situation","check"]}}`), 0o600)
	f, err := Load()
	if err != nil || f.Hooks.Window() != 1_000_000 || f.Hooks.SleepShare() != 0.5 || f.Hooks.On(PieceSituation) || f.Hooks.On("check") || !f.Hooks.On("prompt") {
		t.Fatalf("%+v %v", f.Hooks, err)
	}
	for _, bad := range []string{`{"hooks":{"sleep":1.5}}`, `{"hooks":{"sleep":-0.1}}`, `{"hooks":{"context_window":-5}}`} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "hooks.context_window is tokens") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	for _, piece := range []string{"notes", "prompt", "situation", "karma", "check", "context"} {
		os.WriteFile(p, []byte(`{"hooks":{"off":["`+piece+`"]}}`), 0o600)
		if _, err := Load(); err != nil {
			t.Errorf("%s is a piece: %v", piece, err)
		}
	}
	if (Hooks{}).Linked() != DefaultLinkedBytes || (Hooks{LinkedBytes: 100}).Linked() != 100 {
		t.Fatalf("linked cap: %d %d", (Hooks{}).Linked(), (Hooks{LinkedBytes: 100}).Linked())
	}
	os.WriteFile(p, []byte(`{"hooks":{"linked_bytes":-1}}`), 0o600)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "hooks.linked_bytes is bytes") {
		t.Errorf("a negative linked_bytes is refused: %v", err)
	}
}

func TestPaths(t *testing.T) {
	t.Setenv("HOME", "/h")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "/xc")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if DataDir() != "/h/.local/share/chatlog" || Dir() != "/xc/chatlog" || ClaudeJSON() != "/h/.claude.json" || len(Sources()) != 1 {
		t.Fatalf("%s %s %s %v", DataDir(), Dir(), ClaudeJSON(), Sources())
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "/cc")
	if ClaudeDir() != "/cc" || ClaudeJSON() != "/cc/.claude.json" || strings.Join(Sources(), ",") != "/cc/projects,/h/.claude/projects" {
		t.Fatalf("%s %s %v", ClaudeDir(), ClaudeJSON(), Sources())
	}
}

// Every path chatlog would use during the tests lies outside the real home (testenv.Main moved them all).
func TestPathsStayOutOfTheRealHome(t *testing.T) {
	sock, err := Socket(DataDir())
	if err != nil {
		t.Fatal(err)
	}
	testenv.Check(t, append([]string{DataDir(), Dir(), ClaudeDir(), ClaudeJSON(), Path(), sock}, Sources()...)...)
}

func TestTheWakeSectionIsCheckedWhole(t *testing.T) {
	ok := Wake{MaxBytes: 1, ChatBytes: 1, Commands: []WakeCommand{{Name: "adr-state", Argv: []string{"node", "x"}, Timeout: MaxCommandTimeout}}}
	if err := ok.check(); err != nil || (Wake{}).check() != nil {
		t.Fatalf("a good section and the empty one: %v", err)
	}
	if s := (WakeCommand{}).Seconds(); s != DefaultCommandTimeout {
		t.Fatalf("default time: %d", s)
	}
	for name, w := range map[string]Wake{
		"negative bytes":   {MaxBytes: -1},
		"negative chat":    {ChatBytes: -1},
		"a name with /":    {Commands: []WakeCommand{{Name: "a/b", Argv: []string{"x"}}}},
		"no name":          {Commands: []WakeCommand{{Argv: []string{"x"}}}},
		"a name twice":     {Commands: []WakeCommand{{Name: "a", Argv: []string{"x"}}, {Name: "a", Argv: []string{"y"}}}},
		"no argv":          {Commands: []WakeCommand{{Name: "a"}}},
		"an empty program": {Commands: []WakeCommand{{Name: "a", Argv: []string{""}}}},
		"a long time":      {Commands: []WakeCommand{{Name: "a", Argv: []string{"x"}, Timeout: MaxCommandTimeout + 1}}},
		"a negative time":  {Commands: []WakeCommand{{Name: "a", Argv: []string{"x"}, Timeout: -1}}},
	} {
		if err := w.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The wake section lives in wake.json, read by this chatlog only; config.json stays what an older chatlog reads.
func TestTheWakeSectionIsReadFromWakeJSON(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "wake.json")
	if w, _, err := LoadWakeFrom(p); err != nil || len(w.Commands) != 0 {
		t.Fatalf("no file, no section: %v %+v", err, w)
	}
	os.WriteFile(p, []byte(`{"wake":{"chat_bytes":9,"commands":[{"name":"a","argv":["x"],"dir":"~/r"}]}}`), 0o600)
	w, _, err := LoadWakeFrom(p)
	if err != nil || w.ChatBytes != 9 || len(w.Commands) != 1 || strings.HasPrefix(w.Commands[0].Dir, "~") || w.Recent() != DefaultRecentMinutes {
		t.Fatalf("read, ~ expanded, the recent keys on by default: %v %+v", err, w)
	}
	os.WriteFile(p, []byte(`{"wake":{"recent_minutes":0}}`), 0o600)
	if w, _, err := LoadWakeFrom(p); err != nil || w.Recent() != 0 {
		t.Fatalf("recent_minutes 0 is off, not the default: %v %+v", err, w)
	}
	for _, bad := range []string{`{"wake":{"commands":[{"name":"a"}]}}`, `{"wake":`, `{"wake":{"recent_minutes":-1}}`, `{"wake":{"recent_minutes":10081}}`} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, _, err := LoadWakeFrom(p); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if slices.Contains(Pieces, "gate") {
		t.Fatal("hooks.off holds only the pieces an older chatlog knows")
	}
}

// wake.json and hermes.json are side files of one shape, read by one reader: both are read by Load beside one config.json,
// and either is refused whole when it holds more than one JSON value, as a cut or doubled write would leave it.
func TestTheSideFilesAreReadTogetherAndWhole(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CHATLOG_CONFIG", filepath.Join(dir, "config.json"))
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wake, hermes := `{"wake":{"chat_bytes":9}}`, `{"homes":["/srv/a/state.db"]}`
	write("config.json", `{}`)
	write("wake.json", wake)
	write("hermes.json", hermes)
	f, err := Load()
	if err != nil || f.Wake.ChatBytes != 9 || len(f.Hermes) != 1 || f.Hermes[0] != "/srv/a/state.db" {
		t.Fatalf("both side files: %+v %+v %v", f.Wake, f.Hermes, err)
	}
	for _, tail := range []string{` {}`, ` x`} {
		for _, name := range []string{"wake.json", "hermes.json"} {
			write("wake.json", wake)
			write("hermes.json", hermes)
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			write(name, string(b)+tail)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "after the first JSON value") {
				t.Errorf("%s with %q after it: %v", name, tail, err)
			}
		}
	}
	for _, name := range []string{"wake.json", "hermes.json"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if f, err := Load(); err != nil || len(f.Wake.Commands) != 0 || f.Wake.ChatBytes != 0 || f.Hermes != nil {
		t.Fatalf("no side files is no wake section and no Hermes: %+v %+v %v", f.Wake, f.Hermes, err)
	}
}

// A side file holds what a newer chatlog may add, and a rollback to this one must keep working on it: an unknown key of
// wake.json or hermes.json is a warning that names the file and the key, never a refusal, and what is known is read.
// config.json, which a release before the side files reads too, keeps refusing one.
func TestAnUnknownKeyOfASideFileIsAWarning(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CHATLOG_CONFIG", filepath.Join(dir, "config.json"))
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("config.json", `{}`)
	write("wake.json", `{"wake":{"chat_bytes":9,"later":1}}`)
	write("hermes.json", `{"homes":["/srv/a/state.db"],"next":true}`)
	f, err := Load()
	if err != nil || f.Wake.ChatBytes != 9 || len(f.Hermes) != 1 || f.Hermes[0] != "/srv/a/state.db" {
		t.Fatalf("the known keys read: %+v %+v %v", f.Wake, f.Hermes, err)
	}
	all := strings.Join(f.Warnings, "\n")
	for _, want := range []string{"wake.json", `"later"`, "hermes.json", `"next"`} {
		if !strings.Contains(all, want) {
			t.Errorf("warnings %q do not name %s", f.Warnings, want)
		}
	}
	write("wake.json", `{"wake":{"chat_bytes":9}}`)
	write("hermes.json", `{"homes":[]}`)
	if f, err := Load(); err != nil || len(f.Warnings) != 0 {
		t.Fatalf("known keys only, no warning: %q %v", f.Warnings, err)
	}
	write("config.json", `{"later":1}`)
	if _, err := Load(); err == nil {
		t.Fatal("config.json with an unknown key: refused, as the release before reads it")
	}
}
