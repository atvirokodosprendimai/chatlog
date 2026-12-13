// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"testing"
	"time"
)

func TestDayCeilSecond(t *testing.T) {
	whole := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	next := whole.Add(time.Second)
	for _, c := range []struct {
		name string
		in   DayCeilSecondIn
		want DayCeilSecondOut
	}{
		{"a whole second stays", DayCeilSecondIn{T: whole}, DayCeilSecondOut{T: whole}},
		{"half a second rounds up", DayCeilSecondIn{T: whole.Add(500 * time.Millisecond)}, DayCeilSecondOut{T: next}},
		{"one nanosecond rounds up", DayCeilSecondIn{T: whole.Add(1)}, DayCeilSecondOut{T: next}},
		{"just under the next second rounds to it", DayCeilSecondIn{T: next.Add(-1)}, DayCeilSecondOut{T: next}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := DayCeilSecond(c.in); !got.T.Equal(c.want.T) {
				t.Errorf("got %v, want %v", got.T, c.want.T)
			}
		})
	}
}

func TestDayWindow(t *testing.T) {
	plus2 := time.FixedZone("plus2", 2*3600)
	for _, c := range []struct {
		name string
		in   DayWindowIn
		want DayWindowOut
	}{
		{"whole seconds in UTC", DayWindowIn{Since: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Until: time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)},
			DayWindowOut{From: "2026-01-02T03:04:05Z", To: "2026-01-03T00:00:00Z"}},
		{"a zone is read as UTC", DayWindowIn{Since: time.Date(2026, 1, 2, 5, 4, 5, 0, plus2), Until: time.Date(2026, 1, 2, 6, 0, 0, 0, plus2)},
			DayWindowOut{From: "2026-01-02T03:04:05Z", To: "2026-01-02T04:00:00Z"}},
		{"the end is rounded up, the start is not", DayWindowIn{Since: time.Date(2026, 1, 2, 3, 4, 5, 900, time.UTC), Until: time.Date(2026, 1, 2, 3, 4, 5, 500, time.UTC)},
			DayWindowOut{From: "2026-01-02T03:04:05Z", To: "2026-01-02T03:04:06Z"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := DayWindow(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
