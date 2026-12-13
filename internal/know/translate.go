// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"github.com/atvirokodosprendimai/chatlog/internal/know/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// The store, the search and the transcript package are not pure, so the domain never sees them: these funcs map their
// values into the domain's In values.

// notesOf maps store rows to the notes the domain reads.
func notesOf(kvs []store.KV) []domain.Note {
	out := make([]domain.Note, len(kvs))
	for i, e := range kvs {
		out[i] = domain.Note{Key: e.Key, Value: e.Value, Body: e.Body, Time: e.Time, Stale: e.Stale, Age: e.Age}
	}
	return out
}

// hitsOf maps search hits to the hits the domain reads.
func hitsOf(hits []search.KVHit) []domain.Hit {
	out := make([]domain.Hit, len(hits))
	for i, h := range hits {
		out[i] = domain.Hit{Key: h.Key, Value: h.Value, Score: h.Score, Stale: h.Stale, Age: h.Age}
	}
	return out
}

// injected maps one user entry to transcript.Injected's In and asks it: the one answer for every reader to "did the
// person type this".
func injected(in domain.InjectedIn) bool {
	return transcript.Injected(transcript.InjectedIn{Text: in.Text, Origin: in.Origin, HasOrigin: in.HasOrigin, Scheduled: in.Scheduled, Machine: in.Machine})
}
