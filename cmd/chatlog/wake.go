// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/cmd/chatlog/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/kvtool"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// sessionEnv is the variable the harness sets in every command a session runs: the session's id.
const sessionEnv = "CLAUDE_CODE_SESSION_ID"

// wakeCmd is chatlog wake; env reads the process environment (the wake state is the calling session's: sessionEnv).
func wakeCmd(cfg config.File, env func(string) string) *cli.Command {
	return &cli.Command{
		Name:  "wake",
		Usage: "load what the wake list names (files, kv prefixes, follow lines, steps), whole; with no list: the recovery digest the session-start hook injects",
		Description: fmt.Sprintf("With a wake list (two layers: the global notes under the wake role's prefix (system/wake), file, prefix, follow and\n"+
			"step lines, the thinking every project shares, then this project's own notes of the same kinds, its specifics; a\n"+
			"project key valued off skips the global entry of its name; `chatlog wake load [--layer project] FILE` writes a layer)\n"+
			"this prints what to read whole and the line to answer with; --dump DIR writes it all into pages of at most %d bytes to read in one parallel turn.\n"+
			"A list line `follow PREFIX DEPTH` (as `follow notes/ 2`) also loads the notes kv_link relates to the keys under PREFIX, DEPTH hops away,\n"+
			"either way and whatever the predicate, heads only, each once, with the edge that reached it (the walk of kv_read follow);\n"+
			"--follow N walks every follow line N hops for this run instead, and --follow 0 turns them off.\n"+
			"Without a list, or with --digest, --kind or --bytes, it prints the digest: the rule, the notes, the latest exchanges.", wake.PageMax),
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "kind", Value: wake.Start, Usage: "digest: compact (full), clear (notes only) or start"},
			&cli.StringFlag{Name: "project", Usage: projectUsage + "; default: the project of the current directory"},
			&cli.IntFlag{Name: "bytes", Value: cfg.Hooks.Wake(), Usage: "digest: the cap"},
			&cli.BoolFlag{Name: "digest", Usage: "print the digest even when a wake list exists"},
			&cli.StringFlag{Name: "dump", Usage: fmt.Sprintf("write the list's content into DIR as page-NN.txt (at most %d bytes each) and print the pages and the counts to answer with", wake.PageMax)},
			&cli.IntFlag{Name: "follow", HideDefault: true, Usage: fmt.Sprintf("hops 0..%d for every follow line of the wake list, this run only (0: none is walked); default: each line's own depth", wake.FollowMaxHops)},
		},
		Commands: []*cli.Command{wakeLoadCmd(), wakeDoneCmd(cfg, env)},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			digestAsked := cmd.Bool("digest") || cmd.IsSet("kind") || cmd.IsSet("bytes")
			if f := domain.WakeFlags(domain.WakeFlagsIn{Kind: cmd.String("kind"), Kinds: wake.Kinds, DigestAsked: digestAsked, DumpSet: cmd.IsSet("dump"), Dump: cmd.String("dump"),
				FollowSet: cmd.IsSet("follow"), Follow: cmd.Int("follow"), MaxHops: wake.FollowMaxHops}); f.Err != "" {
				return errors.New(f.Err)
			}
			st, err := openStore(cmd, 5*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			roles := storeRoles(ctx, st, os.Stderr)
			cwd, _ := os.Getwd()
			ctx, own := cwdOwn(ctx, st, cwd) // a relative --project is read from the cwd's root, as through the server
			p := projectFlag(cmd)
			if p == "" {
				p = own // the command's own default: the one project an unknown word may be born as
			}
			if !digestAsked {
				l, err := wake.ReadList(ctx, wake.ReadListIn{Store: st, Project: p, Roles: roles})
				if err != nil {
					return err
				}
				if !l.Empty() {
					return printWakeList(ctx, cmd, st, p, cwd, l, cfg.Wake, roles, env(sessionEnv))
				}
				if cmd.IsSet("dump") || cmd.IsSet("follow") {
					return fmt.Errorf("--dump, --follow: there is no wake list; `chatlog wake load FILE` writes one (docs/wake.md)")
				}
			}
			d, err := wake.DigestFor(ctx, st, wake.DigestIn{Kind: cmd.String("kind"), Project: p, Now: time.Now(), Limit: cmd.Int("bytes"), Roles: roles})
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
func printWakeList(ctx context.Context, cmd *cli.Command, st *store.Store, p, cwd string, l wake.Layered, wc config.Wake, roles system.Roles, session string) error {
	home, _ := os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	now := time.Now() // the dump's time: the recent keys' window ends at it
	follow := wake.FollowOverride{Set: cmd.IsSet("follow"), Hops: int(cmd.Int("follow"))}
	rep, err := wake.Build(ctx, st, wake.BuildIn{Project: p, Layered: &l, Home: home, Pwd: cwd, Now: now, Follow: follow, Roles: roles})
	if err != nil {
		return err
	}
	rep.Session = know.SessionSeg(session) // the done keys the answer names are this session's
	if n := noSessionNote(roles.Prefix("situations"), session); n != "" {
		fmt.Fprintln(errOut(cmd), n) // the owed list below is the legacy keys' only
	}
	groups, err := owedGroups(ctx, st, p, roles, session)
	if err != nil {
		return err
	}
	dir := cmd.String("dump")
	if dir == "" {
		fmt.Print(rep.Outline(groups...))
		return nil
	}
	x := wake.ReadExtras(ctx, wake.ExtrasIn{Store: st, Project: p, Wake: wc, Runner: runWakeCommand})
	rec := wake.ReadRecent(ctx, wake.RecentIn{Store: st, Project: p, Minutes: wc.Recent(), Keys: wc.RecentKeyCount(), Now: now, Follows: l.FollowPrefixes(), Roles: roles})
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
	fmt.Print(wake.AnswerSession(wake.AnswerSessionIn{Roles: roles, Loaded: din.Loaded(), Session: session, Groups: groups}).Text)
	return nil
}

// owedGroups is the wake groups owed for a project and a session (its id) now: its situation notes (under the situations
// role's prefix) and the global ones, the global done counted.
func owedGroups(ctx context.Context, st *store.Store, p string, roles system.Roles, session string) ([]string, error) {
	owed, err := owedArms(ctx, st, p, roles, session)
	return armGroups(owed), err
}

// noSessionNote is the one line said when the session id is not in the environment (empty, or not hex: no segment), so
// only the legacy per-project keys are seen and a per-session wake (<sit><g>/armed/<S>) is not; "" when the session has a
// segment. It names the done key to write by hand.
func noSessionNote(sit, session string) string {
	if know.SessionSeg(session) != "" {
		return ""
	}
	return fmt.Sprintf("chatlog: the session id is not in the environment (%s is empty or not hex), so a per-session wake (%s<g>/armed/<S>) cannot be seen; to finish one write %s<g>/done/<first 8 of the session id> by hand", sessionEnv, sit, sit)
}

// errOut is where a command's notes to the person go: the root's error writer, else the process's stderr.
func errOut(cmd *cli.Command) io.Writer {
	if w := cmd.Root().ErrWriter; w != nil {
		return w
	}
	return os.Stderr
}

func armGroups(arms []know.Arm) []string {
	var groups []string
	for _, a := range arms {
		groups = append(groups, a.Group)
	}
	return groups
}

// owedArms is owedGroups with the time each wake was armed.
func owedArms(ctx context.Context, st *store.Store, p string, roles system.Roles, session string) ([]know.Arm, error) {
	notes, err := st.KVRead(ctx, p, nil, []string{roles.Prefix("situations")}, time.Time{})
	if err != nil {
		return nil, err
	}
	return wake.OwedWith(ctx, st, roles, notes, session)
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

func wakeDoneCmd(cfg config.File, env func(string) string) *cli.Command {
	return &cli.Command{
		Name:      "done",
		ArgsUsage: `"LINE ..."`,
		Usage:     "finish the owed wake: refuses a dump that is missing, older than 1 h or not whole, else writes each owed situation's done note (<situations><g>/done/<S>, S the calling session's segment from CLAUDE_CODE_SESSION_ID; <g>/done without it) = the line answered",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "dir", Usage: "the dump dir; default the one the reminder names for this project"},
			&cli.StringFlag{Name: "project", Usage: projectUsage + "; default: the project of the current directory"},
			&cli.IntFlag{Name: "sweep", Usage: "then soft-delete stale notes older than this many days, as chatlog kv sweep does (0: no sweep)"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			loaded := strings.Join(cmd.Args().Slice(), " ")
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			roles := storeRoles(ctx, st, os.Stderr)
			refused := roles.Text("wake-not-cleared", nil)
			cwd, _ := os.Getwd()
			ctx, own := cwdOwn(ctx, st, cwd)
			p := projectFlag(cmd)
			if p == "" {
				p = own
			}
			dir := cmd.String("dir")
			if dir == "" {
				dir = wake.DumpDir(p)
			}
			now := time.Now()
			m, err := wake.CheckDump(wake.DoneIn{Dir: dir, Loaded: loaded, Want: wake.WantParts(cfg.Wake), Now: now})
			if err != nil {
				return fmt.Errorf("%s: %w", refused, err)
			}
			if m.Project != p {
				return fmt.Errorf("%s: the dump in %s is of project %s, not %s: dump this project's", refused, dir, m.Project, p)
			}
			session := env(sessionEnv)
			arms, err := owedArms(ctx, st, p, roles, session)
			if err != nil {
				return err
			}
			owed := armGroups(arms)
			groups := wake.Finishes(wake.FinishIn{Owed: arms, Dump: m})
			if len(owed) > len(groups) {
				fmt.Printf("owed but not in this dump (it was made before they were armed): %s; dump again for them\n", strings.Join(slices.DeleteFunc(slices.Clone(owed), func(g string) bool { return slices.Contains(groups, g) }), " "))
			}
			if len(groups) == 0 {
				fmt.Println("no wake is owed for this project: nothing written")
				if len(arms) == 0 {
					if n := noSessionNote(roles.Prefix("situations"), session); n != "" {
						fmt.Fprintln(errOut(cmd), n)
					}
				}
			} else {
				done := wake.DoneSetSession(wake.DoneSetSessionIn{Roles: roles, Session: session, Groups: groups, Loaded: loaded})
				set := done.Set
				warns, err := st.KVWritePlan(ctx, store.KVPlan{Project: p, Set: set, Expires: done.Expires})
				for _, w := range warns {
					fmt.Fprintln(os.Stderr, "warning:", w)
				}
				if err != nil {
					return fmt.Errorf("%s: %w", refused, err)
				}
				for _, k := range slices.Sorted(maps.Keys(set)) {
					fmt.Printf("wake cleared (kv %s): %s\n", k, loaded)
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
			&cli.StringFlag{Name: "project", Usage: "the project of a project layer: " + projectUsage + "; default: the project of the current directory"}},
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
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			roles := storeRoles(ctx, st, os.Stderr)
			lf, err := wake.ReadListFileWith(r, roles)
			if err != nil {
				return err
			}
			layer, err := loadLayer(cmd.String("layer"), lf.Layer)
			if err != nil {
				return err
			}
			proj, prefix := store.GlobalProject, wake.ListPrefixFor(roles)
			if layer == wake.LayerProject {
				proj = projectFlag(cmd)
				cwd, err := os.Getwd()
				if err != nil && proj == "" {
					return fmt.Errorf("--layer project: the current directory: %w; name the project with --project", err)
				}
				var own string
				ctx, own = cwdOwn(ctx, st, cwd)
				if proj == "" {
					proj = own
				}
				if proj == "" || proj == store.GlobalProject {
					return fmt.Errorf("--layer project: no project here (the current directory resolves to none); name one with --project")
				}
				prefix = wake.ProjectListPrefixFor(roles)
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
			plan, err := wake.PlanReplaceLayer(ctx, wake.PlanIn{Store: st, Project: proj, Set: set, Roles: roles})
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
	o := domain.LoadLayer(domain.LoadLayerIn{Flag: flag, Line: line, Global: wake.LayerGlobal, Project: wake.LayerProject})
	if o.Err != "" {
		return "", errors.New(o.Err)
	}
	return o.Layer, nil
}
