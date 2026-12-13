// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/wake/domain"
)

// Filter is a listed prefix entry's options: the freshness filter and the read mode Heads (the pure type lives in
// internal/wake/domain; the zero Filter loads the prefix whole).
type Filter = domain.Filter

// ParsePrefix reads a wake list prefix entry: the prefix, then optional `heads` (the bare word), `fresh=<age>` (a Go
// duration: 72h, 90m) and `linked=<prefix>,<prefix>`. A plain prefix has the zero Filter; no prefix, another option (heads
// with a value too), an age that is not one or not above zero, or an empty linked list is an error. The decision is the
// domain's; this only turns its refusal text into an error.
func ParsePrefix(entry string) (string, Filter, error) {
	out := domain.ParsePrefix(domain.ParsePrefixIn{Entry: entry, GlobalPrefix: store.GlobalPrefix})
	if out.Err != "" {
		return "", Filter{}, errors.New(out.Err)
	}
	return out.Prefix, out.Filter, nil
}

// bare is a key or prefix without global/: a global link's subject is stored so, and its object may be written either way.
func bare(k string) string { return strings.TrimPrefix(k, store.GlobalPrefix) }

// edgeBatch is the most keys one edge read names: each is bound twice (subject and object), well under SQLite's limit.
const edgeBatch = 1000

// edgesOf reads the edges, either way, of every note's key as read and bare, in batches of edgeBatch.
func edgesOf(ctx context.Context, st *store.Store, project string, kvs []store.KV) (out, in map[string][]store.Edge, err error) {
	var keys []string
	for _, k := range kvs {
		keys = append(keys, k.Key)
		if b := bare(k.Key); b != k.Key {
			keys = append(keys, b)
		}
	}
	out, in = map[string][]store.Edge{}, map[string][]store.Edge{}
	for start := 0; start < len(keys); start += edgeBatch {
		o, i, err := st.KVEdges(ctx, project, keys[start:min(start+edgeBatch, len(keys))], time.Time{})
		if err != nil {
			return nil, nil, err
		}
		for k, e := range o {
			out[k] = append(out[k], e...)
		}
		for k, e := range i {
			in[k] = append(in[k], e...)
		}
	}
	return out, in, nil
}

// keepFresh is the notes f keeps, in order: written at most f.Fresh before now, or with an edge out of it (its object)
// or into it (its subject) whose other end, bare, starts with one of f.Linked.
func keepFresh(notes []store.KV, out, in map[string][]store.Edge, f Filter, now time.Time) []store.KV {
	return pick(notes, domain.KeepFresh(freshIn(notes, out, in, f, now)).Kept)
}
