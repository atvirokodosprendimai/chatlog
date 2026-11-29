// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/kvtool"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

func kvCmd() *cli.Command { return kvCmdWith(time.Now) }

// kvCmdWith is kvCmd on a given clock: sweep judges staleness by it.
func kvCmdWith(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name:     "kv",
		Usage:    "keep the notes in order: autolink turns references inside values into links, sweep soft-deletes stale notes",
		Commands: []*cli.Command{kvAutolinkCmd(), kvSweepCmd(now)},
	}
}

func kvAutolinkCmd() *cli.Command {
	return &cli.Command{
		Name: "autolink", ArgsUsage: "[PREFIX...]",
		Usage: "link each note to what its value names: an existing key, chat:<id>, <alias>@<sha>; SUPERSEDED... makes (o supersedes k), else (k see_also o)",
		Description: fmt.Sprintf("Default prefixes: %v. Edges are written in batches of %d; a refused batch is reported and the others still go,\n"+
			"and the command then exits non-zero. An edge already there changes nothing.", kvtool.DefaultPrefixes, kvtool.LinkBatch),
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "dry", Usage: "print the counts and the first 15 edges; write nothing"},
			&cli.StringFlag{Name: "project", Usage: "default: the project of the current directory"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			p := cmd.String("project")
			if p == "" {
				cwd, err := os.Getwd()
				if err != nil {
					return fmt.Errorf("the working directory cannot be read (%v): name the project with --project", err)
				}
				p = project.Resolve(cwd, st).Key
			}
			out, err := kvtool.Autolink(ctx, kvtool.AutolinkIn{Store: st, Project: p, Prefixes: cmd.Args().Slice(), Dry: cmd.Bool("dry"), Out: cmd.Root().Writer})
			if err != nil {
				return err
			}
			if out.Failed > 0 {
				return fmt.Errorf("%d batch(es) refused: nothing of those was written", out.Failed)
			}
			return nil
		},
	}
}

func kvSweepCmd(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name:  "sweep",
		Usage: "soft-delete the stale notes (past their expiry, or a now/ waits/ task/ note older than 12 h) older than --min-age; kv_read with deleted still finds them",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "dry", Usage: "count them; delete nothing"},
			&cli.IntFlag{Name: "min-age", Value: 3, Usage: "days a stale note must be old to go"},
			&cli.StringFlag{Name: "project", Value: store.AllProjects, Usage: `one project, or "*" for every project`},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.NArg() > 0 {
				return fmt.Errorf("sweep takes no arguments, got %v", cmd.Args().Slice())
			}
			if cmd.Int("min-age") < 0 {
				return fmt.Errorf("--min-age: days, 0 or more")
			}
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			days := cmd.Int("min-age")
			if days < 0 || days > 36500 {
				return fmt.Errorf("--min-age is days, 0 to 36500")
			}
			out, err := kvtool.Sweep(ctx, kvtool.SweepIn{Store: st, Project: cmd.String("project"), MinAge: time.Duration(days) * 24 * time.Hour,
				Dry: cmd.Bool("dry"), Now: now()})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.Root().Writer, out.String())
			return err
		},
	}
}
