// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/chunk"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/helprun"
	"github.com/atvirokodosprendimai/chatlog/internal/hook"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/ingest"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/session"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

const (
	hookBudget = 3 * time.Second        // the whole hook; Claude Code's own timeout for it is set to 10 s by install
	hookBusy   = time.Second            // the longest a hook waits for the server's write lock
	hookSettle = 500 * time.Millisecond // the longest the forward asks the server for its directory's key, before the budget
	// hookHelpEnd is when, after the hook started, the first-use runs must be done: Claude Code kills the hook at 10 s
	// (install.HookTimeout); the runs get the earlier of this and helprun.Budget, so git, the forward and the help together end in time
	hookHelpEnd = 8 * time.Second
)

func openStore(cmd *cli.Command, busy time.Duration) (*store.Store, error) {
	return store.OpenWith(filepath.Join(dataDir(cmd), "chatlog.db"), busy)
}

// hookCmdIn is what the hook command is made with: the config (and why it was not read) and the outside it reads, as
// arguments so a test passes its own: the environment, the port that runs a first-use help (nil: helprun.Real with
// Env's PATH and HOME, this host's own) and the clock.
type hookCmdIn struct {
	Cfg    config.File
	CfgErr error
	Env    func(string) string
	Exec   helprun.Exec
	Now    func() time.Time
}

func hookCmd(hc hookCmdIn) *cli.Command {
	cfg, now := hc.Cfg, hc.Now
	if now == nil {
		now = time.Now
	}
	if hc.Env == nil {
		hc.Env = os.Getenv
	}
	return &cli.Command{
		Name: "hook", ArgsUsage: "EVENT",
		Usage:    "handle one Claude Code hook event, its JSON on stdin: sent to the server on the socket when one takes it (POST /hook, its store), else handled on this data dir's store; the first-use help it plans is run here, on this host with its own PATH and HOME; exits 0 (but PreCompact with hooks.compact clear inside tmux: 2, the reason on stderr), failures go to hooks.log (the server's for a forwarded event); `chatlog hook seen` prints a message's seen count",
		Commands: []*cli.Command{hookSeenCmd(hookSeenIn{})},
		Action: func(ctx context.Context, cmd *cli.Command) (retErr error) {
			start := now() // the hook-wide end of the first-use runs is counted from here (hookHelpEnd)
			dir, event := dataDir(cmd), cmd.Args().First()
			defer func() {
				if r := recover(); r != nil {
					hook.Log(dir, now(), "hook %s: panic: %v", event, r)
				}
			}()
			if hc.CfgErr != nil {
				hook.Log(dir, now(), "config ignored, defaults used: %v", hc.CfgErr)
			}
			// read whole, as hook.Run reads it, so the same bytes go to the server or to the local store
			in, rerr := io.ReadAll(io.LimitReader(cmd.Root().Reader, 64<<20))
			if rerr != nil {
				hook.Log(dir, now(), "hook %s: stdin: %v", event, rerr)
			}
			// the named-session part runs here, in the hook process, after the event is handled (forwarded or local):
			// only this process has the session's $TMUX_PANE (docs/session.md). It never changes what was printed;
			// PreCompact's block alone makes the hook exit 2, its reason on stderr.
			defer func() {
				out, err := session.Hook(session.HookIn{Event: event, Input: in, Env: session.RealEnv, Tmux: session.Real{},
					Dir: session.Dir(dir), Compact: cfg.Hooks.Compact, Settings: cfg.Session,
					Entrypoint: hc.Env("CLAUDE_CODE_ENTRYPOINT"), Now: now()})
				if err != nil {
					hook.Log(dir, now(), "hook %s: session: %v", event, err)
				}
				if out.Block {
					retErr = cli.Exit(out.Reason, 2)
				}
			}()
			// the project is named before the budget starts: git may take its own bound (project.gitWait), and a
			// forward that starts with a spent budget would reach no store at all
			var head struct {
				Cwd string `json:"cwd"`
			}
			forward := rerr == nil && bytes.HasPrefix(bytes.TrimSpace(in), []byte("{")) && json.Unmarshal(in, &head) == nil
			var id project.ID
			if forward {
				id = project.Resolve(head.Cwd, nil)
			}
			client := api.NewClient(socketPath(cmd))
			if forward { // the key the server's root cache holds for this root, the CLI's there; unchanged if the server does not answer
				client.Own = id.Key                                   // the hook's own default, on every request the client sends (the settle, the forward, the recall)
				sctx, scancel := context.WithTimeout(ctx, hookSettle) // its own bound: never spends the forward's budget
				id = client.ProjectOf(sctx, id)
				scancel()
				client.Own = id.Key
			}
			ctx, cancel := context.WithTimeout(ctx, hookBudget)
			defer cancel()
			out := cmd.Root().Writer
			exec := hc.Exec
			if exec == nil {
				exec = helprun.Real(helprun.Env{Path: hc.Env("PATH"), Home: hc.Env("HOME")})
			}
			// both paths print through the one client step: the first-use runs planned for the event are made here, on
			// the caller's host with its PATH and HOME, and merged into the answer (cmd/chatlog/hooksock_words.md)
			answer := func(ans []byte, runs []hookon.Run) {
				h, err := clientHelp(ctx, clientHelpIn{Out: ans, Runs: runs, Event: event, Exec: exec, Now: now,
					Home: hc.Env("HOME"), Dir: head.Cwd, Cap: cfg.Hooks.Max(), Until: start.Add(hookHelpEnd)})
				if err != nil {
					hook.Log(dir, now(), "hook %s: %v", event, err)
				}
				if len(h.Out) == 0 {
					return
				}
				if _, err := out.Write(h.Out); err != nil {
					hook.Log(dir, now(), "hook %s: %v", event, err)
				}
			}
			// the server that answers handles the event on its store; an input that is not a JSON object is left to the
			// local path, whose hook.RunAnswer logs it
			if forward {
				ans, err := client.Hook(ctx, api.HookRequest{Event: event, Input: in, Project: id.Key,
					KnowHook: hc.Env("CHATLOG_KNOW_HOOK"), Entrypoint: hc.Env("CLAUDE_CODE_ENTRYPOINT"), Agent: hc.Env("CHATLOG_AGENT")})
				switch {
				case err == nil:
					answer([]byte(ans.Out), runsOf(ans.FirstRuns))
					return nil
				case !errors.Is(err, api.ErrNoHookServer): // the server may have it: never a second record here
					hook.Log(dir, now(), "hook %s: forwarded, no answer: %v", event, err)
					return nil
				}
			}
			st, err := openStore(cmd, hookBusy)
			if err != nil {
				hook.Log(dir, now(), "hook %s: %v", event, err)
				return nil
			}
			defer st.Close()
			// the notes' search by meaning needs the server's embedder; a server that is not running is not started for a hook
			recall := func(ctx context.Context, project, q string, limit int) ([]search.KVHit, error) {
				return client.KVSearch(ctx, api.KVSearchRequest{Project: project, Query: q, Limit: limit, Uses: hook.RecallAsksUses(ctx)})
			}
			// the pushed notes: a session without a channel (claude -p) hears new global notes at its next prompt
			d := hookDeps(hookDepsIn{Dir: dir, Store: st, Config: cfg, Recall: recall,
				KnowHook: hc.Env("CHATLOG_KNOW_HOOK"), Entrypoint: hc.Env("CLAUDE_CODE_ENTRYPOINT"), Agent: hc.Env("CHATLOG_AGENT")})
			a, err := hook.RunAnswer(ctx, event, bytes.NewReader(in), d)
			if err != nil {
				hook.Log(dir, now(), "hook %s: %v", event, err)
			}
			answer(a.Out, a.Runs)
			return nil
		},
	}
}

func ingestCmd(cfg config.File) *cli.Command {
	return &cli.Command{
		Name: "ingest", ArgsUsage: "[FILE...]",
		Usage: "read transcripts into the history once, from where each was left: --all for every source; safe to repeat, no socket needed",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "all", Usage: "every transcript of the sources"},
			sourceFlag(cfg),
			hermesFlag(cfg),
			&cli.StringFlag{Name: "since", Value: cfg.Since, Usage: "exchanges older than this are not indexed (YYYY-MM-DD); empty: all"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			files := cmd.Args().Slice()
			if cmd.Bool("all") == (len(files) > 0) {
				return fmt.Errorf("give --all or files, one of the two")
			}
			since, err := search.ParseSince(cmd.String("since"))
			if err != nil {
				return err
			}
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			in := &ingest.Ingester{Store: st, Sources: cmd.StringSlice("source"), Since: since, Limit: chunk.DefaultLimit}
			if cmd.Bool("all") { // Hermes's state.db has no file of its own to name: --all reads it
				in.Hermes = cmd.StringSlice("hermes")
				if files, err = in.Files(); err != nil {
					return err
				}
			}
			before, err := st.Stats(ctx)
			if err != nil {
				return err
			}
			start := time.Now()
			for _, f := range files {
				if err := in.File(ctx, f); err != nil {
					return fmt.Errorf("%s: %w", f, err)
				}
			}
			herr := in.HermesScan(ctx) // a Hermes file locked now is said, after the transcripts are in
			s, err := st.Stats(ctx)
			if err != nil {
				return err
			}
			hermesNote := "" // the line as it was for whoever reads no Hermes
			if n := len(in.HermesDBs()); n > 0 {
				hermesNote = fmt.Sprintf(" and %d Hermes files", n)
			}
			fmt.Printf("%d files%s read in %v: %d new exchanges; the history holds %d exchanges of %d sessions\n",
				len(files), hermesNote, time.Since(start).Round(time.Millisecond), s.Chunks-before.Chunks, s.Chunks, s.Sessions)
			return herr
		},
	}
}

func eventsCmd() *cli.Command {
	return &cli.Command{
		Name: "events", Usage: "the latest hook records (prompts, tool calls, session boundaries) as JSON lines, oldest first; no socket needed",
		Flags: []cli.Flag{&cli.IntFlag{Name: "limit", Value: 20}, &cli.StringFlag{Name: "session", Usage: "only this session's"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			evs, err := st.Events(ctx, cmd.String("session"), cmd.Int("limit"))
			if err != nil {
				return err
			}
			enc := json.NewEncoder(os.Stdout)
			for _, e := range evs {
				if err := enc.Encode(e); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
