// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/kvtool"
	"github.com/atvirokodosprendimai/chatlog/internal/playbook"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

func wakeCmd(cfg config.File) *cli.Command {
	return &cli.Command{
		Name:  "wake",
		Usage: "load what the wake list names (files, kv prefixes, follow lines, steps), whole; with no list: the recovery digest the session-start hook injects",
		Description: fmt.Sprintf("With a wake list (two layers: the global notes' wake/file, wake/prefix, wake/follow, wake/step, the thinking every\n"+
			"project shares, then this project's own wake/ keys of the same kinds, its specifics; a project key valued off skips the\n"+
			"global entry of its name; `chatlog wake load [--layer project] FILE` writes a layer) this prints what to read\n"+
			"whole and the LOADED line to answer with; --dump DIR writes it all into pages of at most %d bytes to read in one parallel turn.\n"+
			"A list line `follow PREFIX DEPTH` (as `follow now/ 2`) also loads the notes kv_link relates to the keys under PREFIX, DEPTH hops away,\n"+
			"either way and whatever the predicate, heads only, each once, with the edge that reached it (the walk of kv_read follow);\n"+
			"--follow N walks every follow line N hops for this run instead, and --follow 0 turns them off.\n"+
			"Without a list, or with --digest, --kind or --bytes, it prints the digest: the rule, the notes, the latest exchanges.", wake.PageMax),
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "kind", Value: wake.Start, Usage: "digest: compact (full), clear (notes only) or start"},
			&cli.StringFlag{Name: "project", Usage: "default: the project of the current directory"},
			&cli.IntFlag{Name: "bytes", Value: cfg.Hooks.Wake(), Usage: "digest: the cap"},
			&cli.BoolFlag{Name: "digest", Usage: "print the digest even when a wake list exists"},
			&cli.StringFlag{Name: "dump", Usage: fmt.Sprintf("write the list's content into DIR as page-NN.txt (at most %d bytes each) and print the pages and the LOADED counts", wake.PageMax)},
			&cli.IntFlag{Name: "follow", HideDefault: true, Usage: fmt.Sprintf("hops 0..%d for every follow line of the wake list, this run only (0: none is walked); default: each line's own depth", wake.FollowMaxHops)},
		},
		Commands: []*cli.Command{wakeLoadCmd(), wakeDoneCmd(cfg)},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if !slices.Contains(wake.Kinds, cmd.String("kind")) {
				return fmt.Errorf("--kind: one of %s", strings.Join(wake.Kinds, ", "))
			}
			digestAsked := cmd.Bool("digest") || cmd.IsSet("kind") || cmd.IsSet("bytes")
			if cmd.IsSet("dump") && (digestAsked || cmd.String("dump") == "") {
				return fmt.Errorf("--dump DIR writes the wake list into DIR; it cannot go with --digest, --kind or --bytes, and DIR is required")
			}
			if n := cmd.Int("follow"); cmd.IsSet("follow") && (digestAsked || n < 0 || n > wake.FollowMaxHops) {
				return fmt.Errorf("--follow N walks the wake list's follow lines N hops (0..%d, 0 turns them off), and only the list's: drop --digest, --kind and --bytes to see the list with it", wake.FollowMaxHops)
			}
			st, err := openStore(cmd, 5*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			p := cmd.String("project")
			cwd, _ := os.Getwd()
			if p == "" {
				p = project.Resolve(cwd, st).Key
			}
			if !digestAsked {
				l, err := wake.ReadList(ctx, wake.ReadListIn{Store: st, Project: p})
				if err != nil {
					return err
				}
				if !l.Empty() {
					return printWakeList(ctx, cmd, st, p, cwd, l, cfg.Wake)
				}
				if cmd.IsSet("dump") || cmd.IsSet("follow") {
					return fmt.Errorf("--dump, --follow: there is no wake list; `chatlog wake load FILE` writes one (docs/wake.md)")
				}
			}
			d, err := wake.Digest(ctx, st, cmd.String("kind"), p, time.Now(), cmd.Int("bytes"))
			if err != nil {
				return err
			}
			fmt.Print(d)
			return nil
		},
	}
}

// printWakeList prints the wake list read, both layers: the outline to read from, or with --dump the pages written and
// where. A dump also carries the parts wake.json asks for (the commands' output, the newest chat) and leaves a
// manifest beside the pages, which `chatlog wake done` checks.
func printWakeList(ctx context.Context, cmd *cli.Command, st *store.Store, p, cwd string, l wake.Layered, wc config.Wake) error {
	home, _ := os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	now := time.Now() // the dump's time: the recent keys' window ends at it
	follow := wake.FollowOverride{Set: cmd.IsSet("follow"), Hops: int(cmd.Int("follow"))}
	rep, err := wake.Build(ctx, st, wake.BuildIn{Project: p, Layered: &l, Home: home, Pwd: cwd, Now: now, Follow: follow})
	if err != nil {
		return err
	}
	groups, err := owedGroups(ctx, st, p)
	if err != nil {
		return err
	}
	dir := cmd.String("dump")
	if dir == "" {
		fmt.Print(rep.Outline(groups...))
		return nil
	}
	x := wake.ReadExtras(ctx, wake.ExtrasIn{Store: st, Project: p, Wake: wc, Runner: runWakeCommand})
	rec := wake.ReadRecent(ctx, wake.RecentIn{Store: st, Project: p, Minutes: wc.Recent(), Now: now, Follows: l.FollowPrefixes()})
	din := wake.DumpIn{Report: rep, Recent: rec, Extras: x, MaxBytes: wc.MaxBytes}
	c := wake.Compose(din)
	pages, err := wake.DumpWithManifest(dir, c.Text, wake.Manifest{Time: time.Now(), Project: p, Groups: groups, Parts: c.Parts, Loaded: din.Loaded()})
	if err != nil {
		return err
	}
	fmt.Printf("== PAGES (at most %d bytes each; the pages listed here, no others): read ALL of them in ONE turn, in parallel\n", wake.PageMax)
	for _, pg := range pages {
		fmt.Printf("  %s  %d bytes\n", pg.Path, pg.Bytes)
	}
	fmt.Print(wake.AnswerWith(din.Loaded(), groups...))
	return nil
}

// owedGroups is the wake groups owed for a project now: its sit/ notes and the global ones, the global done counted.
func owedGroups(ctx context.Context, st *store.Store, p string) ([]string, error) {
	sit, err := st.KVRead(ctx, p, nil, []string{know.SitPrefix}, time.Time{})
	if err != nil {
		return nil, err
	}
	owed, err := wake.OwedWith(ctx, st, sit)
	var groups []string
	for _, a := range owed {
		groups = append(groups, a.Group)
	}
	return groups, err
}

// runWakeCommand is the real Runner: the program run directly (no shell), in its directory, bounded by its time, its
// output (stdout and stderr together) kept up to one byte past wake.RunMax, so the cut is seen.
func runWakeCommand(ctx context.Context, c config.WakeCommand) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.Seconds())*time.Second)
	defer cancel()
	x := exec.CommandContext(ctx, c.Argv[0], c.Argv[1:]...)
	x.Dir = c.Dir
	x.Stdin = nil
	var out capped
	out.max = wake.RunMax + 1
	x.Stdout, x.Stderr = &out, &out
	x.WaitDelay = 2 * time.Second // a child that keeps the pipe open past the end does not hold the dump
	err := x.Run()
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("timed out after %d s: %w", c.Seconds(), err)
	}
	return out.b, err
}

// capped keeps the first max bytes written to it and drops the rest, never failing a write.
type capped struct {
	b   []byte
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - len(c.b); room > 0 {
		c.b = append(c.b, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func wakeDoneCmd(cfg config.File) *cli.Command {
	return &cli.Command{
		Name:      "done",
		ArgsUsage: `"LOADED ..."`,
		Usage:     "finish the owed wake: refuses a dump that is missing, older than 1 h or not whole, else writes sit/<g>/done = the LOADED line for each owed situation",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "dir", Usage: "the dump dir; default the one the reminder names for this project"},
			&cli.StringFlag{Name: "project", Usage: "default: the project of the current directory"},
			&cli.IntFlag{Name: "sweep", Usage: "then soft-delete stale notes older than this many days, as chatlog kv sweep does (0: no sweep)"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			loaded := strings.Join(cmd.Args().Slice(), " ")
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			p := cmd.String("project")
			if p == "" {
				cwd, _ := os.Getwd()
				p = project.Resolve(cwd, st).Key
			}
			dir := cmd.String("dir")
			if dir == "" {
				dir = wake.DumpDir(p)
			}
			now := time.Now()
			m, err := wake.CheckDump(wake.DoneIn{Dir: dir, Loaded: loaded, Want: wake.WantParts(cfg.Wake), Now: now})
			if err != nil {
				return fmt.Errorf("WAKE NOT CLEARED: %w", err)
			}
			if m.Project != p {
				return fmt.Errorf("WAKE NOT CLEARED: the dump in %s is of project %s, not %s: dump this project's", dir, m.Project, p)
			}
			owed, err := owedGroups(ctx, st, p)
			if err != nil {
				return err
			}
			groups := wake.Finishes(owed, m)
			if len(owed) > len(groups) {
				fmt.Printf("owed but not in this dump (it was made before they were armed): %s; dump again for them\n", strings.Join(slices.DeleteFunc(slices.Clone(owed), func(g string) bool { return slices.Contains(groups, g) }), " "))
			}
			if len(groups) == 0 {
				fmt.Println("no wake is owed for this project: nothing written")
			} else {
				warns, err := st.KVWrite(ctx, p, wake.DoneSet(groups, loaded), nil)
				for _, w := range warns {
					fmt.Fprintln(os.Stderr, "warning:", w)
				}
				if err != nil {
					return fmt.Errorf("WAKE NOT CLEARED: %w", err)
				}
				for _, g := range groups {
					fmt.Printf("wake cleared (kv %s): %s\n", know.DoneKey(g), loaded)
				}
			}
			if days := cmd.Int("sweep"); days > 0 {
				if days > 36500 {
					return fmt.Errorf("--sweep is days, at most 36500")
				}
				out, err := kvtool.Sweep(ctx, kvtool.SweepIn{Store: st, Project: store.AllProjects, MinAge: time.Duration(days) * 24 * time.Hour, Now: now})
				if err != nil {
					return fmt.Errorf("sweep: %w", err)
				}
				fmt.Println("kv sweep:", out.String())
			}
			return nil
		},
	}
}

func wakeLoadCmd() *cli.Command {
	return &cli.Command{
		Name:      "load",
		ArgsUsage: "FILE|-",
		Usage:     "write one layer of the wake list from a file (file PATH, prefix P, follow PREFIX DEPTH, step TEXT, note KEY VALUE per line; a project layer also off KIND/N), replacing that layer before: the global notes' (default), or with --layer project (or a `layer project` line) this project's own wake/ keys",
		Flags: []cli.Flag{&cli.BoolFlag{Name: "dry-run", Usage: "say what would be written and deleted, write nothing"},
			&cli.BoolFlag{Name: "clear", Usage: "allow a file with no list entries: the layer is deleted"},
			&cli.StringFlag{Name: "layer", Usage: "global (the list every project shares) or project (this project's own wake/ keys); default the file's layer line, else global"},
			&cli.StringFlag{Name: "project", Usage: "the project of a project layer; default: the project of the current directory"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			var r io.Reader = os.Stdin
			if f := cmd.Args().First(); f != "" && f != "-" {
				fh, err := os.Open(f)
				if err != nil {
					return err
				}
				defer fh.Close()
				r = fh
			} else if f == "" {
				return fmt.Errorf("give a file, or - for the standard input")
			}
			lf, err := wake.ReadListFile(r)
			if err != nil {
				return err
			}
			layer, err := loadLayer(cmd.String("layer"), lf.Layer)
			if err != nil {
				return err
			}
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			proj, prefix := store.GlobalProject, wake.ListPrefix
			if layer == wake.LayerProject {
				proj = cmd.String("project")
				if proj == "" {
					cwd, err := os.Getwd()
					if err != nil {
						return fmt.Errorf("--layer project: the current directory: %w; name the project with --project", err)
					}
					proj = project.Resolve(cwd, st).Key
				}
				if proj == "" || proj == store.GlobalProject {
					return fmt.Errorf("--layer project: no project here (the current directory resolves to none); name one with --project")
				}
				prefix = wake.ProjectListPrefix
			} else if cmd.IsSet("project") {
				return fmt.Errorf("--project names the project of a project layer; the global layer has none: drop it, or add --layer project")
			} else if len(lf.Off) > 0 {
				return fmt.Errorf("off %s: an off line turns a global entry off for one project, so it belongs to a project layer (--layer project)", lf.Off[0])
			}
			set, err := lf.LayerKeys(prefix)
			if err != nil {
				return err
			}
			for _, n := range lf.Notes {
				set[n.Key] = n.Value
			}
			if lf.List.Empty() && len(lf.Off) == 0 && !cmd.Bool("clear") {
				return fmt.Errorf("the file has no file, prefix, follow, step or off line: loading it would delete the whole %s layer; add a line, or give --clear to delete it", layer)
			}
			plan, err := wake.PlanReplaceLayer(ctx, wake.PlanIn{Store: st, Project: proj, Set: set})
			if err != nil {
				return err
			}
			fmt.Printf("layer %s (notes of %s)\n", layer, proj)
			verbs := map[bool]string{true: "would ", false: ""}[cmd.Bool("dry-run")]
			keys := make([]string, 0, len(set))
			for k := range set {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				fmt.Printf("%swrite %s\n", verbs, k)
			}
			for _, k := range plan.Del {
				fmt.Printf("%sdelete %s\n", verbs, k)
			}
			if cmd.Bool("dry-run") {
				return nil
			}
			warns, err := st.KVWritePlan(ctx, plan)
			for _, w := range warns {
				fmt.Fprintln(os.Stderr, "warning:", w)
			}
			return err
		},
	}
}

// loadLayer is the layer a wake load writes: the --layer flag's, else the file's layer line's, else global. A flag and a
// line that name different layers refuse the load: a file written for one layer is not loaded into the other by mistake.
func loadLayer(flag, line string) (string, error) {
	if flag != "" && flag != wake.LayerGlobal && flag != wake.LayerProject {
		return "", fmt.Errorf("--layer: %s or %s, not %q", wake.LayerGlobal, wake.LayerProject, flag)
	}
	switch {
	case flag != "" && line != "" && flag != line:
		return "", fmt.Errorf("--layer %s, but the file's layer line says %s: the file is the other layer's", flag, line)
	case flag != "":
		return flag, nil
	case line != "":
		return line, nil
	}
	return wake.LayerGlobal, nil
}

func seedCmd() *cli.Command {
	return &cli.Command{
		Name:  "seed",
		Usage: "write the starter notes, global (the playbook's rules under rule/ tool/ legend/, and one example each of hook/ and sit/) where a key is absent; safe to repeat",
		Flags: []cli.Flag{&cli.BoolFlag{Name: "dry-run", Usage: "list what would be written"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			missing, err := missingSeeds(ctx, st)
			if err != nil {
				return err
			}
			set := map[string]string{}
			for _, n := range missing {
				set[n.Key] = n.Value
				fmt.Printf("%s%s\n", map[bool]string{true: "would write ", false: "write "}[cmd.Bool("dry-run")], n.Key)
			}
			if len(set) == 0 {
				fmt.Printf("all %d starter notes are there\n", len(playbook.Seed))
				return nil
			}
			if cmd.Bool("dry-run") {
				return nil
			}
			_, err = st.KVWrite(ctx, store.GlobalProject, set, nil)
			return err
		},
	}
}

// missingSeeds lists the starter notes whose key the store does not hold; a key the user rewrote counts as there.
func missingSeeds(ctx context.Context, st *store.Store) ([]playbook.Note, error) {
	keys := make([]string, len(playbook.Seed))
	for i, n := range playbook.Seed {
		keys[i] = n.Key
	}
	have, err := st.KVHas(ctx, store.GlobalProject, keys)
	if err != nil {
		return nil, err
	}
	var out []playbook.Note
	for _, n := range playbook.Seed {
		if !have[n.Key] {
			out = append(out, n)
		}
	}
	return out, nil
}
