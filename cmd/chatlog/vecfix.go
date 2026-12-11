// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"io"
)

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

// vecFix copies every chromem vector into the chunks table (see docs/vectors.md).
func vecFix(ctx context.Context, in vecFixIn) (vecFixOut, error) {
	return vecFixOut{}, errors.New("doctor --fix: not built yet")
}

// vectorsCheck is the doctor check "vectors in SQLite" on a data dir (see docs/vectors.md).
func vectorsCheck(ctx context.Context, dataDir string) (string, error) {
	return "", errors.New("vectors in SQLite: not built yet")
}
