// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/hermes/hermestest"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// releaseCommit is the release a rollback goes back to: a chatlog from before Hermes, kv_fts and hermes.json.
const releaseCommit = "5c70a56"

// buildRelease builds chatlog at releaseCommit from this repository's history. A tree without that history (a
// release tarball) cannot build it: the test says so and skips.
func buildRelease(t *testing.T) string {
	t.Helper()
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skipf("no git history here, so no release to build: %v", err)
	}
	if err := exec.Command("git", "-C", strings.TrimSpace(string(top)), "cat-file", "-e", releaseCommit+"^{commit}").Run(); err != nil {
		t.Skipf("commit %s is not in this clone", releaseCommit)
	}
	src := t.TempDir()
	tarball := exec.Command("git", "-C", strings.TrimSpace(string(top)), "archive", releaseCommit)
	untar := exec.Command("tar", "-x", "-C", src)
	pipe, err := tarball.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	untar.Stdin = pipe
	if err := untar.Start(); err != nil {
		t.Fatal(err)
	}
	if err := tarball.Run(); err != nil {
		t.Fatal(err)
	}
	if err := untar.Wait(); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(src, "chatlog-release")
	build := exec.Command("go", "build", "-o", bin, "./cmd/chatlog")
	build.Dir = src
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", releaseCommit, err, out)
	}
	return bin
}

func cp(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to+".new", b, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(to+".new", to); err != nil { // the way a package manager replaces it
		t.Fatal(err)
	}
}

// Rollback: this chatlog installs with --hermes, reads Hermes and writes notes (kv_fts made); then the release binary
// takes the same path, as a downgrade does, and every command of it works on the same config and data dir, the server
// included; a note it writes is found by this chatlog's lookup by words afterwards (the triggers live in the file).
// An e2e with real binaries and a real server process: it builds a release (tens of seconds) and waits for a socket
// on the wall clock, bounded, so it takes longer than a unit test.
func TestReleaseBinaryAcceptsWhatThisInstallWrote(t *testing.T) {
	release := buildRelease(t)
	h := newHome(t)
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	h.env = append(h.env, "CHATLOG_SOCKET="+sock)
	bin := filepath.Join(h.dir, "bin", "chatlog") // the one path both versions take, in turn
	if err := os.MkdirAll(filepath.Dir(bin), 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(stdin string, args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Env, c.Dir, c.Stdin = h.env, h.dir, strings.NewReader(stdin)
		out, err := c.CombinedOutput()
		return string(out), err
	}

	cp(t, built, bin)
	db := hermestest.New(t, h.path(".hermes/state.db"), "WAL")
	db.Session("s1", "", 1)
	db.Add(hermestest.Msg{Session: "s1", Role: "user", Content: "what does quokkafile hold", Time: 1})
	db.Add(hermestest.Msg{Session: "s1", Role: "assistant", Content: "the deploy keys list", Time: 2})
	for _, args := range [][]string{{"install", "--hermes", "--bin", bin}, {"ingest", "--all"}} {
		if out, err := run("", args...); err != nil {
			t.Fatalf("this chatlog %v: %v\n%s", args, err, out)
		}
	}
	if _, err := os.Stat(h.path(".config/chatlog/hermes.json")); err != nil {
		t.Fatalf("install --hermes wrote no hermes.json: %v", err)
	}
	// wake.json, the other side file this chatlog reads, stands beside hermes.json when the release takes over
	wake := `{"wake":{"chat_bytes":20000,"commands":[{"name":"echo","argv":["echo","state"]}]}}`
	if err := os.WriteFile(h.path(".config/chatlog/wake.json"), []byte(wake), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := run("", "wake", "--kind", "start"); err != nil || strings.Contains(out, "does not read") || strings.Contains(out, "warning") {
		t.Fatalf("this chatlog with wake.json and hermes.json: %v\n%s", err, out)
	}

	cp(t, release, bin) // the rollback
	refused := func(out string) bool {
		return strings.Contains(out, "does not read as chatlog") || strings.Contains(out, "schema:") || strings.Contains(out, "migrate:")
	}
	start := `{"session_id":"r1","cwd":"` + h.dir + `","hook_event_name":"SessionStart","source":"startup"}`
	for _, c := range []struct {
		stdin string
		args  []string
	}{
		// no doctor: a release's doctor asks for the starter notes and its own rule in the skill, which this install no
		// longer writes; it says so as FAIL lines, never as a config it cannot read
		{"", []string{"install"}}, {"", []string{"install", "--dry-run"}},
		{"", []string{"ingest", "--all"}}, {"", []string{"events"}}, {"", []string{"export"}}, {"", []string{"project"}},
		{"", []string{"project", "ls"}}, {"", []string{"instructions"}}, {"", []string{"instructions", "--core"}},
		{"", []string{"wake", "--kind", "start"}}, {start, []string{"hook", "SessionStart"}},
	} {
		out, err := run(c.stdin, c.args...)
		if err != nil || refused(out) {
			t.Fatalf("release %v: %v\n%s", c.args, err, out)
		}
	}
	if out, err := run("", "import-aam", h.path("none.db")); err == nil || refused(out) || !strings.Contains(out, "none.db") {
		t.Fatalf("release import-aam of a missing file: %v\n%s", err, out) // fails on the file, never on the config
	}
	if log, err := os.ReadFile(h.path(".local/share/chatlog/hooks.log")); err == nil && refused(string(log)) {
		t.Fatalf("release hook: %s", log)
	}

	srv := exec.Command(bin, "server", "--idle", "0", "--interval", "1h")
	srv.Env, srv.Dir = h.env, h.dir
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Wait() }()
	t.Cleanup(func() {
		run("", "server", "--stop")
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			srv.Process.Kill()
		}
	})
	up := false
	for range 100 { // wall time: a real server binds a real socket; 10 s at most
		if _, err := run("", "status"); err == nil {
			up = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !up {
		t.Fatal("the release server did not answer within 10 s")
	}
	out, err := run("", "search", "quokkafile")
	if err != nil || !strings.Contains(out, "deploy keys") {
		t.Fatalf("release search of a Hermes exchange: %v\n%s", err, out)
	}
	if out, err := run(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`+"\n", "mcp"); err != nil || !strings.Contains(out, "How to use chatlog") {
		t.Fatalf("release mcp: %v\n%s", err, out)
	}
	var row struct {
		UUID string `json:"uuid"`
	}
	exp, _ := run("", "export")
	for _, l := range strings.Split(exp, "\n") {
		if strings.Contains(l, "quokkafile") {
			json.Unmarshal([]byte(l), &row)
		}
	}
	qs := h.path("q.json")
	if err := os.WriteFile(qs, []byte(`[{"q":"quokkafile","expect":["`+row.UUID+`"]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	// eval scores the vector variant too, and this home has no embedder: the release says so, as on any data dir
	if out, err := run("", "eval", qs); refused(out) || err != nil && !strings.Contains(out, "embedder not configured") {
		t.Fatalf("release eval: %v\n%s", err, out)
	}
	ctx := context.Background()
	if _, err := api.NewClient(sock).KVWrite(ctx, api.KVWriteRequest{Project: "p", Set: map[string]string{"fact/rollback": "the wombat rule"}}); err != nil {
		t.Fatalf("release kv write: %v", err)
	}
	if out, err := run("", "server", "--stop"); err != nil {
		t.Fatalf("release server --stop: %v\n%s", err, out)
	}
	if out, err := run("", "forget", "--session", "no-such-session"); err != nil || refused(out) {
		t.Fatalf("release forget: %v\n%s", err, out)
	}

	st, err := store.Open(h.path(".local/share/chatlog/chatlog.db")) // this chatlog again, on what the release wrote
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got, err := st.KVFind(ctx, store.KVFindIn{Project: "p", Query: "wombat"}); err != nil || len(got) != 1 {
		t.Fatalf("a note the release wrote is not in kv_fts: %+v %v", got, err)
	}
}
