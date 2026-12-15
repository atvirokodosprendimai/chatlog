// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package chunk makes the two texts of an exchange: the full one kept in SQLite and the embedded one, which fits the model.
//
// f(exchange, limit) -> full, embed. The user's words and all assistant text are never cut. Tool output goes first, longest first, from
// the middle; a tool's input only if that was not enough; a run of steps collapses if even the markers do not fit.
//
// The logic is the pure T in internal/chunk/domain; this package is its shell: it translates the transcript's types into the
// domain's (translate.go), calls it and maps its output back to Chunk.
package chunk

import (
	"github.com/atvirokodosprendimai/chatlog/internal/chunk/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// DefaultLimit is the token limit of an embedded text: 4000 fits an 8192-token model such as bge-m3 with room to spare.
const DefaultLimit = domain.DefaultLimit

// Chunk is the result of Build.
type Chunk struct {
	Full      string
	Embed     string
	CutBytes  int  // bytes left out of Embed
	OverLimit bool // words and assistant text alone exceed the limit: nothing more may be cut, the model truncates
}

// Tokens is the count used here: a simple bound of bytes/3. Measured against TEI /tokenize, see the README.
func Tokens(s string) int { return domain.Tokens(s) }

// CallInfo is a tool call as one line names it: "Bash 09:00:03Z 2.1s error", the parts it has.
func CallInfo(p transcript.Part) string { return domain.CallInfo(toPart(p)) }

// Build makes both texts. The embedded text puts words and answer first: the model reads from the start, and if it truncates
// an over-limit text the steps are what it loses.
func Build(e transcript.Exchange, limit int) Chunk {
	return Chunk(domain.Build(domain.BuildIn{Exchange: toDomain(e), Limit: limit}))
}
