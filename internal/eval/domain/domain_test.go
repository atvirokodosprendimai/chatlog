// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"math"
	"testing"
	"time"
)

func TestRank(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RankIn
		want RankOut
	}{
		{"the first expected id is at 2", RankIn{[]string{"a", "b", "c"}, []string{"x", "b"}}, RankOut{2}},
		{"none expected", RankIn{[]string{"a"}, []string{"x"}}, RankOut{0}},
		{"nothing returned", RankIn{nil, []string{"x"}}, RankOut{0}},
		{"nothing expected", RankIn{[]string{"a", "b"}, nil}, RankOut{0}},
		{"the best returned position wins, not the order of expect", RankIn{[]string{"a", "b"}, []string{"b", "a"}}, RankOut{1}},
		{"two expected ids: the earlier one counts", RankIn{[]string{"a", "b", "c"}, []string{"c", "b"}}, RankOut{2}},
		{"a repeated id counts at its first position", RankIn{[]string{"z", "a", "a"}, []string{"a"}}, RankOut{2}},
		{"ids match whole, not by prefix", RankIn{[]string{"ab"}, []string{"a"}}, RankOut{0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Rank(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

// ms is n durations of 1 ms, 2 ms ... n ms.
func ms(n int) []time.Duration {
	t := make([]time.Duration, n)
	for i := range t {
		t[i] = time.Duration(i+1) * time.Millisecond
	}
	return t
}

func TestResult(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ResultIn
		want ResultOut
	}{
		{"no question is all zero", ResultIn{}, ResultOut{}},
		{"one miss", ResultIn{[]int{0}, ms(1)}, ResultOut{P95: time.Millisecond}},
		{"one hit at 1", ResultIn{[]int{1}, ms(1)}, ResultOut{1, 1, 1, time.Millisecond}},
		{"found, third, missed, past five", ResultIn{[]int{1, 3, 0, 6}, []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond, 40 * time.Millisecond}},
			ResultOut{0.25, 0.5, (1 + 1.0/3 + 1.0/6) / 4, 40 * time.Millisecond}},
		{"rank 5 is within five, 6 is not", ResultIn{[]int{5, 6}, ms(2)}, ResultOut{0, 0.5, (0.2 + 1.0/6) / 2, 2 * time.Millisecond}},
		{"two at rank 2", ResultIn{[]int{2, 2}, ms(2)}, ResultOut{0, 1, 0.5, 2 * time.Millisecond}},
		{"the times are sorted first", ResultIn{[]int{1, 1, 1}, []time.Duration{30 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond}}, ResultOut{1, 1, 1, 30 * time.Millisecond}},
		{"p95 of 20 is the last", ResultIn{make([]int, 20), ms(20)}, ResultOut{P95: 20 * time.Millisecond}},
		{"p95 of 100 is the 96th", ResultIn{make([]int, 100), ms(100)}, ResultOut{P95: 96 * time.Millisecond}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Result(c.in)
			if got.Hit1 != c.want.Hit1 || got.Hit5 != c.want.Hit5 || math.Abs(got.MRR-c.want.MRR) > 1e-9 || got.P95 != c.want.P95 {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
