// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/kvtool"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

func kvCmd() *cli.Command { return kvCmdWith(time.Now) }

// kvCmdWith is kvCmd on a given clock: sweep judges staleness by it.
func kvCmdWith(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name:     "kv",
		Usage:    "keep the notes in order: autolink turns references inside values into links, sweep soft-deletes stale notes",
		Commands: []*cli.Command{kvAutolinkCmd(now), kvSweepCmd(now)},
	}
}

func kvAutolinkCmd(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name: "autolink", ArgsUsage: "[PREFIX...]",
		Usage: "link each note to what its value names: an existing key, chat:<id>, <alias>@<sha>; SUPERSEDED... makes (o supersedes k), else (k see_also o)",
		Description: fmt.Sprintf("Default prefixes: %v. Edges are written in batches of %d; a refused batch is reported and the others still go,\n"+
			"and the command then exits non-zero. An edge already there changes nothing.\n\n"+
			"--similar links by meaning instead: each note under the prefixes (default %v) with fewer than --min-links links\n"+
			"(out and in) gets (note see_also neighbour) to its --k nearest notes by the head vectors the server already stored\n"+
			"(no embedder call), with cosine >= --min-score. A neighbour is never the note itself, a %v note, or\n"+
			"one already linked to it either way; a pair is written once; a note with no vector yet is counted as no_vector.\n"+
			"The link counts are those before the run: run it again and a note still under --min-links gets its next nearest.\n"+
			"Run it with --dry first: it prints the scores in steps of 0.05 and the first 30 pairs with both heads, to pick\n"+
			"--min-score from; a write without --min-score is refused.",
			kvtool.DefaultPrefixes, kvtool.LinkBatch, kvtool.SimilarPrefixes, kvtool.SimilarNever),
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "dry", Usage: "print the counts and the first 15 edges (with --similar: the scores and the first 30 pairs); write nothing"},
			&cli.StringFlag{Name: "project", Usage: "default: the project of the current directory"},
			&cli.BoolFlag{Name: "similar", Usage: "link each under-linked note to its nearest notes by the stored head vectors"},
			&cli.IntFlag{Name: "min-links", Value: kvtool.SimilarMinLinks, Usage: "with --similar: a note with fewer links than this is linked"},
			&cli.IntFlag{Name: "k", Value: kvtool.SimilarK, Usage: "with --similar: neighbours per note"},
			&cli.FloatFlag{Name: "min-score", Usage: "with --similar: the least cosine a neighbour has; required to write"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			similar := cmd.Bool("similar")
			for _, f := range []string{"min-links", "k", "min-score"} {
				if cmd.IsSet(f) && !similar {
					return fmt.Errorf("--%s goes with --similar", f)
				}
			}
			if similar {
				switch {
				case cmd.Int("min-links") < 1:
					return fmt.Errorf("--min-links: 1 or more")
				case cmd.Int("k") < 1:
					return fmt.Errorf("--k: 1 or more")
				case !(cmd.Float("min-score") >= -1 && cmd.Float("min-score") <= 1): // NaN too
					return fmt.Errorf("--min-score is a cosine, -1 to 1")
				case !cmd.IsSet("min-score") && !cmd.Bool("dry"):
					return fmt.Errorf("--similar writes only with --min-score: run it with --dry first and pick the score from what it prints")
				}
			}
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
			failed := 0
			progress := cmd.Root().ErrWriter // a line every few seconds, so a long run is never silent
			if progress == nil {
				progress = os.Stderr
			}
			if similar {
				vecs, err := vector.OpenRead(filepath.Join(dataDir(cmd), "kv-vectors"))
				if err != nil {
					return err
				}
				out, err := kvtool.Similar(ctx, kvtool.SimilarIn{Store: st, Vectors: vecs, Project: p, Prefixes: cmd.Args().Slice(),
					MinLinks: int(cmd.Int("min-links")), K: int(cmd.Int("k")), MinScore: cmd.Float("min-score"), Dry: cmd.Bool("dry"),
					Out: cmd.Root().Writer, Progress: progress, Now: now, Workers: runtime.NumCPU()})
				if err != nil {
					return err
				}
				failed = out.Failed
			} else {
				out, err := kvtool.Autolink(ctx, kvtool.AutolinkIn{Store: st, Project: p, Prefixes: cmd.Args().Slice(), Dry: cmd.Bool("dry"),
					Out: cmd.Root().Writer, Progress: progress, Now: now})
				if err != nil {
					return err
				}
				failed = out.Failed
			}
			if failed > 0 {
				return fmt.Errorf("%d batch(es) refused: nothing of those was written", failed)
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
