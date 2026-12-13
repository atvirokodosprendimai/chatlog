// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

func TestFuse(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FuseIn
		want FuseOut
	}{
		{"both lists", FuseIn{Lists: [][]int64{{1, 2, 3}, {3, 4}}}, FuseOut{IDs: []int64{3, 1, 2, 4}}},
		{"one list keeps its order", FuseIn{Lists: [][]int64{{5, 6}, nil}}, FuseOut{IDs: []int64{5, 6}}},
		// 8 scores 2/(k+2); 7 and 9 score 1/(k+1)+1/(k+3), larger by convexity; their tie breaks by id.
		{"a tie breaks by id", FuseIn{Lists: [][]int64{{7, 8, 9}, {9, 8, 7}}}, FuseOut{IDs: []int64{7, 9, 8}}},
		{"an id in both lists beats an id in one", FuseIn{Lists: [][]int64{{10, 20}, {30, 20}}}, FuseOut{IDs: []int64{20, 10, 30}}},
		{"no lists", FuseIn{}, FuseOut{IDs: []int64{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Fuse(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestRankScores(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RankScoresIn
		want RankScoresOut
	}{
		{"by place", RankScoresIn{IDs: []int64{5, 6}}, RankScoresOut{Scores: map[int64]float64{5: 1.0 / 61, 6: 1.0 / 62}}},
		{"no ids", RankScoresIn{}, RankScoresOut{Scores: map[int64]float64{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RankScores(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestWindow(t *testing.T) {
	for _, c := range []struct {
		name string
		in   WindowIn
		want WindowOut
	}{
		{"the densest place", WindowIn{Text: "xxxxxxxxxx cmd cmd yyyyyyyyyy", Terms: []string{"cmd"}, N: 12}, WindowOut{Text: " cmd cmd yyy"}},
		{"no term occurs", WindowIn{Text: "short", Terms: []string{"absent"}, N: 200}, WindowOut{}},
		{"a term of one byte is ignored", WindowIn{Text: "xxxxxxxxxx cmd cmd yyyyyyyyyy", Terms: []string{"c"}, N: 12}, WindowOut{}},
		{"case is ignored and the window is lower case", WindowIn{Text: "XXXXXXXXXX CMD CMD YYYYYYYYYY", Terms: []string{"Cmd"}, N: 12}, WindowOut{Text: " cmd cmd yyy"}},
		{"three near beat one far", WindowIn{Text: "ab..................ab ab ab", Terms: []string{"ab"}, N: 10}, WindowOut{Text: ".ab ab ab"}},
		{"no terms", WindowIn{Text: "ab ab", N: 10}, WindowOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Window(c.in); got != c.want {
				t.Fatalf("got %q want %q", got.Text, c.want.Text)
			}
		})
	}
}
