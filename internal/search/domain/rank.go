// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Item is one reached key of a ranked read: Ref cites it in the shell's list, Depth is how far the walk reached it,
// Score its score, Old says a newer key supersedes it.
type Item struct {
	Ref   int
	Key   string
	Depth int
	Score float64
	Old   bool
}

// byScore puts the higher score first, then the shorter depth; a stable sort keeps the walk's order after that.
func byScore(a, b Item) int {
	return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Depth, b.Depth))
}

// SortIn is the items in the walk's order.
type SortIn struct{ Items []Item }

// SortOut is the items by score.
type SortOut struct{ Items []Item }

// SortByScore orders the items by score, best first (equal scores: the shorter depth, then the walk's order).
func SortByScore(in SortIn) SortOut {
	items := slices.Clone(in.Items)
	slices.SortStableFunc(items, byScore)
	return SortOut{Items: items}
}

const (
	// FreshDays is the age at which a score halves.
	FreshDays = 30.0
	// FreshDaysLasting is the age at which a score under a lasting prefix halves.
	FreshDaysLasting = 180.0
)

// FactorIn is the lasting prefixes of the roles, a key (a global/ key counts under its bare prefix), the global prefix
// and the age of the key's last write.
type FactorIn struct {
	Lasting      []string
	Key          string
	GlobalPrefix string
	Age          time.Duration
}

// FactorOut is the factor a score is scaled by.
type FactorOut struct{ F float64 }

// Factor is 1/(1 + age_days/30) of a key of this age: 1 when new, a half at 30 days (180 for a key under one of the
// lasting prefixes), never 0; an age below 0 counts as 0.
func Factor(in FactorIn) FactorOut {
	days, h, bare := max(in.Age, 0).Hours()/24, FreshDays, strings.TrimPrefix(in.Key, in.GlobalPrefix)
	if slices.ContainsFunc(in.Lasting, func(p string) bool { return strings.HasPrefix(bare, p) }) {
		h = FreshDaysLasting
	}
	return FactorOut{F: 1 / (1 + days/h)}
}

// FreshenIn is the items, the time of each key's last write (nil: none is known), the read's clock as a value, the
// lasting prefixes and the global prefix.
type FreshenIn struct {
	Items        []Item
	Times        map[string]time.Time
	Now          time.Time
	Lasting      []string
	GlobalPrefix string
}

// FreshenOut is the items after the demotion, by score again.
type FreshenOut struct{ Items []Item }

// Freshen scales each score by its key's freshness as of Now (a negative score is divided by the factor instead, so an
// older key always ranks lower than the same score written later) and sorts again (stable); a key with no time keeps
// its score; with no times at all nothing changes.
func Freshen(in FreshenIn) FreshenOut {
	items := slices.Clone(in.Items)
	if in.Times == nil {
		return FreshenOut{Items: items}
	}
	for i := range items {
		t, ok := in.Times[items[i].Key]
		if !ok {
			continue
		}
		v, f := items[i].Score, Factor(FactorIn{Lasting: in.Lasting, Key: items[i].Key, GlobalPrefix: in.GlobalPrefix, Age: in.Now.Sub(t)}).F
		if v >= 0 {
			v *= f
		} else {
			v /= f
		}
		items[i].Score = v
	}
	slices.SortStableFunc(items, byScore)
	return FreshenOut{Items: items}
}

// FreshWhyIn is the lasting prefixes of the roles.
type FreshWhyIn struct{ Lasting []string }

// FreshWhyOut is the line rank_why says of the freshness.
type FreshWhyOut struct{ Line string }

// FreshWhy says the freshness rule, naming the lasting prefixes when there are some.
func FreshWhy(in FreshWhyIn) FreshWhyOut {
	lasting := ""
	if len(in.Lasting) > 0 {
		lasting = " (" + strings.Join(in.Lasting, " ") + ": age_days/180)"
	}
	return FreshWhyOut{Line: "fresh: each score x 1/(1 + age_days/30) by its key's last write" + lasting + "; a negative score divided"}
}

// DemoteIn is the items.
type DemoteIn struct{ Items []Item }

// DemoteOut is the items with every superseded one after every current one, and how many were put below.
type DemoteOut struct {
	Items   []Item
	Demoted int
}

// Demote moves every superseded key after every current one, keeping the order within each, and says how many it put
// below: an old key never outranks the key that replaced it, whatever its score.
func Demote(in DemoteIn) DemoteOut {
	items := slices.Clone(in.Items)
	old := func(it Item) int {
		if it.Old {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(items, func(a, b Item) int { return cmp.Compare(old(a), old(b)) })
	n := 0
	for _, it := range items {
		n += old(it)
	}
	return DemoteOut{Items: items, Demoted: n}
}

// AnyScoredIn is the reached keys and the scores found by name.
type AnyScoredIn struct {
	Keys   []string
	Scored map[string]float64
}

// AnyScoredOut says some reached key got a score.
type AnyScoredOut struct{ Any bool }

// AnyScored says whether any reached key got a score: an index with no vector of them ranks nothing.
func AnyScored(in AnyScoredIn) AnyScoredOut {
	return AnyScoredOut{Any: slices.ContainsFunc(in.Keys, func(k string) bool { _, ok := in.Scored[k]; return ok })}
}

// ScopesIn is the read's project, the global project and prefix, and the keys the walk reached.
type ScopesIn struct {
	Project, GlobalProject, GlobalPrefix string
	Keys                                 []string
}

// ScopesOut is the scopes a rank reads its notes in.
type ScopesOut struct{ Scopes []string }

// Scopes are the read's project, whose own note of a key hides a global note of the same key, and the global notes
// alone too when the walk reached a key written global/<key>, so that note scores as itself. The project comes first.
func Scopes(in ScopesIn) ScopesOut {
	scopes := []string{in.Project}
	if in.Project != in.GlobalProject && slices.ContainsFunc(in.Keys, func(k string) bool { return strings.HasPrefix(k, in.GlobalPrefix) }) {
		scopes = append(scopes, in.GlobalProject)
	}
	return ScopesOut{Scopes: scopes}
}

// Entry is a value of one note: its project, its key and the value.
type Entry[T any] struct {
	Project, Key string
	Value        T
}

// FileIn is the notes' values in the order they were read and the global project and prefix.
type FileIn[T any] struct {
	Entries                     []Entry[T]
	GlobalProject, GlobalPrefix string
}

// FileOut is each value under the names the walk can give its note.
type FileOut[T any] struct{ Values map[string]T }

// File files a value of each note under its key, and for a global note also under global/<key> (a link object written
// so). A project's own note wins its key over a global note of the same key, whatever the order.
func File[T any](in FileIn[T]) FileOut[T] {
	v, own := map[string]T{}, map[string]bool{}
	for _, e := range in.Entries {
		if e.Project != in.GlobalProject {
			v[e.Key], own[e.Key] = e.Value, true
			continue
		}
		v[in.GlobalPrefix+e.Key] = e.Value
		if !own[e.Key] {
			v[e.Key] = e.Value
		}
	}
	return FileOut[T]{Values: v}
}

// FileScores is File for scores; a score that is not a finite number is dropped (JSON cannot carry it).
func FileScores(in FileIn[float64]) FileOut[float64] {
	in.Entries = slices.DeleteFunc(slices.Clone(in.Entries), func(e Entry[float64]) bool { return math.IsNaN(e.Value) || math.IsInf(e.Value, 0) })
	return File(in)
}

// CheckScoresIn is the scores a reranker gave and how many texts it judged.
type CheckScoresIn struct {
	Got  []float32
	Want int
}

// CheckScoresOut is the scores as float64.
type CheckScoresOut struct{ Scores []float64 }

// CheckScores accepts one finite score per text; another count or a score that is not a finite number is an error.
func CheckScores(in CheckScoresIn) (CheckScoresOut, error) {
	if len(in.Got) != in.Want {
		return CheckScoresOut{}, fmt.Errorf("%d scores for %d texts", len(in.Got), in.Want)
	}
	out := make([]float64, len(in.Got))
	for i, g := range in.Got {
		v := float64(g)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return CheckScoresOut{}, errors.New("a score that is not a finite number")
		}
		out[i] = v
	}
	return CheckScoresOut{Scores: out}, nil
}
