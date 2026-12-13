// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package transcript turns Claude Code transcript files into exchanges: the user's message, what the assistant did, its answer.
//
// f(lines of a file, offset) -> exchanges + cursor. It holds no state between calls: the cursor stands at the line that
// opens the last exchange, so a later read rebuilds that exchange whole from the file.
//
// It is the thin shell: it opens the file, cuts it into lines and hands each to the pure T in internal/transcript/domain;
// translate.go maps the file's facts and the redaction into the domain's In.
package transcript

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/atvirokodosprendimai/chatlog/internal/transcript/domain"
)

// PartKind says what a step inside an exchange is.
type PartKind = domain.PartKind

// The kinds of a Part. Only ToolOutput, Machine and ToolCall may ever be cut from the embedded text.
const (
	Text       = domain.Text
	ToolCall   = domain.ToolCall
	ToolOutput = domain.ToolOutput
	Machine    = domain.Machine
)

// Part is one step between the user's words and the answer.
type Part = domain.Part

// Exchange is one message of the user's and everything up to the next one. All text is already redacted.
type Exchange = domain.Exchange

// Tail is what a read leaves behind.
type Tail struct {
	ReadTo int64     // end of the last complete line
	Cursor int64     // where the next read must start: the opening line of Open, or ReadTo
	Open   *Exchange // the exchange not yet closed by a later message
}

// MachinePrefixes reads a text of one prefix a line (the system text machine-prefixes): each line trimmed, blank
// lines left out.
func MachinePrefixes(text string) []string {
	return domain.MachinePrefixes(domain.MachinePrefixesIn{Text: text}).Prefixes
}

// InjectedIn is one user entry as the harness wrote it: its text and, when the transcript records it, who produced it.
type InjectedIn = domain.InjectedIn

// Injected says whether a user entry was put in the person's role by the harness instead of typed by the person. It is
// the one answer to "did the person type this", for the exchanges here and for the turns the gates count (know.TurnOf).
func Injected(in InjectedIn) bool { return domain.Injected(in).Injected }

// Finish moves the last text to Answer: one rule for every source of exchanges (Claude transcripts, Hermes sessions).
func Finish(e Exchange) Exchange { return domain.Finish(domain.FinishIn{Exchange: e}).Exchange }

// Read reads path from offset up to its last complete line and calls emit for each closed exchange, with the offset a later
// read may start from. A line still being written is left for the next read; a complete line that is not JSON is passed over.
func Read(path string, offset int64, emit func(e Exchange, next int64) error) (Tail, error) {
	return ReadWith(ReadIn{Path: path, Offset: offset}, emit)
}

// ReadIn is one read of a transcript: the file, the offset to start from, and the text prefixes that mark another
// harness's user entries as a machine's (the system text machine-prefixes), beside Claude Code's own.
type ReadIn struct {
	Path    string
	Offset  int64
	Machine []string
}

// ReadWith is Read with the machine prefixes of in.
func ReadWith(in ReadIn, emit func(e Exchange, next int64) error) (Tail, error) {
	path, offset := in.Path, in.Offset
	f, err := os.Open(path)
	if err != nil {
		return Tail{}, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return Tail{}, err
	}
	cfg := configOf(in)
	var st domain.State
	br := bufio.NewReaderSize(f, 1<<20)
	pos := offset
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return Tail{}, fmt.Errorf("%s: %w", path, err)
		}
		out := domain.Feed(domain.FeedIn{Config: cfg, State: st, Line: line, Offset: pos})
		st = out.State
		if out.Closed != nil {
			if err := emit(*out.Closed, out.Next); err != nil {
				return Tail{}, err
			}
		}
		pos += int64(len(line))
	}
	end := domain.End(domain.EndIn{State: st, ReadTo: pos})
	return Tail{ReadTo: pos, Cursor: end.Cursor, Open: end.Open}, nil
}
