// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// EncodeUndoIn is the edges one run is about to write.
type EncodeUndoIn struct{ Found []Found }

// EncodeUndoOut is the undo file: each edge as one JSON line {s, p, o, rule}.
type EncodeUndoOut struct{ Data []byte }

// EncodeUndo shapes the undo file of a run, one JSON line per edge.
func EncodeUndo(in EncodeUndoIn) (EncodeUndoOut, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, f := range in.Found {
		if err := enc.Encode(f); err != nil {
			return EncodeUndoOut{}, err
		}
	}
	return EncodeUndoOut{Data: buf.Bytes()}, nil
}

// ParseUndoIn is an undo file (one JSON line {s, p, o, rule} per edge, blank lines skipped) and the longest line it may hold.
type ParseUndoIn struct {
	From    io.Reader
	LineMax int
}

// ParseUndoOut is the edges the file names.
type ParseUndoOut struct{ Del []Link }

// ParseUndo reads the edges an undo file names. A line that is not such an edge refuses the whole file, naming its line.
func ParseUndo(in ParseUndoIn) (ParseUndoOut, error) {
	var out ParseUndoOut
	sc := bufio.NewScanner(in.From)
	sc.Buffer(make([]byte, 0, 4096), in.LineMax)
	for n := 1; sc.Scan(); n++ {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var f Found
		if err := json.Unmarshal(line, &f); err != nil || f.S == "" || f.P == "" || f.O == "" {
			return out, fmt.Errorf("undo line %d is not an edge {s, p, o}: %q", n, line)
		}
		out.Del = append(out.Del, f.Link)
	}
	return out, sc.Err()
}
