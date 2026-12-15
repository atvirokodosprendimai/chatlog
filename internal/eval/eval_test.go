// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package eval

import (
	"math"
	"testing"
	"time"
)

// The logic is tested in internal/eval/domain; this is the shell: Add collects, Result and Rank hand it to the T.
func TestScore(t *testing.T) {
	type add struct {
		rank int
		took time.Duration
	}
	for _, c := range []struct {
		name string
		adds []add
		want Result
	}{
		{"none", nil, Result{}},
		{"found, third, missed, past five", []add{{1, 10 * time.Millisecond}, {3, 20 * time.Millisecond}, {0, 30 * time.Millisecond}, {6, 40 * time.Millisecond}},
			Result{Hit1: 0.25, Hit5: 0.5, MRR: (1 + 1.0/3 + 1.0/6) / 4, P95: 40 * time.Millisecond}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var s Score
			for _, a := range c.adds {
				s.Add(a.rank, a.took)
			}
			got := s.Result()
			if got.Hit1 != c.want.Hit1 || got.Hit5 != c.want.Hit5 || math.Abs(got.MRR-c.want.MRR) > 1e-9 || got.P95 != c.want.P95 {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRank(t *testing.T) {
	for _, c := range []struct {
		name        string
		got, expect []string
		want        int
	}{
		{"the first expected id is at 2", []string{"a", "b", "c"}, []string{"x", "b"}, 2},
		{"none expected", []string{"a"}, []string{"x"}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Rank(c.got, c.expect); got != c.want {
				t.Errorf("%d, want %d", got, c.want)
			}
		})
	}
}
