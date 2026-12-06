// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A follow line of the wake list, `follow PREFIX DEPTH`, loads what kv_link relates to the keys under PREFIX: every key
// (and pointer) within DEPTH hops, either way, whatever the predicate, each once with its head and the edge that reached
// it. The walk is store.KVWalk, the one kv_read follow takes, so the dump and a recall walk alike.
const (
	KindFollow = "follow"
	// FollowMaxHops is the deepest follow line: the walk counts its start keys as depth 1.
	FollowMaxHops = store.KVWalkMaxDepth - 1
	followHeader  = "=== KV follow "
)

// ParseFollow reads a follow entry, `PREFIX DEPTH`: the prefix, and the depth as a whole number of hops 0..FollowMaxHops
// (0 is off: no section).
func ParseFollow(entry string) (prefix string, hops int, err error) {
	f := strings.Fields(entry)
	if len(f) != 2 {
		return "", 0, fmt.Errorf("follow takes a prefix and a depth in hops, as `follow now/ 2`, not %q", entry)
	}
	n, err := strconv.Atoi(f[1])
	if err != nil || n < 0 || n > FollowMaxHops {
		return "", 0, fmt.Errorf("follow %s %s: the depth is a whole number of hops 0..%d", f[0], f[1], FollowMaxHops)
	}
	return f[0], n, nil
}

// FollowOverride is `chatlog wake --follow N` for one run: when Set, Hops is the depth of every follow line (0: none
// is walked). The zero value leaves each line its own depth.
type FollowOverride struct {
	Set  bool
	Hops int
}

// Follow is one follow line read: the prefix, the depth it was walked to, how many keys the walk started from, what it
// reached (keys with their heads, and pointers as objects) and whether the walk's cap stopped it. A refused one is an
// entry that does not parse (Refused why): nothing of it is read, and the LOADED line names it among the skipped.
type Follow struct {
	Prefix    string
	Hops      int
	Starts    int
	Reached   []store.Reached
	Truncated bool
	Refused   string
}

// counts is the keys and the objects the walk reached.
func (f Follow) counts() (keys, objects int) {
	for _, r := range f.Reached {
		if r.Object {
			objects++
		} else {
			keys++
		}
	}
	return keys, objects
}

// call is the kv_read that walks the same, for a session that wants more (a cut walk, the bodies); the prefix is quoted,
// so one with a quote in it still reads as one argument.
func (f Follow) call() string {
	return fmt.Sprintf(`kv_read prefixes [%q] follow %d`, f.Prefix, f.Hops+1)
}

// readFollow reads one follow entry: the live keys under its prefix are the walk's start (a global one by both its names,
// as a link may name it either way), walked hops+1 levels with the pointers kept. o overrides the entry's depth; a depth
// of 0 reads nothing.
func readFollow(ctx context.Context, st *store.Store, project, entry string, o FollowOverride) (Follow, error) {
	prefix, hops, err := ParseFollow(entry)
	if err != nil {
		return Follow{Prefix: entry, Refused: err.Error()}, nil
	}
	if o.Set {
		hops = o.Hops
	}
	f := Follow{Prefix: prefix, Hops: hops}
	if hops <= 0 {
		return f, nil
	}
	kvs, err := st.KVReadFull(ctx, project, nil, []string{prefix}, time.Time{}, false, false)
	if err != nil {
		return f, err
	}
	var start []string
	for _, k := range kvs {
		n := recentName(k)
		start = append(start, n)
		if b := bare(n); b != n {
			start = append(start, b)
		}
	}
	f.Starts = len(kvs)
	w, err := st.KVWalk(ctx, store.KVWalkIn{Project: project, Start: slices.Compact(slices.Sorted(slices.Values(start))), Depth: hops + 1, Objects: true})
	if err != nil {
		return f, err
	}
	f.Reached, f.Truncated = w.Reached, w.Truncated
	return f, nil
}

// on is a follow line that loads something: parsed, and walked at least one hop.
func (f Follow) on() bool { return f.Refused == "" && f.Hops > 0 }

// content is the section of one follow line: a header, then each reached key `key: head` (a pointer `object NAME`) with
// the edge that first reached it, `hop N: s p o` as the link was written, so its direction reads off the line.
func (f Follow) content() string {
	var b strings.Builder
	if f.Refused != "" {
		fmt.Fprintf(&b, "=== REFUSED KV follow %s (%s): fix the entry with chatlog wake load\n", f.Prefix, f.Refused)
		return b.String()
	}
	keys, objects := f.counts()
	fmt.Fprintf(&b, "%s%s (%d hops over kv_link, both ways, from %d keys: %d keys, %d objects, heads only)\n", followHeader, f.Prefix, f.Hops, f.Starts, keys, objects)
	for _, r := range f.Reached {
		if r.Object {
			fmt.Fprintf(&b, "object %s\n", r.Key)
		} else {
			fmt.Fprintf(&b, "%s: %s\n", r.Key, r.Head)
		}
		fmt.Fprintf(&b, "  hop %d: %s %s %s\n", r.Depth-1, r.Via.S, r.Via.P, r.Via.O)
	}
	if f.Truncated {
		fmt.Fprintf(&b, "%s%s CUT at %d: more stood beyond the last one: %s\n", followHeader, f.Prefix, store.KVWalkCap, f.call())
	}
	return b.String()
}
