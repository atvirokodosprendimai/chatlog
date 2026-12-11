// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// legacyFixture is a chromem directory as Open writes it, with these ids, and the path of its one collection directory.
func legacyFixture(t *testing.T, ids ...int64) (dir, cdir string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "vectors")
	x, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if err := x.Add(context.Background(), id, []float32{float32(id), 1}); err != nil {
			t.Fatal(err)
		}
	}
	subs, err := os.ReadDir(dir)
	if err != nil || len(subs) != 1 {
		t.Fatalf("Open made %d entries (%v), want one collection dir", len(subs), err)
	}
	return dir, filepath.Join(dir, subs[0].Name())
}

func readAll(t *testing.T, dir string) (map[int64][]float32, error) {
	t.Helper()
	got := map[int64][]float32{}
	_, err := ReadLegacy(dir, func(id int64, v []float32) error { got[id] = v; return nil })
	return got, err
}

// TestReadLegacyAgreesWithChromem: every id chromem serves is read, with the vector chromem serves; LegacyCount agrees;
// a missing dir has none and is not created.
func TestReadLegacyAgreesWithChromem(t *testing.T) {
	dir, _ := legacyFixture(t, 3, 1, 2)
	got, err := readAll(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	x, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	served, err := x.Get(context.Background(), []int64{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || len(served) != 3 {
		t.Fatalf("read %d, chromem serves %d, want 3 each", len(got), len(served))
	}
	for id, v := range served {
		if !bitsEq(got[id], v) {
			t.Errorf("id %d: read %v, chromem serves %v", id, got[id], v)
		}
	}
	if n, err := LegacyCount(dir); err != nil || n != 3 {
		t.Errorf("LegacyCount %d %v, want 3", n, err)
	}
	missing := filepath.Join(t.TempDir(), "none")
	if n, err := ReadLegacy(missing, func(int64, []float32) error { return nil }); n != 0 || err != nil {
		t.Errorf("missing dir: %d %v", n, err)
	}
	if has, err := LegacyCount(missing); has != 0 || err != nil {
		t.Errorf("missing dir: has %v %v", has, err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("reading a missing dir created it (%v)", err)
	}
}

// TestReadLegacyRefusesWhatChromemRefuses: vector files without a metadata file, and two collections of one name, are
// errors, never a silent skip; LegacyCount says the same error, so doctor cannot call such a dir empty.
func TestReadLegacyRefusesWhatChromemRefuses(t *testing.T) {
	dir, cdir := legacyFixture(t, 1, 2)
	if err := os.Remove(filepath.Join(cdir, metaFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := readAll(t, dir); err == nil || !strings.Contains(err.Error(), "no "+metaFile) {
		t.Errorf("no metadata: err %v", err)
	}
	if _, err := LegacyCount(dir); err == nil {
		t.Error("no metadata: LegacyCount gave no error")
	}

	dir, cdir = legacyFixture(t, 1)
	twin := filepath.Join(dir, "twin")
	if err := os.MkdirAll(twin, 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(cdir, metaFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(twin, metaFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAll(t, dir); err == nil || !strings.Contains(err.Error(), "two chromem collections") {
		t.Errorf("two collections: err %v", err)
	}
}

func bitsEq(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	ea, eb := Encode(a), Encode(b)
	for i := range ea {
		if ea[i] != eb[i] {
			return false
		}
	}
	return true
}
