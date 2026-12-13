// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/kvtool"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

func kvCmd() *cli.Command { return kvCmdWith(time.Now) }

// kvCmdWith is kvCmd on a given clock: sweep judges staleness by it.
func kvCmdWith(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name:     "kv",
		Usage:    "keep the notes in order: link writes one edge (with who stated it), autolink turns references inside values into links, sweep soft-deletes stale notes; inc, dec and get count; lock and unlock make a prefix append-only and back; dump prints notes as lines `chatlog call` replays",
		Commands: []*cli.Command{kvLinkCmd(), kvAutolinkCmd(now), kvSweepCmd(now), kvIncCmd("inc"), kvIncCmd("dec"), kvGetCmd(), kvLockCmd("lock"), kvLockCmd("unlock"), kvDumpCmd()},
	}
}

func kvAutolinkCmd(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name: "autolink", ArgsUsage: "[PREFIX...]",
		Usage: "link each note to what its value names (keys, supersedes wording, repeat-word classes, chat:<id>, <alias>@<sha>, path.ext:N, URLs) and to its family, every edge by=src; --undo takes a run back; --dangling lists edges to missing keys",
		Description: "Default prefixes: the autolink role (system/autolink; none until set). The rules (docs/kv-linkgen.md): a named existing key gives (k see_also o); a value that\n" +
			"starts with the superseded word (system/superseded_word) gives (o supersedes k); 'supersedes X' or 'replaces X' gives\n" +
			"(k supersedes X), 'superseded by X' gives (X supersedes k); a value holding the repeat word (system/repeat_word) links\n" +
			"the keys it names to each other; chat:<id> gives (k decided_by chat:<id>); <alias>@<sha> gives (k see_also it); keys\n" +
			"of one folder whose key stripped of the stem_suffix pattern (system/stem_suffix) is one stem are a\n" +
			"family: each older one gets (k see_also newest); a file line path.ext:N[-M] and an http(s) URL give (k see_also it).\n" +
			"Every edge it writes says by=src (read from a pointer); --similar edges say by=me. Never an edge to a note under the\n" +
			"link_never role (system/link_never), to itself, to a key not read, or for a pair already linked either way; one edge\n" +
			"per pair, the strongest. A second run finds nothing new.\n" +
			"All new edges go in one transaction (all or nothing; a refusal exits non-zero); --undo-file FILE keeps them as JSON\n" +
			"lines, written before the edges, and --undo FILE deletes exactly those, in one transaction. A run expects to be the\n" +
			"only writer of links while it runs.\n\n" +
			"--dangling prints a plan: every edge read from a live key whose subject is no live key or whose object reads as a\n" +
			"key (its first segment is a live key's) and is none, with its fix: repoint global/X to X, or a missing key to the\n" +
			"newest live member of its family; else delete. Filter the plan, then --apply PLAN writes it in one transaction.\n\n" +
			"--similar links by meaning instead: each note under the prefixes (default: the autolink prefixes less the link_never\n" +
			"ones) with fewer than --min-links links (out and in) gets (note see_also neighbour) to its --k nearest notes by the\n" +
			"head vectors the server already stored (no embedder call), with cosine >= --min-score. A neighbour is never the note\n" +
			"itself, a link_never note, or one already linked to it either way; a pair is written once; a note with no vector yet\n" +
			"is counted as no_vector.\n" +
			"The link counts are those before the run: run it again and a note still under --min-links gets its next nearest.\n" +
			"Run it with --dry first: it prints the scores in steps of 0.05, then the pairs at --min-score or above (0 when not\n" +
			"given), highest score first, with both heads: the 30 highest, every one with --all. --clusters also groups those pairs\n" +
			"into connected components (a-b and b-c are one cluster), biggest first, each with its keys and heads. Pick\n" +
			"--min-score from what it prints; a write without --min-score is refused.",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "dry", Usage: "print the counts and the first 20 edges (with --similar: the scores and the 30 highest pairs at --min-score); write nothing"},
			&cli.BoolFlag{Name: "all", Usage: "with --dry: print every edge found, not the first 20 (with --similar: every pair at --min-score, not the 30 highest)"},
			&cli.StringFlag{Name: "undo-file", Usage: "write each new edge to this new file as a JSON line {s,p,o,rule}, for --undo; refused when the file exists"},
			&cli.StringFlag{Name: "undo", Usage: "delete exactly the edges an earlier run wrote to this undo file, in one transaction (with --dry: count them)"},
			&cli.BoolFlag{Name: "dangling", Usage: "print a plan: each edge with an end that is no live key and its fix (repoint or delete); writes nothing"},
			&cli.StringFlag{Name: "apply", Usage: "write a plan --dangling printed (filtered by hand as you like), in one transaction"},
			&cli.StringFlag{Name: "project", Usage: projectUsage + "; default: the project of the current directory"},
			&cli.StringFlag{Name: "from", Usage: "read the notes from a kv_read answer saved to FILE (prefixes [\"\"], follow 1), not the store: with --dry or --dangling"},
			&cli.BoolFlag{Name: "similar", Usage: "link each under-linked note to its nearest notes by the stored head vectors"},
			&cli.IntFlag{Name: "min-links", Value: kvtool.SimilarMinLinks, Usage: "with --similar: a note with fewer links than this is linked"},
			&cli.IntFlag{Name: "k", Value: kvtool.SimilarK, Usage: "with --similar: neighbours per note"},
			&cli.FloatFlag{Name: "min-score", Usage: "with --similar: the least cosine a neighbour has; required to write"},
			&cli.BoolFlag{Name: "clusters", Usage: "with --similar --dry: group the pairs at --min-score into connected components, biggest first"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			similar, undo, dangling, apply := cmd.Bool("similar"), cmd.IsSet("undo"), cmd.Bool("dangling"), cmd.IsSet("apply")
			for _, f := range []string{"min-links", "k", "min-score", "clusters"} {
				if cmd.IsSet(f) && !similar {
					return fmt.Errorf("--%s goes with --similar", f)
				}
			}
			modes := 0
			for _, on := range []bool{similar, undo, dangling, apply} {
				if on {
					modes++
				}
			}
			switch {
			case modes > 1:
				return fmt.Errorf("--similar, --undo, --dangling and --apply are four runs: one at a time")
			case cmd.Bool("all") && !cmd.Bool("dry"):
				return fmt.Errorf("--all goes with --dry")
			case cmd.IsSet("undo-file") && modes > 0:
				return fmt.Errorf("--undo-file goes with the plain autolink run")
			case cmd.IsSet("undo-file") && cmd.Bool("dry"):
				return fmt.Errorf("--undo-file goes with a run that writes; --dry writes nothing")
			case apply && cmd.Bool("dry"):
				return fmt.Errorf("--apply writes; --dry writes nothing: print the plan with --dangling instead")
			case (undo || apply) && cmd.String("undo")+cmd.String("apply") == "":
				return fmt.Errorf("--undo and --apply name a file")
			case cmd.IsSet("undo-file") && cmd.String("undo-file") == "":
				return fmt.Errorf("--undo-file names a file")
			case (undo || dangling || apply) && cmd.NArg() > 0:
				return fmt.Errorf("--undo, --dangling and --apply take no prefixes, got %v", cmd.Args().Slice())
			}
			if similar {
				switch {
				case cmd.Int("min-links") < 1:
					return fmt.Errorf("--min-links: 1 or more")
				case cmd.Int("k") < 1:
					return fmt.Errorf("--k: 1 or more")
				case cmd.Bool("clusters") && !cmd.Bool("dry"):
					return fmt.Errorf("--clusters goes with --dry: it prints, it writes nothing")
				case !(cmd.Float("min-score") >= -1 && cmd.Float("min-score") <= 1): // NaN too
					return fmt.Errorf("--min-score is a cosine, -1 to 1")
				case !cmd.IsSet("min-score") && !cmd.Bool("dry"):
					return fmt.Errorf("--similar writes only with --min-score: run it with --dry first and pick the score from what it prints")
				}
			}
			if from := cmd.String("from"); from != "" {
				if similar || undo || apply || cmd.IsSet("undo-file") || !(cmd.Bool("dry") || dangling) {
					return fmt.Errorf("--from reads an export and writes nothing: with --dry or --dangling")
				}
				f, err := os.Open(from)
				if err != nil {
					return err
				}
				defer f.Close()
				ex, err := kvtool.ReadExport(f)
				if err != nil {
					return fmt.Errorf("--from %s: not a kv_read answer (a JSON array of notes): %w", from, err)
				}
				roles := cliRoles(ctx, cmd)
				if dangling {
					_, err = kvtool.Dangling(ctx, kvtool.DanglingIn{Store: ex, Out: cmd.Root().Writer, Roles: roles})
					return err
				}
				hint(cmd.Root().ErrWriter, autolinkHint(cmd.Args().Slice(), roles))
				_, err = kvtool.Autolink(ctx, kvtool.AutolinkIn{Store: ex, Prefixes: cmd.Args().Slice(), Dry: true, All: cmd.Bool("all"), Out: cmd.Root().Writer, Roles: roles})
				return err
			}
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			roles := storeRoles(ctx, st, os.Stderr)
			p := projectFlag(cmd)
			cwd, err := os.Getwd()
			if err != nil && p == "" {
				return fmt.Errorf("the working directory cannot be read (%v): name the project with --project", err)
			}
			ctx, own := cwdOwn(ctx, st, cwd) // a relative --project is read from the cwd's root, as through the server
			if p == "" {
				p = own // the command's own default: the one project an unknown word may be born as
			}
			failed := 0
			progress := cmd.Root().ErrWriter // a line every few seconds, so a long run is never silent
			if progress == nil {
				progress = os.Stderr
			}
			switch {
			case undo:
				f, err := os.Open(cmd.String("undo"))
				if err != nil {
					return err
				}
				defer f.Close()
				_, err = kvtool.Undo(ctx, kvtool.UndoIn{Store: st, Project: p, From: f, Dry: cmd.Bool("dry"), Out: cmd.Root().Writer})
				return err
			case apply:
				f, err := os.Open(cmd.String("apply"))
				if err != nil {
					return err
				}
				defer f.Close()
				_, err = kvtool.ApplyDangling(ctx, kvtool.ApplyDanglingIn{Store: st, Project: p, Plan: f, Out: cmd.Root().Writer})
				return err
			case dangling:
				_, err := kvtool.Dangling(ctx, kvtool.DanglingIn{Store: st, Project: p, Out: cmd.Root().Writer, Roles: roles})
				return err
			case similar:
				// the notes' vectors as the server loads them: the committed rows of chunks (over the older chromem
				// directory until doctor --fix recorded it copied), read beside a running server, nothing written
				legacy := legacyDir(dataDir(cmd), store.ChunkKV)
				loaded, err := vector.Load(ctx, vector.LoadIn{Rows: st, Kind: store.ChunkKV, Legacy: legacy})
				if err != nil {
					return fmt.Errorf("loading the kv vectors: %w", err)
				}
				if loaded.Index.Count() == 0 {
					return fmt.Errorf("no vectors at %s or in the chunks table yet: the server writes them as it embeds", legacy)
				}
				vecs := loaded.Index
				out, err := kvtool.Similar(ctx, kvtool.SimilarIn{Store: st, Vectors: vecs, Project: p, Prefixes: cmd.Args().Slice(),
					MinLinks: int(cmd.Int("min-links")), K: int(cmd.Int("k")), MinScore: cmd.Float("min-score"), Dry: cmd.Bool("dry"),
					All: cmd.Bool("all"), Clusters: cmd.Bool("clusters"),
					Out: cmd.Root().Writer, Progress: progress, Now: now, Workers: runtime.NumCPU(), Roles: roles})
				if err != nil {
					return err
				}
				failed = out.Failed
			default:
				in := kvtool.AutolinkIn{Store: st, Project: p, Prefixes: cmd.Args().Slice(), Dry: cmd.Bool("dry"), All: cmd.Bool("all"),
					Out: cmd.Root().Writer, Progress: progress, Now: now, Roles: roles}
				var lf *lazyFile
				if path := cmd.String("undo-file"); path != "" {
					if _, err := os.Stat(path); err == nil {
						return fmt.Errorf("--undo-file %s exists: it holds an earlier run's edges; name a new file", path)
					}
					lf = &lazyFile{path: path}
					in.Undo = lf
				}
				hint(progress, autolinkHint(cmd.Args().Slice(), roles))
				out, err := kvtool.Autolink(ctx, in)
				if lf != nil {
					if cerr := lf.Close(); cerr != nil && err == nil {
						err = fmt.Errorf("--undo-file %s: %w", lf.path, cerr)
					}
				}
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

// lazyFile creates its file (never over an existing one) at the first write, so a run that writes nothing leaves no file.
type lazyFile struct {
	path string
	f    *os.File
}

func (l *lazyFile) Write(p []byte) (int, error) {
	if l.f == nil {
		f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return 0, err
		}
		l.f = f
	}
	return l.f.Write(p)
}

func (l *lazyFile) Close() error {
	if l.f == nil {
		return nil
	}
	return l.f.Close()
}

// hint writes line and a newline to w; an empty line writes nothing.
func hint(w io.Writer, line string) {
	if line != "" {
		fmt.Fprintln(w, line)
	}
}

// autolinkHint is the stderr line of an autolink run that reads no note because no prefix was given and the autolink
// role holds none; "" otherwise.
func autolinkHint(given []string, roles system.Roles) string {
	if len(given) > 0 || len(kvtool.AutolinkPrefixes(roles)) > 0 {
		return ""
	}
	return "no autolink prefixes: set the role system/autolink (docs/system.md) or pass prefixes"
}

func kvSweepCmd(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name:  "sweep",
		Usage: "soft-delete the stale notes (past their expiry, or under the stale prefixes, system/stale, older than system/stale_after) older than --min-age; kv_read with deleted still finds them",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "dry", Usage: "count them; delete nothing"},
			&cli.IntFlag{Name: "min-age", Value: 3, Usage: "days a stale note must be old to go"},
			&cli.StringFlag{Name: "project", Value: store.AllProjects, Usage: "one project (" + projectUsage + `), or "*" for every project`},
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
			cwd, _ := os.Getwd()
			ctx, _ = cwdOwn(ctx, st, cwd) // a relative --project is read from the cwd's root, as through the server
			out, err := kvtool.Sweep(ctx, kvtool.SweepIn{Store: st, Project: projectFlag(cmd), MinAge: time.Duration(days) * 24 * time.Hour,
				Dry: cmd.Bool("dry"), Now: now()})
			if err != nil {
				return err
			}
			if _, err = fmt.Fprintln(cmd.Root().Writer, out.String()); err != nil {
				return err
			}
			hint(cmd.Root().ErrWriter, sweepHint(out, storeRoles(ctx, st, cmd.Root().ErrWriter)))
			return nil
		},
	}
}

// sweepHint is the stderr line of a sweep that found nothing while the stale role holds no prefix, so only a note past
// its expiry could ever go; "" otherwise.
func sweepHint(out kvtool.SweepOut, roles system.Roles) string {
	if out.N > 0 || out.Skipped > 0 || len(roles.List("stale")) > 0 {
		return ""
	}
	return "no stale prefixes and nothing past an expiry to sweep: set the role system/stale (docs/system.md) to sweep old notes"
}
