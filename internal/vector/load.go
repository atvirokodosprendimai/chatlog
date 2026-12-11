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
	// Unread is, once the kind is recorded as copied, how many more vector files its chromem directory holds than the
	// copy counted: an older binary ran after the copy and wrote them, and only a new doctor --fix brings them in. A
	// directory that cannot be read is not counted here; doctor names it.
	Unread int
}

// Load builds the kind's index in memory. When doctor --fix has not recorded the kind as copied, the chromem directory
// is read first (read-only, nothing written there) and the table's rows go over it, so a vector this version wrote
// before the copy is served too and a newer one wins; once recorded, the table alone is read, and the directory's files
// are only counted (Unread).
func Load(ctx context.Context, in LoadIn) (LoadOut, error) {
	out := LoadOut{Index: New()}
	copied, migrated, err := in.Rows.VectorsMigrated(ctx, in.Kind)
	if err != nil {
		return out, err
	}
	switch {
	case !migrated && in.Legacy != "":
		out.Legacy, err = ReadLegacy(in.Legacy, func(id int64, v []float32) error { return out.Index.Add(ctx, id, v) })
		if err != nil {
			return out, err
		}
	case migrated && in.Legacy != "":
		if n, err := LegacyCount(in.Legacy); err == nil && int64(n) > copied {
			out.Unread = n - int(copied)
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
// created, written or removed. A missing dir has no vectors. A file that does not decode, or whose id is not an integer
// written the way Open writes one (plain decimal: "7", never "07" or "+7", which would fold two documents into one id),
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
		if err != nil || strconv.FormatInt(id, 10) != d.ID {
			return n, fmt.Errorf("chromem file %s: id %q is not a plain decimal integer", path, d.ID)
		}
		if err := f(id, d.Embedding); err != nil {
			return n, fmt.Errorf("chromem file %s: %w", path, err)
		}
		n++
	}
	return n, nil
}

// LegacyCount is how many vector files a chromem directory holds in the collection ReadLegacy reads, without decoding
// one: doctor asks it on every run. It is what ReadLegacy would read (or fail on), the same walk.
func LegacyCount(dir string) (int, error) {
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
		if legacyDoc(e) {
			n++
		}
	}
	return n, nil
}

// legacyCollection is the directory of the one collection named collection under dir, "" when there is none (dir
// missing, or no subdirectory holds it). Every way vectors could be left behind in silence is an error naming the
// directory instead: a subdirectory with vector files and no metadata file (chromem's own load refuses it too), one
// with vector files under another collection name (chatlog never wrote one), and two subdirectories naming the
// collection (chromem would keep one of them, and a copy of both would count ids twice). A subdirectory with no vector
// file is skipped, as chromem skips it.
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
		files, err := os.ReadDir(cdir)
		if err != nil {
			return "", err
		}
		docs := 0
		for _, e := range files {
			if legacyDoc(e) {
				docs++
			}
		}
		switch {
		case name == collection:
			if found != "" {
				return "", fmt.Errorf("two chromem collections named %q: %s and %s", collection, found, cdir)
			}
			found = cdir
		case docs == 0:
			continue
		case name == "":
			return "", fmt.Errorf("chromem directory %s holds %d vector files but no %s metadata file: not read, so none is lost in silence", cdir, docs, metaFile)
		default:
			return "", fmt.Errorf("chromem directory %s holds %d vector files of a collection named %q, which chatlog never writes: not read, so none is lost in silence", cdir, docs, name)
		}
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
