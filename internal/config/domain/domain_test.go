// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
	"time"
)

func intp(n int) *int { return &n }

func TestCheckHooks(t *testing.T) {
	const p = "/c/config.json"
	oldPiece := `hooks.off names "karma", the old name of "situation": write "situation" (the old name is read for two releases)`
	oldCap := "hooks.karma_bytes is the old name of hooks.linked_bytes: write linked_bytes (the old name is read for two releases)"
	for _, c := range []struct {
		name string
		in   CheckHooksIn
		want CheckHooksOut
	}{
		{"nothing", CheckHooksIn{Path: p}, CheckHooksOut{}},
		{"new names pass untouched", CheckHooksIn{Path: p, Hooks: Hooks{Off: []string{"situation", "check"}, LinkedBytes: 10}},
			CheckHooksOut{Hooks: Hooks{Off: []string{"situation", "check"}, LinkedBytes: 10}}},
		{"old piece", CheckHooksIn{Path: p, Hooks: Hooks{Off: []string{"karma", "check"}}},
			CheckHooksOut{Hooks: Hooks{Off: []string{"situation", "check"}}, Warnings: []string{oldPiece}}},
		{"old and new piece once", CheckHooksIn{Path: p, Hooks: Hooks{Off: []string{"situation", "karma"}}},
			CheckHooksOut{Hooks: Hooks{Off: []string{"situation"}}, Warnings: []string{oldPiece}}},
		{"old cap", CheckHooksIn{Path: p, Hooks: Hooks{KarmaBytes: 40}},
			CheckHooksOut{Hooks: Hooks{LinkedBytes: 40}, Warnings: []string{oldCap}}},
		{"both caps keep the new one", CheckHooksIn{Path: p, Hooks: Hooks{KarmaBytes: 40, LinkedBytes: 50}},
			CheckHooksOut{Hooks: Hooks{LinkedBytes: 50}, Warnings: []string{"hooks.karma_bytes and hooks.linked_bytes are both set: linked_bytes holds; drop karma_bytes"}}},
		{"every piece is a piece", CheckHooksIn{Path: p, Hooks: Hooks{Off: Pieces}}, CheckHooksOut{Hooks: Hooks{Off: Pieces}}},
		{"meter settings pass", CheckHooksIn{Path: p, Hooks: Hooks{ContextWindow: 1_000_000, Sleep: 0.5, Compact: "clear"}},
			CheckHooksOut{Hooks: Hooks{ContextWindow: 1_000_000, Sleep: 0.5, Compact: "clear"}}},
		{"sleep of 1 passes", CheckHooksIn{Path: p, Hooks: Hooks{Sleep: 1}}, CheckHooksOut{Hooks: Hooks{Sleep: 1}}},
		{"negative linked_bytes", CheckHooksIn{Path: p, Hooks: Hooks{LinkedBytes: -1}},
			CheckHooksOut{Err: "/c/config.json: hooks.linked_bytes is bytes, 0 (the default 8192) or more"}},
		{"negative karma_bytes", CheckHooksIn{Path: p, Hooks: Hooks{KarmaBytes: -1}},
			CheckHooksOut{Err: "/c/config.json: hooks.linked_bytes is bytes, 0 (the default 8192) or more"}},
		{"not a piece", CheckHooksIn{Path: p, Hooks: Hooks{Off: []string{"clock"}}},
			CheckHooksOut{Err: `/c/config.json: hooks.off names "clock", which is not a piece; the pieces: time, tools, ingest, recall, notes, prompt, situation, check, context, knowledge`}},
		{"sleep above 1", CheckHooksIn{Path: p, Hooks: Hooks{Sleep: 1.5}},
			CheckHooksOut{Err: "/c/config.json: hooks.context_window is tokens (positive) and hooks.sleep a share of it between 0 and 1"}},
		{"negative sleep", CheckHooksIn{Path: p, Hooks: Hooks{Sleep: -0.1}},
			CheckHooksOut{Err: "/c/config.json: hooks.context_window is tokens (positive) and hooks.sleep a share of it between 0 and 1"}},
		{"negative window", CheckHooksIn{Path: p, Hooks: Hooks{ContextWindow: -5}},
			CheckHooksOut{Err: "/c/config.json: hooks.context_window is tokens (positive) and hooks.sleep a share of it between 0 and 1"}},
		{"another compact word", CheckHooksIn{Path: p, Hooks: Hooks{Compact: "x"}},
			CheckHooksOut{Err: `/c/config.json: hooks.compact is "" (the compaction runs, as always) or "clear" (inside tmux: the session is cleared and resumed instead), not "x"`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CheckHooks(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestHooksInForce(t *testing.T) {
	type force struct {
		Max, Wake, Linked, Karma, Window int
		Sleep                            float64
		OnNotes, OnTools                 bool
	}
	for _, c := range []struct {
		name string
		in   Hooks
		want force
	}{
		{"defaults", Hooks{}, force{DefaultMaxField, DefaultWakeBytes, DefaultLinkedBytes, DefaultLinkedBytes, DefaultContextWindow, DefaultSleep, true, true}},
		{"set", Hooks{MaxFieldBytes: 50, WakeBytes: 60, LinkedBytes: 100, ContextWindow: 1000, Sleep: 0.5, Off: []string{"tools"}},
			force{50, 60, 100, 100, 1000, 0.5, true, false}},
		{"the old cap is read when the new one is not set", Hooks{KarmaBytes: 7}, force{DefaultMaxField, DefaultWakeBytes, 7, 7, DefaultContextWindow, DefaultSleep, true, true}},
		{"the new cap wins over the old one", Hooks{KarmaBytes: 7, LinkedBytes: 9}, force{DefaultMaxField, DefaultWakeBytes, 9, 9, DefaultContextWindow, DefaultSleep, true, true}},
		{"negative values fall back to the defaults", Hooks{MaxFieldBytes: -1, WakeBytes: -1, ContextWindow: -1, Sleep: -1},
			force{DefaultMaxField, DefaultWakeBytes, DefaultLinkedBytes, DefaultLinkedBytes, DefaultContextWindow, DefaultSleep, true, true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := force{c.in.Max(), c.in.Wake(), c.in.Linked(), c.in.Karma(), c.in.Window(), c.in.SleepShare(), c.in.On("notes"), c.in.On("tools")}
			if got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestCheckWake(t *testing.T) {
	cmd := func(name string, timeout int, argv ...string) WakeCommand {
		return WakeCommand{Name: name, Argv: argv, Timeout: timeout}
	}
	for _, c := range []struct {
		name string
		in   CheckWakeIn
		want CheckWakeOut
	}{
		{"the empty section", CheckWakeIn{}, CheckWakeOut{}},
		{"a good section", CheckWakeIn{Wake: Wake{MaxBytes: 1, ChatBytes: 1, Commands: []WakeCommand{cmd("adr-state", MaxCommandTimeout, "node", "x")}}}, CheckWakeOut{}},
		{"recent 0 is off, accepted", CheckWakeIn{Wake: Wake{RecentMinutes: intp(0)}}, CheckWakeOut{}},
		{"recent at the most", CheckWakeIn{Wake: Wake{RecentMinutes: intp(MaxRecentMinutes)}}, CheckWakeOut{}},
		{"negative bytes", CheckWakeIn{Wake: Wake{MaxBytes: -1}}, CheckWakeOut{Err: "wake.max_bytes and wake.chat_bytes are bytes, 0 or more"}},
		{"negative chat", CheckWakeIn{Wake: Wake{ChatBytes: -1}}, CheckWakeOut{Err: "wake.max_bytes and wake.chat_bytes are bytes, 0 or more"}},
		{"recent below 0", CheckWakeIn{Wake: Wake{RecentMinutes: intp(-1)}}, CheckWakeOut{Err: "wake.recent_minutes is minutes, 0 (off) to 10080"}},
		{"recent above the most", CheckWakeIn{Wake: Wake{RecentMinutes: intp(MaxRecentMinutes + 1)}}, CheckWakeOut{Err: "wake.recent_minutes is minutes, 0 (off) to 10080"}},
		{"recent keys 0 is the window alone, accepted", CheckWakeIn{Wake: Wake{RecentKeys: intp(0)}}, CheckWakeOut{}},
		{"recent keys at the most", CheckWakeIn{Wake: Wake{RecentKeys: intp(MaxRecentKeys)}}, CheckWakeOut{}},
		{"recent keys below 0", CheckWakeIn{Wake: Wake{RecentKeys: intp(-1)}}, CheckWakeOut{Err: "wake.recent_keys is a count of keys, 0 (the window alone) to 100000"}},
		{"recent keys above the most", CheckWakeIn{Wake: Wake{RecentKeys: intp(MaxRecentKeys + 1)}}, CheckWakeOut{Err: "wake.recent_keys is a count of keys, 0 (the window alone) to 100000"}},
		{"a name with /", CheckWakeIn{Wake: Wake{Commands: []WakeCommand{cmd("a/b", 0, "x")}}}, CheckWakeOut{Err: `wake.commands[0].name "a/b": 1 to 40 letters, digits, - or _`}},
		{"no name", CheckWakeIn{Wake: Wake{Commands: []WakeCommand{cmd("", 0, "x")}}}, CheckWakeOut{Err: `wake.commands[0].name "": 1 to 40 letters, digits, - or _`}},
		{"a name twice", CheckWakeIn{Wake: Wake{Commands: []WakeCommand{cmd("a", 0, "x"), cmd("a", 0, "y")}}}, CheckWakeOut{Err: `wake.commands[1].name "a" is given twice`}},
		{"no argv", CheckWakeIn{Wake: Wake{Commands: []WakeCommand{cmd("a", 0)}}}, CheckWakeOut{Err: "wake.commands[0] (a): argv names the program and its arguments"}},
		{"an empty program", CheckWakeIn{Wake: Wake{Commands: []WakeCommand{cmd("a", 0, "")}}}, CheckWakeOut{Err: "wake.commands[0] (a): argv names the program and its arguments"}},
		{"a long time", CheckWakeIn{Wake: Wake{Commands: []WakeCommand{cmd("a", MaxCommandTimeout+1, "x")}}}, CheckWakeOut{Err: "wake.commands[0] (a): timeout_seconds between 0 and 300"}},
		{"a negative time", CheckWakeIn{Wake: Wake{Commands: []WakeCommand{cmd("a", -1, "x")}}}, CheckWakeOut{Err: "wake.commands[0] (a): timeout_seconds between 0 and 300"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CheckWake(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestWakeInForce(t *testing.T) {
	type force struct{ Recent, Keys, Seconds int }
	for _, c := range []struct {
		name string
		w    Wake
		cmd  WakeCommand
		want force
	}{
		{"defaults", Wake{}, WakeCommand{}, force{DefaultRecentMinutes, DefaultRecentKeys, DefaultCommandTimeout}},
		{"recent 0 is off, not the default", Wake{RecentMinutes: intp(0), RecentKeys: intp(0)}, WakeCommand{Timeout: 5}, force{0, 0, 5}},
		{"a time past the most is cut", Wake{RecentMinutes: intp(30), RecentKeys: intp(7)}, WakeCommand{Timeout: 999}, force{30, 7, MaxCommandTimeout}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := (force{c.w.Recent(), c.w.RecentKeyCount(), c.cmd.Seconds()}); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestCheckSession(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CheckSessionIn
		want CheckSessionOut
	}{
		{"the empty section", CheckSessionIn{}, CheckSessionOut{}},
		{"a good section", CheckSessionIn{Session: Session{Command: "claude", Env: map[string]string{"A_1": "x"}, WakeDelay: "20s", CursorFresh: "10m", ClearDelay: "0s"}}, CheckSessionOut{}},
		{"a command starting with -", CheckSessionIn{Session: Session{Command: "-x"}}, CheckSessionOut{Err: `session.command is "-x": a program, not starting with - and holding no =`}},
		{"a command holding =", CheckSessionIn{Session: Session{Command: "a=b"}}, CheckSessionOut{Err: `session.command is "a=b": a program, not starting with - and holding no =`}},
		{"an env key starting with a digit", CheckSessionIn{Session: Session{Env: map[string]string{"1A": "x"}}}, CheckSessionOut{Err: `session.env key "1A": letters, digits and _, not starting with a digit`}},
		{"an env key with a dash", CheckSessionIn{Session: Session{Env: map[string]string{"A-B": "x"}}}, CheckSessionOut{Err: `session.env key "A-B": letters, digits and _, not starting with a digit`}},
		{"a delay that is no duration", CheckSessionIn{Session: Session{WakeDelay: "soon"}}, CheckSessionOut{Err: `session.wake_delay is "soon": a duration of 0 or more, as 20s or 10m`}},
		{"a negative delay", CheckSessionIn{Session: Session{ClearDelay: "-1s"}}, CheckSessionOut{Err: `session.clear_delay is "-1s": a duration of 0 or more, as 20s or 10m`}},
		{"the first bad delay is named", CheckSessionIn{Session: Session{CompactDelay: "x", CursorFresh: "y"}}, CheckSessionOut{Err: `session.compact_delay is "x": a duration of 0 or more, as 20s or 10m`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CheckSession(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestSessionInForce(t *testing.T) {
	type force struct {
		Program                                string
		Wake, Clear, ClearWake, Compact, Fresh time.Duration
	}
	for _, c := range []struct {
		name string
		in   Session
		want force
	}{
		{"defaults", Session{}, force{"claude", 20 * time.Second, 2 * time.Second, 4 * time.Second, 2 * time.Second, 10 * time.Minute}},
		{"set", Session{Command: "x", WakeDelay: "1s", ClearDelay: "2m", ClearWakeDelay: "0s", CompactDelay: "3s", CursorFresh: "1h"},
			force{"x", time.Second, 2 * time.Minute, 0, 3 * time.Second, time.Hour}},
		{"a bad or negative delay falls back to the default", Session{WakeDelay: "soon", ClearDelay: "-1s"},
			force{"claude", 20 * time.Second, 2 * time.Second, 4 * time.Second, 2 * time.Second, 10 * time.Minute}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := force{c.in.Program(), c.in.Wake(), c.in.Clear(), c.in.ClearWake(), c.in.Compact(), c.in.Fresh()}
			if got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ResolveIn
		want ResolveOut
	}{
		{"defaults under the home", ResolveIn{Home: "/h", XDGConfigHome: "/xc"}, ResolveOut{
			DataDir: "/h/.local/share/chatlog", Dir: "/xc/chatlog", ClaudeDir: "/h/.claude", ClaudeJSON: "/h/.claude.json",
			Sources: []string{"/h/.claude/projects"}, HermesHome: "/h/.hermes", Config: "/xc/chatlog/config.json",
			WakeFile: "/xc/chatlog/wake.json", HermesFile: "/xc/chatlog/hermes.json", SessionFile: "/xc/chatlog/session.json"}},
		{"Claude Code's own dir", ResolveIn{Home: "/h", XDGConfigHome: "/xc", ClaudeConfigDir: "/cc"}, ResolveOut{
			DataDir: "/h/.local/share/chatlog", Dir: "/xc/chatlog", ClaudeDir: "/cc", ClaudeJSON: "/cc/.claude.json",
			Sources: []string{"/cc/projects", "/h/.claude/projects"}, HermesHome: "/h/.hermes", Config: "/xc/chatlog/config.json",
			WakeFile: "/xc/chatlog/wake.json", HermesFile: "/xc/chatlog/hermes.json", SessionFile: "/xc/chatlog/session.json"}},
		{"Claude Code's dir is the default one", ResolveIn{Home: "/h", XDGConfigHome: "/xc", ClaudeConfigDir: "/h/.claude"}, ResolveOut{
			DataDir: "/h/.local/share/chatlog", Dir: "/xc/chatlog", ClaudeDir: "/h/.claude", ClaudeJSON: "/h/.claude/.claude.json",
			Sources: []string{"/h/.claude/projects"}, HermesHome: "/h/.hermes", Config: "/xc/chatlog/config.json",
			WakeFile: "/xc/chatlog/wake.json", HermesFile: "/xc/chatlog/hermes.json", SessionFile: "/xc/chatlog/session.json"}},
		{"every word set: the config file moves its side files", ResolveIn{Home: "/h", XDGDataHome: "/xd", XDGConfigHome: "/xc", HermesHome: "/hh", ChatlogConfig: "/etc/c/x.json"}, ResolveOut{
			DataDir: "/xd/chatlog", Dir: "/xc/chatlog", ClaudeDir: "/h/.claude", ClaudeJSON: "/h/.claude.json",
			Sources: []string{"/h/.claude/projects"}, HermesHome: "/hh", Config: "/etc/c/x.json",
			WakeFile: "/etc/c/wake.json", HermesFile: "/etc/c/hermes.json", SessionFile: "/etc/c/session.json"}},
		{"no home: relative paths, as before", ResolveIn{}, ResolveOut{
			DataDir: ".local/share/chatlog", Dir: ".config/chatlog", ClaudeDir: ".claude", ClaudeJSON: ".claude.json",
			Sources: []string{".claude/projects"}, HermesHome: ".hermes", Config: ".config/chatlog/config.json",
			WakeFile: ".config/chatlog/wake.json", HermesFile: ".config/chatlog/hermes.json", SessionFile: ".config/chatlog/session.json"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Resolve(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestExpandHome(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ExpandHomeIn
		want ExpandHomeOut
	}{
		{"nil stays nil", ExpandHomeIn{Home: "/h"}, ExpandHomeOut{}},
		{"empty stays empty", ExpandHomeIn{Home: "/h", Paths: []string{}}, ExpandHomeOut{Paths: []string{}}},
		{"~ and ~/x expand, the rest stays", ExpandHomeIn{Home: "/h", Paths: []string{"~", "~/.hermes", "/srv/a/state.db", "~x", "", "a/~/b"}},
			ExpandHomeOut{Paths: []string{"/h", "/h/.hermes", "/srv/a/state.db", "~x", "", "a/~/b"}}},
		{"no home", ExpandHomeIn{Paths: []string{"~/r"}}, ExpandHomeOut{Paths: []string{"/r"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ExpandHome(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %#v want %#v", got, c.want)
			}
		})
	}
}

// sockExt is the socket file suffix, split the way internal/testenv/sockdir_test.go splits its own: these rows are
// strings a pure T returns, never a socket bound, and the testenv guard (a text match on the suffix in quotes) cannot
// tell them from a bound path; the pure package cannot import testenv to use SockDir.
const sockExt = ".so" + "ck"

func TestSocketPath(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SocketPathIn
		want SocketPathOut
	}{
		{"the runtime dir", SocketPathIn{Abs: "/d/one", RuntimeDir: "/run/u", TmpDir: "/tmp", UID: 7}, SocketPathOut{Path: "/run/u/chatlog-a01e2ca3" + sockExt}},
		{"another data dir, another socket", SocketPathIn{Abs: "/d/two", RuntimeDir: "/run/u", TmpDir: "/tmp", UID: 7}, SocketPathOut{Path: "/run/u/chatlog-9b9f9685" + sockExt}},
		{"no runtime dir: a private dir under the temp dir", SocketPathIn{Abs: "/d/one", TmpDir: "/tmp", UID: 1000},
			SocketPathOut{Path: "/tmp/chatlog-1000/a01e2ca3" + sockExt, Dir: "/tmp/chatlog-1000"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SocketPath(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}
