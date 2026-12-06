// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// undoLineMax is the longest line an undo file may hold: a link's three parts are bounded by the store (key and object).
const undoLineMax = 64 << 10

// writeUndo writes each edge as one JSON line {s, p, o, rule}; with no writer it writes nothing.
func writeUndo(w io.Writer, fs []Found) error {
	if w == nil {
		return nil
	}
	enc := json.NewEncoder(w)
	for _, f := range fs {
		if err := enc.Encode(f); err != nil {
			return err
		}
	}
	return nil
}

// UndoIn takes back the edges one run wrote: From is that run's undo file, one JSON line {s, p, o, rule} per edge (blank
// lines skipped). Dry counts them and deletes nothing.
type UndoIn struct {
	Store   Notes
	Project string
	From    io.Reader
	Dry     bool
	Out     io.Writer
}

// UndoOut is how many edges the file named.
type UndoOut struct {
	Edges int
}

// Undo deletes every edge the file names in one KVLink call (one transaction: a tombstone each, so a read at an earlier
// time still sees them). A line that is not such an edge refuses the whole undo, naming its line.
func Undo(ctx context.Context, in UndoIn) (UndoOut, error) {
	var out UndoOut
	var del []store.Link
	sc := bufio.NewScanner(in.From)
	sc.Buffer(make([]byte, 0, 4096), undoLineMax)
	for n := 1; sc.Scan(); n++ {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var f Found
		if err := json.Unmarshal(line, &f); err != nil || f.S == "" || f.P == "" || f.O == "" {
			return out, fmt.Errorf("undo line %d is not an edge {s, p, o}: %q", n, line)
		}
		del = append(del, f.Link)
	}
	if err := sc.Err(); err != nil {
		return out, err
	}
	out.Edges = len(del)
	if len(del) == 0 {
		fmt.Fprintln(in.Out, "nothing to undo")
		return out, nil
	}
	if in.Dry {
		fmt.Fprintf(in.Out, "would delete %d edges\n", len(del))
		return out, nil
	}
	if err := in.Store.KVLink(ctx, in.Project, nil, del); err != nil {
		return out, err
	}
	fmt.Fprintf(in.Out, "deleted %d edges\n", len(del))
	return out, nil
}
