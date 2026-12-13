// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/helprun"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// fixedNow is the clock of these tests: one instant, never the real one.
func fixedNow() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

// farNow is a fixed clock far ahead, for a run through helprun.Real, which cuts at its deadline by the wall clock: the
// cut stays out of reach without the test reading the real clock (the script it runs ends at once).
func farNow() time.Time { return time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC) }

// envOf is an environment holding only m.
func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// fakeExec answers each program by its argv[0] and records what it was asked to run.
type fakeExec struct {
	out   map[string]helprun.ExecOut
	calls []helprun.ExecIn
}

func (f *fakeExec) exec(_ context.Context, in helprun.ExecIn) helprun.ExecOut {
	f.calls = append(f.calls, in)
	return f.out[in.Argv[0]]
}

// helpLine is the one line Claude Code reads for a PreToolUse whose context is text, as json.Encoder writes it.
func helpLine(t *testing.T, text string) string {
	t.Helper()
	b, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	return `{"hookSpecificOutput":{"additionalContext":` + string(b) + `,"hookEventName":"PreToolUse"}}` + "\n"
}

// preInput is one PreToolUse of Bash running command, as Claude Code writes it.
func preInput(t *testing.T, session, cwd, command string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"session_id": session, "hook_event_name": "PreToolUse", "cwd": cwd, "tool_name": "Bash",
		"tool_use_id": "u1", "tool_input": map[string]string{"command": command}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The client step: the answer and its runs in, what is printed out. No runs leaves the answer byte for byte and runs
// nothing; runs are made through the port, in the event's cwd, and their text joins the answer's own context.
func TestClientHelpMergesTheRunsIntoWhatIsPrinted(t *testing.T) {
	help := []hookon.Run{{Tool: "zt", Argv: [][]string{{"zt", "--help"}}}}
	usage := map[string]helprun.ExecOut{"zt": {Output: "zt usage\n"}}
	head := "first use of zt in this session: zt --help"
	for _, c := range []struct {
		name  string
		out   string
		runs  []hookon.Run
		exec  map[string]helprun.ExecOut
		want  string
		calls int
	}{
		{name: "no runs: byte for byte, nothing run", out: "{\"x\": 1}  \n", exec: usage, want: "{\"x\": 1}  \n"},
		{name: "no runs, nothing printed: nothing", exec: usage, want: ""},
		{name: "runs, nothing printed: one line with the help", runs: help, exec: usage, want: helpLine(t, head+"\nzt usage"), calls: 1},
		{name: "runs and a note's context: the note, then the help", out: helpLine(t, "note says hi"), runs: help, exec: usage,
			want: helpLine(t, "note says hi\n"+head+"\nzt usage"), calls: 1},
		{name: "a plan's NotRun is kept, nothing run", runs: []hookon.Run{{Tool: "zt", Argv: [][]string{{"zt", "--help"}}, NotRun: "deadline"}},
			exec: usage, want: helpLine(t, head+": not run (deadline)")},
		{name: "not found on this host", runs: help, exec: map[string]helprun.ExecOut{"zt": {NotFound: true}}, want: helpLine(t, head+": not found"), calls: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeExec{out: c.exec}
			got, err := clientHelp(context.Background(), clientHelpIn{Out: []byte(c.out), Runs: c.runs, Exec: f.exec, Now: fixedNow,
				Home: "/h", Dir: "/w", Cap: config.DefaultMaxField})
			if err != nil || string(got.Out) != c.want {
				t.Fatalf("printed %q, %v\nwant    %q", got.Out, err, c.want)
			}
			if len(f.calls) != c.calls {
				t.Fatalf("ran %d programs, want %d: %+v", len(f.calls), c.calls, f.calls)
			}
			for _, in := range f.calls {
				if in.Dir != "/w" || !in.Deadline.Equal(fixedNow().Add(helprun.Budget)) {
					t.Fatalf("ran %+v, want in the event's cwd /w under the one deadline", in)
				}
			}
		})
	}
}

// An older server answers {"out": ...} with no first_runs: the client prints out byte for byte and runs nothing. The
// other way round, an older client that ignores first_runs, is internal/api TestHookAnswerFirstRunsIgnoredByAnOlderClient.
func TestHookAnOlderServersAnswerIsPrintedAsIs(t *testing.T) {
	sock, cwd := hookSock(t), t.TempDir()
	old := helpLine(t, "first use of zzhelp in this session: zzhelp --help\nthe help the old server ran <itself> & said")
	body, err := json.Marshal(map[string]string{"out": old})
	if err != nil {
		t.Fatal(err)
	}
	serveHookSock(t, sock, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != api.HookPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write(body); err != nil {
			t.Error(err)
		}
	}))
	never := func(_ context.Context, in helprun.ExecIn) helprun.ExecOut {
		t.Errorf("ran %v: an answer with no first_runs runs nothing", in.Argv)
		return helprun.ExecOut{}
	}
	got := runHookAs(context.Background(), t, hookRun{Dir: t.TempDir(), Sock: sock, Event: "PreToolUse",
		Input: preInput(t, "old-s1", cwd, "zzhelp run"), Cmd: hookCmdIn{Env: envOf(nil), Exec: never, Now: fixedNow}})
	if got != old {
		t.Fatalf("printed %q\nwant    %q", got, old)
	}
}

// End to end, offline: the server's POST /hook (serveHook on a scratch store, the role first_tools on with a made-up
// tool) plans the first use, and the client runs it through helprun.Real with the PATH it was given, not the process's.
// The test binary's own PATH never holds bin, so the help found proves the run used the caller's PATH.
func TestHookFirstUseHelpRunsWithTheCallersPath(t *testing.T) {
	ctx := context.Background()
	dir, st := ownStore(t)
	t.Cleanup(func() { st.Close() })
	if _, err := st.KVWritePlan(ctx, store.KVPlan{Project: store.GlobalProject,
		Set:  map[string]string{"system/first_tools": "zt/", "zt/zzhelp": "zzhelp"},
		Body: map[string]string{"zt/zzhelp": "zzhelp --help"}}); err != nil {
		t.Fatal(err)
	}
	svc := &search.Service{Store: st}
	served := serveHookIn{Dir: dir, Svc: svc, Sources: []string{t.TempDir()}}
	sock := hookSock(t)
	serveHookSock(t, sock, api.Serve(api.ServeIn{Svc: svc, Hook: func(ctx context.Context, r api.HookRequest) (api.HookAnswer, error) {
		return serveHook(ctx, served, r)
	}}))
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "zzhelp"), []byte("#!/bin/sh\necho zzhelp usage\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cwd, head := t.TempDir(), "first use of zzhelp in this session: zzhelp --help"
	for _, c := range []struct{ name, session, path, want string }{
		{"the caller's PATH holds it: its help", "e2e-a", bin, head + "\nzzhelp usage"},
		{"the caller's PATH lacks it: not found", "e2e-b", t.TempDir(), head + ": not found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := runHookAs(ctx, t, hookRun{Dir: t.TempDir(), Sock: sock, Event: "PreToolUse", Input: preInput(t, c.session, cwd, "zzhelp run"),
				Cmd: hookCmdIn{Env: envOf(map[string]string{"PATH": c.path, "HOME": cwd}), Now: farNow}})
			if want := helpLine(t, c.want); got != want {
				t.Fatalf("printed %q\nwant    %q", got, want)
			}
		})
	}
}

// The forward may have spent the hook's ctx: the runs are made anyway, under their own bound, and a panic in the step
// prints the answer without the help.
func TestClientHelpOutlivesASpentContextAndAPanic(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var live bool
	exec := func(c context.Context, in helprun.ExecIn) helprun.ExecOut {
		live = c.Err() == nil
		return helprun.ExecOut{Output: "zt usage"}
	}
	help := []hookon.Run{{Tool: "zt", Argv: [][]string{{"zt", "--help"}}}}
	got, err := clientHelp(ctx, clientHelpIn{Runs: help, Exec: exec, Now: fixedNow, Cap: config.DefaultMaxField})
	if err != nil || !live || string(got.Out) != helpLine(t, "first use of zt in this session: zt --help\nzt usage") {
		t.Fatalf("printed %q, %v, ran with a live ctx %v", got.Out, err, live)
	}
	boom := func(context.Context, helprun.ExecIn) helprun.ExecOut { panic("boom") }
	ans := helpLine(t, "note says hi")
	got, err = clientHelp(context.Background(), clientHelpIn{Out: []byte(ans), Runs: help, Exec: boom, Now: fixedNow})
	if err == nil || string(got.Out) != ans {
		t.Fatalf("printed %q, %v; want the answer as it was and an error", got.Out, err)
	}
}
