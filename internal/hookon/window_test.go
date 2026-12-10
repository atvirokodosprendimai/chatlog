// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A window counts the events of the last DUR from the key's rows (hookon_words.md, "window DUR"): the owner's example,
// events at t0, t0+40m, t0+70m, t0+80m read at t0+90m with a window of 1h count 3; a reset at t0+75m leaves 1.
func TestAWindowCountsOnlyTheEventsOfItsLastDuration(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	row := func(m int, v string) store.KV {
		return store.KV{Key: "k", Value: v, Time: t0.Add(time.Duration(m) * time.Minute)}
	}
	gone := func(m int) store.KV {
		r := row(m, "")
		at := r.Time
		r.DeletedAt = &at
		return r
	}
	since := t0.Add(90 * time.Minute).Add(-time.Hour)
	for _, c := range []struct {
		name string
		rows []store.KV
		want int64
	}{
		{"four incs, the first older than the hour", []store.KV{row(0, "1"), row(40, "2"), row(70, "3"), row(80, "4")}, 3},
		{"a reset at 75m starts again", []store.KV{row(0, "1"), row(40, "2"), row(70, "3"), row(75, "0"), row(80, "1")}, 1},
		{"no rows", nil, 0},
		{"only older rows", []store.KV{row(0, "1"), row(10, "2")}, 0},
		{"a row stamped at since counts", []store.KV{row(0, "1"), row(30, "2")}, 1},
		{"a dec takes one back", []store.KV{row(0, "1"), row(40, "2"), row(70, "3"), row(80, "2")}, 1},
		{"an inc of 5 counts 5", []store.KV{row(0, "1"), row(40, "6")}, 5},
		{"a delete starts again", []store.KV{row(0, "1"), row(40, "2"), gone(50), row(60, "1")}, 1},
		{"a text value starts again", []store.KV{row(40, "2"), row(50, "abc"), row(60, "0"), row(70, "1")}, 1},
		{"a dec of an older event never goes below 0", []store.KV{row(0, "3"), row(40, "2"), row(50, "3")}, 1},
		{"a value with spaces reads as the counter does", []store.KV{row(0, " 1 "), row(40, " 3")}, 2},
	} {
		if got := Windowed(c.rows, since); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
