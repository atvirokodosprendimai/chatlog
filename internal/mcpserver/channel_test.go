// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/channel"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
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
	go func() {
		done <- serve(ctx, stdioIn{Server: newServerFor(nil, "test", project.ID{Key: "KEY", Name: "x"}), Stdin: inR, Stdout: outW,
			Log: func(s string) { t.Log(s) },
			Channel: &channel.RunIn{File: channel.OSFile{Path: events}, Watch: wake,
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
	go func() { _ = serve(ctx, stdioIn{Server: srv, Stdin: inR, Stdout: outW, Log: func(string) {}}) }()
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
}
