// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// vecKinds are the kinds of the chunks table in the order doctor --fix copies and reports them, each with the chromem
// directory under the data dir its vectors lived in before this version.
var vecKinds = []struct{ kind, dir string }{{store.ChunkExchange, "vectors"}, {store.ChunkKV, "kv-vectors"}}

// legacyDir is the chromem directory a kind's vectors lived in before the chunks table: the one place its name is
// written, for the server, forget, kv autolink --similar and doctor.
func legacyDir(dataDir, kind string) string {
	for _, k := range vecKinds {
		if k.kind == kind {
			return filepath.Join(dataDir, k.dir)
		}
	}
	panic("legacyDir: no chromem directory for kind " + kind) // a kind is one of vecKinds' constants: a typo in code
}

// vecBatch is how many vectors one transaction of the copy writes.
const vecBatch = 500

// errServerRunning is the refusal while the store's one writer, a server, runs.
var errServerRunning = errors.New("the chatlog server is running: stop it (and Claude Code sessions, whose chatlog mcp restarts it, or set CHATLOG_AUTOSTART=0), then run this again")

// vecFixIn is one run of `chatlog doctor --fix`: the data dir whose chromem directories (vectors/, kv-vectors/) are
// copied into its chatlog.db, the socket a running server would answer on, and where the per-kind lines go. Batch
// (0: vecBatch) and Copy (nil: the store's CopyChunks) are ports a test sets.
type vecFixIn struct {
	DataDir string
	Socket  string
	Out     io.Writer
	Batch   int
	Copy    func(context.Context, *store.Store, store.CopyIn) (store.CopyOut, error)
}

// vecFixKind is what the copy found for one kind: Chromem vectors in its directory, Chunks rows of the kind in the
// table after the copy, Copied rows this run wrote, Missing chromem ids with no row after it (0 when it worked).
type vecFixKind struct {
	Kind                             string
	Chromem, Chunks, Copied, Missing int64
}

// vecFixOut is every kind's result, exchange first, then kv.
type vecFixOut struct {
	Kinds []vecFixKind
}

// vecFix copies every chromem vector into the chunks table (see docs/vectors.md). It holds the server's own lock for
// the whole run, so it is refused, writing nothing, while a server runs on the data dir, and a server started meanwhile
// (chatlog mcp autostarts one) exits at once instead of writing beside it. Each kind is copied on its own: its line
// `<kind>: chromem N, chunks M, copied K, missing X` is printed even when its copy failed part way, and it is recorded
// as copied (with N) only when its copy ran to the end with X == 0. Every failed kind is named in the returned error,
// after the other kind had its turn. The chromem directories are only read.
func vecFix(ctx context.Context, in vecFixIn) (vecFixOut, error) {
	var out vecFixOut
	if c, err := net.DialTimeout("unix", in.Socket, time.Second); err == nil {
		_ = c.Close() // a probe: the answer was the connection, and nothing was sent on it
		return out, errServerRunning
	}
	if err := os.MkdirAll(in.DataDir, 0o700); err != nil {
		return out, err
	}
	unlock, err := lockServer(in.DataDir)
	if err != nil { // a server on another socket, or one starting just now: either is a second writer
		return out, fmt.Errorf("%w (%v)", errServerRunning, err)
	}
	defer unlock()
	st, err := store.Open(filepath.Join(in.DataDir, "chatlog.db"))
	if err != nil {
		return out, err
	}
	defer st.Close()
	if in.Batch <= 0 {
		in.Batch = vecBatch
	}
	if in.Copy == nil {
		in.Copy = func(ctx context.Context, st *store.Store, c store.CopyIn) (store.CopyOut, error) {
			return st.CopyChunks(ctx, c)
		}
	}
	var failed []string
	for _, k := range vecKinds {
		r, cerr := copyKind(ctx, st, in, k.kind, filepath.Join(in.DataDir, k.dir))
		out.Kinds = append(out.Kinds, r)
		if _, err := fmt.Fprintf(in.Out, "%s: chromem %d, chunks %d, copied %d, missing %d\n", r.Kind, r.Chromem, r.Chunks, r.Copied, r.Missing); err != nil {
			return out, err
		}
		switch {
		case cerr != nil:
			failed = append(failed, fmt.Sprintf("%s: %v", r.Kind, cerr))
		case r.Missing > 0:
			failed = append(failed, fmt.Sprintf("%s: %d chromem vectors without a row after the copy", r.Kind, r.Missing))
		default:
			if err := st.SetVectorsMigrated(ctx, r.Kind, r.Chromem); err != nil {
				failed = append(failed, fmt.Sprintf("%s: recording the copy: %v", r.Kind, err))
			}
		}
	}
	if len(failed) > 0 {
		return out, fmt.Errorf("not recorded as copied, the server keeps reading their chromem directory: %s", strings.Join(failed, "; "))
	}
	return out, nil
}

// copyKind copies one chromem directory into the chunks rows of its kind, in.Batch vectors to a transaction, a row
// already there kept. Missing counts, batch by batch, the chromem ids that have no row after their batch committed. On
// an error the counts so far come back with it (the batches before it stay committed: harmless rows, the kind is not
// recorded); Chromem is then what was read before the error.
func copyKind(ctx context.Context, st *store.Store, in vecFixIn, kind, dir string) (vecFixKind, error) {
	r := vecFixKind{Kind: kind}
	batch := make([]store.Chunk, 0, in.Batch)
	flush := func() error {
		c, err := in.Copy(ctx, st, store.CopyIn{Kind: kind, Items: batch})
		if err != nil {
			return err
		}
		r.Copied += c.Copied
		r.Missing += int64(len(batch)) - c.Present
		batch = batch[:0]
		return nil
	}
	n, err := vector.ReadLegacy(dir, func(id int64, v []float32) error {
		blob, err := vector.Encode(v)
		if err != nil {
			return fmt.Errorf("%s %d: %w", kind, id, err)
		}
		batch = append(batch, store.Chunk{Parent: id, Vec: blob})
		if len(batch) == in.Batch {
			return flush()
		}
		return nil
	})
	r.Chromem = int64(n)
	if err == nil {
		err = flush()
	}
	var cerr error
	r.Chunks, cerr = st.ChunkCount(ctx, kind)
	return r, errors.Join(err, cerr)
}

// vectorsCheck is the doctor check "vectors in SQLite" on a data dir. A doctorWarn names each kind whose chromem
// directory holds vectors the server does not read from the table: the kind is not recorded as copied, or its directory
// holds more vectors than the copy counted (an older binary ran after the copy and wrote new ones there). Else the
// rows of each kind in chunks.
func vectorsCheck(ctx context.Context, dataDir string) (string, error) {
	st, err := store.OpenWith(filepath.Join(dataDir, "chatlog.db"), 5*time.Second)
	if err != nil {
		return "", err
	}
	defer st.Close()
	var unmoved, counts []string
	for _, k := range vecKinds {
		have, err := vector.LegacyCount(filepath.Join(dataDir, k.dir))
		if err != nil { // the server and doctor --fix read the same files: neither can start on them until this is fixed
			return "", fmt.Errorf("%w (look at the directory, then move it aside; a server that has not copied it cannot start on it)", err)
		}
		copied, ok, err := st.VectorsMigrated(ctx, k.kind)
		if err != nil {
			return "", err
		}
		switch {
		case have > 0 && !ok:
			unmoved = append(unmoved, k.kind)
		case ok && int64(have) > copied:
			unmoved = append(unmoved, fmt.Sprintf("%s: %d in its chromem directory, %d at the copy", k.kind, have, copied))
		}
		n, err := st.ChunkCount(ctx, k.kind)
		if err != nil {
			return "", err
		}
		counts = append(counts, fmt.Sprintf("%s %d", k.kind, n))
	}
	if len(unmoved) > 0 {
		return "", doctorWarn{fmt.Errorf("vectors not in SQLite: run chatlog doctor --fix (%s)", strings.Join(unmoved, "; "))}
	}
	return strings.Join(counts, ", ") + " in chunks", nil
}
