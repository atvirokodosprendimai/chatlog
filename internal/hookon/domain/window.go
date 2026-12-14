// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"math"
	"strconv"
	"strings"
	"time"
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

// CounterRow is one row of a counter key: its value text, when it was written, and whether it is a delete.
type CounterRow struct {
	Value   string
	Time    time.Time
	Deleted bool
}

// WindowedIn is a key's rows in write order, the time the window starts, and whether the read was cut at its row limit.
type WindowedIn struct {
	Rows  []CounterRow
	Since time.Time
	Cut   bool
}

// Windowed is the count of a counter key's events since a time (hookon_words.md, "window DUR"), from the key's rows in
// write order (the row before the window's first, then every row after it). A delete, a 0 or a value that is not an
// integer starts again; a row stamped at or after Since adds its rise over the value before it (a dec takes back), the
// count never below 0 and held at the largest int64 past it; an older row, and the first row of a cut read, only sets
// the value the next one rises from.
func Windowed(in WindowedIn) int64 {
	var count, prev int64
	for i, r := range in.Rows {
		v, err := strconv.ParseInt(strings.TrimSpace(r.Value), 10, 64)
		switch {
		case r.Deleted || err != nil || v == 0:
			v, count = 0, 0
		case !r.Time.Before(in.Since) && (i > 0 || !in.Cut): // a cut read's first row is only where the rest rise from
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
