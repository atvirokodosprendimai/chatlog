// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// Filter is a listed prefix's freshness filter: a key is loaded when it was written within Fresh of the wake, or is
// linked, either way, to a key under one of Linked. The zero Filter loads the prefix whole.
type Filter struct {
	Fresh  time.Duration
	Linked []string
}

// On says the filter takes something out.
func (f Filter) On() bool { return f.Fresh > 0 || len(f.Linked) > 0 }

// ParsePrefix reads a wake list prefix entry: the prefix, then optional `fresh=<age>` (72h, 90m, 3d) and
// `linked=<prefix>,<prefix>`. A plain prefix is itself with the zero Filter; another option, an age that is not one or
// not above zero, or an empty linked list is an error.
func ParsePrefix(entry string) (string, Filter, error) {
	fields := strings.Fields(entry)
	if len(fields) == 0 {
		return "", Filter{}, errors.New("no prefix")
	}
	var f Filter
	for _, opt := range fields[1:] {
		name, val, _ := strings.Cut(opt, "=")
		switch name {
		case "fresh":
			d, err := age(val)
			if err != nil || d <= 0 {
				return "", Filter{}, fmt.Errorf("fresh=%s: an age above zero, as 72h, 90m or 3d", val)
			}
			f.Fresh = d
		case "linked":
			for _, p := range strings.Split(val, ",") {
				if p != "" {
					f.Linked = append(f.Linked, p)
				}
			}
			if len(f.Linked) == 0 {
				return "", Filter{}, errors.New("linked= names one or more prefixes, as now/,waits/")
			}
		default:
			return "", Filter{}, fmt.Errorf("%q: a prefix takes only fresh=<age> and linked=<prefixes>", opt)
		}
	}
	return fields[0], f, nil
}

// age is a Go duration, or whole days as <n>d.
func age(s string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		return time.Duration(days) * 24 * time.Hour, err
	}
	return time.ParseDuration(s)
}

// edgeKeys is each key as a link may name it: as read, and without global/ (a global link's subject is stored bare).
func edgeKeys(kvs []store.KV) []string {
	var keys []string
	for _, k := range kvs {
		keys = append(keys, k.Key)
		if bare, ok := strings.CutPrefix(k.Key, store.GlobalPrefix); ok {
			keys = append(keys, bare)
		}
	}
	return keys
}

// keepFresh is the notes f keeps, in order: written at most f.Fresh before now, or with an edge out of it (its object)
// or into it (its subject) whose other end, global/ aside, starts with one of f.Linked.
func keepFresh(notes []store.KV, out, in map[string][]store.Edge, f Filter, now time.Time) []store.KV {
	var kept []store.KV
	for _, n := range notes {
		if f.Fresh > 0 && now.Sub(n.Time) <= f.Fresh || linkedTo(n.Key, out, in, f.Linked) {
			kept = append(kept, n)
		}
	}
	return kept
}

// linkedTo says key has an edge, either way, to a key under one of prefixes.
func linkedTo(key string, out, in map[string][]store.Edge, prefixes []string) bool {
	under := func(other string) bool {
		other = strings.TrimPrefix(other, store.GlobalPrefix)
		for _, p := range prefixes {
			if strings.HasPrefix(other, p) {
				return true
			}
		}
		return false
	}
	bare := strings.TrimPrefix(key, store.GlobalPrefix)
	for _, k := range []string{key, bare} {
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
