// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"math"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// vecFixture writes chromem directories the way the server before this version did (vector.Open + Add): exchange ids
// 1..5 in vectors/, kv rids 10..12 in kv-vectors/, 16 floats each, and returns what chromem holds for each id, read
// back from the files (chromem stores a vector scaled to unit length, so the want is what is on disk, not what was
// given).
func vecFixture(t *testing.T, dir string) map[string]map[int64][]float32 {
	t.Helper()
	ctx := context.Background()
	add := func(sub string, ids ...int64) {
		x, err := vector.Open(filepath.Join(dir, sub))
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			v := make([]float32, vector.Dim)
			for i := range v {
				v[i] = float32(math.Sin(float64(id*31 + int64(i))))
			}
			if err := x.Add(ctx, id, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("vectors", 1, 2, 3, 4, 5)
	add("kv-vectors", 10, 11, 12)
	// the want is what chromem itself serves for each id (its own load, not ReadLegacy, the code under test)
	want := map[string]map[int64][]float32{}
	for kind, c := range map[string]struct {
		sub string
		ids []int64
	}{store.ChunkExchange: {"vectors", []int64{1, 2, 3, 4, 5}}, store.ChunkKV: {"kv-vectors", []int64{10, 11, 12}}} {
		x, err := vector.Open(filepath.Join(dir, c.sub))
		if err != nil {
			t.Fatal(err)
		}
		if want[kind], err = x.Get(ctx, c.ids); err != nil {
			t.Fatal(err)
		}
	}
	if len(want[store.ChunkExchange]) != 5 || len(want[store.ChunkKV]) != 3 {
		t.Fatalf("fixture read back %d and %d vectors, want 5 and 3", len(want[store.ChunkExchange]), len(want[store.ChunkKV]))
	}
	return want
}

// treeSum is a digest of every entry under dir, directories too, with its mode and a file's bytes: the chromem
// directories must be left as they were, no entry made, removed or changed.
func treeSum(t *testing.T, dir string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %v\n", p, info.Mode())
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		fmt.Fprintf(h, "%d\n", len(b))
		h.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// chunksOf reads every row of a kind back through Decode.
func chunksOf(t *testing.T, st *store.Store, kind string) map[int64][]float32 {
	t.Helper()
	out := map[int64][]float32{}
	if err := st.EachChunk(context.Background(), kind, func(p int64, b []byte) error {
		v, err := vector.Decode(b)
		out[p] = v
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func bitsEqual(a, b []float32) bool {
	return slices.EqualFunc(a, b, func(x, y float32) bool { return math.Float32bits(x) == math.Float32bits(y) })
}

// TestVecFixCopiesEveryKind: a fixture chromem data dir -> doctor --fix -> the table holds every vector of each kind
// under its id, bit-equal after Decode to what chromem held; the counts are printed per kind; the meta row records each
// kind; the chromem directories are untouched (a second run is TestVecFixRepeatCopiesNothing).
func TestVecFixCopiesEveryKind(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	want := vecFixture(t, dir)
	chromemSum := func() string {
		return treeSum(t, filepath.Join(dir, "vectors")) + treeSum(t, filepath.Join(dir, "kv-vectors"))
	}
	before := chromemSum()
	var out bytes.Buffer
	in := vecFixIn{DataDir: dir, Socket: filepath.Join(testenv.SockDir(t), "none.sock"), Out: &out}
	got, err := vecFix(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds := []vecFixKind{{store.ChunkExchange, 5, 5, 5, 0}, {store.ChunkKV, 3, 3, 3, 0}}
	if !slices.Equal(got.Kinds, wantKinds) {
		t.Fatalf("first run %+v, want %+v", got.Kinds, wantKinds)
	}
	for _, line := range []string{"exchange: chromem 5, chunks 5, copied 5, missing 0", "kv: chromem 3, chunks 3, copied 3, missing 0"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("output lacks %q:\n%s", line, out.String())
		}
	}
	st, err := store.Open(filepath.Join(dir, "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	for kind, w := range want {
		rows := chunksOf(t, st, kind)
		if len(rows) != len(w) {
			t.Errorf("%s: %d rows, want %d", kind, len(rows), len(w))
		}
		for id, v := range w {
			if !bitsEqual(rows[id], v) {
				t.Errorf("%s %d: row %v, chromem held %v", kind, id, rows[id], v)
			}
		}
		n, ok, err := st.VectorsMigrated(ctx, kind)
		if err != nil || !ok || n != int64(len(w)) {
			t.Errorf("%s: migrated %d %v %v, want %d true", kind, n, ok, err, len(w))
		}
	}
	st.Close()
	// the chromem directories are entry for entry, byte for byte as before (the data dir itself gains the database and
	// the server lock the copy holds)
	if after := chromemSum(); after != before {
		t.Fatal("doctor --fix changed the chromem directories")
	}
}

// TestVecFixRepeatCopiesNothing: a second run on the same data dir writes no row and still finds every vector.
func TestVecFixRepeatCopiesNothing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	vecFixture(t, dir)
	in := vecFixIn{DataDir: dir, Socket: filepath.Join(testenv.SockDir(t), "none.sock"), Out: &bytes.Buffer{}}
	if _, err := vecFix(ctx, in); err != nil {
		t.Fatal(err)
	}
	got, err := vecFix(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds := []vecFixKind{{store.ChunkExchange, 5, 5, 0, 0}, {store.ChunkKV, 3, 3, 0, 0}}
	if !slices.Equal(got.Kinds, wantKinds) {
		t.Fatalf("second run %+v, want %+v", got.Kinds, wantKinds)
	}
}

// TestVecFixKeepsNewerRow: a vector this version already wrote to the table (a re-embedded exchange) is not replaced by
// the older chromem one, and still counts as present.
func TestVecFixKeepsNewerRow(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	vecFixture(t, dir)
	st, err := store.Open(filepath.Join(dir, "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	newer := make([]float32, vector.Dim)
	newer[0] = 1
	if _, err := st.CopyChunks(ctx, store.CopyIn{Kind: store.ChunkExchange, Items: []store.Chunk{{Parent: 3, Vec: encodeOK(t, newer)}}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	got, err := vecFix(ctx, vecFixIn{DataDir: dir, Socket: filepath.Join(testenv.SockDir(t), "none.sock"), Out: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	if k := got.Kinds[0]; k != (vecFixKind{store.ChunkExchange, 5, 5, 4, 0}) {
		t.Fatalf("exchange %+v, want chromem 5, chunks 5, copied 4, missing 0", k)
	}
	st, err = store.Open(filepath.Join(dir, "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v := chunksOf(t, st, store.ChunkExchange)[3]; !bitsEqual(v, newer) {
		t.Fatalf("exchange 3 is %v after the copy, want the newer row %v", v, newer)
	}
}

// TestVecFixRefusedWhileServerRuns: something answering on the socket is a running server, the store's one writer:
// the copy is refused and writes nothing.
func TestVecFixRefusedWhileServerRuns(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	vecFixture(t, dir)
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, err = vecFix(ctx, vecFixIn{DataDir: dir, Socket: sock, Out: &bytes.Buffer{}})
	if err == nil || !strings.Contains(err.Error(), "server is running") {
		t.Fatalf("err %v, want a refusal naming the running server", err)
	}
	st, err := store.Open(filepath.Join(dir, "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, kind := range []string{store.ChunkExchange, store.ChunkKV} {
		if n, err := st.ChunkCount(ctx, kind); err != nil || n != 0 {
			t.Errorf("%s: %d rows (%v) after a refused run, want 0", kind, n, err)
		}
	}
}

// TestVecFixRefusesOtherLengths: a chromem vector that is not 1024 floats (1023 or 1025; chromem kept any length) is
// refused by doctor --fix with its kind and id named; that kind fails the run and its meta row is not written, so the
// server keeps reading its chromem directory; the kind that copied whole is recorded.
func TestVecFixRefusesOtherLengths(t *testing.T) {
	for _, n := range []int{1023, 1025} {
		ctx := context.Background()
		dir := t.TempDir()
		vecFixture(t, dir)
		x, err := vector.Open(filepath.Join(dir, "kv-vectors"))
		if err != nil {
			t.Fatal(err)
		}
		odd := make([]float32, n)
		odd[0] = 1
		if err := x.Add(ctx, 13, odd); err != nil {
			t.Fatal(err)
		}
		_, err = vecFix(ctx, vecFixIn{DataDir: dir, Socket: filepath.Join(testenv.SockDir(t), "none.sock"), Out: &bytes.Buffer{}})
		if err == nil || !strings.Contains(err.Error(), "kv 13") || !strings.Contains(err.Error(), "1024") {
			t.Fatalf("%d floats: err %v, want a refusal naming kv 13 and 1024", n, err)
		}
		st, err := store.Open(filepath.Join(dir, "chatlog.db"))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok, err := st.VectorsMigrated(ctx, store.ChunkKV); err != nil || ok {
			t.Errorf("%d floats: kv recorded as copied (%v %v) after its copy failed", n, ok, err)
		}
		if m, ok, err := st.VectorsMigrated(ctx, store.ChunkExchange); err != nil || !ok || m != 5 {
			t.Errorf("%d floats: exchange migrated %d %v %v, want 5 true", n, m, ok, err)
		}
		st.Close()
	}
}

// encodeOK is vector.Encode for a vector the test made 1024 floats long.
func encodeOK(t testing.TB, v []float32) []byte {
	t.Helper()
	b, err := vector.Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
