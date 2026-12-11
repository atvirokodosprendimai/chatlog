// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"context"
	"errors"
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
// N and Projects count only the keys a write takes; Skipped counts the stale keys left out because the store would
// hold their delete (a lock, or a live child left behind; docs/kv-lock.md), and a project left with none is not named.
type SweepOut struct {
	Dry      bool
	N        int
	Projects []ProjectKeys
	Skipped  int
}

// String is the line the sweep prints: "swept N project: n ..." or "dry N project: n ...", then
// " skipped M held (a lock or live children)" only when M > 0.
func (o SweepOut) String() string {
	verb := "swept"
	if o.Dry {
		verb = "dry"
	}
	counts := make([]string, len(o.Projects))
	for i, p := range o.Projects {
		counts[i] = fmt.Sprintf("%s: %d", p.Project, len(p.Keys))
	}
	line := fmt.Sprintf("%s %d %s", verb, o.N, strings.Join(counts, " "))
	if o.Skipped > 0 {
		line = strings.TrimSuffix(line, " ") + fmt.Sprintf(" skipped %d held (a lock or live children)", o.Skipped)
	}
	return line
}

// Sweep soft-deletes the stale notes older than MinAge, one write per project: kv_read with deleted still finds them.
// A key the store would hold is left out and counted (in a dry run too), so a sweep never fails on one.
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
		}
	}
	for _, p := range slices.Sorted(maps.Keys(by)) {
		keys, skipped, err := unheld(ctx, in.Store, p, by[p])
		if err != nil {
			return out, fmt.Errorf("sweep %s: %w", p, err)
		}
		out.Skipped += skipped
		if len(keys) > 0 {
			out.Projects = append(out.Projects, ProjectKeys{Project: p, Keys: keys})
			out.N += len(keys)
		}
	}
	if in.Dry || out.N == 0 {
		out.Dry = true
		return out, nil
	}
	var done []ProjectKeys // what was written, so a failed project leaves out and N saying only what landed
	n := 0
	for _, p := range out.Projects {
		keys, skipped, err := sweepWrite(ctx, in.Store, p)
		if err != nil {
			out.Projects, out.N = done, n
			return out, fmt.Errorf("sweep %s: %w", p.Project, err)
		}
		out.Skipped += skipped
		if len(keys) > 0 {
			done = append(done, ProjectKeys{Project: p.Project, Keys: keys})
			n += len(keys)
		}
	}
	out.Projects, out.N = done, n
	return out, nil
}

// sweepWrite deletes one project's keys in one write. The store judges them again in that write's transaction; when it
// holds some (a child or a lock that came after the question), the keys are asked about again once and the rest is
// written, the held ones counted: a sweep never fails on a held key.
func sweepWrite(ctx context.Context, s *store.Store, p ProjectKeys) ([]string, int, error) {
	_, err := s.KVWrite(ctx, p.Project, nil, p.Keys)
	switch {
	case err == nil:
		return p.Keys, 0, nil
	case !errors.Is(err, store.ErrHeld):
		return nil, 0, err
	}
	keys, skipped, err := unheld(ctx, s, p.Project, slices.Clone(p.Keys))
	if err != nil || len(keys) == 0 {
		return nil, skipped, err
	}
	if _, err := s.KVWrite(ctx, p.Project, nil, keys); err != nil {
		return nil, skipped, err
	}
	return keys, skipped, nil
}

// unheld leaves out of keys those whose delete the store would hold, asking again until none is: a parent passes while
// its child is in the same write, and is held once that child is left out. It returns the rest and how many it left out.
func unheld(ctx context.Context, s *store.Store, project string, keys []string) ([]string, int, error) {
	n := len(keys)
	for len(keys) > 0 {
		held, err := s.KVDelHeld(ctx, project, keys)
		if err != nil {
			return nil, 0, err
		}
		if len(held) == 0 {
			break
		}
		keys = slices.DeleteFunc(keys, func(k string) bool { _, h := held[k]; return h })
	}
	return keys, n - len(keys), nil
}
