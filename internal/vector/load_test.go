// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"bytes"
	"context"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// fakeRows is the chunks table in memory: the vectors of each kind by parent, and the kinds recorded as copied.
type fakeRows struct {
	chunks   map[string]map[int64][]byte
	migrated map[string]bool
}

func (f fakeRows) EachChunk(_ context.Context, kind string, fn func(parent int64, vec []byte) error) error {
	var parents []int64
	for p := range f.chunks[kind] {
		parents = append(parents, p)
	}
	slices.Sort(parents)
	for _, p := range parents {
		if err := fn(p, f.chunks[kind][p]); err != nil {
			return err
		}
	}
	return nil
}

func (f fakeRows) VectorsMigrated(_ context.Context, kind string) (int64, bool, error) {
	return 0, f.migrated[kind], nil
}

// legacyDir is a chromem directory as the older server wrote it, holding these vectors by id.
func legacyDir(t *testing.T, vecs map[int64][]float32) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "vectors")
	x, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for id, v := range vecs {
		if err := x.Add(context.Background(), id, v); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// near says a and b are the same vector after both are scaled to unit length, as the index keeps them.
func near(a, b []float32) bool {
	ua, ub := Unit(a), Unit(b)
	if len(ua) != len(ub) || ua == nil {
		return false
	}
	for i := range ua {
		if math.Abs(float64(ua[i]-ub[i])) > 1e-6 {
			return false
		}
	}
	return true
}

// Until the kind is recorded as copied, the chromem directory is read and the table's rows go over it (a chunk wins
// over the legacy vector of its id); once recorded, the table alone; a legacy directory that is not there is no error.
func TestLoadLegacyUntilMigrated(t *testing.T) {
	ctx := context.Background()
	legacy := legacyDir(t, map[int64][]float32{1: {1, 0}, 2: {0, 1}})
	rows := fakeRows{chunks: map[string]map[int64][]byte{"exchange": {2: Encode([]float32{0.6, 0.8}), 3: Encode([]float32{1, 1})}},
		migrated: map[string]bool{}}

	out, err := Load(ctx, LoadIn{Rows: rows, Kind: "exchange", Legacy: legacy})
	if err != nil || out.Legacy != 2 || out.Chunks != 2 || out.Index.Count() != 3 {
		t.Fatalf("not migrated: legacy %d chunks %d count %d: %v", out.Legacy, out.Chunks, out.Index.Count(), err)
	}
	got, err := out.Index.Get(ctx, []int64{1, 2, 3})
	if err != nil || !near(got[1], []float32{1, 0}) || !near(got[2], []float32{0.6, 0.8}) || !near(got[3], []float32{1, 1}) {
		t.Fatalf("not migrated: %v %v (id 2 must carry its chunk's vector, not the legacy one)", got, err)
	}

	rows.migrated["exchange"] = true
	out, err = Load(ctx, LoadIn{Rows: rows, Kind: "exchange", Legacy: legacy})
	if err != nil || out.Legacy != 0 || out.Chunks != 2 || out.Index.Count() != 2 {
		t.Fatalf("migrated: legacy %d chunks %d count %d: %v", out.Legacy, out.Chunks, out.Index.Count(), err)
	}
	if got, err := out.Index.Get(ctx, []int64{1}); err != nil || len(got) != 0 {
		t.Fatalf("migrated: legacy id 1 still served: %v %v", got, err)
	}

	rows.migrated["exchange"] = false
	out, err = Load(ctx, LoadIn{Rows: rows, Kind: "exchange", Legacy: filepath.Join(t.TempDir(), "none")})
	if err != nil || out.Legacy != 0 || out.Index.Count() != 2 {
		t.Fatalf("missing legacy dir: legacy %d count %d: %v", out.Legacy, out.Index.Count(), err)
	}
}

// snapshot is every file under dir by its path, with its bytes.
func snapshot(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	m := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		m[p] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A loaded index changes only memory: Add and Delete leave the chromem directory's files as they were, and a Legacy
// that names a missing directory is not created.
func TestLoadWritesNoFile(t *testing.T) {
	ctx := context.Background()
	legacy := legacyDir(t, map[int64][]float32{1: {1, 0}, 2: {0, 1}})
	before := snapshot(t, legacy)
	rows := fakeRows{chunks: map[string]map[int64][]byte{"kv": {5: Encode([]float32{1, 1})}}, migrated: map[string]bool{}}
	out, err := Load(ctx, LoadIn{Rows: rows, Kind: "kv", Legacy: legacy})
	if err != nil {
		t.Fatal(err)
	}
	if err := out.Index.Add(ctx, 9, []float32{0.5, 0.5}); err != nil {
		t.Fatal(err)
	}
	if err := out.Index.Delete(ctx, 1, 5); err != nil {
		t.Fatal(err)
	}
	after := snapshot(t, legacy)
	if len(after) != len(before) {
		t.Fatalf("files %d before, %d after", len(before), len(after))
	}
	for p, b := range before {
		if !bytes.Equal(after[p], b) {
			t.Fatalf("%s changed", p)
		}
	}

	missing := filepath.Join(t.TempDir(), "kv-vectors")
	out, err = Load(ctx, LoadIn{Rows: rows, Kind: "kv", Legacy: missing})
	if err != nil {
		t.Fatal(err)
	}
	if err := out.Index.Add(ctx, 9, []float32{0.5, 0.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("Load created %s: %v", missing, err)
	}
}
