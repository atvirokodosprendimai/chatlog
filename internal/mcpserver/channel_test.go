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
	if err := os.WriteFile(events, []byte(`{"project":"KEY","prefix":"agent/old","seq":1,"key":"agent/old/000001","item":"before"}`+"\n"), 0o600); err != nil {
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
				Filter: channel.Filter{Projects: []string{"KEY"}, Prefixes: []string{"agent/", "global/core/"}}}})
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
	if _, err := f.WriteString(`{"project":"OTHER","prefix":"agent/y","seq":1,"key":"agent/y/000001","item":"not mine"}` + "\n" +
		`{"project":"KEY","prefix":"agent/chanemit","seq":3,"key":"agent/chanemit/000003","item":"done chat task/chanemit abc"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	wake <- struct{}{}
	n := next()
	params, _ := n["params"].(map[string]any)
	meta, _ := params["meta"].(map[string]any)
	if n["method"] != "notifications/claude/channel" || params["content"] != "agent/chanemit 3 done chat task/chanemit abc" ||
		meta["seq"] != "3" || meta["key"] != "agent/chanemit/000003" || meta["project"] != "KEY" || meta["prefix"] != "agent/chanemit" {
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

// channelFor: off makes nothing; on makes the ports with this session's project and prefixes; a watcher that cannot
// be made (here: the data dir does not exist) is an error, and Serve then runs without the channel.
func TestChannelForMakesThePortsOrSaysWhyNot(t *testing.T) {
	here := project.ID{Key: "KEY", Name: "x"}
	if ch, err := channelFor(channelForIn{Ctx: t.Context(), Here: here}); ch != nil || err != nil {
		t.Fatalf("off: %v %v", ch, err)
	}
	dir := t.TempDir()
	on := ChannelIn{On: true, EventsPath: filepath.Join(dir, "queue-events.jsonl"), Prefixes: []string{"agent/"}}
	ch, err := channelFor(channelForIn{Ctx: t.Context(), Channel: on, Here: here})
	if runtime.GOOS != "linux" {
		if !errors.Is(err, channel.ErrUnsupported) || ch != nil {
			t.Fatalf("no inotify here: %v %v", ch, err)
		}
		return
	}
	if err != nil || ch == nil || ch.Watch == nil || ch.Projects == nil ||
		!slices.Equal(ch.Filter.Projects, []string{"KEY"}) || !slices.Equal(ch.Filter.Prefixes, []string{"agent/"}) {
		t.Fatalf("on: %+v %v", ch, err)
	}
	on.EventsPath = filepath.Join(dir, "no-such-dir", "queue-events.jsonl")
	if ch, err := channelFor(channelForIn{Ctx: t.Context(), Channel: on, Here: here}); ch != nil || err == nil {
		t.Fatalf("a data dir that does not exist: %v %v", ch, err)
	}
}

// The knowledge window is the global note's value read through the server; no note is "" (the channel's default).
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
	if v, err := windowNote(t.Context(), c); v != "" || err != nil {
		t.Fatalf("no note: %q %v", v, err)
	}
	if _, err := st.KVWrite(t.Context(), store.GlobalProject, map[string]string{channel.KnowledgeWindowNote: "45s owner 12-11"}, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := windowNote(t.Context(), c); v != "45s owner 12-11" || err != nil {
		t.Fatalf("the note: %q %v", v, err)
	}
}
