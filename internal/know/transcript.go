// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"bytes"
	"iter"
	"os"

	"github.com/atvirokodosprendimai/chatlog/internal/know/domain"
)

// TailBytes is the most of a transcript's end that is read: a turn and its last usage fit in it, a whole long session
// does not have to. chunkBytes is how much is read at a time, from the end: a turn is short, so most reads stop at the first.
// Reading the file is the port; what the lines say is the pure T in internal/know/domain.
const (
	TailBytes  = 4 << 20
	chunkBytes = 128 << 10
)

// Use is one tool call of a turn.
type Use = domain.Use

// Turn is the last turn of a transcript: the prompt the user typed and the tool calls the assistant made after it, in order.
type Turn = domain.Turn

// backwards calls visit with the lines of a file, last first, until it returns true; it reads chunkBytes at a time from
// the end and never more than TailBytes. A line cut by the start of that tail is not visited.
func backwards(path string, visit func(line []byte) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	pos, limit := fi.Size(), max(fi.Size()-TailBytes, 0)
	var rest []byte // the start of what was read last: a line whose beginning is still unread
	for pos > limit {
		n := min(int64(chunkBytes), pos-limit)
		pos -= n
		buf := make([]byte, n, int(n)+len(rest))
		if _, err := f.ReadAt(buf, pos); err != nil {
			return err
		}
		data := append(buf, rest...)
		for {
			i := bytes.LastIndexByte(data, '\n')
			if i < 0 {
				break
			}
			if line := data[i+1:]; len(line) > 0 && visit(line) {
				return nil
			}
			data = data[:i]
		}
		rest = data
	}
	if pos == 0 && len(rest) > 0 {
		visit(rest)
	}
	return nil
}

// tailLines is the lines of a file, last first, as the domain reads them: lazily, so a turn that starts near the end
// reads one chunk. A read error is left in *errp when the sequence ends.
func tailLines(path string, errp *error) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		*errp = backwards(path, func(line []byte) bool { return !yield(line) })
	}
}

// LastTurn reads the last turn of the main thread: everything after the last prompt a person typed. ok is false when
// the tail holds no such prompt.
func LastTurn(path string) (t Turn, ok bool, err error) {
	out, err := TurnOf(TurnIn{Path: path})
	return out.Turn, out.OK, err
}

// TurnIn names the transcript to read a turn from. Agent is set for a subagent's own transcript, whose every entry is
// marked a side chain: there they are the thread, not entries to pass over. Machine are other harnesses' text prefixes
// (transcript.MachinePrefixes of the system text machine-prefixes): a user entry opening like one is no prompt.
type TurnIn struct {
	Path    string
	Agent   bool
	Machine []string
}

// TurnOut is the last turn read; OK is false when the tail holds no prompt. Answer is the turn's last answer: the text of
// the assistant's entries after the turn's last tool call ("" none).
type TurnOut = domain.TurnOut

// Row, TurnSource, TurnFromIn and TurnFromOut are the turn reader's (domain.TurnFrom, turnsrc_words.md).
type (
	Row         = domain.Row
	TurnSource  = domain.TurnSource
	TurnFromIn  = domain.TurnFromIn
	TurnFromOut = domain.TurnFromOut
)

// The turn's sources.
const (
	SourceNone       = domain.SourceNone
	SourceStore      = domain.SourceStore
	SourceTranscript = domain.SourceTranscript
	StopBlockedMark  = domain.StopBlockedMark
)

// TurnFrom picks the turn a verdict judges from the session's rows and the transcript's turn.
func TurnFrom(in TurnFromIn) TurnFromOut { return domain.TurnFrom(in) }

// TurnOf reads the last turn of a transcript: the prompt, every tool call after it, in order, and the last answer: the
// text blocks after the turn's last tool call (the walk is backwards: text is taken until the first tool call is met).
func TurnOf(in TurnIn) (TurnOut, error) {
	var err error
	out := domain.TurnOf(domain.TurnOfIn{Lines: tailLines(in.Path, &err), Agent: in.Agent, Machine: in.Machine, Injected: injected})
	return out, err
}

// Used is the context a conversation holds now: the last main-thread assistant message's input, cache read and cache
// creation tokens. 0 when the tail has no usage.
func Used(path string) (n int, err error) {
	out := domain.Used(domain.UsedIn{Lines: tailLines(path, &err)})
	return out.Tokens, err
}
