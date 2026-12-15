// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	id1 = "0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	id2 = "1c2d3e4f-5a6b-4c7d-8e9f-0a1b2c3d4e5f"
)

var t0 = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func TestValidName(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want bool
	}{
		{"letters", "work", true},
		{"digit first", "1a", true},
		{"underscore and dash", "a_b-c", true},
		{"64 long", strings.Repeat("a", 64), true},
		{"65 long", strings.Repeat("a", 65), false},
		{"empty", "", false},
		{"dash first", "-x", false},
		{"space", "a b", false},
		{"dot", "a.b", false},
		{"colon", "a:b", false},
		{"path", "../x", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ValidName(c.in); got != c.want {
				t.Fatalf("ValidName(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestValidID(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want bool
	}{
		{"uuid", id1, true},
		{"upper case", strings.ToUpper(id1), false},
		{"one char more", id1 + "0", false},
		{"empty", "", false},
		{"path", "../../x", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ValidID(c.in); got != c.want {
				t.Fatalf("ValidID(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestDefaultName(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want string
	}{
		{"last part", "/home/u/code/work", "work"},
		{"space made dash", "/home/u/code/my proj", "my-proj"},
		{"dot made dash", "/x/a.b", "a-b"},
		{"leading dot dropped", "/x/.dots", "dots"},
		{"root is claude", "/", "claude"},
		{"empty is claude", "", "claude"},
		{"nothing kept is claude", "/x/...", "claude"},
		{"cut to 64", "/x/" + strings.Repeat("a", 70), strings.Repeat("a", 64)},
		{"no slash", "plain", "plain"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := DefaultName(c.in); got != c.want {
				t.Fatalf("DefaultName(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestUsableName(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want string
	}{
		{"valid kept", "work", "work"},
		{"bad dropped", "my work", ""},
		{"dot dropped", "my.proj", ""},
		{"empty", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := UsableName(c.in); got != c.want {
				t.Fatalf("UsableName(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestPlanName(t *testing.T) {
	for _, c := range []struct {
		name    string
		in, cwd string
		want    string
		wantBad bool
	}{
		{"given", "work", "/w", "work", false},
		{"default from cwd", "", "/home/u/my proj", "my-proj", false},
		{"bad given", "a b", "/w", "", true},
		{"dot given", "a.b", "/w", "", true},
		{"dash first", "-x", "/w", "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := PlanName(c.in, c.cwd)
			if got != c.want || errors.Is(err, ErrBadName) != c.wantBad || (err != nil) != c.wantBad {
				t.Fatalf("PlanName(%q, %q) = %q, %v; want %q, bad %v", c.in, c.cwd, got, err, c.want, c.wantBad)
			}
			if c.wantBad && !strings.Contains(err.Error(), NameRule) {
				t.Fatalf("error %q lacks the rule", err)
			}
		})
	}
}

func TestPlan(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      PlanIn
		want    PlanOut
		wantErr bool
	}{
		{"plain start", PlanIn{Name: "work", Cwd: "/w", Program: "claude"}, PlanOut{Name: "work",
			New:    NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "-n", "work"}},
			Attach: AttachIn{Name: "work"}, Notes: []string{"work runs: claude -n work"}}, false},
		{"default name from the folder", PlanIn{Cwd: "/home/u/my proj", Program: "claude"}, PlanOut{Name: "my-proj",
			New:    NewIn{Name: "my-proj", Dir: "/home/u/my proj", Argv: []string{"claude", "-n", "my-proj"}},
			Attach: AttachIn{Name: "my-proj"}, Notes: []string{"my-proj runs: claude -n my-proj"}}, false},
		{"bad name", PlanIn{Name: "a b", Cwd: "/w", Program: "claude"}, PlanOut{}, true},
		{"start ignores the record", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Record: []byte(id1 + "\n"), HasRecord: true},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "-n", "work"}},
				Attach: AttachIn{Name: "work"}, Notes: []string{"work runs: claude -n work"}}, false},
		{"restore resumes the id", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Restore: true, Record: []byte(id1 + "\n"), HasRecord: true},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "--resume", id1, "-n", "work"}},
				Attach: AttachIn{Name: "work"}, Notes: []string{"work runs: claude --resume " + id1 + " -n work"}}, false},
		{"restore, record without newline", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Restore: true, Record: []byte(id1), HasRecord: true},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "--resume", id1, "-n", "work"}},
				Attach: AttachIn{Name: "work"}, Notes: []string{"work runs: claude --resume " + id1 + " -n work"}}, false},
		{"restore, no record", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Restore: true},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "-n", "work"}},
				Attach: AttachIn{Name: "work"},
				Notes:  []string{"no recorded session for work, starting a new one", "work runs: claude -n work"}}, false},
		{"restore, record not an id", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Restore: true, Record: []byte("not-an-id\n"), HasRecord: true},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "-n", "work"}},
				Attach: AttachIn{Name: "work"},
				Notes:  []string{"no recorded session for work, starting a new one", "work runs: claude -n work"}}, false},
		{"program, args, env and extra", PlanIn{Name: "work", Cwd: "/w", Program: "cl2", Args: []string{"--a"}, Env: map[string]string{"K": "v"},
			Extra: []string{"--model", "x y"}, Restore: true, Record: []byte(id1), HasRecord: true},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Env: map[string]string{"K": "v"},
				Argv: []string{"cl2", "--a", "--resume", id1, "-n", "work", "--model", "x y"}},
				Attach: AttachIn{Name: "work"}, Notes: []string{"work runs: cl2 --a --resume " + id1 + " -n work --model x y"}}, false},
		{"inside tmux switches", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Inside: true},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "-n", "work"}},
				Attach: AttachIn{Name: "work", Inside: true}, Notes: []string{"work runs: claude -n work"}}, false},
		{"wake types the resume command", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Wake: true, WakeDelay: 7 * time.Second, Resume: "/resume work", ResumeKey: "k/resume"},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "-n", "work"}},
				Wake:   TypeIn{Target: "=work:", Lines: []Line{{After: 7 * time.Second, Text: "/resume work"}}},
				Attach: AttachIn{Name: "work"}, Notes: []string{"work runs: claude -n work", "/resume work will be typed in 7s"}}, false},
		{"wake with no resume command", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Wake: true, ResumeKey: "k/resume"},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "-n", "work"}},
				Attach: AttachIn{Name: "work"}, Notes: []string{"work runs: claude -n work", "--wake types nothing: no resume command is set (k/resume)"}}, false},
		{"resume without wake is not typed", PlanIn{Name: "work", Cwd: "/w", Program: "claude", Resume: "/resume work"},
			PlanOut{Name: "work", New: NewIn{Name: "work", Dir: "/w", Argv: []string{"claude", "-n", "work"}},
				Attach: AttachIn{Name: "work"}, Notes: []string{"work runs: claude -n work"}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Plan(c.in)
			if (err != nil) != c.wantErr || (c.wantErr && !errors.Is(err, ErrBadName)) {
				t.Fatalf("err = %v, want error %v", err, c.wantErr)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestCheckType(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      TypeIn
		wantErr string
	}{
		{"ok", TypeIn{Target: "%7", Lines: []Line{{Text: "/clear"}}}, ""},
		{"no lines, no target", TypeIn{}, ""},
		{"no target", TypeIn{Lines: []Line{{Text: "/clear"}}}, "no target"},
		{"ends in semicolon", TypeIn{Target: "%7", Lines: []Line{{Text: "/clear;"}}}, "may not end in ;"},
		{"newline", TypeIn{Target: "%7", Lines: []Line{{Text: "a\nb"}}}, "line break"},
		{"carriage return", TypeIn{Target: "%7", Lines: []Line{{Text: "a\rb"}}}, "line break"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := CheckType(c.in)
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("got %v, want none", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Fatalf("got %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestTypeArgs(t *testing.T) {
	for _, c := range []struct {
		name string
		bin  string
		in   TypeIn
		want []string
	}{
		{"one line", "tmux", TypeIn{Target: "%7", Lines: []Line{{After: 2 * time.Second, Text: "/compact"}}},
			[]string{"-c", `sleep 2.000 && "$1" send-keys -t "$2" -l -- "$3" && "$1" send-keys -t "$2" Enter`, "sh", "tmux", "%7", "/compact"}},
		{"two lines, a text stays an argument", "/usr/bin/tmux", TypeIn{Target: "=work:", Lines: []Line{{After: 1500 * time.Millisecond, Text: "/clear"}, {After: 4 * time.Second, Text: "$(rm -rf /)"}}},
			[]string{"-c", `sleep 1.500 && "$1" send-keys -t "$2" -l -- "$3" && "$1" send-keys -t "$2" Enter && sleep 4.000 && "$1" send-keys -t "$2" -l -- "$4" && "$1" send-keys -t "$2" Enter`,
				"sh", "/usr/bin/tmux", "=work:", "/clear", "$(rm -rf /)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := TypeArgs(c.bin, c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestNoSession(t *testing.T) {
	for _, c := range []struct {
		name   string
		stderr string
		want   bool
	}{
		{"no session", "can't find session: work", true},
		{"no server", "no server running on /tmp/tmux-1/default", true},
		{"cannot connect", "error connecting to /tmp/tmux-1/default (No such file or directory)", true},
		{"another failure", "protocol version mismatch", false},
		{"empty", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := NoSession(c.stderr); got != c.want {
				t.Fatalf("NoSession(%q) = %v, want %v", c.stderr, got, c.want)
			}
		})
	}
}

func TestShellLine(t *testing.T) {
	for _, c := range []struct {
		name string
		argv []string
		env  map[string]string
		want string
	}{
		{"plain", []string{"claude", "-n", "work"}, nil, "exec claude -n work"},
		{"env in key order", []string{"cl2", "--x"}, map[string]string{"B": "2", "A": "1"}, "exec env A=1 B=2 cl2 --x"},
		{"space quoted", []string{"claude", "--model", "x y"}, nil, "exec claude --model 'x y'"},
		{"single quote escaped", []string{"a'b"}, nil, `exec 'a'\''b'`},
		{"empty word quoted", []string{"a", ""}, nil, "exec a ''"},
		{"env value quoted", []string{"p"}, map[string]string{"K": "a b"}, "exec env 'K=a b' p"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ShellLine(c.argv, c.env); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestRoute(t *testing.T) {
	start := `{"session_id":"` + id1 + `"}`
	for _, c := range []struct {
		name    string
		in      RouteIn
		want    RouteOut
		wantErr bool
	}{
		{"start", RouteIn{Event: "SessionStart", Input: []byte(start), Pane: "%7"}, RouteOut{Act: ActStart, SessionID: id1}, false},
		{"start, bad json", RouteIn{Event: "SessionStart", Input: []byte("{"), Pane: "%7"}, RouteOut{}, true},
		{"start, no id", RouteIn{Event: "SessionStart", Input: []byte("{}"), Pane: "%7"}, RouteOut{Act: ActStart}, false},
		{"precompact", RouteIn{Event: "PreCompact", Input: []byte("{"), Pane: "%42"}, RouteOut{Act: ActCompact}, false},
		{"stop", RouteIn{Event: "Stop", Pane: "%7"}, RouteOut{Act: ActStop}, false},
		{"other event", RouteIn{Event: "UserPromptSubmit", Pane: "%7"}, RouteOut{}, false},
		{"no pane", RouteIn{Event: "Stop"}, RouteOut{}, false},
		{"no pane, bad json is not read", RouteIn{Event: "SessionStart", Input: []byte("{")}, RouteOut{}, false},
		{"pane not an id", RouteIn{Event: "Stop", Pane: "7"}, RouteOut{}, false},
		{"pane with a suffix", RouteIn{Event: "Stop", Pane: "%7;x"}, RouteOut{}, false},
		{"pane too long", RouteIn{Event: "Stop", Pane: "%1234567890"}, RouteOut{}, false},
		{"sdk child", RouteIn{Event: "Stop", Pane: "%7", Entrypoint: "sdk-cli"}, RouteOut{}, false},
		{"interactive entrypoint", RouteIn{Event: "Stop", Pane: "%7", Entrypoint: "cli"}, RouteOut{Act: ActStop}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Route(c.in)
			if (err != nil) != c.wantErr || got != c.want {
				t.Fatalf("got %+v, %v; want %+v, error %v", got, err, c.want, c.wantErr)
			}
		})
	}
}

func TestRecord(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RecordIn
		want RecordOut
	}{
		{"recorded whole", RecordIn{Name: "work", ID: id1}, RecordOut{Write: true, Content: []byte(id1 + "\n")}},
		{"a new id replaces", RecordIn{Name: "work", ID: id2}, RecordOut{Write: true, Content: []byte(id2 + "\n")}},
		{"bad id", RecordIn{Name: "work", ID: "../../x"}, RecordOut{}},
		{"empty id", RecordIn{Name: "work"}, RecordOut{}},
		{"upper case id", RecordIn{Name: "work", ID: strings.ToUpper(id1)}, RecordOut{}},
		{"bad name", RecordIn{Name: "../x", ID: id1}, RecordOut{}},
		{"name with a space", RecordIn{Name: "a b", ID: id1}, RecordOut{}},
		{"empty name", RecordIn{ID: id1}, RecordOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Record(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPreCompact(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PreCompactIn
		want PreCompactOut
	}{
		{"clear then resume", PreCompactIn{Cmds: []string{"/clear", "/resume work"}, ClearDelay: 2 * time.Second, ClearWakeDelay: 4 * time.Second},
			PreCompactOut{Lines: []Line{{2 * time.Second, "/clear"}, {4 * time.Second, "/resume work"}}, Typed: "/clear and /resume work"}},
		{"clear alone", PreCompactIn{Cmds: []string{"/clear"}, ClearDelay: time.Second, ClearWakeDelay: 3 * time.Second},
			PreCompactOut{Lines: []Line{{time.Second, "/clear"}}, Typed: "/clear"}},
		{"no commands", PreCompactIn{}, PreCompactOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := PreCompact(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestStop(t *testing.T) {
	typed := func(d time.Duration) []Line { return []Line{{d, "/compact"}} }
	fresh := 10 * time.Minute
	for _, c := range []struct {
		name string
		in   StopIn
		want StopOut
	}{
		{"new marker", StopIn{Now: t0, ModTime: t0.Add(-time.Minute), Fresh: fresh, Delay: 2 * time.Second}, StopOut{Lines: typed(2 * time.Second)}},
		{"exactly fresh", StopIn{Now: t0, ModTime: t0.Add(-fresh), Fresh: fresh, Delay: 5 * time.Second}, StopOut{Lines: typed(5 * time.Second)}},
		{"a second older", StopIn{Now: t0, ModTime: t0.Add(-fresh - time.Second), Fresh: fresh, Delay: 2 * time.Second}, StopOut{Stale: true}},
		{"no clock never stale", StopIn{ModTime: t0, Fresh: fresh, Delay: 2 * time.Second}, StopOut{Lines: typed(2 * time.Second)}},
		{"marker in the future", StopIn{Now: t0, ModTime: t0.Add(time.Hour), Fresh: fresh, Delay: 2 * time.Second}, StopOut{Lines: typed(2 * time.Second)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.Compact = "/compact"
			if got := Stop(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestResolveName(t *testing.T) {
	for _, c := range []struct {
		name string
		in   NameIn
		want NameOut
	}{
		{"given", NameIn{Name: "work", Pane: "%7"}, NameOut{Name: "work"}},
		{"given, no pane", NameIn{Name: "work"}, NameOut{Name: "work"}},
		{"from the pane", NameIn{Pane: "%7"}, NameOut{AskTmux: true}},
		{"no name, no pane", NameIn{}, NameOut{Result: Result{2, "compact-now: not in tmux and no NAME: nothing would type /compact", true}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ResolveName(c.in); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPaneFailed(t *testing.T) {
	want := Result{2, "compact-now: no tmux session name for pane %9 (fake tmux: no pane %9): give NAME", true}
	if got := PaneFailed("%9", "fake tmux: no pane %9"); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCheckName(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want Result
	}{
		{"valid", "work", Result{}},
		{"path", "../x", Result{2, "compact-now: bad name '../x': " + NameRule, true}},
		{"dash first", "-x", Result{2, "compact-now: bad name '-x': " + NameRule, true}},
		{"space", "a b", Result{2, "compact-now: bad name 'a b': " + NameRule, true}},
		{"65 long", strings.Repeat("a", 65), Result{2, "compact-now: bad name '" + strings.Repeat("a", 65) + "': " + NameRule, true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CheckName(c.in); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestCursor(t *testing.T) {
	const refused = "compact-now: refused: pos/work was not written"
	fresh := 10 * time.Minute
	for _, c := range []struct {
		name string
		in   CursorIn
		want Result
	}{
		{"fresh", CursorIn{Refused: refused, Fresh: fresh, Now: t0, At: t0.Add(-time.Minute), Found: true}, Result{}},
		{"exactly fresh", CursorIn{Refused: refused, Fresh: fresh, Now: t0, At: t0.Add(-fresh), Found: true}, Result{}},
		{"a second too old", CursorIn{Refused: refused, Fresh: fresh, Now: t0, At: t0.Add(-fresh - time.Second), Found: true}, Result{1, refused, true}},
		{"a clock a minute ahead", CursorIn{Refused: refused, Fresh: fresh, Now: t0, At: t0.Add(time.Minute), Found: true}, Result{}},
		{"stamped too far ahead", CursorIn{Refused: refused, Fresh: fresh, Now: t0, At: t0.Add(fresh + time.Second), Found: true}, Result{1, refused, true}},
		{"not found", CursorIn{Refused: refused, Fresh: fresh, Now: t0, At: t0}, Result{1, refused, true}},
		{"read failed", CursorIn{Refused: refused, Fresh: fresh, Now: t0, At: t0, Found: true, ReadFailed: true, ReadErr: "socket says no"},
			Result{1, refused + " (the read failed: socket says no)", true}},
		{"short fresh", CursorIn{Refused: refused, Fresh: 30 * time.Second, Now: t0, At: t0.Add(-time.Minute), Found: true}, Result{1, refused, true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Cursor(c.in); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestMarkerFailed(t *testing.T) {
	want := Result{1, "compact-now: the marker of work is not written: disk full", true}
	if got := MarkerFailed("work", "disk full"); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// queuedText is the words of the text compact-queued, as the fixture of this test.
func queuedText(v map[string]string) string {
	return "compact-now: queued for " + v["name"] + ": when this turn ends, " + v["compact"] + " (with hooks.compact clear: " + v["typed"] + " instead)"
}

func TestQueued(t *testing.T) {
	for _, c := range []struct {
		name string
		cmds []string
		want Result
	}{
		{"clear alone", []string{"/clear"}, Result{0, "compact-now: queued for work: when this turn ends, /compact (with hooks.compact clear: /clear instead)", true}},
		{"clear and resume", []string{"/clear", "/resume work"}, Result{0, "compact-now: queued for work: when this turn ends, /compact (with hooks.compact clear: /clear and /resume work instead)", true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Queued(queuedText, "work", "/compact", c.cmds); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
