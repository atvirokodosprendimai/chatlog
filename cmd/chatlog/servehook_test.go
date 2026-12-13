// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/hook"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A forwarded failure is handled on the server's store, for the project the client named: the event row is the
// server's, the hook/on note the server holds counts it, though the event's cwd does not exist where the server runs.
func TestServeHookRunsTheHookOnTheServersStore(t *testing.T) {
	ctx := context.Background()
	dir, st := ownStore(t)
	t.Cleanup(func() { st.Close() })
	if _, err := st.KVWrite(store.WithOwn(ctx, "p1"), "p1", map[string]string{"hook/on/posttool/fail": "on", "hook/on/posttool/fail/tool": "Bash",
		"hook/on/posttool/fail/err": "yes", "hook/on/posttool/fail/action": "inc"}, nil); err != nil {
		t.Fatal(err)
	}
	input := `{"session_id":"s1","cwd":"/no/such/fleet/checkout","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"go test ./x"},"error":"Exit code 1"}`
	serveHook(ctx, serveHookIn{Dir: dir, Svc: &search.Service{Store: st}}, api.HookRequest{Event: "PostToolUseFailure", Input: json.RawMessage(input), Project: "p1"})
	h := sha256.Sum256([]byte("go test ./x"))
	key := "counter/hook/fail/s1/" + hex.EncodeToString(h[:])[:16]
	sum, err := st.KVSum(ctx, store.KVSumIn{Project: "p1", Paths: []string{key}})
	if err != nil || sum.Sums[key].Total != 1 {
		t.Fatalf("the server's note counted the failure in p1: %v %+v", err, sum)
	}
	evs, err := st.Events(ctx, "s1", 10)
	if err != nil || len(evs) == 0 || evs[0].Event != "PostToolUseFailure" {
		t.Fatalf("the event row is in the server's store: %v %+v", err, evs)
	}
	if b, err := os.ReadFile(hook.LogPath(dir)); err == nil {
		t.Fatalf("hook.Run failed on the server: %s", b)
	}
}

// transcriptLines is one exchange in the shape internal/hook's transcript fixture has, its prompt carrying word.
func transcriptLines(word string) string {
	return `{"type":"user","uuid":"u1","sessionId":"s1","cwd":"/u/webshop","timestamp":"2026-11-08T09:00:00Z","origin":{"kind":"human"},"message":{"content":"what changed ` + word + `"}}` + "\n" +
		`{"type":"assistant","uuid":"a1","sessionId":"s1","timestamp":"2026-11-08T09:00:05Z","message":{"content":[{"type":"text","text":"two files"}]}}` + "\n"
}

// writeTranscript writes text to p, making its directory.
func writeTranscript(t *testing.T, p, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A forwarded event names its transcript by a path on the server's host, and anyone on the socket can send one: a
// transcript outside the server's --source list is never read (no file of the host is ingested on a caller's word),
// while one under a source is read as on a laptop. The refusal is in the server's hooks.log.
func TestServeHookReadsOnlyTranscriptsUnderItsSources(t *testing.T) {
	ctx := context.Background()
	dir, st := ownStore(t)
	t.Cleanup(func() { st.Close() })
	src := t.TempDir()
	outside := writeTranscript(t, filepath.Join(t.TempDir(), "s1.jsonl"), transcriptLines("FOREIGNMARKER"))
	inside := writeTranscript(t, filepath.Join(src, "proj", "s1.jsonl"), transcriptLines("FOREIGNMARKER"))
	found := func() int {
		ids, err := st.FTS(ctx, "FOREIGNMARKER", 10, store.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		return len(ids)
	}
	stop := func(field, p string) {
		serveHook(ctx, serveHookIn{Dir: dir, Svc: &search.Service{Store: st}, Sources: []string{src}}, api.HookRequest{Event: "Stop",
			Input: json.RawMessage(fmt.Sprintf(`{"session_id":"s1",%q:%q}`, field, p))})
	}
	for _, field := range []string{"transcript_path", "agent_transcript_path", "Transcript_Path"} {
		if stop(field, outside); found() != 0 {
			t.Fatalf("%s outside the sources was ingested", field)
		}
	}
	if b, _ := os.ReadFile(hook.LogPath(dir)); !strings.Contains(string(b), outside) {
		t.Fatalf("the refusal names the path in hooks.log: %q", b)
	}
	if stop("transcript_path", inside); found() != 1 {
		t.Fatalf("a transcript under a source is ingested: %d", found())
	}
}

// A transcript path under a source that is not a regular file (a FIFO: an open would wait for a writer forever; a
// device such as /dev/zero would be read without end) is refused before anything opens it: serveHook returns.
func TestServeHookNeverOpensATranscriptThatIsNotAFile(t *testing.T) {
	ctx := context.Background()
	dir, st := ownStore(t)
	t.Cleanup(func() { st.Close() })
	src := t.TempDir()
	fifo := filepath.Join(src, "proj", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(fifo), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	serveHook(ctx, serveHookIn{Dir: dir, Svc: &search.Service{Store: st}, Sources: []string{src}}, api.HookRequest{Event: "Stop",
		Input: json.RawMessage(fmt.Sprintf(`{"session_id":"s1","transcript_path":%q}`, fifo))})
	if s, err := st.Stats(ctx); err != nil || s.Chunks != 0 {
		t.Fatalf("nothing ingested: %v %+v", err, s)
	}
}

// A panic in the handler (here: no store) is an error, so POST /hook answers 500: the client logs it loud and does not
// handle the event a second time, as it would after an empty 200 it took for an answer.
func TestServeHookPanicIsAnError(t *testing.T) {
	dir := t.TempDir()
	_, err := serveHook(context.Background(), serveHookIn{Dir: dir, Svc: &search.Service{}}, api.HookRequest{Event: "Stop", Input: json.RawMessage(`{"session_id":"s1"}`)})
	if b, _ := os.ReadFile(hook.LogPath(dir)); err == nil || !strings.Contains(string(b), "panic") {
		t.Fatalf("want an error and the panic in hooks.log: %v %q", err, b)
	}
}
