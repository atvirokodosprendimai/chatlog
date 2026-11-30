// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// SweepIn is one sweep: the notes of Project ("*" for every project) that are stale at Now and at least MinAge old.
// Dry counts them and deletes nothing.
type SweepIn struct {
	Store   *store.Store
	Project string
	MinAge  time.Duration
	Dry     bool
	Now     time.Time
}

// ProjectKeys is the keys swept in one project, named as a read labels it (global, or the project's short key).
type ProjectKeys struct {
	Project string
	Keys    []string
}

// SweepOut is what a sweep found; Dry is true when nothing was deleted, because it was asked or there was nothing.
type SweepOut struct {
	Dry      bool
	N        int
	Projects []ProjectKeys
}

// String is the line the sweep prints: "swept N project: n ..." or "dry N project: n ...".
func (o SweepOut) String() string {
	verb := "swept"
	if o.Dry {
		verb = "dry"
	}
	counts := make([]string, len(o.Projects))
	for i, p := range o.Projects {
		counts[i] = fmt.Sprintf("%s: %d", p.Project, len(p.Keys))
	}
	return fmt.Sprintf("%s %d %s", verb, o.N, strings.Join(counts, " "))
}

// Sweep soft-deletes the stale notes older than MinAge, one write per project: kv_read with deleted still finds them.
func Sweep(ctx context.Context, in SweepIn) (SweepOut, error) {
	var out SweepOut
	notes, err := in.Store.KVRead(ctx, in.Project, nil, []string{""}, in.Now)
	if err != nil {
		return out, err
	}
	by := map[string][]string{}
	for _, e := range notes {
		if e.Stale && in.Now.Sub(e.Time) >= in.MinAge {
			by[e.Project] = append(by[e.Project], e.Key)
			out.N++
		}
	}
	for _, p := range slices.Sorted(maps.Keys(by)) {
		out.Projects = append(out.Projects, ProjectKeys{Project: p, Keys: by[p]})
	}
	if in.Dry || out.N == 0 {
		out.Dry = true
		return out, nil
	}
	for _, p := range out.Projects {
		if _, err := in.Store.KVWrite(ctx, p.Project, nil, p.Keys); err != nil {
			return out, fmt.Errorf("sweep %s: %w", p.Project, err)
		}
	}
	return out, nil
}
