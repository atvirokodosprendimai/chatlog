// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func item(ref int, key string, depth int, score float64, old bool) Item {
	return Item{Ref: ref, Key: key, Depth: depth, Score: score, Old: old}
}

// sameItems compares items by ref and key exactly and by score within 1e-9.
func sameItems(a, b []Item) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Ref != b[i].Ref || a[i].Key != b[i].Key || a[i].Depth != b[i].Depth || a[i].Old != b[i].Old || math.Abs(a[i].Score-b[i].Score) > 1e-9 {
			return false
		}
	}
	return true
}

func TestSortByScore(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SortIn
		want SortOut
	}{
		{"higher score first", SortIn{Items: []Item{item(0, "a", 2, 0.1, false), item(1, "b", 2, 0.9, false)}}, SortOut{Items: []Item{item(1, "b", 2, 0.9, false), item(0, "a", 2, 0.1, false)}}},
		{"equal scores: the shorter depth first", SortIn{Items: []Item{item(0, "a", 2, 0.5, false), item(1, "b", 1, 0.5, false)}}, SortOut{Items: []Item{item(1, "b", 1, 0.5, false), item(0, "a", 2, 0.5, false)}}},
		{"equal score and depth keep the walk's order", SortIn{Items: []Item{item(0, "a", 2, 0.5, false), item(1, "b", 2, 0.5, false), item(2, "c", 2, 0.5, false)}},
			SortOut{Items: []Item{item(0, "a", 2, 0.5, false), item(1, "b", 2, 0.5, false), item(2, "c", 2, 0.5, false)}}},
		{"negative scores", SortIn{Items: []Item{item(0, "a", 2, -0.5, false), item(1, "b", 2, -0.1, false)}}, SortOut{Items: []Item{item(1, "b", 2, -0.1, false), item(0, "a", 2, -0.5, false)}}},
		{"no items", SortIn{}, SortOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SortByScore(c.in); !reflect.DeepEqual(got.Items, c.want.Items) && !(len(got.Items) == 0 && len(c.want.Items) == 0) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestFactor(t *testing.T) {
	day := 24 * time.Hour
	lasting := []string{"a0/", "b0/"}
	for _, c := range []struct {
		name string
		in   FactorIn
		want FactorOut
	}{
		{"new", FactorIn{Key: "a0/x"}, FactorOut{F: 1}},
		{"a half at 30 days", FactorIn{Key: "a0/x", Age: 30 * day}, FactorOut{F: 0.5}},
		{"a global key counts under its bare prefix", FactorIn{Key: "global/b0/y", GlobalPrefix: "global/", Age: 180 * day}, FactorOut{F: 1.0 / 7}},
		{"a lasting key ages slower", FactorIn{Lasting: lasting, Key: "a0/x", Age: 30 * day}, FactorOut{F: 1 / (1 + 30.0/180)}},
		{"a lasting key halves at 180 days, global/ cut", FactorIn{Lasting: lasting, Key: "global/b0/y", GlobalPrefix: "global/", Age: 180 * day}, FactorOut{F: 0.5}},
		{"a key under no lasting prefix", FactorIn{Lasting: lasting, Key: "c0/z", Age: 30 * day}, FactorOut{F: 0.5}},
		{"a prefix of the global part only: global/ not cut", FactorIn{Lasting: lasting, Key: "global/b0/y", Age: 180 * day}, FactorOut{F: 1.0 / 7}},
		{"an age below 0 counts as 0", FactorIn{Key: "a0/x", Age: -5 * day}, FactorOut{F: 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Factor(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestFreshen(t *testing.T) {
	now := time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	lasting := []string{"rule/", "fact/"}
	for _, c := range []struct {
		name string
		in   FreshenIn
		want []Item
	}{
		{"equal scores: the newer key first", FreshenIn{
			Items: []Item{item(0, "fact/old", 2, 0.5, false), item(1, "fact/new", 2, 0.5, false)},
			Times: map[string]time.Time{"fact/old": now.Add(-60 * day), "fact/new": now.Add(-day)}, Now: now, Lasting: lasting},
			[]Item{item(1, "fact/new", 2, 0.5/(1+1.0/180), false), item(0, "fact/old", 2, 0.5/(1+60.0/180), false)}},
		{"an old rule/ with a clearly higher score beats a fresh weak now/", FreshenIn{
			Items: []Item{item(0, "now/y", 2, 0.3, false), item(1, "rule/x", 2, 0.8, false)},
			Times: map[string]time.Time{"rule/x": now.Add(-90 * day), "now/y": now}, Now: now, Lasting: lasting},
			[]Item{item(1, "rule/x", 2, 0.8/1.5, false), item(0, "now/y", 2, 0.3, false)}},
		{"a known/ of the same age ages at 30 days and does not", FreshenIn{
			Items: []Item{item(0, "now/y", 2, 0.3, false), item(1, "known/x", 2, 0.8, false)},
			Times: map[string]time.Time{"known/x": now.Add(-90 * day), "now/y": now}, Now: now, Lasting: lasting},
			[]Item{item(0, "now/y", 2, 0.3, false), item(1, "known/x", 2, 0.8/4, false)}},
		{"a negative score is divided, so an older key ranks lower", FreshenIn{
			Items: []Item{item(0, "fact/old", 2, -0.2, false), item(1, "fact/new", 2, -0.2, false)},
			Times: map[string]time.Time{"fact/old": now.Add(-60 * day), "fact/new": now}, Now: now, Lasting: lasting},
			[]Item{item(1, "fact/new", 2, -0.2, false), item(0, "fact/old", 2, -0.2*(1+60.0/180), false)}},
		{"no times, no change and no sort", FreshenIn{
			Items: []Item{item(0, "fact/a", 2, 0.1, false), item(1, "fact/b", 2, 0.9, false)}, Now: now, Lasting: lasting},
			[]Item{item(0, "fact/a", 2, 0.1, false), item(1, "fact/b", 2, 0.9, false)}},
		{"a key with no time keeps its score", FreshenIn{
			Items: []Item{item(0, "fact/a", 2, 0.5, false), item(1, "fact/b", 2, 0.4, false)},
			Times: map[string]time.Time{"fact/b": now}, Now: now, Lasting: lasting},
			[]Item{item(0, "fact/a", 2, 0.5, false), item(1, "fact/b", 2, 0.4, false)}},
		{"a global key counts under its bare prefix", FreshenIn{
			Items: []Item{item(0, "global/rule/x", 2, 0.8, false), item(1, "now/y", 2, 0.3, false)},
			Times: map[string]time.Time{"global/rule/x": now.Add(-90 * day), "now/y": now}, Now: now, Lasting: lasting, GlobalPrefix: "global/"},
			[]Item{item(0, "global/rule/x", 2, 0.8/1.5, false), item(1, "now/y", 2, 0.3, false)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Freshen(c.in); !sameItems(got.Items, c.want) {
				t.Fatalf("got %+v want %+v", got.Items, c.want)
			}
		})
	}
}

func TestDemote(t *testing.T) {
	for _, c := range []struct {
		name string
		in   DemoteIn
		want DemoteOut
	}{
		{"none superseded", DemoteIn{Items: []Item{item(0, "a", 1, 0.9, false), item(1, "b", 1, 0.8, false)}},
			DemoteOut{Items: []Item{item(0, "a", 1, 0.9, false), item(1, "b", 1, 0.8, false)}}},
		{"superseded after current, order kept in each", DemoteIn{Items: []Item{item(0, "a", 1, 0.9, true), item(1, "b", 1, 0.8, false), item(2, "c", 1, 0.7, true), item(3, "d", 1, 0.6, false)}},
			DemoteOut{Items: []Item{item(1, "b", 1, 0.8, false), item(3, "d", 1, 0.6, false), item(0, "a", 1, 0.9, true), item(2, "c", 1, 0.7, true)}, Demoted: 2}},
		{"all superseded", DemoteIn{Items: []Item{item(0, "a", 1, 0.9, true), item(1, "b", 1, 0.8, true), item(2, "c", 1, 0.7, true)}},
			DemoteOut{Items: []Item{item(0, "a", 1, 0.9, true), item(1, "b", 1, 0.8, true), item(2, "c", 1, 0.7, true)}, Demoted: 3}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Demote(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestFreshWhy(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FreshWhyIn
		want FreshWhyOut
	}{
		{"no lasting prefix", FreshWhyIn{}, FreshWhyOut{Line: "fresh: each score x 1/(1 + age_days/30) by its key's last write; a negative score divided"}},
		{"made-up lasting prefixes", FreshWhyIn{Lasting: []string{"a0/", "b0/"}},
			FreshWhyOut{Line: "fresh: each score x 1/(1 + age_days/30) by its key's last write (a0/ b0/: age_days/180); a negative score divided"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := FreshWhy(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestAnyScored(t *testing.T) {
	for _, c := range []struct {
		name string
		in   AnyScoredIn
		want AnyScoredOut
	}{
		{"one reached key scored, with a zero score", AnyScoredIn{Keys: []string{"a", "b"}, Scored: map[string]float64{"b": 0}}, AnyScoredOut{Any: true}},
		{"no score", AnyScoredIn{Keys: []string{"a", "b"}}, AnyScoredOut{}},
		{"a score of a key not reached", AnyScoredIn{Keys: []string{"a"}, Scored: map[string]float64{"c": 1}}, AnyScoredOut{}},
		{"no keys", AnyScoredIn{Scored: map[string]float64{"c": 1}}, AnyScoredOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := AnyScored(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestScopes(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ScopesIn
		want ScopesOut
	}{
		{"the project alone", ScopesIn{Project: "p", GlobalProject: "G", GlobalPrefix: "global/", Keys: []string{"note/a"}}, ScopesOut{Scopes: []string{"p"}}},
		{"a global key adds the global notes after the project", ScopesIn{Project: "p", GlobalProject: "G", GlobalPrefix: "global/", Keys: []string{"note/a", "global/x"}}, ScopesOut{Scopes: []string{"p", "G"}}},
		{"the global project itself is one scope", ScopesIn{Project: "G", GlobalProject: "G", GlobalPrefix: "global/", Keys: []string{"global/x"}}, ScopesOut{Scopes: []string{"G"}}},
		{"no keys", ScopesIn{Project: "p", GlobalProject: "G", GlobalPrefix: "global/"}, ScopesOut{Scopes: []string{"p"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Scopes(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestFile(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FileIn[string]
		want FileOut[string]
	}{
		{"a project note files under its key", FileIn[string]{Entries: []Entry[string]{{"p", "k", "v"}}, GlobalProject: "G", GlobalPrefix: "global/"},
			FileOut[string]{Values: map[string]string{"k": "v"}}},
		{"a global note files under both names", FileIn[string]{Entries: []Entry[string]{{"G", "k", "g"}}, GlobalProject: "G", GlobalPrefix: "global/"},
			FileOut[string]{Values: map[string]string{"global/k": "g", "k": "g"}}},
		{"a project note wins its key over a global note read before it", FileIn[string]{Entries: []Entry[string]{{"G", "k", "g"}, {"p", "k", "p"}}, GlobalProject: "G", GlobalPrefix: "global/"},
			FileOut[string]{Values: map[string]string{"global/k": "g", "k": "p"}}},
		{"a project note wins its key over a global note read after it", FileIn[string]{Entries: []Entry[string]{{"p", "k", "p"}, {"G", "k", "g"}}, GlobalProject: "G", GlobalPrefix: "global/"},
			FileOut[string]{Values: map[string]string{"global/k": "g", "k": "p"}}},
		{"no notes", FileIn[string]{GlobalProject: "G", GlobalPrefix: "global/"}, FileOut[string]{Values: map[string]string{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := File(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestFileScores(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FileIn[float64]
		want FileOut[float64]
	}{
		{"a score that is not a finite number is dropped", FileIn[float64]{Entries: []Entry[float64]{{"p", "a", math.NaN()}, {"p", "b", math.Inf(1)}, {"p", "c", math.Inf(-1)}, {"p", "d", 0.5}}, GlobalProject: "G", GlobalPrefix: "global/"},
			FileOut[float64]{Values: map[string]float64{"d": 0.5}}},
		{"a global score files under both names", FileIn[float64]{Entries: []Entry[float64]{{"G", "k", 0.25}}, GlobalProject: "G", GlobalPrefix: "global/"},
			FileOut[float64]{Values: map[string]float64{"global/k": 0.25, "k": 0.25}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := FileScores(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestCheckScores(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CheckScoresIn
		want CheckScoresOut
		err  string
	}{
		{"one finite score per text", CheckScoresIn{Got: []float32{0.5, 0.25}, Want: 2}, CheckScoresOut{Scores: []float64{0.5, 0.25}}, ""},
		{"too few scores", CheckScoresIn{Got: []float32{0.5}, Want: 2}, CheckScoresOut{}, "1 scores for 2 texts"},
		{"too many scores", CheckScoresIn{Got: []float32{0.5, 0.5, 0.5}, Want: 2}, CheckScoresOut{}, "3 scores for 2 texts"},
		{"a NaN", CheckScoresIn{Got: []float32{0.5, float32(math.NaN())}, Want: 2}, CheckScoresOut{}, "a score that is not a finite number"},
		{"an infinity", CheckScoresIn{Got: []float32{float32(math.Inf(1))}, Want: 1}, CheckScoresOut{}, "a score that is not a finite number"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := CheckScores(c.in)
			if (err == nil) != (c.err == "") || err != nil && err.Error() != c.err {
				t.Fatalf("error %v, want %q", err, c.err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}
