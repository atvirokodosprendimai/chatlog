// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// KvSumLevels is how many levels one prefix's sum names at most; past it the deepest are cut first.
const KvSumLevels = 500

// kvInt reads a value as a counter: a base-10 64-bit integer, spaces round it allowed.
func kvInt(v string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
}

// addInt adds b to a; ok is false when the sum passes 64 bits.
func addInt(a, b int64) (sum int64, ok bool) {
	sum = a + b
	return sum, !(b > 0 && sum < a || b < 0 && sum > a)
}

// KvIncIn is one counter step: the key as the caller wrote it, the signed delta (dec is negative) and the key's last row
// in its scope.
type KvIncIn struct {
	Key   string
	Delta int64
	Held  KvHeld
}

// KvIncOut is the new value, or Fail, the text that names the key that cannot be counted.
type KvIncOut struct {
	New  int64
	Fail string
}

// KvInc adds the delta to the key's value: an absent or deleted key counts from 0; a live value that is no integer, or a
// sum past 64 bits, fails.
func KvInc(in KvIncIn) KvIncOut {
	verb := "inc"
	if in.Delta < 0 {
		verb = "dec"
	}
	var old int64
	if in.Held.Live {
		var err error
		if old, err = kvInt(in.Held.Value); err != nil {
			return KvIncOut{Fail: fmt.Sprintf("%s %q: value %q is not a number, %s", verb, in.Key, in.Held.Value, in.Held.By("written"))}
		}
	}
	n, ok := addInt(old, in.Delta)
	if !ok {
		return KvIncOut{Fail: fmt.Sprintf("%s %q: %d %+d is past 64 bits", verb, in.Key, old, in.Delta)}
	}
	return KvIncOut{New: n}
}

// KvSumOf is one path's sum: Total over Counters integer values, Skipped keys under a prefix whose value is not an
// integer, and for a prefix the sum under it and under each folder below it that holds a counter (Levels, at most
// KvSumLevels, LevelsCut the number cut).
type KvSumOf struct {
	Total     int64            `json:"total"`
	Counters  int              `json:"counters"`
	Skipped   int              `json:"skipped"`
	Levels    map[string]int64 `json:"levels,omitempty"`
	LevelsCut int              `json:"levels_cut,omitempty"`
}

// KvSumEntry is a note a read of the prefix returned: its key as the read carries it and its value.
type KvSumEntry struct{ Key, Value string }

// KvSumPrefixIn is the notes a prefix read returned and the prefix as the caller wrote it.
type KvSumPrefixIn struct {
	Path    string
	Entries []KvSumEntry
}

// KvSumPrefixOut is the sum, or the Reason the sum is refused (past 64 bits).
type KvSumPrefixOut struct {
	Of     KvSumOf
	Reason string
}

// KvSumPrefix sums the integer values under a prefix, and per folder below it.
func KvSumPrefix(in KvSumPrefixIn) KvSumPrefixOut {
	read, _ := strings.CutPrefix(in.Path, KvGlobalPrefix) // the prefix as the returned keys carry it
	of := KvSumOf{Levels: map[string]int64{in.Path: 0}}
	for _, e := range in.Entries {
		n, err := kvInt(e.Value)
		if err != nil {
			of.Skipped++
			continue
		}
		of.Counters++
		var ok bool
		if of.Total, ok = addInt(of.Total, n); !ok {
			return KvSumPrefixOut{Reason: fmt.Sprintf("sum %q: past 64 bits", in.Path)}
		}
		rest := strings.TrimPrefix(e.Key, read)
		for _, l := range levelsOf(in.Path, rest) {
			if of.Levels[l], ok = addInt(of.Levels[l], n); !ok {
				return KvSumPrefixOut{Reason: fmt.Sprintf("sum %q: %q past 64 bits", in.Path, l)}
			}
		}
	}
	of.LevelsCut = cutLevels(of.Levels, KvSumLevels)
	return KvSumPrefixOut{Of: of}
}

// levelsOf is the prefix and every folder of rest below it, each ending in "/".
func levelsOf(prefix, rest string) []string {
	out := []string{prefix}
	for i := range len(rest) {
		if rest[i] == '/' {
			out = append(out, prefix+rest[:i+1])
		}
	}
	return out
}

// cutLevels deletes the deepest levels (the most "/"; among equals, the last by name) until at most limit remain, and
// returns how many it deleted.
func cutLevels(levels map[string]int64, limit int) int {
	n := len(levels) - limit
	if n <= 0 {
		return 0
	}
	names := slices.Collect(maps.Keys(levels))
	slices.SortFunc(names, func(a, b string) int {
		if d := strings.Count(b, "/") - strings.Count(a, "/"); d != 0 {
			return d
		}
		return strings.Compare(b, a)
	})
	for _, k := range names[:n] {
		delete(levels, k)
	}
	return n
}

// KvSumRow is a note a read of one key returned: its value, when it was written and the project as people read it.
type KvSumRow struct {
	Value   string
	Time    time.Time
	Project string
}

// KvSumKeyIn is the rows a read of one key returned (several only for every project) and the key as the caller wrote it.
type KvSumKeyIn struct {
	Path string
	Rows []KvSumRow
}

// KvSumKeyOut is the key's value as a counter (0 when absent or deleted), or the Reason it is refused.
type KvSumKeyOut struct {
	Of     KvSumOf
	Reason string
}

// KvSumKey sums one key's rows as counters: a value that is no integer is refused, a sum past 64 bits too.
func KvSumKey(in KvSumKeyIn) KvSumKeyOut {
	var of KvSumOf
	for _, e := range in.Rows {
		n, err := kvInt(e.Value)
		if err != nil {
			return KvSumKeyOut{Reason: fmt.Sprintf("get %q: value %q is not a number, written %s in project %s", in.Path, e.Value, e.Time.UTC().Format(KvStamp), e.Project)}
		}
		var ok bool
		if of.Total, ok = addInt(of.Total, n); !ok {
			return KvSumKeyOut{Reason: fmt.Sprintf("sum %q: past 64 bits", in.Path)}
		}
		of.Counters++
	}
	return KvSumKeyOut{Of: of}
}
