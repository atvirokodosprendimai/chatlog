// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package vector

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	chromem "github.com/philippgille/chromem-go"
)

// collection is the one collection name every chromem directory of chatlog holds (both kinds used it).
const collection = "exchanges"

// New is an empty index in memory: Add and Delete change only memory, no file is written. The vectors it serves are
// loaded into it by Load from the chunks table, their source of truth.
func New() *Index {
	// CreateCollection on a fresh in-memory DB fails only for an empty name, and this one is a constant
	c, _ := chromem.NewDB().CreateCollection(collection, nil, noEmbed)
	return &Index{c: c}
}

// Rows is the port to the chunks table a Load reads: *store.Store is the real one.
type Rows interface {
	EachChunk(ctx context.Context, kind string, f func(parent int64, vec []byte) error) error
	VectorsMigrated(ctx context.Context, kind string) (n int64, ok bool, err error)
}

// LoadIn names one kind's vectors: its rows in the table and the chromem directory they lived in before (empty: none).
type LoadIn struct {
	Rows   Rows
	Kind   string
	Legacy string
}

// LoadOut is the index in memory and where its vectors came from.
type LoadOut struct {
	Index  *Index
	Legacy int // vectors read from the chromem directory (0 once the kind is recorded as copied)
	Chunks int // vectors read from the table
}

// Load builds the kind's index in memory. When doctor --fix has not recorded the kind as copied, the chromem directory
// is read first (read-only, nothing written there) and the table's rows go over it, so a vector this version wrote
// before the copy is served too and a newer one wins; once recorded, the table alone is read.
func Load(ctx context.Context, in LoadIn) (LoadOut, error) {
	out := LoadOut{Index: New()}
	_, migrated, err := in.Rows.VectorsMigrated(ctx, in.Kind)
	if err != nil {
		return out, err
	}
	if !migrated && in.Legacy != "" {
		out.Legacy, err = ReadLegacy(in.Legacy, func(id int64, v []float32) error { return out.Index.Add(ctx, id, v) })
		if err != nil {
			return out, err
		}
	}
	err = in.Rows.EachChunk(ctx, in.Kind, func(parent int64, blob []byte) error {
		v, err := Decode(blob)
		if err != nil {
			return fmt.Errorf("vector of %s %d: %w", in.Kind, parent, err)
		}
		out.Chunks++
		return out.Index.Add(ctx, parent, v)
	})
	return out, err
}

// ReadLegacy calls f with every vector of a chromem directory as this package's Open wrote it (dir/<collection hash>/
// one gob file per vector, plus the collection's metadata file), in file-name order. It only reads: nothing in dir is
// created, written or removed. A missing dir has no vectors. A file that does not decode, or whose id is not an integer,
// is an error naming the file, and so is a directory chromem itself would refuse (see legacyCollection). It returns how
// many vectors it gave f.
func ReadLegacy(dir string, f func(id int64, v []float32) error) (int, error) {
	cdir, err := legacyCollection(dir)
	if err != nil || cdir == "" {
		return 0, err
	}
	files, err := os.ReadDir(cdir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range files {
		if !legacyDoc(e) {
			continue
		}
		path := filepath.Join(cdir, e.Name())
		var d chromem.Document
		if err := readGob(path, &d); err != nil {
			return n, fmt.Errorf("chromem file %s: %w", path, err)
		}
		id, err := strconv.ParseInt(d.ID, 10, 64)
		if err != nil {
			return n, fmt.Errorf("chromem file %s: id %q is not an integer", path, d.ID)
		}
		if err := f(id, d.Embedding); err != nil {
			return n, fmt.Errorf("chromem file %s: %w", path, err)
		}
		n++
	}
	return n, nil
}

// LegacyHas says whether a chromem directory holds at least one vector file of the collection ReadLegacy reads, without
// decoding a vector: doctor asks it on every run, and it answers yes exactly when ReadLegacy would give f something (or
// fail on a file).
func LegacyHas(dir string) (bool, error) {
	cdir, err := legacyCollection(dir)
	if err != nil || cdir == "" {
		return false, err
	}
	files, err := os.ReadDir(cdir)
	if err != nil {
		return false, err
	}
	for _, e := range files {
		if legacyDoc(e) {
			return true, nil
		}
	}
	return false, nil
}

// legacyCollection is the directory of the one collection named collection under dir, "" when there is none (dir
// missing, or no subdirectory holds it). As chromem's own load does, a subdirectory with document files and no metadata
// file is an error, never skipped: its vectors would be lost in silence. Two subdirectories naming the collection are an
// error too: chromem would keep one of them, and a copy of both would count ids twice.
func legacyCollection(dir string) (string, error) {
	subs, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	found := ""
	for _, sub := range subs {
		if !sub.IsDir() {
			continue
		}
		cdir := filepath.Join(dir, sub.Name())
		name, err := legacyName(cdir)
		if err != nil {
			return "", err
		}
		if name == "" {
			files, err := os.ReadDir(cdir)
			if err != nil {
				return "", err
			}
			for _, e := range files {
				if legacyDoc(e) {
					return "", fmt.Errorf("chromem directory %s holds vector files but no %s metadata file: not read, so none is lost in silence", cdir, metaFile)
				}
			}
			continue
		}
		if name != collection {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("two chromem collections named %q: %s and %s", collection, found, cdir)
		}
		found = cdir
	}
	return found, nil
}

// metaFile is chromem's collection metadata file name; every other .gob file of a collection is one document.
const metaFile = "00000000.gob"

// legacyDoc says whether a directory entry of a collection is one document file.
func legacyDoc(e fs.DirEntry) bool {
	return !e.IsDir() && e.Name() != metaFile && strings.HasSuffix(e.Name(), ".gob")
}

// legacyName is the collection name its metadata file holds; "" for a directory without one (not a collection).
func legacyName(cdir string) (string, error) {
	var meta struct {
		Name     string
		Metadata map[string]string
	}
	err := readGob(filepath.Join(cdir, metaFile), &meta)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("chromem metadata in %s: %w", cdir, err)
	}
	return meta.Name, nil
}

// readGob decodes one gob file, gzip-compressed or not, as chromem writes either.
func readGob(path string, into any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var r io.Reader = bytes.NewReader(b)
	if len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	}
	return gob.NewDecoder(r).Decode(into)
}
