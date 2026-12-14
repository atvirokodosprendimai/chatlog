// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func row(m int, v string) CounterRow {
	return CounterRow{Value: v, Time: t0.Add(time.Duration(m) * time.Minute)}
}

func gone(m int) CounterRow {
	r := row(m, "")
	r.Deleted = true
	return r
}

// A window counts the events of the last DUR from the key's rows (hookon_words.md, "window DUR"): the example, events
// at t0, t0+40m, t0+70m, t0+80m read at t0+90m with a window of 1h count 3; a reset at t0+75m leaves 1.
func TestWindowed(t *testing.T) {
	since := t0.Add(30 * time.Minute)
	const maxInt, minInt = "9223372036854775807", "-9223372036854775808"
	for _, c := range []struct {
		name string
		in   WindowedIn
		want int64
	}{
		{"four incs, the first older than the hour", WindowedIn{Rows: []CounterRow{row(0, "1"), row(40, "2"), row(70, "3"), row(80, "4")}, Since: since}, 3},
		{"a reset at 75m starts again", WindowedIn{Rows: []CounterRow{row(0, "1"), row(40, "2"), row(70, "3"), row(75, "0"), row(80, "1")}, Since: since}, 1},
		{"no rows", WindowedIn{Since: since}, 0},
		{"only older rows", WindowedIn{Rows: []CounterRow{row(0, "1"), row(10, "2")}, Since: since}, 0},
		{"a row stamped at since counts", WindowedIn{Rows: []CounterRow{row(0, "1"), row(30, "2")}, Since: since}, 1},
		{"a dec takes one back", WindowedIn{Rows: []CounterRow{row(0, "1"), row(40, "2"), row(70, "3"), row(80, "2")}, Since: since}, 1},
		{"an inc of 5 counts 5", WindowedIn{Rows: []CounterRow{row(0, "1"), row(40, "6")}, Since: since}, 5},
		{"a delete starts again", WindowedIn{Rows: []CounterRow{row(0, "1"), row(40, "2"), gone(50), row(60, "1")}, Since: since}, 1},
		{"a text value starts again", WindowedIn{Rows: []CounterRow{row(40, "2"), row(50, "abc"), row(60, "0"), row(70, "1")}, Since: since}, 1},
		{"a dec of an older event never goes below 0", WindowedIn{Rows: []CounterRow{row(0, "3"), row(40, "2"), row(50, "3")}, Since: since}, 1},
		{"a value with spaces reads as the counter does", WindowedIn{Rows: []CounterRow{row(0, " 1 "), row(40, " 3")}, Since: since}, 2},
		{"the rise itself past 64 bits holds at the largest", WindowedIn{Rows: []CounterRow{row(0, minInt), row(40, maxInt)}, Since: since}, 1<<63 - 1},
		{"the count past 64 bits holds at the largest", WindowedIn{Rows: []CounterRow{row(0, minInt), row(40, "-1"), row(50, "5")}, Since: since}, 1<<63 - 1},
		{"a cut read: the first row is only where the rest rise from", WindowedIn{Rows: []CounterRow{row(40, "3"), row(50, "4"), row(60, "5")}, Since: t0, Cut: true}, 2},
		{"not cut: the first row rises from 0", WindowedIn{Rows: []CounterRow{row(40, "3"), row(50, "4"), row(60, "5")}, Since: t0}, 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Windowed(c.in); got != c.want {
				t.Errorf("%d, want %d", got, c.want)
			}
		})
	}
}
