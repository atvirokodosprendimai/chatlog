// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvq

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// claim takes the oldest (fifo) or newest (lifo) open item. The write carries if_value = the open head it read, so of two
// claimers of one item one wins and the other reads again and takes the next.
func (q *Queue) claim(ctx context.Context, r Request) (Answer, error) {
	if err := checkWho(r.Who, true); err != nil {
		return Answer{}, err
	}
	lifo := false
	switch r.Order {
	case "", FIFO:
	case LIFO:
		lifo = true
	default:
		return Answer{}, refuse("order %q: %s or %s", r.Order, FIFO, LIFO)
	}
	for try := 0; try < Tries; try++ {
		items, _, err := q.entries(ctx, r.Project, r.Prefix, false, true)
		if err != nil {
			return Answer{}, err
		}
		var open []Item
		for _, it := range items {
			if it.State == StateOpen {
				open = append(open, it)
			}
		}
		if len(open) == 0 {
			return Answer{Empty: true}, nil
		}
		pick := open[0]
		if lifo {
			pick = open[len(open)-1]
		}
		next := pick
		next.State, next.Who, next.At = StateClaimed, r.Who, q.now()
		next.Head = head(next)
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, store.KVPlan{Project: r.Project, Set: map[string]string{pick.Key: next.Head},
			IfValue: map[string]string{pick.Key: pick.Head}, Body: bodyOf(pick.Key, pick.Body)})
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		return Answer{Seq: next.Seq, Key: next.Key, Item: &next, Warnings: warn}, nil
	}
	return Answer{}, refuse("claim %s: lost the race %d times in a row; try again", r.Prefix, Tries)
}

// change rewrites one item's head from a state it may leave (from) through to, with if_value on the head it read.
func (q *Queue) change(ctx context.Context, r Request, from []string, to func(Item) (Item, error)) (Answer, error) {
	if r.Seq <= 0 {
		return Answer{}, refuse("seq: the item's number, 1 or more")
	}
	for try := 0; try < Tries; try++ {
		items, _, err := q.entries(ctx, r.Project, r.Prefix, false, true)
		if err != nil {
			return Answer{}, err
		}
		var cur *Item
		for i := range items {
			if items[i].Seq == r.Seq {
				cur = &items[i]
			}
		}
		if cur == nil {
			return Answer{}, refuse("%s: no live item seq %d", r.Prefix, r.Seq)
		}
		ok := false
		for _, s := range from {
			ok = ok || cur.State == s
		}
		if !ok {
			return Answer{}, refuse("%s seq %d is %s: %s takes an item that is %s", r.Prefix, r.Seq, cur.State, r.Op, strings.Join(from, " or "))
		}
		next, err := to(*cur)
		if err != nil {
			return Answer{}, err
		}
		next.Head = head(next)
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, store.KVPlan{Project: r.Project, Set: map[string]string{cur.Key: next.Head},
			IfValue: map[string]string{cur.Key: cur.Head}, Body: bodyOf(cur.Key, cur.Body)})
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		return Answer{Seq: next.Seq, Key: next.Key, Item: &next, Warnings: warn}, nil
	}
	return Answer{}, refuse("%s %s seq %d: lost the race %d times in a row; try again", r.Op, r.Prefix, r.Seq, Tries)
}

// done marks an open or claimed item done; the key stays. who defaults to the claimer.
func (q *Queue) done(ctx context.Context, r Request) (Answer, error) {
	if err := checkText("note", r.Note, NoteMax, false); err != nil {
		return Answer{}, err
	}
	if err := checkWho(r.Who, false); err != nil {
		return Answer{}, err
	}
	return q.change(ctx, r, []string{StateOpen, StateClaimed}, func(it Item) (Item, error) {
		if r.Who != "" {
			it.Who = r.Who
		}
		it.State, it.At, it.Note = StateDone, q.now(), r.Note
		return it, nil
	})
}

// release puts a claimed item back to open.
func (q *Queue) release(ctx context.Context, r Request) (Answer, error) {
	return q.change(ctx, r, []string{StateClaimed}, func(it Item) (Item, error) {
		return Item{Seq: it.Seq, Key: it.Key, State: StateOpen, Item: it.Item, Body: it.Body}, nil
	})
}

func count(items []Item) *Counts {
	c := &Counts{Total: len(items)}
	for _, it := range items {
		switch it.State {
		case StateOpen:
			c.Open++
		case StateClaimed:
			c.Claimed++
		case StateDone:
			c.Done++
		default:
			c.Other++
		}
	}
	c.Progress = fmt.Sprintf("%d/%d", c.Done, c.Total)
	return c
}

// ls is the task list. With no live item but deleted ones, the list was archived: it says so and shows them as they stood.
func (q *Queue) ls(ctx context.Context, r Request) (Answer, error) {
	all, _, err := q.entries(ctx, r.Project, r.Prefix, true, false)
	if err != nil {
		return Answer{}, err
	}
	items := live(all)
	if len(items) == 0 && len(all) > 0 {
		return Answer{Items: all, Counts: count(all), Archived: true}, nil
	}
	return Answer{Items: items, Counts: count(items)}, nil
}

// cursorSeq reads a cursor head "seq=<n> at=<time>".
func cursorSeq(v string) (int, error) {
	f, _, _ := strings.Cut(v, " ")
	n, ok := strings.CutPrefix(f, "seq=")
	if !ok {
		return 0, fmt.Errorf("cursor head %q is not seq=<n>", v)
	}
	return strconv.Atoi(n)
}

// read returns the live items after the cursor, in seq order; it moves nothing.
func (q *Queue) read(ctx context.Context, r Request) (Answer, error) {
	if err := checkCursor(r.Cursor); err != nil {
		return Answer{}, err
	}
	limit := r.Limit
	switch {
	case limit < 0:
		return Answer{}, refuse("limit: 0 (default %d) or more", ReadDefault)
	case limit == 0:
		limit = ReadDefault
	}
	limit = min(limit, ReadMax)
	items, cursors, err := q.entries(ctx, r.Project, r.Prefix, false, true)
	if err != nil {
		return Answer{}, err
	}
	at := 0
	if c, ok := cursors[r.Cursor]; ok {
		if at, err = cursorSeq(c.Value); err != nil {
			return Answer{}, err
		}
	}
	out := []Item{}
	for _, it := range items {
		if it.Seq > at && len(out) < limit {
			out = append(out, it)
		}
	}
	return Answer{Items: out, CursorSeq: at}, nil
}

// ListIn names one list (its project and prefix) and one reader (its cursor name).
type ListIn struct{ Project, Prefix, Cursor string }

// ListOut is the list's live items in seq order and the seq the reader's cursor stands at (0: it has acked none).
type ListOut struct {
	Items  []Item
	Cursor int
}

// List reads one list and one reader's cursor in a single read: what a reader needs to say what is left to it (the
// items after Cursor) and how far it is (k of N). It moves nothing.
func (q *Queue) List(ctx context.Context, in ListIn) (ListOut, error) {
	prefix, err := checkPrefix(in.Prefix)
	if err != nil {
		return ListOut{}, err
	}
	if err := checkCursor(in.Cursor); err != nil {
		return ListOut{}, err
	}
	items, cursors, err := q.entries(ctx, in.Project, prefix, false, false)
	if err != nil {
		return ListOut{}, err
	}
	out := ListOut{Items: items}
	if c, ok := cursors[in.Cursor]; ok {
		if out.Cursor, err = cursorSeq(c.Value); err != nil {
			return ListOut{}, err
		}
	}
	return out, nil
}

// ack moves one cursor forward to seq, with if_value on its head (if_absent when new); no other cursor is written.
func (q *Queue) ack(ctx context.Context, r Request) (Answer, error) {
	if err := checkCursor(r.Cursor); err != nil {
		return Answer{}, err
	}
	if r.Seq <= 0 {
		return Answer{}, refuse("seq: the item read last, 1 or more")
	}
	key := r.Prefix + "/" + cursorPre + r.Cursor
	for try := 0; try < Tries; try++ {
		items, cursors, err := q.entries(ctx, r.Project, r.Prefix, false, false)
		if err != nil {
			return Answer{}, err
		}
		found := false
		for _, it := range items {
			found = found || it.Seq == r.Seq
		}
		if !found {
			return Answer{}, refuse("%s: no live item seq %d to ack", r.Prefix, r.Seq)
		}
		plan := store.KVPlan{Project: r.Project, Set: map[string]string{key: fmt.Sprintf("seq=%d at=%s", r.Seq, q.now())}}
		at := 0
		if c, ok := cursors[r.Cursor]; ok {
			if at, err = cursorSeq(c.Value); err != nil {
				return Answer{}, err
			}
			plan.IfValue = map[string]string{key: c.Value}
		} else {
			plan.IfAbsent = []string{key}
		}
		switch {
		case r.Seq < at:
			return Answer{}, refuse("cursor %s is at %d: ack %d would move it back", r.Cursor, at, r.Seq)
		case r.Seq == at:
			return Answer{Key: key, CursorSeq: at}, nil
		}
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, plan)
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		return Answer{Key: key, CursorSeq: r.Seq, Warnings: warn}, nil
	}
	return Answer{}, refuse("ack %s %s: lost the race %d times in a row; try again", r.Prefix, r.Cursor, Tries)
}

// archive soft-deletes every live item and cursor in one write, each guarded by if_value on the head read, so an item claimed
// or a cursor acked meanwhile makes the archive read again. Refused while an item is open or claimed, or a cursor has not
// reached the last item (a subscriber would lose what it has not read), unless force.
func (q *Queue) archive(ctx context.Context, r Request) (Answer, error) {
	for try := 0; try < Tries; try++ {
		items, cursors, err := q.entries(ctx, r.Project, r.Prefix, false, false)
		if err != nil {
			return Answer{}, err
		}
		if len(items)+len(cursors) == 0 {
			return Answer{}, refuse("%s: nothing live to archive", r.Prefix)
		}
		var busy []string
		plan := store.KVPlan{Project: r.Project, IfValue: map[string]string{}}
		for _, it := range items {
			if it.State == StateOpen || it.State == StateClaimed {
				busy = append(busy, fmt.Sprintf("%d %s", it.Seq, it.State))
			}
			plan.Del = append(plan.Del, it.Key)
			plan.IfValue[it.Key] = it.Head
		}
		last := 0
		if len(items) > 0 {
			last = items[len(items)-1].Seq
		}
		for _, name := range slices.Sorted(maps.Keys(cursors)) {
			c := cursors[name]
			if at, err := cursorSeq(c.Value); err != nil || at < last {
				busy = append(busy, "cursor "+name+" behind")
			}
			key := r.Prefix + "/" + cursorPre + name
			plan.Del = append(plan.Del, key)
			plan.IfValue[key] = c.Value
		}
		if len(busy) > 0 && !r.Force {
			return Answer{}, refuse("%s: %d item(s) or cursor(s) not done (%s): finish them, or archive with force", r.Prefix, len(busy), strings.Join(busy, ", "))
		}
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, plan)
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		return Answer{Deleted: len(plan.Del), Archived: true, Counts: count(items), Warnings: warn}, nil
	}
	return Answer{}, refuse("archive %s: lost the race %d times in a row; try again", r.Prefix, Tries)
}
