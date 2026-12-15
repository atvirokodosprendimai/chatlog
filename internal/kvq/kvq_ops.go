// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvq

import (
	"context"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// claim takes the oldest (fifo) or newest (lifo) open item. The write carries if_value = the open head it read, so of two
// claimers of one item one wins and the other reads again and takes the next.
func (q *Queue) claim(ctx context.Context, r Request, lifo bool) (Answer, error) {
	for try := 0; try < Tries; try++ {
		items, _, err := q.entries(ctx, r.Project, r.Prefix, false, true)
		if err != nil {
			return Answer{}, err
		}
		c := domain.PickClaim(domain.ClaimIn{Items: items, Lifo: lifo, Who: r.Who, Now: q.now()})
		if c.Empty {
			return Answer{Empty: true}, nil
		}
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, store.KVPlan{Project: r.Project, Set: map[string]string{c.Pick.Key: c.Next.Head},
			IfValue: map[string]string{c.Pick.Key: c.Pick.Head}, Body: bodyOf(c.Pick.Key, c.Pick.Body)})
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		next := c.Next
		return Answer{Seq: next.Seq, Key: next.Key, Item: &next, Warnings: warn}, nil
	}
	return Answer{}, refuse("claim %s: lost the race %d times in a row; try again", r.Prefix, Tries)
}

// change moves one item between states, done (an open or claimed item; who defaults to the claimer) or release (a claimed
// one back to open), with if_value on the head it read. The key stays.
func (q *Queue) change(ctx context.Context, r Request) (Answer, error) {
	for try := 0; try < Tries; try++ {
		items, _, err := q.entries(ctx, r.Project, r.Prefix, false, true)
		if err != nil {
			return Answer{}, err
		}
		c, err := domain.Change(domain.ChangeIn{Op: r.Op, Prefix: r.Prefix, Seq: r.Seq, Who: r.Who, Note: r.Note, Now: q.now(), Items: items})
		if err != nil {
			return Answer{}, refusal(err)
		}
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, store.KVPlan{Project: r.Project, Set: map[string]string{c.Cur.Key: c.Next.Head},
			IfValue: map[string]string{c.Cur.Key: c.Cur.Head}, Body: bodyOf(c.Cur.Key, c.Cur.Body)})
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		next := c.Next
		return Answer{Seq: next.Seq, Key: next.Key, Item: &next, Warnings: warn}, nil
	}
	return Answer{}, refuse("%s %s seq %d: lost the race %d times in a row; try again", r.Op, r.Prefix, r.Seq, Tries)
}

// ls is the task list. With no live item but deleted ones, the list was archived: it says so and shows them as they stood.
func (q *Queue) ls(ctx context.Context, r Request) (Answer, error) {
	all, _, err := q.entries(ctx, r.Project, r.Prefix, true, false)
	if err != nil {
		return Answer{}, err
	}
	l := domain.Ls(domain.LsIn{All: all})
	return Answer{Items: l.Items, Counts: &l.Counts, Archived: l.Archived}, nil
}

// read returns the live items after the cursor, in seq order; it moves nothing.
func (q *Queue) read(ctx context.Context, r Request, limit int) (Answer, error) {
	items, cursors, err := q.entries(ctx, r.Project, r.Prefix, false, true)
	if err != nil {
		return Answer{}, err
	}
	c, has := cursors[r.Cursor]
	w, err := domain.ReadWindow(domain.ReadIn{Items: items, CursorHead: c.Value, HasCursor: has, Limit: limit})
	if err != nil {
		return Answer{}, err
	}
	return Answer{Items: w.Items, CursorSeq: w.CursorSeq}, nil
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
	chk, err := domain.Check(checkIn(Request{Op: "read", Prefix: in.Prefix, Cursor: in.Cursor}))
	if err != nil {
		return ListOut{}, refusal(err)
	}
	items, cursors, err := q.entries(ctx, in.Project, chk.Prefix, false, false)
	if err != nil {
		return ListOut{}, err
	}
	c, has := cursors[in.Cursor]
	w, err := domain.ReadWindow(domain.ReadIn{CursorHead: c.Value, HasCursor: has})
	if err != nil {
		return ListOut{}, err
	}
	return ListOut{Items: items, Cursor: w.CursorSeq}, nil
}

// ack moves one cursor forward to seq, with if_value on its head (if_absent when new); no other cursor is written.
func (q *Queue) ack(ctx context.Context, r Request) (Answer, error) {
	for try := 0; try < Tries; try++ {
		items, cursors, err := q.entries(ctx, r.Project, r.Prefix, false, false)
		if err != nil {
			return Answer{}, err
		}
		c, has := cursors[r.Cursor]
		p, err := domain.AckPlan(domain.AckIn{Prefix: r.Prefix, Cursor: r.Cursor, Now: q.now(), Seq: r.Seq, Items: items, CursorHead: c.Value, HasCursor: has})
		if err != nil {
			return Answer{}, refusal(err)
		}
		if p.Noop {
			return Answer{Key: p.Key, CursorSeq: p.At}, nil
		}
		plan := store.KVPlan{Project: r.Project, Set: map[string]string{p.Key: p.Value}}
		if has {
			plan.IfValue = map[string]string{p.Key: c.Value}
		} else {
			plan.IfAbsent = []string{p.Key}
		}
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, plan)
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		return Answer{Key: p.Key, CursorSeq: r.Seq, Warnings: warn}, nil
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
		p, err := domain.ArchivePlan(domain.ArchiveIn{Prefix: r.Prefix, Items: items, Cursors: headsOf(cursors), Force: r.Force})
		if err != nil {
			return Answer{}, refusal(err)
		}
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, store.KVPlan{Project: r.Project, Del: p.Del, IfValue: p.IfValue})
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		return Answer{Deleted: len(p.Del), Archived: true, Counts: &p.Counts, Warnings: warn}, nil
	}
	return Answer{}, refuse("archive %s: lost the race %d times in a row; try again", r.Prefix, Tries)
}
