// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strings"
	"time"
)

// Head is one key as the recent pick sees it: its name as kv_read finds it (a global one with global/), its project and
// the time of its last change (a write, or a delete).
type Head struct {
	Key, Project string
	Changed      time.Time
}

// The rule that decided how many keys the recent part keeps.
const (
	RuleWindow = "window" // every key changed in the window, as many as they are
	RuleCount  = "count"  // the newest Keys keys, more than the window holds
)

// PickRecentIn is every head of the notes a session sees, the dump's time, the window's length in minutes and the count
// of newest keys to keep at least (0: the window alone).
type PickRecentIn struct {
	Heads   []Head
	Now     time.Time
	Minutes int
	Keys    int
}

// PickRecentOut is the kept keys, newest change first, each key of a project once; Since, the oldest change the part
// reaches back to (the window's start, or the oldest kept key's change when that is older); and the rule that decided.
type PickRecentOut struct {
	Kept  []Head
	Since time.Time
	Rule  string
}

// PickRecent keeps max(Keys, the keys changed in [Now - Minutes, Now]) of the newest keys, all of them when fewer exist.
// A change after Now is not counted: the dump is of the notes as they stood at Now.
func PickRecent(in PickRecentIn) PickRecentOut {
	start := in.Now.Add(-time.Duration(in.Minutes) * time.Minute)
	var past []Head
	for _, h := range in.Heads {
		if !h.Changed.After(in.Now) {
			past = append(past, h)
		}
	}
	past = Newest(past)
	win := 0
	for win < len(past) && !past[win].Changed.Before(start) {
		win++
	}
	n := max(win, min(in.Keys, len(past)))
	out := PickRecentOut{Kept: past[:n:n], Since: start, Rule: RuleWindow}
	if n > win {
		out.Rule, out.Since = RuleCount, past[n-1].Changed
	}
	return out
}

// Newest is heads sorted newest change first (NewestFirst) with each key of a project once.
func Newest(heads []Head) []Head {
	s := slices.Clone(heads)
	slices.SortStableFunc(s, NewestFirst)
	return slices.CompactFunc(s, func(a, b Head) bool { return a.Key == b.Key && a.Project == b.Project })
}

// NewestFirst orders heads by their last change, the newest first, then by key and project among equals.
func NewestFirst(a, b Head) int {
	if c := b.Changed.Compare(a.Changed); c != 0 {
		return c
	}
	return strings.Compare(a.Key+"\x00"+a.Project, b.Key+"\x00"+b.Project)
}
