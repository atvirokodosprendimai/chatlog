// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package hermes reads Hermes Agent's own session store (state.db) into exchanges, read-only. Build is the shell of the
// pure part (internal/hermes/domain): the messages of one session -> exchanges; Reader is the port onto the file. The words: _words.md.
package hermes

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hermes/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/redact"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// SourcePrefix marks every exchange read from Hermes: in its uuid and its source.
const SourcePrefix = domain.SourcePrefix

// Message is one row of Hermes's messages table, the columns chatlog reads.
type Message struct {
	ID         int64
	Role       string // user, assistant, tool, system
	Content    string
	ToolCallID string // a tool row: the call it answers
	ToolCalls  string // an assistant row: JSON list of calls
	UID        string // message_uid, stable for the row's life
	Time       time.Time
	Summary    bool // _compressed_summary: a summary Hermes put in the user's role
}

// Session is what the sessions table says of one session.
type Session struct {
	ID    string
	Cwd   string
	Ended bool
}

// BuildIn is one session's messages read from From on, ascending by id. Source names the file in each exchange.
type BuildIn struct {
	Source   string
	Session  Session
	From     int64
	Messages []Message
}

// BuildOut is what the messages made: the closed exchanges, the one still open, and the id the next read starts from.
type BuildOut struct {
	Closed []transcript.Exchange
	Open   *transcript.Exchange
	Next   int64
}

// Build turns one session's messages into exchanges: the domain builds them, then every text is redacted and the last
// text of each becomes its answer. No clock, no file.
func Build(in BuildIn) BuildOut {
	d := domain.Build(toDomain(in))
	out := BuildOut{Next: d.Next}
	for _, e := range d.Closed {
		out.Closed = append(out.Closed, seal(fromDomain(e)))
	}
	if d.Open != nil {
		e := seal(fromDomain(*d.Open))
		out.Open = &e
	}
	return out
}

// seal redacts the words and every step, then moves the last text to the answer (so the answer is redacted too).
func seal(e transcript.Exchange) transcript.Exchange {
	e.Words = redact.String(e.Words)
	for i := range e.Parts {
		e.Parts[i].Text = redact.String(e.Parts[i].Text)
	}
	return transcript.Finish(e)
}
