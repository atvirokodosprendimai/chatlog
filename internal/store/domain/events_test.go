// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"testing"
	"time"
)

func TestEventDuration(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, c := range []struct {
		name string
		in   EventDurationIn
		want EventDurationOut
	}{
		{"a second and a half", EventDurationIn{Start: start, End: start.Add(1500 * time.Millisecond)}, EventDurationOut{Ms: 1500}},
		{"the end before the start is 0", EventDurationIn{Start: start, End: start.Add(-time.Second)}, EventDurationOut{}},
		{"no time at all", EventDurationIn{Start: start, End: start}, EventDurationOut{}},
		{"under a millisecond", EventDurationIn{Start: start, End: start.Add(999 * time.Microsecond)}, EventDurationOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := EventDuration(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
