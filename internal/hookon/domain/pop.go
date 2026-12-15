// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// PopItem is one item of a kv_queue list as the pop reads it: its seq and its one-line text.
type PopItem struct {
	Seq  int
	Item string
}

// PopList is one list: its prefix, its live items in seq order, and the reader's cursor on it
// (the last seq acked, 0 none).
type PopList struct {
	Prefix string
	Items  []PopItem
	Cursor int
}

// PopMark is where the list stood at a pop's block: the plan's prefix, both cursors, and Top, the highest seq of the
// urgent list's live items (0 none), so urgent work pushed after the block is seen without an ack.
type PopMark struct {
	Prefix            string
	Plan, Urgent, Top int
}

// PopIn is what one pop reads. Reader is the cursor name (the agent); Plan is the plan list and
// Urgent the list read before it (<prefix>/now); StopActive is Claude Code's stop_hook_active; Last
// is the mark of the pop's block in THIS turn, nil when the pop has not blocked in it.
type PopIn struct {
	Reader       string
	Plan, Urgent PopList
	StopActive   bool
	Last         *PopMark
}

// PopOut is the pop's answer. Block says the turn's end is refused with Text; Mark is the cursors to
// record when Block is set, and zero otherwise.
type PopOut struct {
	Block bool
	Text  string
	Mark  PopMark
}

// Pop decides whether an agent may end its turn while its queue holds an unacked step. It reads no
// store, clock, environment, file or network: the caller passes the lists and cursors in.
//
// The rules, in order:
//  1. The next step is the first Urgent item with a seq above the Urgent cursor; when there is none,
//     the first Plan item with a seq above the Plan cursor; when there is none either, Pop passes
//     (a zero PopOut).
//  2. When StopActive (a Stop hook already blocked this turn), Pop passes only when Last is set,
//     names the same plan prefix, and nothing moved since that block: neither cursor is above the
//     one in Last and no urgent item above Last.Top was pushed. No mark of its own this turn (another
//     block won the first stop) blocks. Every repeat block needs an ack or a new urgent push, and
//     both lists are finite, so the stop cannot loop.
//  3. A block carries Mark = the plan prefix, both cursors and the urgent top now, and a Text that names the step and
//     the ack that marks it done: for a plan step "next <pos>/<N> of <plan prefix>: <item> (done:
//     kv_queue op=ack prefix=<plan prefix> cursor=<reader> seq=<seq>)", where N is the number of plan
//     items and pos the step's 1-based place among them; for an urgent step "urgent first, <urgent
//     prefix>: <item> (done: kv_queue op=ack prefix=<urgent prefix> cursor=<reader> seq=<seq>)".
func Pop(in PopIn) PopOut {
	urgent, uok := nextItem(in.Urgent)
	pos, plan, pok := 0, PopItem{}, false
	if !uok {
		for i, it := range in.Plan.Items {
			if it.Seq > in.Plan.Cursor {
				pos, plan, pok = i+1, it, true
				break
			}
		}
		if !pok {
			return PopOut{}
		}
	}
	top := 0
	for _, it := range in.Urgent.Items {
		top = max(top, it.Seq)
	}
	if in.StopActive {
		l := in.Last
		if l != nil && l.Prefix == in.Plan.Prefix && in.Plan.Cursor <= l.Plan && in.Urgent.Cursor <= l.Urgent && top <= l.Top {
			return PopOut{}
		}
	}
	out := PopOut{Block: true, Mark: PopMark{Prefix: in.Plan.Prefix, Plan: in.Plan.Cursor, Urgent: in.Urgent.Cursor, Top: top}}
	if uok {
		out.Text = fmt.Sprintf("urgent first, %s: %s (done: kv_queue op=ack prefix=%s cursor=%s seq=%d)",
			in.Urgent.Prefix, urgent.Item, in.Urgent.Prefix, in.Reader, urgent.Seq)
	} else {
		out.Text = fmt.Sprintf("next %d/%d of %s: %s (done: kv_queue op=ack prefix=%s cursor=%s seq=%d)",
			pos, len(in.Plan.Items), in.Plan.Prefix, plan.Item, in.Plan.Prefix, in.Reader, plan.Seq)
	}
	return out
}

// nextItem is the first item of l with a seq above its cursor.
func nextItem(l PopList) (PopItem, bool) {
	for _, it := range l.Items {
		if it.Seq > l.Cursor {
			return it, true
		}
	}
	return PopItem{}, false
}

// String writes the mark as "<prefix> plan=<n> now=<m> top=<t>", the form ParseMark reads back.
func (m PopMark) String() string {
	return fmt.Sprintf("%s plan=%d now=%d top=%d", m.Prefix, m.Plan, m.Urgent, m.Top)
}

// ParseMark reads a mark written by String. Anything else (empty, other fields, a non-number or a
// negative number) gives false.
func ParseMark(s string) (PopMark, bool) {
	f := strings.Fields(s)
	if len(f) != 4 {
		return PopMark{}, false
	}
	plan, ok1 := markNum(f[1], "plan=")
	now, ok2 := markNum(f[2], "now=")
	top, ok3 := markNum(f[3], "top=")
	if !ok1 || !ok2 || !ok3 {
		return PopMark{}, false
	}
	return PopMark{Prefix: f[0], Plan: plan, Urgent: now, Top: top}, true
}

// markNum reads the non-negative number after key in field.
func markNum(field, key string) (int, bool) {
	v, ok := strings.CutPrefix(field, key)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
