// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// ProjectKeys is the keys swept in one project, named as a read labels it (global, or the project's short key).
type ProjectKeys struct {
	Project string
	Keys    []string
}

// SweepNote is a note as a sweep judges it: the project it is read under, whether it is stale, and its last write.
type SweepNote struct {
	Key, Project string
	Stale        bool
	Time         time.Time
}

// SweepSelectIn is the notes read and the sweep's clock and bound: a note is picked when it is stale and at least
// MinAge old at Now.
type SweepSelectIn struct {
	Notes  []SweepNote
	Now    time.Time
	MinAge time.Duration
}

// SweepSelectOut is the picked keys by project, the projects in name order, the keys in the order read.
type SweepSelectOut struct{ Projects []ProjectKeys }

// SweepSelect picks the stale notes older than MinAge, grouped by project.
func SweepSelect(in SweepSelectIn) SweepSelectOut {
	by := map[string][]string{}
	for _, e := range in.Notes {
		if e.Stale && in.Now.Sub(e.Time) >= in.MinAge {
			by[e.Project] = append(by[e.Project], e.Key)
		}
	}
	var out []ProjectKeys
	for _, p := range slices.Sorted(maps.Keys(by)) {
		out = append(out, ProjectKeys{Project: p, Keys: by[p]})
	}
	return SweepSelectOut{Projects: out}
}

// SweepLineIn is what a sweep found: Dry when nothing was deleted, N the keys a write takes, Projects them by project,
// Skipped the stale keys left out because the store would hold their delete.
type SweepLineIn struct {
	Dry      bool
	N        int
	Projects []ProjectKeys
	Skipped  int
}

// SweepLineOut is the line the sweep prints.
type SweepLineOut struct{ Line string }

// SweepLine is the line the sweep prints: "swept N project: n ..." or "dry N project: n ...", then
// " skipped M held (a lock or live children)" only when M > 0.
func SweepLine(in SweepLineIn) SweepLineOut {
	verb := "swept"
	if in.Dry {
		verb = "dry"
	}
	counts := make([]string, len(in.Projects))
	for i, p := range in.Projects {
		counts[i] = fmt.Sprintf("%s: %d", p.Project, len(p.Keys))
	}
	line := fmt.Sprintf("%s %d %s", verb, in.N, strings.Join(counts, " "))
	if in.Skipped > 0 {
		line = strings.TrimSuffix(line, " ") + fmt.Sprintf(" skipped %d held (a lock or live children)", in.Skipped)
	}
	return SweepLineOut{Line: line}
}
