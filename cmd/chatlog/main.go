// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Command chatlog keeps the chat history searchable: see `chatlog instructions`.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // a configured timezone works on a machine without the zone database

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/cmd/chatlog/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/chunk"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/eval"
	"github.com/atvirokodosprendimai/chatlog/internal/hook"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/ingest"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/mcpserver"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// version is set at release by -ldflags "-X main.version=<tag>"; a source build says dev.
var version = "dev"

func dataDir(cmd *cli.Command) string { return cmd.String("data-dir") }

func socketPath(cmd *cli.Command) string {
	if s := cmd.String("socket"); s != "" {
		return s
	}
	p, err := config.Socket(dataDir(cmd))
	if err != nil {
		log.Printf("chatlog: %v; the socket goes in the data dir", err)
		return filepath.Join(dataDir(cmd), "chatlog.sock")
	}
	return p
}

// stampWriter starts every log line with the date and time and its offset.
type stampWriter struct{}

func (stampWriter) Write(b []byte) (int, error) {
	return fmt.Fprintf(os.Stderr, "%s %s", time.Now().Format(time.RFC3339), b)
}

func main() {
	log.SetFlags(0)
	log.SetOutput(stampWriter{})
	// A config that does not parse stops every command but hook, which must never break a session: it logs and goes on.
	// A config that does not parse stops the commands that need it. hook must never break a session; install, doctor
	// and the rest of the repair path must work to fix things: those warn and use the defaults.
	cfg, cfgErr := config.Load()
	if cfgErr != nil {
		tolerant := false
		for _, a := range os.Args[1:] {
			tolerant = tolerant || slices.Contains([]string{"hook", "install", "doctor", "instructions", "help", "--help", "-h"}, a)
		}
		if !tolerant {
			log.Printf("chatlog: %v", cfgErr)
			os.Exit(1)
		}
		if !slices.Contains(os.Args[1:], "hook") {
			log.Printf("chatlog: warning, defaults used: %v", cfgErr)
		}
	}
	if !slices.Contains(os.Args[1:], "hook") { // hook stays quiet; doctor names them too
		for _, w := range cfg.Warnings {
			log.Printf("chatlog: warning: %s", w)
		}
	}
	root := &cli.Command{
		Name:    "chatlog",
		Version: version,
		Usage:   "the record of what the user and the assistant said and did, searchable",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "data-dir", Sources: cli.EnvVars("CHATLOG_DIR"), Value: config.DataDir()},
			&cli.StringFlag{Name: "socket", Sources: cli.EnvVars("CHATLOG_SOCKET"), Usage: "default: a short per-data-dir path under $XDG_RUNTIME_DIR, else the temp dir"},
		},
		Commands: []*cli.Command{serverCmd(cfg), searchCmd(), statusCmd(), mcpCmd(), callCmd(), hookCmd(hookCmdIn{Cfg: cfg, CfgErr: cfgErr, Env: os.Getenv, Now: time.Now}), ingestCmd(cfg), eventsCmd(),
			installCmd(), doctorCmd(cfg), wakeCmd(cfg, os.Getenv), projectCmd(), forgetCmd(), exportCmd(), evalCmd(), kvCmd(), queueCmd(), scoreCmd(), dayCmd(), sessionCmd(cfg), compactNowCmd(cfg), {
				Name: "instructions", Usage: "what it is for and how to read its output (--core: the rules alone); the texts are notes under system/text/ with general defaults",
				Flags: []cli.Flag{&cli.BoolFlag{Name: "core", Usage: "print only the rules every session follows; the same text the MCP server gives at initialize"}},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					roles := cliRoles(ctx, cmd)
					if cmd.Bool("core") {
						fmt.Print(mcpserver.Instructions(roles))
						return nil
					}
					fmt.Print(instructionsText(instructionsIn{Roles: roles, Core: mcpserver.Instructions(roles)}).Text)
					return nil
				},
			}},
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := root.Run(ctx, os.Args); err != nil {
		log.Printf("chatlog: %v", err)
		os.Exit(1)
	}
}

func serverCmd(cfg config.File) *cli.Command {
	return &cli.Command{
		Name:  "server",
		Usage: "ingest transcripts and serve the socket",
		Flags: []cli.Flag{
			sourceFlag(cfg),
			hermesFlag(cfg),
			&cli.StringFlag{Name: "since", Value: cfg.Since, Usage: "exchanges older than this are not indexed (YYYY-MM-DD); empty: all"},
			&cli.StringFlag{Name: "tei", Value: cfg.TEI, Usage: "TEI embedder URL; empty: no vectors, full-text search only"},
			&cli.StringFlag{Name: "reranker", Value: cfg.Reranker, Usage: "TEI reranker URL; empty: no rerank"},
			&cli.DurationFlag{Name: "interval", Value: 30 * time.Second, Usage: "how often to look for new text"},
			&cli.BoolFlag{Name: "once", Usage: "ingest and embed once, then exit; no socket"},
			&cli.DurationFlag{Name: "idle", Value: 2 * time.Hour, Usage: "exit after this long with no search and no new text (0: never); chatlog mcp starts it again"},
			&cli.BoolFlag{Name: "stop", Usage: "stop the server of this data dir and exit"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error { return runServer(ctx, cmd, cfg) },
	}
}

func sourceFlag(cfg config.File) cli.Flag {
	src := cfg.Sources
	if len(src) == 0 {
		src = config.Sources()
	}
	return &cli.StringSliceFlag{Name: "source", Usage: "a projects directory, file or glob (repeatable)", Value: src}
}

// hermesFlag names the Hermes homes read beside the transcripts: none unless hermes.json or the flag says so.
func hermesFlag(cfg config.File) cli.Flag {
	return &cli.StringSliceFlag{Name: "hermes", Usage: "a Hermes home (HERMES_HOME) or state.db file to read, read-only (repeatable); default: hermes.json beside config.json, none", Value: cfg.Hermes}
}

func runServer(ctx context.Context, cmd *cli.Command, cfg config.File) error {
	dir := dataDir(cmd)
	if cmd.Bool("stop") {
		return stopServer(dir, socketPath(cmd))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	unlock, err := lockServer(dir) // --once too: two embedders on one data dir would double the vectors' work
	if err != nil {
		return err
	}
	defer unlock()
	st, err := store.Open(filepath.Join(dir, "chatlog.db"))
	if err != nil {
		return err
	}
	defer st.Close()
	start := time.Now()
	// the indexes live in memory, built from the chunks table (and, until doctor --fix recorded a kind as copied, from
	// its older chromem directory, read-only); nothing is written back to a directory
	ex, err := vector.Load(ctx, vector.LoadIn{Rows: st, Kind: store.ChunkExchange, Legacy: legacyDir(dir, store.ChunkExchange)})
	if err != nil {
		return fmt.Errorf("loading the exchange vectors: %w", err)
	}
	kv, err := vector.Load(ctx, vector.LoadIn{Rows: st, Kind: store.ChunkKV, Legacy: legacyDir(dir, store.ChunkKV)})
	if err != nil {
		return fmt.Errorf("loading the kv vectors: %w", err)
	}
	log.Printf("vectors loaded: exchanges %d (%d from chunks, %d from vectors/), kv %d (%d from chunks, %d from kv-vectors/) in %v",
		ex.Index.Count(), ex.Chunks, ex.Legacy, kv.Index.Count(), kv.Chunks, kv.Legacy, time.Since(start).Round(time.Millisecond))
	for _, l := range []vector.LoadOut{ex, kv} {
		if l.Unread > 0 {
			log.Printf("WARN %d vectors in a chromem directory written after doctor --fix (an older binary ran) are not served: run chatlog doctor --fix", l.Unread)
		}
	}
	vec, kvVec := ex.Index, kv.Index
	since, err := search.ParseSince(cmd.String("since"))
	if err != nil {
		return err
	}
	client := tei.New(cmd.String("tei"), cmd.String("reranker"))
	in := &ingest.Ingester{Store: st, Vec: vec, KVVec: kvVec, TEI: client, Sources: cmd.StringSlice("source"), Hermes: cmd.StringSlice("hermes"),
		Since: since, Limit: chunk.DefaultLimit}

	if cmd.Bool("once") {
		return runOnce(ctx, in, vec)
	}
	ln, err := listen(socketPath(cmd))
	if err != nil {
		return err
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	startVectors := vec.Count()
	var up, seen atomic.Int64
	up.Store(time.Now().Unix())
	seen.Store(time.Now().Unix())
	svc := &search.Service{Store: st, Vec: vec, KVVec: kvVec, TEI: client}
	handler := api.Serve(api.ServeIn{Svc: svc, Status: func(ctx context.Context) (api.Status, error) {
		s, err := st.Stats(ctx)
		secs := time.Now().Unix() - up.Load()
		rate := 0.0
		if secs > 0 {
			rate = float64(vec.Count()-startVectors) / float64(secs) * 60
		}
		return api.Status{Status: s, Vectors: vec.Count(), EmbedPerMin: rate, UptimeSecond: secs}, err
	}, Hermes: in.HermesRead, Notify: &kvq.FileNotifier{Path: filepath.Join(dir, kvq.EventsFile)},
		Hook: func(ctx context.Context, req api.HookRequest) (api.HookAnswer, error) {
			return serveHook(ctx, serveHookIn{Dir: dir, Cfg: cfg, Svc: svc, Sources: in.Sources}, req)
		}})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(time.Now().Unix())
		handler.ServeHTTP(w, r)
	})}
	go in.Run(ctx, cmd.Duration("interval"))
	if idle := cmd.Duration("idle"); idle > 0 {
		go exitWhenIdle(ctx, cancel, st, &seen, idle, socketPath(cmd))
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log.Printf("serving on %s", ln.Addr())
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// hookServeBudget bounds one forwarded event on the server: under the client's hookBudget, leaving it time to read the
// answer (a remote client's socket may be a forwarded one).
const hookServeBudget = hookBudget * 2 / 3

// serveHookIn is what the server handles a forwarded event with.
type serveHookIn struct {
	Dir     string // the server's data dir: its hooks.log, spool and cursors
	Cfg     config.File
	Svc     *search.Service
	Sources []string // the server's --source list: the only transcripts a forwarded event may have read
}

// serveHook is POST /hook on the server: the one hook handler (hook.RunAnswer) on the server's store, its deps made by
// hookDeps as the local path makes them, the notes' recall the search /kv/search runs. Within hookServeBudget, so a
// stuck event never holds a server goroutine. A transcript path the server's sources do not cover is blanked first
// (withinSources): anyone on the socket can send an event, and none makes the server read a file of its host. What
// hook.RunAnswer made to print is the answer, with the first-use runs the client makes on its own host (FirstRuns: the
// server never starts a program); its error goes to the server's hooks.log, never to the client, which prints the
// answer as it is (cmd/chatlog/hooksock_words.md). A panic is logged and returned as an error: the client is answered
// 500, logs it, and does not handle the event again (the server may have done part of it).
func serveHook(ctx context.Context, in serveHookIn, req api.HookRequest) (out api.HookAnswer, err error) {
	defer func() {
		if r := recover(); r != nil {
			hook.Log(in.Dir, time.Now(), "hook %s (forwarded): panic: %v", req.Event, r)
			out, err = api.HookAnswer{}, fmt.Errorf("hook %s: panic on the server (its hooks.log)", req.Event)
		}
	}()
	input, blanked, err := withinSources(req.Input, in.Sources)
	if err != nil {
		hook.Log(in.Dir, time.Now(), "hook %s (forwarded): %v", req.Event, err)
		return api.HookAnswer{}, err
	}
	for _, b := range blanked {
		hook.Log(in.Dir, time.Now(), "hook %s (forwarded): %s %s is outside the server's sources (or not a regular file): not read", req.Event, b.Field, b.Path)
	}
	// the client giving up (its own budget, a dropped ssh -R) must not cut an event half done: the server's bound is its
	// own, and shorter than the client's, so the answer is back before the client stops waiting
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hookServeBudget)
	defer cancel()
	recall := func(ctx context.Context, project, q string, limit int) ([]search.KVHit, error) {
		return api.KVSearchFor(ctx, in.Svc, nil, api.KVSearchRequest{Project: project, Query: q, Limit: limit, Uses: hook.RecallAsksUses(ctx)})
	}
	d := hookDeps(hookDepsIn{Dir: in.Dir, Store: in.Svc.Store, Config: in.Cfg, Recall: recall,
		Project: req.Project, KnowHook: req.KnowHook, Entrypoint: req.Entrypoint, Agent: req.Agent})
	a, err := hook.RunAnswer(ctx, req.Event, bytes.NewReader(input), d)
	if err != nil {
		hook.Log(in.Dir, time.Now(), "hook %s (forwarded): %v", req.Event, err)
	}
	return api.HookAnswer{Out: string(a.Out), FirstRuns: firstRunsOf(a.Runs)}, nil
}

// firstRunsOf is the first-use runs of the hook as the wire carries them; none is nil, so first_runs is left out.
func firstRunsOf(runs []hookon.Run) []api.FirstRun {
	var out []api.FirstRun
	for _, r := range runs {
		out = append(out, api.FirstRun{Tool: r.Tool, Argv: r.Argv, NotRun: r.NotRun})
	}
	return out
}

// transcriptFields are the input's fields hook.Run opens a file by (hook.Input's TranscriptPath and AgentTranscriptPath).
var transcriptFields = []string{"transcript_path", "agent_transcript_path"}

// blankedPath is one transcript path withinSources took out of an input.
type blankedPath struct{ Field, Path string }

// withinSources is a forwarded input with every transcript path the sources do not cover (ingest.Covers) set to "",
// so hook.Run reads no file but the server's own transcripts. A key counts as encoding/json matches it to hook.Input's
// field: case folded. The input comes back untouched when nothing was blanked; one that is not a JSON object is an error.
func withinSources(input json.RawMessage, sources []string) (json.RawMessage, []blankedPath, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(input, &m); err != nil || m == nil {
		return nil, nil, fmt.Errorf("hook input is not a JSON object: %v", err)
	}
	var out []blankedPath
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !slices.ContainsFunc(transcriptFields, func(f string) bool { return strings.EqualFold(k, f) }) {
			continue
		}
		var p string
		if json.Unmarshal(m[k], &p) != nil || p == "" || ingest.Covers(sources, p) {
			continue
		}
		m[k] = json.RawMessage(`""`)
		out = append(out, blankedPath{k, p})
	}
	if len(out) == 0 {
		return input, nil, nil
	}
	b, err := json.Marshal(m)
	return b, out, err
}

// exitWhenIdle ends the server after idle without a request or new text: one started by `chatlog mcp` does not outlive
// the sessions that use it by more than that; the next `chatlog mcp` starts it again.
func exitWhenIdle(ctx context.Context, stop func(), st *store.Store, seen *atomic.Int64, idle time.Duration, sock string) {
	last := ""
	tick := time.NewTicker(min(idle/4, time.Minute))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if s, err := st.Stats(ctx); err == nil && s.LastIngest != last {
			if last != "" {
				seen.Store(time.Now().Unix())
			}
			last = s.LastIngest
		}
		if time.Since(time.Unix(seen.Load(), 0)) > idle {
			log.Printf("idle for %v: exiting", idle)
			stop()
			return
		}
		// a socket removed under it (a runtime dir cleared at logout) leaves a server nobody can reach that holds the
		// lock against the next one: end it
		if _, err := os.Stat(sock); err != nil {
			log.Printf("socket %s is gone: exiting", sock)
			stop()
			return
		}
	}
}

// stopServer ends the server holding the data dir's lock and waits until its socket is gone.
func stopServer(dir, sock string) error {
	f, err := os.OpenFile(filepath.Join(dir, "server.lock"), os.O_RDWR, 0o600)
	if err != nil {
		return errors.New("no server has run on this data dir")
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
		fmt.Println("no server runs on", dir)
		return nil
	}
	b, _ := io.ReadAll(f)
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return fmt.Errorf("a server holds %s but its pid is unreadable", f.Name())
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop %d: %w", pid, err)
	}
	for range 50 {
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			fmt.Printf("stopped the server (pid %d)\n", pid)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("server pid %d did not stop within 5 s", pid)
}

func runOnce(ctx context.Context, in *ingest.Ingester, vec *vector.Index) error {
	start := time.Now()
	if err := in.Scan(ctx); err != nil {
		return err
	}
	scanned := time.Since(start)
	st, err := in.Store.Stats(ctx)
	if err != nil {
		return err
	}
	log.Printf("ingest: %d chunks, %d files in %v", st.Chunks, st.Files, scanned.Round(time.Millisecond))
	start = time.Now()
	embErr := in.Embed(ctx, true)
	log.Printf("embed: %d vectors in %v", vec.Count(), time.Since(start).Round(time.Millisecond))
	return embErr
}

// listen opens the socket as 0600. A live server on it is an error; a stale file is removed.
func listen(path string) (net.Listener, error) {
	if len(path) >= 104 { // sun_path: 104 bytes on macOS, 108 on Linux, the terminating NUL included
		return nil, fmt.Errorf("socket path is %d bytes, over the 103 a unix socket allows: set CHATLOG_SOCKET (or --socket) to a shorter path: %s", len(path), path)
	}
	if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
		conn.Close()
		return nil, fmt.Errorf("a server already answers on %s", path)
	}
	os.Remove(path)
	old := syscall.Umask(0o177) // no moment exists in which the socket is open to others
	ln, err := net.Listen("unix", path)
	syscall.Umask(old)
	return ln, err
}

func searchCmd() *cli.Command {
	return &cli.Command{
		Name:      "search",
		Usage:     "the same query as chat_search",
		ArgsUsage: "QUERY",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "since"}, &cli.StringFlag{Name: "until"}, &cli.StringFlag{Name: "role", Usage: "user, assistant or any"}, &cli.StringFlag{Name: "repo"},
			&cli.StringFlag{Name: "origin", Usage: "default the user's own session; subagent or all"},
			&cli.BoolFlag{Name: "archive", Usage: "also search the archive: rows kept but hidden by default, old and maybe no longer true"},
			&cli.IntFlag{Name: "limit", Value: 10}, &cli.BoolFlag{Name: "json"},
			&cli.StringFlag{Name: "mode"}, &cli.StringFlag{Name: "form"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			q := strings.Join(cmd.Args().Slice(), " ")
			resp, err := api.NewClient(socketPath(cmd)).Search(ctx, search.Request{Query: q, Limit: cmd.Int("limit"),
				Since: cmd.String("since"), Until: cmd.String("until"), Role: cmd.String("role"), Repo: cmd.String("repo"), Mode: cmd.String("mode"), Form: cmd.String("form"), Origin: cmd.String("origin"), Archive: cmd.Bool("archive")})
			if err != nil {
				return err
			}
			if cmd.Bool("json") {
				return json.NewEncoder(os.Stdout).Encode(resp)
			}
			printHits(resp)
			return nil
		},
	}
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	return tei.Clip(s, n)
}

func printHits(r search.Response) {
	fmt.Printf("%d hits, %s, %d ms\n", len(r.Hits), r.Mode, r.TookMs)
	for _, d := range r.Degraded {
		fmt.Printf("DEGRADED %s\n", d)
	}
	for _, h := range r.Hits {
		fmt.Printf("\n%.3f  id=%d  %s  %s  %s%s\n", h.Score, h.ID, h.Time.Local().Format("2006-01-02 15:04"), h.Project, h.Session, map[bool]string{true: "  [archived]", false: ""}[h.Archived])
		if h.Agent != "" {
			fmt.Printf("  to agent %s\n", h.Agent)
		}
		fmt.Printf("  User: %s\n  A: %s\n", oneLine(h.Words, 300), oneLine(h.AnswerHead, 300))
	}
}

func statusCmd() *cli.Command {
	return &cli.Command{
		Name: "status", Usage: "chunks, last ingest, sessions, pending embeds",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			st, err := api.NewClient(socketPath(cmd)).Status(ctx)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(st)
		},
	}
}

func mcpCmd() *cli.Command {
	return &cli.Command{
		Name: "mcp", Usage: "stdio MCP server; talks only to the socket, and starts the server when nothing answers on it (CHATLOG_AUTOSTART=0: never); a Claude Code channel too (--channel)",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "channel", Value: "on", Sources: cli.EnvVars("CHATLOG_CHANNEL"),
				Usage: "on: declare claude/channel and send this project's and the global kv_queue pushes under --channel-prefixes as channel events (a session started with --dangerously-load-development-channels server:chatlog starts a turn on each); off (or 0, false, no): not; another word: off, said on stderr"},
			&cli.StringSliceFlag{Name: "channel-prefixes", Sources: cli.EnvVars("CHATLOG_CHANNEL_PREFIXES"),
				Usage: "the queue prefixes the channel sends, comma separated; default: the channel role's prefixes (system/channel, none until set)"},
			&cli.StringFlag{Name: "channel-knowledge", Value: "on", Sources: cli.EnvVars("CHATLOG_CHANNEL_KNOWLEDGE"),
				Usage: "on: the channel also sends each new piece of global knowledge (a note under the knowledge prefixes, a problem with a solved_by edge, a solution) as one line \"knowledge: <key> - <head>\"; a note scoped to a node (applies_to a scope node) only when this project's wake follows that node; off (or 0, false, no): not; another word: off, said on stderr"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			c := api.NewClient(socketPath(cmd))
			if os.Getenv("CHATLOG_AUTOSTART") != "0" {
				startServer(cmd)
				// the server exits after --idle; a session left open longer starts it again at its next call
				c.Revive = func() { startServer(cmd) }
			}
			on, warn := mcpserver.ChannelSwitch(cmd.String("channel"))
			if warn != "" {
				fmt.Fprintln(os.Stderr, warn)
			}
			know, warn := mcpserver.KnowledgeSwitch(cmd.String("channel-knowledge"))
			if warn != "" {
				fmt.Fprintln(os.Stderr, warn)
			}
			// read once, at the start: a role moved later takes the next session; with no --channel-prefixes the
			// channel reads the channel role's prefixes from these roles
			roles := clientRoles(ctx, c, os.Stderr)
			hint(os.Stderr, channelHint(on, cmd.StringSlice("channel-prefixes"), roles))
			return mcpserver.Serve(mcpserver.ServeIn{Client: c, Version: version, Channel: mcpserver.ChannelIn{On: on, Knowledge: know,
				EventsPath: filepath.Join(dataDir(cmd), kvq.EventsFile), Prefixes: cmd.StringSlice("channel-prefixes"), Roles: roles,
				// Claude Code puts its session id into the env of every MCP child; empty (an older Claude Code, a hand start)
				// is no own session: an agent's push is sent as before
				Session: strings.TrimSpace(os.Getenv("CLAUDE_CODE_SESSION_ID"))}})
		},
	}
}

// channelHint is the stderr line of an mcp server whose channel is on with no queue prefix from the flag, the env or
// the channel role: no queue push is sent (knowledge lines still go when they are on); "" otherwise.
func channelHint(on bool, given []string, roles system.Roles) string {
	return domain.ChannelHint(domain.ChannelHintIn{On: on, Given: len(given), Role: len(roles.List("channel"))}).Line
}

// lockServer takes the data dir's server lock, so two servers never ingest, embed and listen on one data dir.
func lockServer(dir string) (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(dir, "server.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another chatlog server holds %s (chatlog server --stop ends it): %w", f.Name(), err)
	}
	// the pid, for --stop
	if err := f.Truncate(0); err == nil {
		f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	}
	return func() { f.Close() }, nil
}

// startServer starts `chatlog server` in the background when nothing answers on the socket, so the history is searchable
// whenever Claude Code runs, with no service to install. The server's lock makes a second start exit at once.
func startServer(cmd *cli.Command) {
	if c, err := net.DialTimeout("unix", socketPath(cmd), 200*time.Millisecond); err == nil {
		c.Close()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := dataDir(cmd)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	logPath := filepath.Join(dir, "server.log")
	hook.Rotate(logPath)
	out, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer out.Close()
	args := []string{"--data-dir", dir}
	if s := cmd.String("socket"); s != "" {
		args = append(args, "--socket", s)
	}
	c := exec.Command(exe, append(args, "server")...)
	c.Stdout, c.Stderr = out, out
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // its own session: it outlives this MCP server and its terminal
	if c.Start() == nil {
		c.Process.Release()
	}
}

// variant is one retrieval setting the eval compares.
type variant struct {
	name, mode, form string
}

var variants = []variant{
	{"vector", search.ModeVector, ""},
	{"fts", search.ModeFTS, ""},
	{"fused", search.ModeFused, ""},
	{"rerank head", search.ModeRerank, search.FormHead},
	{"rerank words-answer", search.ModeRerank, search.FormWordsAnswer},
	{"rerank window", search.ModeRerank, search.FormWindow},
}

func evalCmd() *cli.Command {
	return &cli.Command{
		Name: "eval", Usage: "hit@1, hit@5, MRR and p95 of each retrieval variant", ArgsUsage: "FILE",
		Flags: []cli.Flag{&cli.StringFlag{Name: "since", Usage: "scope of the search"}, &cli.StringFlag{Name: "repo", Usage: "scope; / also takes the base project"}, &cli.BoolFlag{Name: "misses", Usage: "print each question's rank per variant"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			b, err := os.ReadFile(cmd.Args().First())
			if err != nil {
				return err
			}
			var qs []eval.Question
			if err := json.Unmarshal(b, &qs); err != nil {
				return err
			}
			c := api.NewClient(socketPath(cmd))
			fmt.Printf("%d questions, scope since=%q\n%-26s %6s %6s %6s %8s %s\n", len(qs), cmd.String("since"), "variant", "hit@1", "hit@5", "MRR", "p95", "degraded")
			for _, v := range variants {
				var score eval.Score
				degraded := 0
				for _, q := range qs {
					req := search.Request{Query: q.Q, Limit: 20, Since: cmd.String("since"), Repo: cmd.String("repo"), Mode: v.mode, Form: v.form}
					start := time.Now()
					resp, err := c.Search(ctx, req)
					if err != nil {
						return fmt.Errorf("%s %q: %w", v.name, q.Q, err)
					}
					degraded += len(resp.Degraded)
					got := make([]string, len(resp.Hits))
					for i, h := range resp.Hits {
						got[i] = h.UUID
					}
					rank := eval.Rank(got, q.Expect)
					score.Add(rank, time.Since(start))
					if cmd.Bool("misses") {
						fmt.Printf("  %-26s rank %-3s %s\n", v.name, strconv.Itoa(rank), oneLine(q.Q, 60))
					}
				}
				r := score.Result()
				fmt.Printf("%-26s %6.2f %6.2f %6.3f %8v %d\n", v.name, r.Hit1, r.Hit5, r.MRR, r.P95.Round(time.Millisecond), degraded)
			}
			return nil
		},
	}
}
