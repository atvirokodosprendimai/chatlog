// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// fixIn is a doctor --fix run on dir with nothing on the socket.
func fixIn(t *testing.T, dir string, out *bytes.Buffer) vecFixIn {
	return vecFixIn{DataDir: dir, Socket: filepath.Join(testenv.SockDir(t), "none.sock"), Out: out}
}

// migrated reads the meta row of a kind.
func migrated(t *testing.T, dir, kind string) (int64, bool) {
	t.Helper()
	st, err := store.Open(filepath.Join(dir, "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	n, ok, err := st.VectorsMigrated(context.Background(), kind)
	if err != nil {
		t.Fatal(err)
	}
	return n, ok
}

// TestVecFixMissingIsNotRecorded: a batch whose ids are not all in the table after it committed (here the copy port
// reports one short for kv) prints missing 1 for that kind, leaves it unrecorded and fails the run; the other kind is
// recorded.
func TestVecFixMissingIsNotRecorded(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	vecFixture(t, dir)
	var out bytes.Buffer
	in := fixIn(t, dir, &out)
	in.Copy = func(ctx context.Context, st *store.Store, c store.CopyIn) (store.CopyOut, error) {
		r, err := st.CopyChunks(ctx, c)
		if c.Kind == store.ChunkKV {
			r.Present--
		}
		return r, err
	}
	_, err := vecFix(ctx, in)
	if err == nil || !strings.Contains(err.Error(), "kv: 1 chromem vectors without a row") {
		t.Fatalf("err %v, want kv named with its missing count", err)
	}
	if !strings.Contains(out.String(), "kv: chromem 3, chunks 3, copied 3, missing 1") {
		t.Errorf("output:\n%s", out.String())
	}
	if _, ok := migrated(t, dir, store.ChunkKV); ok {
		t.Error("kv recorded as copied with a vector missing")
	}
	if n, ok := migrated(t, dir, store.ChunkExchange); !ok || n != 5 {
		t.Errorf("exchange: %d %v, want 5 true", n, ok)
	}
}

// TestVecFixBatchSizes: any batch size, one that divides the count and one that does not, gives the same rows and
// counts, so the last partial batch and an exact multiple are both flushed and nothing is copied twice.
func TestVecFixBatchSizes(t *testing.T) {
	for _, b := range []int{0, 1, 2, 3, 5, 500} { // 0: the default batch
		dir := t.TempDir()
		want := vecFixture(t, dir)
		in := fixIn(t, dir, &bytes.Buffer{})
		in.Batch = b
		got, err := vecFix(context.Background(), in)
		if err != nil {
			t.Fatalf("batch %d: %v", b, err)
		}
		wantKinds := []vecFixKind{{store.ChunkExchange, 5, 5, 5, 0}, {store.ChunkKV, 3, 3, 3, 0}}
		if !slices.Equal(got.Kinds, wantKinds) {
			t.Errorf("batch %d: %+v, want %+v", b, got.Kinds, wantKinds)
		}
		st, err := store.Open(filepath.Join(dir, "chatlog.db"))
		if err != nil {
			t.Fatal(err)
		}
		for kind, w := range want {
			rows := chunksOf(t, st, kind)
			for id, v := range w {
				if !bitsEqual(rows[id], v) {
					t.Errorf("batch %d: %s %d is %v, chromem held %v", b, kind, id, rows[id], v)
				}
			}
		}
		st.Close()
	}
}

// TestVecFixRefusedWhileLockHeld: a server holds the data dir's lock (on a socket this run does not know, or while it
// starts): the copy is refused and writes nothing.
func TestVecFixRefusedWhileLockHeld(t *testing.T) {
	dir := t.TempDir()
	vecFixture(t, dir)
	unlock, err := lockServer(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	_, err = vecFix(context.Background(), fixIn(t, dir, &bytes.Buffer{}))
	if !errors.Is(err, errServerRunning) {
		t.Fatalf("err %v, want the running-server refusal", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "chatlog.db")); !os.IsNotExist(err) {
		t.Errorf("a refused run opened the store (%v)", err)
	}
}

// TestVecFixReadErrorStillReports: a chromem file that does not decode fails its kind: its line is printed with what
// was read, the kind is not recorded, the run fails naming it, and the other kind is still copied and recorded.
func TestVecFixReadErrorStillReports(t *testing.T) {
	dir := t.TempDir()
	vecFixture(t, dir)
	subs, err := os.ReadDir(filepath.Join(dir, "kv-vectors"))
	if err != nil || len(subs) != 1 {
		t.Fatalf("%d entries %v", len(subs), err)
	}
	cdir := filepath.Join(dir, "kv-vectors", subs[0].Name())
	files, err := os.ReadDir(cdir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.Name() != "00000000.gob" {
			if err := os.WriteFile(filepath.Join(cdir, f.Name()), []byte("not a gob"), 0o600); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	var out bytes.Buffer
	_, err = vecFix(context.Background(), fixIn(t, dir, &out))
	if err == nil || !strings.Contains(err.Error(), "kv: ") {
		t.Fatalf("err %v, want kv named", err)
	}
	// the broken file is the first in name order, so nothing of kv was read before it
	if !strings.Contains(out.String(), "exchange: chromem 5, chunks 5, copied 5, missing 0") || !strings.Contains(out.String(), "kv: chromem 0, chunks 0, copied 0, missing 0") {
		t.Errorf("output lacks a line:\n%s", out.String())
	}
	if _, ok := migrated(t, dir, store.ChunkKV); ok {
		t.Error("kv recorded after a file failed")
	}
	if _, ok := migrated(t, dir, store.ChunkExchange); !ok {
		t.Error("exchange not recorded though it copied whole")
	}
}

// TestVecWarnAfterOlderBinaryWrote: after a copy, an older binary (rolled back to) adds vectors to the chromem directory;
// the server reads only the table then, so doctor warns until --fix copies them too.
func TestVecWarnAfterOlderBinaryWrote(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	vecFixture(t, dir)
	if _, err := vecFix(ctx, fixIn(t, dir, &bytes.Buffer{})); err != nil {
		t.Fatal(err)
	}
	if _, err := vectorsCheck(ctx, dir); err != nil {
		t.Fatalf("right after the copy: %v", err)
	}
	x, err := vector.Open(filepath.Join(dir, "kv-vectors"))
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Add(ctx, 13, make([]float32, vector.Dim)); err != nil {
		t.Fatal(err)
	}
	_, err = vectorsCheck(ctx, dir)
	var w doctorWarn
	if !errors.As(err, &w) || !strings.Contains(err.Error(), "kv: 4 in its chromem directory, 3 at the copy") {
		t.Fatalf("err %v, want a WARN naming kv 4 vs 3", err)
	}
	if _, err := vecFix(ctx, fixIn(t, dir, &bytes.Buffer{})); err != nil {
		t.Fatal(err)
	}
	if _, err := vectorsCheck(ctx, dir); err != nil {
		t.Fatalf("after the second copy: %v", err)
	}
}

// TestVecFixFreshDataDir: a data dir with no chromem directory (a new install) records both kinds as copied with 0, so
// doctor has nothing to warn about and the server never looks for a directory.
func TestVecFixFreshDataDir(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if _, err := vecFix(context.Background(), fixIn(t, dir, &out)); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{store.ChunkExchange, store.ChunkKV} {
		if n, ok := migrated(t, dir, kind); !ok || n != 0 {
			t.Errorf("%s: %d %v, want 0 true", kind, n, ok)
		}
		if _, err := os.Stat(legacyDir(dir, kind)); !os.IsNotExist(err) {
			t.Errorf("%s: the copy created its chromem directory (%v)", kind, err)
		}
	}
	if !strings.Contains(out.String(), "exchange: chromem 0, chunks 0, copied 0, missing 0") {
		t.Errorf("output:\n%s", out.String())
	}
}

// TestForgetLeavesNoChromemDir: forget on a data dir without a chromem directory succeeds and creates none (vector.Open
// would have made one), and with the server lock held it is refused.
func TestForgetLeavesNoChromemDir(t *testing.T) {
	dir := t.TempDir()
	run := func() error {
		root := &cli.Command{Name: "chatlog", Writer: &bytes.Buffer{}, ErrWriter: &bytes.Buffer{},
			Flags:          []cli.Flag{&cli.StringFlag{Name: "data-dir"}, &cli.StringFlag{Name: "socket"}},
			Commands:       []*cli.Command{forgetCmd()},
			ExitErrHandler: func(context.Context, *cli.Command, error) {}}
		return root.Run(context.Background(), []string{"chatlog", "--data-dir", dir, "--socket", filepath.Join(testenv.SockDir(t), "none.sock"), "forget", "--session", "nobody"})
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacyDir(dir, store.ChunkExchange)); !os.IsNotExist(err) {
		t.Errorf("forget created the chromem directory (%v)", err)
	}
	unlock, err := lockServer(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := run(); !errors.Is(err, errServerRunning) {
		t.Errorf("with the lock held: %v, want the running-server refusal", err)
	}
}
