// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/session"
)

// sessionDeps is what the session command reaches outside itself; a test passes fakes.
type sessionDeps struct {
	startServer func(*cli.Command)              // starts the chatlog server when the socket does not answer
	tmux        func(*cli.Command) session.Tmux // the tmux port, on the root's terminal
	getwd       func() (string, error)
	env         session.Env // TMUX is read through it
	readFile    func(string) ([]byte, error)
}

// sessionCmd is `chatlog session start|restore [--wake] [NAME] [-- CLAUDE_ARGS...]` (docs/session.md).
func sessionCmd(cfg config.File) *cli.Command {
	return sessionCmdWith(cfg, sessionDeps{startServer: startServer, getwd: os.Getwd, env: session.RealEnv, readFile: os.ReadFile,
		tmux: func(cmd *cli.Command) session.Tmux {
			r := cmd.Root()
			return session.Real{Stdin: r.Reader, Stdout: r.Writer, Stderr: r.ErrWriter}
		}})
}

func sessionCmdWith(cfg config.File, d sessionDeps) *cli.Command {
	sub := func(name string, restore bool, usage string) *cli.Command {
		return &cli.Command{
			Name: name, Usage: usage, ArgsUsage: "[--wake] [NAME] [-- CLAUDE_ARGS...]",
			// parsed by hand: the cli drops `--`, and without it `start -- ARG` and `start ARG` read the same
			SkipFlagParsing: true,
			Action: func(ctx context.Context, cmd *cli.Command) error {
				a, err := parseSessionArgs(cmd.Args().Slice())
				if err != nil {
					return cli.Exit("chatlog session: "+err.Error(), 2)
				}
				if a.help {
					return cli.ShowSubcommandHelp(cmd)
				}
				cwd, err := d.getwd()
				if err != nil {
					return err
				}
				plan, err := session.Plan(session.PlanIn{Name: a.name, Cwd: cwd, Restore: restore, Wake: a.wake,
					Inside: d.env("TMUX") != "", Extra: a.extra, Dir: session.Dir(dataDir(cmd)), ReadFile: d.readFile,
					Settings: cfg.Session})
				if err != nil {
					return cli.Exit("chatlog session: "+err.Error(), 2)
				}
				d.startServer(cmd)
				_, err = session.Start(session.StartIn{Plan: plan, Tmux: d.tmux(cmd), Out: cmd.Root().Writer})
				return err
			},
		}
	}
	return &cli.Command{
		Name:  "session",
		Usage: "start or restore a Claude Code session in a tmux session of its own name, so it can be found and resumed after a crash (docs/session.md)",
		Description: "NAME: " + session.NameRule + "; without it, this folder's name. " +
			"A tmux session NAME that runs is ended first, with everything in it. The program, its first arguments and its " +
			"environment come from session.json (default: plain claude); the arguments after -- follow the session's own. " +
			"--wake types the resume command into the session once it is up (session.json wake_delay, default 20s). " +
			"Starts the chatlog server when it does not answer. Global flags (--data-dir) go before `session`.",
		Commands: []*cli.Command{
			sub("start", false, "start a new session NAME (claude -n NAME) in tmux and attach to it (inside tmux: switch to it)"),
			sub("restore", true, "resume the session last recorded for NAME (claude --resume ID -n NAME); with no record, say so and start a new one"),
		},
	}
}

// sessionArgs is a start or restore command line.
type sessionArgs struct {
	wake, help bool
	name       string
	extra      []string
}

// parseSessionArgs reads `[--wake] [NAME] [--wake] [-- CLAUDE_ARGS...]`: before --, --wake and -h/--help are flags and
// any other word is the NAME (one at most; Plan refuses one that breaks the rule, a dash first included); after --,
// every word goes to claude.
func parseSessionArgs(args []string) (sessionArgs, error) {
	var a sessionArgs
	for i, w := range args {
		switch {
		case w == "--":
			a.extra = args[i+1:]
			return a, nil
		case w == "--wake":
			a.wake = true
		case w == "-h" || w == "--help":
			a.help = true
		case a.name != "":
			return a, errors.New("one NAME at most (" + a.name + ", then " + w + "); claude's arguments go after --")
		default:
			a.name = w
		}
	}
	return a, nil
}
