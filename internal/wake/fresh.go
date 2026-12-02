// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Filter is a listed prefix entry's options: the freshness filter (a key is loaded when it was written within Fresh of the
// wake, or is linked, either way, to a key under one of Linked) and the read mode Heads (each kept key's head, its set
// value, without its body). The zero Filter loads the prefix whole. Heads takes no key out, so On does not count it.
type Filter struct {
	Fresh  time.Duration
	Linked []string // global/ trimmed: a link's end is compared bare
	Heads  bool
}

// On says the filter takes something out.
func (f Filter) On() bool { return f.Fresh > 0 || len(f.Linked) > 0 }

// ParsePrefix reads a wake list prefix entry: the prefix, then optional `heads` (the bare word), `fresh=<age>` (a Go
// duration: 72h, 90m) and `linked=<prefix>,<prefix>`. A plain prefix has the zero Filter; no prefix, another option (heads
// with a value too), an age that is not one or not above zero, or an empty linked list is an error.
func ParsePrefix(entry string) (string, Filter, error) {
	fields := strings.Fields(entry)
	if len(fields) == 0 {
		return "", Filter{}, errors.New("no prefix")
	}
	var f Filter
	for _, opt := range fields[1:] {
		if opt == "heads" {
			f.Heads = true
			continue
		}
		name, val, _ := strings.Cut(opt, "=")
		switch name {
		case "fresh":
			d, err := time.ParseDuration(val)
			if err != nil || d <= 0 {
				return "", Filter{}, fmt.Errorf("fresh=%s: an age above zero, as 72h or 90m", val)
			}
			f.Fresh = d
		case "linked":
			for _, p := range strings.Split(val, ",") {
				if p != "" {
					f.Linked = append(f.Linked, bare(p))
				}
			}
			if len(f.Linked) == 0 {
				return "", Filter{}, errors.New("linked= names one or more prefixes, as now/,waits/")
			}
		default:
			return "", Filter{}, fmt.Errorf("%q: a prefix takes only heads, fresh=<age> and linked=<prefixes>", opt)
		}
	}
	return fields[0], f, nil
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
	var kept []store.KV
	for _, n := range notes {
		if (f.Fresh > 0 && now.Sub(n.Time) <= f.Fresh) || linkedTo(n.Key, out, in, f.Linked) {
			kept = append(kept, n)
		}
	}
	return kept
}

// linkedTo says key, as read or bare, has an edge either way to a key under one of prefixes.
func linkedTo(key string, out, in map[string][]store.Edge, prefixes []string) bool {
	under := func(other string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(bare(other), p) {
				return true
			}
		}
		return false
	}
	for _, k := range []string{key, bare(key)} {
		for _, e := range out[k] {
			if under(e.O) {
				return true
			}
		}
		for _, e := range in[k] {
			if under(e.S) {
				return true
			}
		}
	}
	return false
}
