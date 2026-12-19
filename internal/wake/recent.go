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
	"github.com/atvirokodosprendimai/chatlog/internal/wake/domain"
)

// The recent keys: after a /clear the newest state is in the notes written just before it (a handoff, a rule of the last
// minutes, a delete), under any prefix, while the list reads only the prefixes it names. A dump carries the N newest keys
// of the project and of the global notes, written or deleted, or every key changed in the window [now - M min, now] when
// that is more (domain.PickRecent), each at its last value, a deleted one marked, each with its edges either way.
const recentHeader = "=== KV recent "

// recentPrefixes is the whole of the notes a session sees: the project's merged with the global ones, and the global ones
// on their own (a global key the project's own key of the same name hides in the merged read).
var recentPrefixes = []string{"", store.GlobalPrefix}

// RecentIn is what ReadRecent needs: the store, the project, the window's length (0 or less: no section) and its end,
// the dump's time, the newest keys to keep at least (0: the window alone), the wake's follow prefixes
// (Layered.FollowPrefixes) and the roles (zero: the defaults) for the scope filter (scope.go).
type RecentIn struct {
	Store   *store.Store
	Project string
	Minutes int
	Keys    int
	Now     time.Time
	Follows []string
	Roles   system.Roles
}

// Recent is the recent keys read: the window, the newest keys asked for, the rule that decided (domain.RuleWindow or
// domain.RuleCount), Since (the oldest change the part reaches back to: the window's start, or the oldest kept key's
// change when older), the notes kept (newest change first, a global key named with global/, bodies whole, edges hung
// on), how many global scope notes the scope filter left out, or the error that stopped the read.
type Recent struct {
	On           bool
	Minutes      int
	Keys         int
	Rule         string
	Since, Until time.Time
	Notes        []store.KV
	ScopeSkipped int
	Err          string
}

// ReadRecent reads the recent keys. A read that fails is a section that says so, never an error of the dump, as a failed
// chat read is.
func ReadRecent(ctx context.Context, in RecentIn) Recent {
	if in.Minutes <= 0 {
		return Recent{}
	}
	r := Recent{On: true, Minutes: in.Minutes, Keys: max(in.Keys, 0), Rule: domain.RuleWindow, Until: in.Now, Since: in.Now.Add(-time.Duration(in.Minutes) * time.Minute)}
	got, err := readRecent(ctx, in)
	if err != nil {
		r.Err = err.Error()
		return r
	}
	r.Notes, r.ScopeSkipped, r.Since, r.Rule = got.notes, got.skipped, got.since, got.rule
	return r
}

// recentRead is what readRecent found: the notes kept, the global scope notes left out, and the pick's Since and rule.
type recentRead struct {
	notes   []store.KV
	skipped int
	since   time.Time
	rule    string
}

// readRecent finds the keys by their heads (no body read), leaves out the global scope notes the follows do not reach
// (scopedHeads: before the pick, so such a note takes no place among the N newest), picks them (domain.PickRecent), then
// reads those keys whole, keeps the picked ones (a key written between the two reads stays, at its newest change; a
// project key deleted in between while a global key of its name lives is lost, a rare race), hangs their edges on them
// and runs the scope filter again on the whole notes. The scope notes counted are those changed in [Since, Now].
func readRecent(ctx context.Context, in RecentIn) (recentRead, error) {
	st, project := in.Store, in.Project
	all, err := st.KVReadFull(ctx, project, nil, recentPrefixes, time.Time{}, true, false)
	if err != nil {
		return recentRead{}, err
	}
	heads, left, err := scopedHeads(ctx, in, all)
	if err != nil {
		return recentRead{}, err
	}
	p := domain.PickRecent(domain.PickRecentIn{Heads: headsOf(heads), Now: in.Now, Minutes: in.Minutes, Keys: in.Keys})
	got := recentRead{since: p.Since, rule: p.Rule}
	for _, h := range domain.Newest(headsOf(left)) {
		if !h.Changed.Before(p.Since) && !h.Changed.After(in.Now) {
			got.skipped++
		}
	}
	if len(p.Kept) == 0 {
		return got, nil
	}
	names := make([]string, 0, len(p.Kept))
	for _, h := range p.Kept {
		names = append(names, h.Key)
	}
	whole, err := st.KVReadFull(ctx, project, slices.Compact(slices.Sorted(slices.Values(names))), nil, time.Time{}, true, true)
	if err != nil {
		return recentRead{}, err
	}
	notes := keepPicked(whole, p.Kept)
	out, into, err := edgesOf(ctx, st, project, notes)
	if err != nil {
		return recentRead{}, fmt.Errorf("links: %w", err)
	}
	for i, n := range notes {
		notes[i].Out, notes[i].In = out[n.Key], into[n.Key]
		if b := bare(n.Key); b != n.Key {
			notes[i].Out, notes[i].In = append(notes[i].Out, out[b]...), append(notes[i].In, into[b]...)
		}
	}
	kept, skipped, _ := scopeSkip(notes, out, in.Follows, in.Roles)
	got.notes, got.skipped = kept, got.skipped+skipped
	return got, nil
}

// scopedHeads is the heads the scope filter keeps and the ones it leaves out (the global scope notes no follow line
// reaches), in order; every head is kept while the scope role holds none or no head is global.
func scopedHeads(ctx context.Context, in RecentIn, heads []store.KV) (kept, left []store.KV, err error) {
	if in.Roles.Prefix("scope") == "" {
		return heads, nil, nil
	}
	var global []store.KV
	for _, h := range heads {
		if h.Project == store.GlobalProject {
			global = append(global, h)
		}
	}
	if len(global) == 0 {
		return heads, nil, nil
	}
	out, _, err := edgesOf(ctx, in.Store, in.Project, global)
	if err != nil {
		return nil, nil, fmt.Errorf("links: %w", err)
	}
	keep := make([]bool, len(heads))
	for _, i := range domain.ScopeSkip(scopeSkipIn(heads, out, in.Follows, in.Roles)).Kept {
		keep[i] = true
	}
	for i, h := range heads {
		if keep[i] {
			kept = append(kept, h)
		} else {
			left = append(left, h)
		}
	}
	return kept, left, nil
}

// recentName is a key as kv_read finds it: a global one with global/, so it is not taken for the project's of that name.
func recentName(k store.KV) string {
	if k.Project == store.GlobalProject && !strings.HasPrefix(k.Key, store.GlobalPrefix) {
		return store.GlobalPrefix + k.Key
	}
	return k.Key
}

// keepPicked is the notes read whole whose key (named as recentName names it) and project the pick kept, newest change
// first (domain.NewestFirst), each key of a project once.
func keepPicked(whole []store.KV, kept []domain.Head) []store.KV {
	want := make(map[string]bool, len(kept))
	for _, h := range kept {
		want[h.Key+"\x00"+h.Project] = true
	}
	var notes []store.KV
	for _, n := range whole {
		n.Key = recentName(n)
		if want[n.Key+"\x00"+n.Project] {
			notes = append(notes, n)
		}
	}
	slices.SortStableFunc(notes, func(a, b store.KV) int { return domain.NewestFirst(headOf(a), headOf(b)) })
	return slices.CompactFunc(notes, func(a, b store.KV) bool { return a.Key == b.Key && a.Project == b.Project })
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

// recentCall is the kv_read that gets every key the part reaches back to (changed since Since), for the keys a cap left
// out.
func (r Recent) recentCall() string {
	return fmt.Sprintf(`kv_read prefixes ["", "%s"] changed_since=%s with_deleted 1 follow 1 full 1`, store.GlobalPrefix, r.Since.UTC().Format(time.RFC3339))
}

// span says which keys the part holds, for its header: the window alone (Keys 0), or the newest Keys keys, or the
// window's when that is more.
func (r Recent) span() string {
	w := fmt.Sprintf("edited in the %d min before %s", r.Minutes, r.Until.UTC().Format(time.RFC3339))
	if r.Keys == 0 {
		return w
	}
	return fmt.Sprintf("the %d newest keys, or every key %s when more", r.Keys, w)
}
