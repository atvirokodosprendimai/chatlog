// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"context"
	"encoding/gob"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	chromem "github.com/philippgille/chromem-go"
)

// writeGob writes v as a plain gob file, as chromem writes a document or a collection's metadata.
func writeGob(t *testing.T, path string, v any) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := gob.NewEncoder(f).Encode(v); err != nil {
		t.Fatal(err)
	}
}

// TestReadLegacyRefusesFoldedIDs: an id that is not plain decimal ("007" beside "7") would fold two documents into one
// parent and lose one vector with nothing missing: it is an error naming the file.
func TestReadLegacyRefusesFoldedIDs(t *testing.T) {
	dir, cdir := legacyFixture(t, 7)
	writeGob(t, filepath.Join(cdir, "folded.gob"), chromem.Document{ID: "007", Embedding: []float32{1, 0}})
	_, err := ReadLegacy(dir, func(int64, []float32) error { return nil })
	if err == nil || !strings.Contains(err.Error(), `id "007" is not a plain decimal integer`) {
		t.Fatalf("err %v", err)
	}
}

// TestReadLegacyRefusesForeignCollection: vector files under a collection name chatlog never wrote are not skipped in
// silence (the count would read 0 and the kind be recorded as copied); a foreign directory with no vector file is.
func TestReadLegacyRefusesForeignCollection(t *testing.T) {
	dir, _ := legacyFixture(t, 1)
	empty := filepath.Join(dir, "empty-foreign")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	writeGob(t, filepath.Join(empty, metaFile), struct {
		Name     string
		Metadata map[string]string
	}{Name: "notes"})
	if n, err := LegacyCount(dir); err != nil || n != 1 {
		t.Fatalf("a foreign collection with no vectors: %d %v, want 1 nil", n, err)
	}
	writeGob(t, filepath.Join(empty, "a.gob"), chromem.Document{ID: "5", Embedding: []float32{1, 0}})
	_, err := LegacyCount(dir)
	if err == nil || !strings.Contains(err.Error(), `collection named "notes"`) {
		t.Fatalf("err %v", err)
	}
}

// recordRows is the chunks table in memory: the rows of one kind and the copy record.
type recordRows struct {
	rows     map[int64][]byte
	copied   int64
	migrated bool
}

func (f recordRows) EachChunk(_ context.Context, _ string, fn func(int64, []byte) error) error {
	for p, v := range f.rows {
		if err := fn(p, v); err != nil {
			return err
		}
	}
	return nil
}

func (f recordRows) VectorsMigrated(context.Context, string) (int64, bool, error) {
	return f.copied, f.migrated, nil
}

// TestLoadCountsUnread: once a kind is recorded with N copied, Load serves the table alone and counts the chromem files
// beyond N (written by an older binary after the copy); before the record, or with nothing beyond N, it counts none.
func TestLoadCountsUnread(t *testing.T) {
	dir, _ := legacyFixture(t, 1, 2, 3)
	rows := map[int64][]byte{1: mustEncode(t, pad(1, 0))}
	for _, c := range []struct {
		name string
		rows recordRows
		want LoadOut
	}{
		{"recorded with 1", recordRows{rows, 1, true}, LoadOut{Chunks: 1, Unread: 2}},
		{"recorded with 3", recordRows{rows, 3, true}, LoadOut{Chunks: 1}},
		{"not recorded", recordRows{rows, 0, false}, LoadOut{Chunks: 1, Legacy: 3}},
	} {
		out, err := Load(context.Background(), LoadIn{Rows: c.rows, Kind: "kv", Legacy: dir})
		if err != nil {
			t.Fatal(err)
		}
		if out.Chunks != c.want.Chunks || out.Legacy != c.want.Legacy || out.Unread != c.want.Unread {
			t.Errorf("%s: chunks %d legacy %d unread %d, want %+v", c.name, out.Chunks, out.Legacy, out.Unread, c.want)
		}
	}
}

// bitsEqual compares two vectors bit for bit without Encode, the code under test elsewhere.
func bitsEqual(a, b []float32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Float32bits(a[i]) != math.Float32bits(b[i]) {
			return false
		}
	}
	return true
}
