// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "testing"

func TestMeter(t *testing.T) {
	for _, c := range []struct {
		name string
		in   MeterIn
		want MeterOut
	}{
		{"nothing used", MeterIn{0, 200000, 0.6}, MeterOut{}},
		{"a negative use", MeterIn{-5, 200000, 0.6}, MeterOut{}},
		{"no window", MeterIn{5, 0, 0.6}, MeterOut{}},
		{"under the sleep", MeterIn{50_000, 200_000, 0.6}, MeterOut{"context: 50k of ~200k (25%), ~150k left; sleep at 60% (~120k).", false}},
		{"one token under", MeterIn{119_999, 200_000, 0.6}, MeterOut{"context: 119k of ~200k (60%), ~80k left; sleep at 60% (~120k).", false}},
		{"at the sleep", MeterIn{120_000, 200_000, 0.6}, MeterOut{"context: 120k of ~200k (60%), ~80k left; sleep at 60% (~120k).", true}},
		{"past the window", MeterIn{250_000, 200_000, 0.6}, MeterOut{"context: 250k of ~200k (125%), ~0k left; sleep at 60% (~120k).", true}},
		{"a larger window and another share", MeterIn{600_000, 1_000_000, 0.5}, MeterOut{"context: 600k of ~1000k (60%), ~400k left; sleep at 50% (~500k).", true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Meter(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
