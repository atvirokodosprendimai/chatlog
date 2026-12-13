// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The recent keys: after a /clear the newest state is in the notes written just before it (a handoff, a rule of the last
// minutes, a delete), under any prefix, while the list reads only the prefixes it names. A dump carries every key of the
// project and of the global notes written or deleted in the window [now - N min, now], at its last value, a deleted one
// marked, each with its edges either way.
const recentHeader = "=== KV recent "

// recentPrefixes is the whole of the notes a session sees: the project's merged with the global ones, and the global ones
// on their own (a global key the project's own key of the same name hides in the merged read).
var recentPrefixes = []string{"", store.GlobalPrefix}

// RecentIn is what ReadRecent needs: the store, the project, the window's length (0 or less: no section) and its end,
// the dump's time, the wake's follow prefixes (Layered.FollowPrefixes) and the roles (zero: the defaults) for the scope
// filter (scope.go).
type RecentIn struct {
	Store   *store.Store
	Project string
	Minutes int
	Now     time.Time
	Follows []string
	Roles   system.Roles
}

// Recent is the recent keys read: the window, the notes changed in it (newest change first, a global key named with
// global/, bodies whole, edges hung on), how many global scope notes the scope filter left out, or the error that
// stopped the read.
type Recent struct {
	On           bool
	Minutes      int
	Since, Until time.Time
	Notes        []store.KV
	ScopeSkipped int
	Err          string
}

// ReadRecent reads the keys changed in the window. A read that fails is a section that says so, never an error of the
// dump, as a failed chat read is.
func ReadRecent(ctx context.Context, in RecentIn) Recent {
	if in.Minutes <= 0 {
		return Recent{}
	}
	r := Recent{On: true, Minutes: in.Minutes, Until: in.Now, Since: in.Now.Add(-time.Duration(in.Minutes) * time.Minute)}
	notes, skipped, err := readRecent(ctx, in, r.Since, r.Until)
	if err != nil {
		r.Err = err.Error()
		return r
	}
	r.Notes, r.ScopeSkipped = notes, skipped
	return r
}

// readRecent finds the keys by their heads (no body read), then reads those keys whole, keeps what is still in the window
// (a key written between the two reads has left it), hangs their edges on them and leaves out the global scope notes
// the follows do not reach (scopeSkip), counted.
func readRecent(ctx context.Context, in RecentIn, since, until time.Time) ([]store.KV, int, error) {
	st, project := in.Store, in.Project
	heads, err := st.KVReadFull(ctx, project, nil, recentPrefixes, time.Time{}, true, false)
	if err != nil {
		return nil, 0, err
	}
	hit := inWindow(heads, since, until)
	if len(hit) == 0 {
		return nil, 0, nil
	}
	var names []string
	for _, k := range hit {
		names = append(names, recentName(k))
	}
	whole, err := st.KVReadFull(ctx, project, slices.Compact(slices.Sorted(slices.Values(names))), nil, time.Time{}, true, true)
	if err != nil {
		return nil, 0, err
	}
	notes := inWindow(whole, since, until)
	for i := range notes {
		notes[i].Key = recentName(notes[i])
	}
	out, into, err := edgesOf(ctx, st, project, notes)
	if err != nil {
		return nil, 0, fmt.Errorf("links: %w", err)
	}
	for i, n := range notes {
		notes[i].Out, notes[i].In = out[n.Key], into[n.Key]
		if b := bare(n.Key); b != n.Key {
			notes[i].Out, notes[i].In = append(notes[i].Out, out[b]...), append(notes[i].In, into[b]...)
		}
	}
	kept, skipped, _ := scopeSkip(notes, out, in.Follows, in.Roles)
	return kept, skipped, nil
}

// recentName is a key as kv_read finds it: a global one with global/, so it is not taken for the project's of that name.
func recentName(k store.KV) string {
	if k.Project == store.GlobalProject && !strings.HasPrefix(k.Key, store.GlobalPrefix) {
		return store.GlobalPrefix + k.Key
	}
	return k.Key
}

// inWindow is the notes whose last change (a write, or a delete) is in [since, until], both ends in, newest change first
// and by key among equals, and each key of a project once.
func inWindow(notes []store.KV, since, until time.Time) []store.KV {
	var kept []store.KV
	for _, n := range notes {
		if c := n.Changed(); !c.Before(since) && !c.After(until) {
			kept = append(kept, n)
		}
	}
	slices.SortStableFunc(kept, func(a, b store.KV) int {
		if c := b.Changed().Compare(a.Changed()); c != 0 {
			return c
		}
		return strings.Compare(a.Key+"\x00"+a.Project, b.Key+"\x00"+b.Project)
	})
	return slices.CompactFunc(kept, func(a, b store.KV) bool { return a.Key == b.Key && a.Project == b.Project })
}

// recentItems is the section's text, one item per key in the line form of a KV section: `key: value`, its body, then
// `deleted_at` for a deleted one and its edges; a key the list printed whole is named only, so its value is not there twice.
func recentItems(r Recent, whole map[string]bool) []string {
	items := make([]string, 0, len(r.Notes))
	for _, n := range r.Notes {
		var b strings.Builder
		if whole[n.Key+"\x00"+n.Project] {
			fmt.Fprintf(&b, "%s (whole above)\n", n.Key)
		} else {
			fmt.Fprintf(&b, "%s: %s\n", n.Key, n.Value)
			if n.Body != "" {
				b.WriteString(n.Body)
				if !strings.HasSuffix(n.Body, "\n") {
					b.WriteString("\n")
				}
			}
		}
		if n.DeletedAt != nil {
			fmt.Fprintf(&b, "  deleted_at: %s\n", n.DeletedAt.UTC().Format(time.RFC3339))
		}
		for _, e := range n.Out {
			if e.OProject != "" {
				fmt.Fprintf(&b, "  out: %s %s (o_project %s)\n", e.P, e.O, e.OProject)
				continue
			}
			fmt.Fprintf(&b, "  out: %s %s\n", e.P, e.O)
		}
		for _, e := range n.In {
			fmt.Fprintf(&b, "  in: %s %s\n", e.S, e.P)
		}
		items = append(items, b.String())
	}
	return items
}

// wholeInList is the keys the list's prefixes print whole (not a heads one: its bodies are not there), named as the
// recent section names them, with their project.
func wholeInList(r Report) map[string]bool {
	whole := map[string]bool{}
	for _, p := range r.Prefixes {
		if p.Heads || p.Refused != "" {
			continue
		}
		for _, n := range p.Notes {
			whole[recentName(n)+"\x00"+n.Project] = true
		}
	}
	if r.Project != nil { // the project layer's prefixes are in the list too
		for k := range wholeInList(*r.Project) {
			whole[k] = true
		}
	}
	return whole
}

// recentCall is the kv_read that gets every key of the window, for the keys a cap left out.
func (r Recent) recentCall() string {
	return fmt.Sprintf(`kv_read prefixes ["", "%s"] changed_since=%s with_deleted 1 follow 1 full 1`, store.GlobalPrefix, r.Since.UTC().Format(time.RFC3339))
}
