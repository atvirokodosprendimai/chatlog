// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// vecKinds are the kinds of the chunks table in the order doctor --fix copies and reports them, each with the chromem
// directory under the data dir its vectors lived in before this version.
var vecKinds = []struct{ kind, dir string }{{store.ChunkExchange, "vectors"}, {store.ChunkKV, "kv-vectors"}}

// vecBatch is how many vectors one transaction of the copy writes.
const vecBatch = 500

// vecFixIn is one run of `chatlog doctor --fix`: the data dir whose chromem directories (vectors/, kv-vectors/) are
// copied into its chatlog.db, the socket a running server would answer on, and where the per-kind lines go.
type vecFixIn struct {
	DataDir string
	Socket  string
	Out     io.Writer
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

// vecFix copies every chromem vector into the chunks table (see docs/vectors.md). It is refused, writing nothing, while
// a server answers on the socket: the store has one writer. Per kind it prints `<kind>: chromem N, chunks M, copied K,
// missing X` and, when X is 0, records the kind as copied with N; a kind with X > 0 is not recorded and the run returns
// an error naming every such kind. The chromem directories are only read.
func vecFix(ctx context.Context, in vecFixIn) (vecFixOut, error) {
	var out vecFixOut
	if c, err := net.DialTimeout("unix", in.Socket, time.Second); err == nil {
		c.Close() // a probe: the answer was the connection, its close changes nothing
		return out, errors.New("the chatlog server is running: stop it (and Claude Code sessions, whose chatlog mcp restarts it, or set CHATLOG_AUTOSTART=0), then run doctor --fix again")
	}
	st, err := store.Open(filepath.Join(in.DataDir, "chatlog.db"))
	if err != nil {
		return out, err
	}
	defer st.Close()
	var missing []string
	for _, k := range vecKinds {
		r, err := copyKind(ctx, st, k.kind, filepath.Join(in.DataDir, k.dir))
		if err != nil {
			return out, fmt.Errorf("%s vectors: %w", k.kind, err)
		}
		out.Kinds = append(out.Kinds, r)
		if _, err := fmt.Fprintf(in.Out, "%s: chromem %d, chunks %d, copied %d, missing %d\n", r.Kind, r.Chromem, r.Chunks, r.Copied, r.Missing); err != nil {
			return out, err
		}
		if r.Missing > 0 {
			missing = append(missing, fmt.Sprintf("%s %d", r.Kind, r.Missing))
			continue
		}
		if err := st.SetVectorsMigrated(ctx, r.Kind, r.Chromem); err != nil {
			return out, err
		}
	}
	if len(missing) > 0 {
		return out, fmt.Errorf("chromem vectors without a row in chunks after the copy (%s): those kinds are not recorded as copied", strings.Join(missing, ", "))
	}
	return out, nil
}

// copyKind copies one chromem directory into the chunks rows of its kind, vecBatch vectors to a transaction, a row
// already there kept. Missing counts, batch by batch, the chromem ids that have no row after their batch committed.
func copyKind(ctx context.Context, st *store.Store, kind, dir string) (vecFixKind, error) {
	r := vecFixKind{Kind: kind}
	batch := make([]store.Chunk, 0, vecBatch)
	flush := func() error {
		c, err := st.CopyChunks(ctx, store.CopyIn{Kind: kind, Items: batch})
		if err != nil {
			return err
		}
		r.Copied += c.Copied
		r.Missing += int64(len(batch)) - c.Present
		batch = batch[:0]
		return nil
	}
	n, err := vector.ReadLegacy(dir, func(id int64, v []float32) error {
		batch = append(batch, store.Chunk{Parent: id, Vec: vector.Encode(v)})
		if len(batch) == vecBatch {
			return flush()
		}
		return nil
	})
	if err != nil {
		return r, err
	}
	if err := flush(); err != nil {
		return r, err
	}
	r.Chromem = int64(n)
	r.Chunks, err = st.ChunkCount(ctx, kind)
	return r, err
}

// vectorsCheck is the doctor check "vectors in SQLite" on a data dir: a doctorWarn naming the kinds whose chromem
// directory holds vectors while the kind is not recorded as copied, else the rows of each kind in chunks.
func vectorsCheck(ctx context.Context, dataDir string) (string, error) {
	st, err := store.OpenWith(filepath.Join(dataDir, "chatlog.db"), 5*time.Second)
	if err != nil {
		return "", err
	}
	defer st.Close()
	var unmoved, counts []string
	for _, k := range vecKinds {
		has, err := vector.LegacyHas(filepath.Join(dataDir, k.dir))
		if err != nil {
			return "", err
		}
		_, ok, err := st.VectorsMigrated(ctx, k.kind)
		if err != nil {
			return "", err
		}
		if has && !ok {
			unmoved = append(unmoved, k.kind)
		}
		n, err := st.ChunkCount(ctx, k.kind)
		if err != nil {
			return "", err
		}
		counts = append(counts, fmt.Sprintf("%s %d", k.kind, n))
	}
	if len(unmoved) > 0 {
		return "", doctorWarn{fmt.Errorf("vectors not in SQLite: run chatlog doctor --fix (%s)", strings.Join(unmoved, ", "))}
	}
	return strings.Join(counts, ", ") + " in chunks", nil
}
