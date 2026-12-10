// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The bounds of a note's window: a count over less than a second or more than 30 days is not what a hook asks.
const (
	minWindow = time.Second
	maxWindow = 720 * time.Hour
)

// WindowRows is the most rows of one key a windowed count reads: past it only the latest are counted (an undercount),
// so a hot key with a long window costs a bounded read on every event.
const WindowRows = 10000

// Read is one windowed count a hit asks for: a counter key over the last Window by the hook's clock.
type Read struct {
	Key    string
	Window time.Duration
}

// Windowed is the count of a counter key's events since a time (hookon_words.md, "window DUR"), from the key's rows in
// write order (store.KVRowsSince: the row before the window's first, then every row after it). A delete, a 0 or a
// value that is not an integer starts again; a row stamped at or after since adds its rise over the value before it
// (a dec takes back), the count never below 0 and held at the largest int64 past it; an older row, and the first row
// of a cut read (store.KVRowsSince past its limit), only sets the value the next one rises from.
func Windowed(rows []store.KV, since time.Time, cut bool) int64 {
	var count, prev int64
	for i, r := range rows {
		v, err := strconv.ParseInt(strings.TrimSpace(r.Value), 10, 64)
		switch {
		case r.DeletedAt != nil || err != nil || v == 0:
			v, count = 0, 0
		case !r.Time.Before(since) && (i > 0 || !cut): // a cut read's first row is only where the rest rise from
			count = rise(count, v, prev)
		}
		prev = v
	}
	return count
}

// rise is count + v - prev for a count of 0 or more: never below 0, held at the largest int64 where it would pass it.
func rise(count, v, prev int64) int64 {
	d := v - prev
	if (v >= 0) != (prev >= 0) && (d >= 0) != (v >= 0) { // v - prev passed 64 bits: v and prev of two signs, d not v's
		if v > prev {
			return math.MaxInt64
		}
		return 0
	}
	n := count + d
	if d > 0 && n < count {
		return math.MaxInt64
	}
	return max(0, n)
}
