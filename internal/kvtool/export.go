// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// ErrReadOnly refuses a write to an export: an export is a picture of a store, and a write there would change nothing.
var ErrReadOnly = errors.New("an export is read only: run without --from to write")

// Export is the Notes port over a kv_read answer saved to a file (keys with their out and in edges, follow 1): a run
// over it is the same T as over the store, offline, so a dry run needs no store. It reads; KVLink refuses.
type Export struct {
	notes []store.KV
}

// ReadExport reads a kv_read answer, a JSON array of notes, each with time and its out and in edges.
func ReadExport(r io.Reader) (Export, error) {
	var e Export
	if err := json.NewDecoder(r).Decode(&e.notes); err != nil {
		return e, err
	}
	slices.SortFunc(e.notes, func(a, b store.KV) int { return strings.Compare(a.Key, b.Key) })
	return e, nil
}

// KVRead returns the notes under any of prefixes (all of them for "" or none named), sorted by key; keys and at are not
// asked of an export by this package.
func (e Export) KVRead(_ context.Context, _ string, _, prefixes []string, _ time.Time) ([]store.KV, error) {
	if len(prefixes) == 0 || slices.Contains(prefixes, "") {
		return slices.Clone(e.notes), nil
	}
	var out []store.KV
	for _, n := range e.notes {
		if hasPrefix(n.Key, prefixes) {
			out = append(out, n)
		}
	}
	return out, nil
}

// KVHeads returns every note under prefix, sorted by key; the rid is the note's rank by the time of its last write (1 the
// oldest), so a larger rid is a newer write as in the store.
func (e Export) KVHeads(_ context.Context, _, prefix string) ([]store.KVHead, error) {
	byTime := slices.Clone(e.notes)
	slices.SortStableFunc(byTime, func(a, b store.KV) int { return cmp.Or(a.Time.Compare(b.Time), strings.Compare(a.Key, b.Key)) })
	rid := make(map[string]int64, len(byTime))
	for i, n := range byTime {
		rid[n.Key] = int64(i + 1)
	}
	var out []store.KVHead
	for _, n := range e.notes {
		if strings.HasPrefix(n.Key, prefix) {
			out = append(out, store.KVHead{Rid: rid[n.Key], Key: n.Key, Value: n.Value, Project: n.Project})
		}
	}
	return out, nil
}

// KVEdges returns the out and in edges the export holds for each of keys.
func (e Export) KVEdges(_ context.Context, _ string, keys []string, _ time.Time) (map[string][]store.Edge, map[string][]store.Edge, error) {
	out, in := map[string][]store.Edge{}, map[string][]store.Edge{}
	for _, k := range keys {
		i, ok := slices.BinarySearchFunc(e.notes, k, func(n store.KV, k string) int { return strings.Compare(n.Key, k) })
		if !ok {
			continue
		}
		for _, x := range e.notes[i].Out {
			out[k] = append(out[k], store.Edge{P: x.P, O: x.O, By: x.By})
		}
		for _, x := range e.notes[i].In {
			in[k] = append(in[k], store.Edge{S: x.S, P: x.P, By: x.By})
		}
	}
	return out, in, nil
}

// KVLink refuses: see ErrReadOnly.
func (e Export) KVLink(context.Context, string, []store.Link, []store.Link) error { return ErrReadOnly }

// AllAliases knows none: an export carries no projects, so alias@sha links nothing over it.
func (e Export) AllAliases(context.Context) ([]string, error) { return nil, nil }
