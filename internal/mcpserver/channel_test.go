// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/channel"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// wakeWatcher is the fake Watcher: Wait returns when the test sends on wake.
type wakeWatcher chan struct{}

func (w wakeWatcher) Wait(ctx context.Context) error {
	select {
	case <-w:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sizedFile is the real events file, telling the test when the emitter took its start (its first Size).
type sizedFile struct {
	channel.OSFile
	once  sync.Once
	sized chan struct{}
}

func (s *sizedFile) Size() (int64, error) {
	n, err := s.OSFile.Size()
	s.once.Do(func() { close(s.sized) })
	return n, err
}

// The stdio server, as Claude Code drives it: initialize declares claude/channel; after notifications/initialized a
// push appended to the events file comes out on stdout as one notifications/claude/channel with the item and its meta;
// another project's push does not. The events file is a real file in a temp dir; the watcher is the fake.
func TestStdioServerSendsAPushAsAChannelNotification(t *testing.T) {
	events := filepath.Join(t.TempDir(), "queue-events.jsonl")
	if err := os.WriteFile(events, []byte(`{"project":"KEY","prefix":"team/old","seq":1,"key":"team/old/000001","item":"before"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wake := wakeWatcher(make(chan struct{}))
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	file := &sizedFile{OSFile: channel.OSFile{Path: events}, sized: make(chan struct{})}
	go func() {
		done <- serve(ctx, stdioIn{Server: newServerFor(nil, "test", project.ID{Key: "KEY", Name: "x"}), Stdin: inR, Stdout: outW,
			Log: func(s string) { t.Log(s) },
			Channel: &channel.RunIn{File: file, Watch: wake,
				Filter: channel.Filter{Projects: []string{"KEY"}, Prefixes: []string{"team/", "global/desk/"}}}})
	}()
	out := bufio.NewScanner(outR)
	next := func() map[string]any {
		t.Helper()
		if !out.Scan() {
			t.Fatalf("stdout ended: %v", out.Err())
		}
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("%s: %v", out.Bytes(), err)
		}
		return m
	}
	send := func(s string) {
		t.Helper()
		if _, err := io.WriteString(inW, s+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	init := next()
	caps, _ := init["result"].(map[string]any)["capabilities"].(map[string]any)
	if exp, _ := caps["experimental"].(map[string]any); exp == nil || exp["claude/channel"] == nil {
		t.Fatalf("initialize declares experimental claude/channel: %v", init)
	}
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	<-file.sized // the emitter took its start: what is appended now is new
	f, err := os.OpenFile(events, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"project":"OTHER","prefix":"team/y","seq":1,"key":"team/y/000001","item":"not mine"}` + "\n" +
		`{"project":"KEY","prefix":"team/chanemit","seq":3,"key":"team/chanemit/000003","item":"done chat job/chanemit abc"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	wake <- struct{}{}
	n := next()
	params, _ := n["params"].(map[string]any)
	meta, _ := params["meta"].(map[string]any)
	if n["method"] != "notifications/claude/channel" || params["content"] != "team/chanemit 3 done chat job/chanemit abc" ||
		meta["seq"] != "3" || meta["key"] != "team/chanemit/000003" || meta["project"] != "KEY" || meta["prefix"] != "team/chanemit" {
		t.Fatalf("the push as one channel notification (the old line and another project's are not sent): %v", n)
	}
	inW.Close() // stdin ends: the server returns
	if err := <-done; err != nil {
		t.Fatalf("serve: %v", err)
	}
}

// With the channel off nothing is declared: a client that does not load channels sees the server as before.
func TestNoChannelDeclaresNoCapability(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := newServerFor(nil, "test", project.ID{Key: "KEY", Name: "x"})
	done := make(chan error, 1)
	go func() { done <- serve(ctx, stdioIn{Server: srv, Stdin: inR, Stdout: outW, Log: func(string) {}}) }()
	go func() {
		_, _ = io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`+"\n")
	}()
	out := bufio.NewScanner(outR)
	if !out.Scan() {
		t.Fatal(out.Err())
	}
	var m map[string]any
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	caps, _ := m["result"].(map[string]any)["capabilities"].(map[string]any)
	if _, has := caps["experimental"]; has {
		t.Fatalf("no channel, no experimental capability: %v", caps)
	}
	inW.Close()
	if err := <-done; err != nil { // joined: mcp-go's stdio session is one package value, the next test's serve must not overlap
		t.Fatalf("serve: %v", err)
	}
}

// The --channel / CHATLOG_CHANNEL word: a word the server cannot read turns the channel off with a warning and never
// stops the MCP server (a bool flag refused "off" and the whole server exited).
func TestChannelSwitchReadsOnAndOffWords(t *testing.T) {
	for v, want := range map[string]bool{"": true, "on": true, "1": true, "TRUE": true, "yes": true, "off": false, "0": false, "false": false, " No ": false} {
		if on, warn := ChannelSwitch(v); on != want || warn != "" {
			t.Errorf("%q: on %v warn %q, want on %v and no warning", v, on, warn, want)
		}
	}
	if on, warn := ChannelSwitch("maybe"); on || !strings.Contains(warn, `"maybe"`) {
		t.Errorf("an unknown word: on %v warn %q, want off with a warning naming it", on, warn)
	}
}

func TestKnowledgeSwitchReadsTheSameWords(t *testing.T) {
	for v, want := range map[string]bool{"": true, "on": true, "off": false, "no": false} {
		if on, warn := KnowledgeSwitch(v); on != want || warn != "" {
			t.Errorf("%q: on %v warn %q, want on %v and no warning", v, on, warn, want)
		}
	}
	if on, warn := KnowledgeSwitch("maybe"); on || !strings.Contains(warn, `"maybe"`) || !strings.Contains(warn, "CHATLOG_CHANNEL_KNOWLEDGE") {
		t.Errorf("an unknown word: on %v warn %q, want off with a warning naming it and its variable", on, warn)
	}
}

// channelRoles is a made-up setup resolved from role notes.
func channelRoles(notes map[string]string) system.Roles {
	var in system.ResolveIn
	for k, v := range notes {
		in.Notes = append(in.Notes, system.Note{Key: system.Root + k, Value: v})
	}
	return system.Resolve(in).Roles
}

// channelFor: off makes nothing; on makes the ports with this session's project and prefixes (the flag's, else the
// channel role's); a watcher that cannot be made (here: the data dir does not exist) is an error, and Serve then runs
// without the channel.
func TestChannelForMakesThePortsOrSaysWhyNot(t *testing.T) {
	here := project.ID{Key: "KEY", Name: "x"}
	if ch, err := channelFor(channelForIn{Ctx: t.Context(), Here: here}); ch != nil || err != nil {
		t.Fatalf("off: %v %v", ch, err)
	}
	dir := t.TempDir()
	roles := channelRoles(map[string]string{"channel": "team/ global/desk/"})
	events := filepath.Join(dir, "queue-events.jsonl")
	for _, c := range []struct {
		name string
		in   ChannelIn
		want []string
	}{
		{"the flag's prefixes", ChannelIn{On: true, EventsPath: events, Prefixes: []string{"crew/"}, Roles: roles}, []string{"crew/"}},
		{"no flag: the channel role", ChannelIn{On: true, EventsPath: events, Roles: roles}, []string{"team/", "global/desk/"}},
		{"no flag, no role note: none", ChannelIn{On: true, EventsPath: events}, nil},
	} {
		ch, err := channelFor(channelForIn{Ctx: t.Context(), Channel: c.in, Here: here})
		if runtime.GOOS != "linux" {
			if !errors.Is(err, channel.ErrUnsupported) || ch != nil {
				t.Fatalf("no inotify here: %v %v", ch, err)
			}
			return
		}
		if err != nil || ch == nil || ch.Watch == nil || ch.Projects == nil ||
			!slices.Equal(ch.Filter.Projects, []string{"KEY"}) || !slices.Equal(ch.Filter.Prefixes, c.want) ||
			ch.Filter.Roles.Value("channel") != c.in.Roles.Value("channel") {
			t.Fatalf("%s: %+v %v", c.name, ch, err)
		}
	}
	// Knowledge on: the wake follows, the window note and the mode note are wired (read through the server when the
	// channel runs, so only set here); knowledge off: none of the three.
	know := ChannelIn{On: true, Knowledge: true, EventsPath: events, Roles: roles}
	if ch, err := channelFor(channelForIn{Ctx: t.Context(), Channel: know, Here: here}); err != nil || ch == nil ||
		ch.Follows == nil || ch.Window == nil || ch.Mode == nil || !ch.Filter.Knowledge {
		t.Fatalf("knowledge on: %+v %v", ch, err)
	}
	plain := ChannelIn{On: true, EventsPath: events, Roles: roles}
	if ch, err := channelFor(channelForIn{Ctx: t.Context(), Channel: plain, Here: here}); err != nil || ch == nil ||
		ch.Follows != nil || ch.Window != nil || ch.Mode != nil || ch.Filter.Knowledge {
		t.Fatalf("knowledge off: %+v %v", ch, err)
	}
	on := ChannelIn{On: true, EventsPath: filepath.Join(dir, "no-such-dir", "queue-events.jsonl"), Prefixes: []string{"team/"}}
	if ch, err := channelFor(channelForIn{Ctx: t.Context(), Channel: on, Here: here}); ch != nil || err == nil {
		t.Fatalf("a data dir that does not exist: %v %v", ch, err)
	}
}

// The knowledge window is the global note's value read through the server, the note under the hooks prefix of the roles;
// no note is "" (the channel's default).
func TestWindowNoteReadsTheGlobalNote(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	c := api.NewClient(sock)
	c.Own = "p" // the channel's own project, as hereOf marks it
	roles := channelRoles(map[string]string{"hooks": "ctl/"})
	if v, err := windowNote(t.Context(), c, roles); v != "" || err != nil {
		t.Fatalf("no note: %q %v", v, err)
	}
	if _, err := st.KVWrite(t.Context(), store.GlobalProject, map[string]string{"global/ctl/channel/knowledge/window": "45s why"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := windowNote(t.Context(), c, roles); v != "45s why" || err != nil {
		t.Fatalf("the note: %q %v", v, err)
	}
	if v, err := windowNote(t.Context(), c, system.Roles{}); v != "" || err != nil {
		t.Fatalf("the default hooks prefix holds no note: %q %v", v, err)
	}
	// the follow lines are read under the wake role's prefix: a made-up one, and none under the default
	boot := channelRoles(map[string]string{"wake": "boot/", "scope": "zone/"})
	if _, err := st.KVWrite(t.Context(), store.GlobalProject, map[string]string{"global/boot/follow/1": "zone/north 0"}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := followPrefixes(t.Context(), c, "p", boot); err != nil || !slices.Contains(got.All, "zone/north") || len(got.Own) != 0 {
		t.Fatalf("follow lines under boot/: the global line is in All and never in Own: %+v %v", got, err)
	}
	// the project's own follow line is in both lists; the own list holds only it
	if _, err := st.KVWrite(store.WithOwn(t.Context(), "p"), "p", map[string]string{"boot/follow/2": "zone/south 0"}, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := followPrefixes(t.Context(), c, "p", boot); err != nil || !slices.Equal(got.All, []string{"zone/north", "zone/south"}) || !slices.Equal(got.Own, []string{"zone/south"}) {
		t.Fatalf("follow lines of both layers, and the project's own alone: %+v %v", got, err)
	}
	if got, err := followPrefixes(t.Context(), c, "p", system.Roles{}); err != nil || slices.Contains(got.All, "zone/north") || len(got.Own) != 0 {
		t.Fatalf("the default wake prefix holds no such line: %+v %v", got, err)
	}
}

// The knowledge mode note is read in the session's project first, then in a project it uses, then the global one; no
// note anywhere is "" (the channel's default, all). The session names its project by the full key (as hereOf resolves
// it) while the store marks the project's own rows by a shorter label; the used project's label sorts before it, so a
// pick by row order or by label would take the used note over the own one.
func TestModeNoteReadsOwnThenUsedThenGlobal(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	ctx := t.Context()
	keyP := "ffff444" + strings.Repeat("0", 33)
	if err := st.AddAlias(ctx, keyP, "p"); err != nil {
		t.Fatal(err)
	}
	c := api.NewClient(sock)
	c.Own = keyP
	roles := channelRoles(map[string]string{"hooks": "ctl/"})
	if _, err := st.KVWrite(store.WithOwn(ctx, "p"), "p", map[string]string{"rule/p": "a note of p"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := modeNote(ctx, c, keyP, roles); v != "" || err != nil {
		t.Fatalf("no note: %q %v", v, err)
	}
	if _, err := st.KVWrite(ctx, store.GlobalProject, map[string]string{"global/ctl/channel/knowledge/mode": "all global"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := modeNote(ctx, c, keyP, roles); v != "all global" || err != nil {
		t.Fatalf("the global note: %q %v", v, err)
	}
	keyLib := "bbbb222" + strings.Repeat("0", 33)
	if err := st.AddAlias(ctx, keyLib, "ALib"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(store.WithOwn(ctx, "ALib"), "ALib", map[string]string{"ctl/channel/knowledge/mode": "scoped lib"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := modeNote(ctx, c, keyP, roles); v != "all global" || err != nil {
		t.Fatalf("a project p does not use is not read: %q %v", v, err)
	}
	if _, err := st.KVWrite(store.WithOwn(ctx, "p"), "p", map[string]string{store.UsesKey: "ALib"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := modeNote(ctx, c, keyP, roles); v != "scoped lib" || err != nil {
		t.Fatalf("the used project's note: %q %v", v, err)
	}
	if _, err := st.KVWrite(store.WithOwn(ctx, "p"), "p", map[string]string{"ctl/channel/knowledge/mode": "all own"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := modeNote(ctx, c, keyP, roles); v != "all own" || err != nil {
		t.Fatalf("the own note: %q %v", v, err)
	}
	if v, err := modeNote(ctx, c, keyP, system.Roles{}); v != "" || err != nil {
		t.Fatalf("the default hooks prefix holds no note: %q %v", v, err)
	}
}

// stdioFirstChannelNote serves run (its File and Watch are set here) through the stdio server, appends lines to the
// events file once the emitter has sized it, and returns the params of the first notification the client receives.
func stdioFirstChannelNote(t *testing.T, run *channel.RunIn, lines string) map[string]any {
	t.Helper()
	events := filepath.Join(t.TempDir(), "queue-events.jsonl")
	if err := os.WriteFile(events, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wake := wakeWatcher(make(chan struct{}))
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	file := &sizedFile{OSFile: channel.OSFile{Path: events}, sized: make(chan struct{})}
	run.File, run.Watch = file, wake
	go func() {
		done <- serve(ctx, stdioIn{Server: newServerFor(nil, "test", project.ID{Key: "KEY", Name: "x"}), Stdin: inR, Stdout: outW,
			Log: func(s string) { t.Log(s) }, Channel: run})
	}()
	out := bufio.NewScanner(outR)
	send := func(s string) {
		t.Helper()
		if _, err := io.WriteString(inW, s+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	next := func() map[string]any {
		t.Helper()
		if !out.Scan() {
			t.Fatalf("stdout ended: %v", out.Err())
		}
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("%s: %v", out.Bytes(), err)
		}
		return m
	}
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	next()
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	<-file.sized
	f, err := os.OpenFile(events, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(lines); err != nil {
		t.Fatal(err)
	}
	f.Close()
	wake <- struct{}{}
	params, _ := next()["params"].(map[string]any)
	inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("serve: %v", err)
	}
	return params
}

// An agent's push reaches the session its coordinator note names and not another: through the stdio server, with the
// coordinator read by a fake port (made-up agents and session ids). The other session's push comes first in the file, so
// the first notification being the own one shows the other was not sent.
func TestStdioServerSendsAnAgentPushOnlyToItsCoordinator(t *testing.T) {
	const own, other = "11111111-aaaa-4bbb-8ccc-000000000001", "22222222-aaaa-4bbb-8ccc-000000000002"
	coords := map[string]string{"crewa": own, "crewb": other}
	params := stdioFirstChannelNote(t, &channel.RunIn{
		Filter: channel.Filter{Projects: []string{"KEY"}, Prefixes: []string{"agent/"}, Session: own},
		Coord: func(_ context.Context, project, agent string) (string, error) {
			if project != "KEY" {
				t.Errorf("the coordinator is read in the event's project: %q", project)
			}
			return coords[agent], nil
		}},
		`{"project":"KEY","prefix":"agent/crewb","seq":1,"key":"agent/crewb/000001","item":"for the other"}`+"\n"+
			`{"project":"KEY","prefix":"agent/crewa","seq":2,"key":"agent/crewa/000002","item":"for me"}`+"\n")
	if params["content"] != "agent/crewa 2 for me" {
		t.Fatalf("the own agent's push comes first (the other session's agent is not sent): %v", params)
	}
}

// After a /clear the coordinator session has a new id while this server keeps the old one from its env: a push whose
// coordinator differs but began by clear is sent, one whose coordinator began by startup is not (made-up ids). The
// startup coordinator's push comes first, so the first notification being the successor's shows it was not sent.
func TestStdioServerSendsAnAgentPushOfASuccessorCoordinator(t *testing.T) {
	const own, other, successor = "11111111-aaaa-4bbb-8ccc-000000000001", "22222222-aaaa-4bbb-8ccc-000000000002", "33333333-aaaa-4bbb-8ccc-000000000003"
	coords := map[string]string{"crewb": other, "crewc": successor}
	born := map[string]string{other: "startup", successor: "clear"}
	var mu sync.Mutex
	var asked []string
	params := stdioFirstChannelNote(t, &channel.RunIn{
		Filter: channel.Filter{Projects: []string{"KEY"}, Prefixes: []string{"agent/"}, Session: own},
		Coord:  func(_ context.Context, _, agent string) (string, error) { return coords[agent], nil },
		Born: func(_ context.Context, session string) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, session)
			return born[session], nil
		}},
		`{"project":"KEY","prefix":"agent/crewb","seq":1,"key":"agent/crewb/000001","item":"for the other"}`+"\n"+
			`{"project":"KEY","prefix":"agent/crewc","seq":2,"key":"agent/crewc/000002","item":"after the clear"}`+"\n")
	if params["content"] != "agent/crewc 2 after the clear" {
		t.Fatalf("the successor's push comes first (the startup coordinator's is not sent): %v", params)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(asked, []string{other, successor}) {
		t.Fatalf("how each coordinator began is asked once per push: %v", asked)
	}
}

// A start that cannot be read is a doubt: the push is sent (a push is never lost).
func TestStdioServerSendsAnAgentPushWhenTheCoordinatorsStartIsNotReadable(t *testing.T) {
	const own, other = "11111111-aaaa-4bbb-8ccc-000000000001", "22222222-aaaa-4bbb-8ccc-000000000002"
	params := stdioFirstChannelNote(t, &channel.RunIn{
		Filter: channel.Filter{Projects: []string{"KEY"}, Prefixes: []string{"agent/"}, Session: own},
		Coord:  func(context.Context, string, string) (string, error) { return other, nil },
		Born: func(context.Context, string) (string, error) {
			return "", errors.New("a server from before /session/born")
		}},
		`{"project":"KEY","prefix":"agent/crewb","seq":1,"key":"agent/crewb/000001","item":"unknown start"}`+"\n")
	if params["content"] != "agent/crewb 1 unknown start" {
		t.Fatalf("the push is sent: %v", params)
	}
}

// The client asks the server how a session began: the source of its earliest SessionStart row, "" for none.
func TestBornReadsHowASessionBeganThroughTheServer(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.AddEvent(t.Context(), store.Event{Event: "SessionStart", Session: "s1", Input: "clear"}); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	c := api.NewClient(sock)
	for session, want := range map[string]string{"s1": "clear", "s2": ""} {
		if out, err := c.Born(t.Context(), api.BornIn{Session: session}); err != nil || out.Source != want {
			t.Errorf("session %s: %+v %v, want source %q", session, out, err, want)
		}
	}
}

// The coordinator note is the project's own fleet/coord/<agent> row, read through the server: no note is "", and a
// global row of that key is not the project's.
func TestCoordNoteReadsTheProjectsOwnNote(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: api.Handler(&search.Service{Store: st}, nil)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	c := api.NewClient(sock)
	c.Own = "p"
	if v, err := coordNote(t.Context(), c, "p", "crewa"); v != "" || err != nil {
		t.Fatalf("no note: %q %v", v, err)
	}
	if _, err := st.KVWrite(t.Context(), store.GlobalProject, map[string]string{"global/fleet/coord/crewa": "99999999-aaaa-4bbb-8ccc-000000000009"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := coordNote(t.Context(), c, "p", "crewa"); v != "" || err != nil {
		t.Fatalf("a global row is not the project's: %q %v", v, err)
	}
	if _, err := st.KVWrite(store.WithOwn(t.Context(), "p"), "p", map[string]string{"fleet/coord/crewa": "11111111-aaaa-4bbb-8ccc-000000000001"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := coordNote(t.Context(), c, "p", "crewa"); v != "11111111-aaaa-4bbb-8ccc-000000000001" || err != nil {
		t.Fatalf("the project's note: %q %v", v, err)
	}
	if v, err := coordNote(t.Context(), c, "p", "crewb"); v != "" || err != nil {
		t.Fatalf("another agent has no note: %q %v", v, err)
	}
}
