// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package config

import (
	"os"
	"path/filepath"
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
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), `{"homes": [paths]}`) {
		t.Fatalf("an unknown key of hermes.json: %v", err)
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
	os.WriteFile(p, []byte(`{"hooks":{"context_window":1000000,"sleep":0.5,"off":["karma","check"]}}`), 0o600)
	f, err := Load()
	if err != nil || f.Hooks.Window() != 1_000_000 || f.Hooks.SleepShare() != 0.5 || f.Hooks.On("karma") || f.Hooks.On("check") || !f.Hooks.On("prompt") {
		t.Fatalf("%+v %v", f.Hooks, err)
	}
	for _, bad := range []string{`{"hooks":{"sleep":1.5}}`, `{"hooks":{"sleep":-0.1}}`, `{"hooks":{"context_window":-5}}`} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "hooks.context_window is tokens") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	for _, piece := range []string{"notes", "prompt", "karma", "check", "context"} {
		os.WriteFile(p, []byte(`{"hooks":{"off":["`+piece+`"]}}`), 0o600)
		if _, err := Load(); err != nil {
			t.Errorf("%s is a piece: %v", piece, err)
		}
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
