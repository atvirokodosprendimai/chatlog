// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// EventHookOnPop is a pop note's block: tool = stop/<name>, input = the mark (hookon.PopMark: the plan's prefix and the
// agent's two cursors when it blocked). The next stop of the session reads the latest one: a stop that a Stop hook
// already blocked is blocked again only when a cursor moved past it (docs/hooks.md, "pop PREFIX").
const EventHookOnPop = "HookOnPop"

// popUrgent is the list under the plan read before it: work pushed there is the next step, whatever the plan says.
const popUrgent = "/now"

// popAgent is the agent a stop belongs to: the last element of the event's directory (a fleet agent runs in its own
// ~/fix/<name>); "" when the event names none.
func popAgent(cwd string) string {
	if strings.TrimSpace(cwd) == "" {
		return ""
	}
	return filepath.Base(filepath.Clean(cwd))
}

// popNote answers a pop hit at Stop: it reads the agent's two lists and cursors (kvq.List, one read each) and the
// session's last pop mark, asks hookon.Pop, and on a block records the new mark and returns the reason. A list the
// queue refuses (a directory name that is no cursor name, a prefix too deep) is a stop with nothing to pop: it passes
// silently. A read or a write that fails is returned for the log; the turn then ends as it would without the note.
func (d Deps) popNote(ctx context.Context, in Input, project string, h hookon.Hit) (string, error) {
	agent := popAgent(in.Cwd)
	if agent == "" {
		return "", nil
	}
	prefix := strings.ReplaceAll(h.Note.Text, hookon.PopAgent, agent)
	q := kvq.Queue{Store: d.Store, Now: d.Now}
	var lists [2]hookon.PopList
	for i, p := range []string{prefix, prefix + popUrgent} {
		l, err := q.List(ctx, kvq.ListIn{Project: project, Prefix: p, Cursor: agent})
		if errors.Is(err, store.ErrRefused) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("hook notes: pop %s: %s not read, the turn ends: %w", h.Note.Name, p, err)
		}
		lists[i] = popList(p, l)
	}
	pin := hookon.PopIn{Reader: agent, Plan: lists[0], Urgent: lists[1], StopActive: in.StopHookActive}
	if in.SessionID != "" && in.StopHookActive { // only a stop after a block compares cursors: the first stop of a turn reads no mark
		s, ok, err := d.Store.LastInput(ctx, in.SessionID, EventHookOnPop)
		if err != nil {
			return "", fmt.Errorf("hook notes: pop %s: last block not read, the turn ends: %w", h.Note.Name, err)
		}
		if m, ok2 := hookon.ParseMark(s); ok && ok2 {
			pin.Last = &m
		}
	}
	out := hookon.Pop(pin)
	if !out.Block {
		return "", nil
	}
	err := d.record(ctx, store.Event{Time: d.Now(), Event: EventHookOnPop, Session: in.SessionID, Cwd: in.Cwd,
		Tool: h.Note.Event + "/" + h.Note.Name, Input: out.Mark.String()})
	if err != nil {
		err = fmt.Errorf("hook notes: pop %s: its mark not recorded (a stop after it passes): %w", h.Note.Name, err)
	}
	return "chatlog " + hookon.PrefixOf(d.roles) + h.Note.Event + "/" + h.Note.Name + ": " + out.Text, err
}

// popList translates a kvq list into the pop's shape: the seq and the text of each live item, and the cursor.
func popList(prefix string, l kvq.ListOut) hookon.PopList {
	out := hookon.PopList{Prefix: prefix, Cursor: l.Cursor}
	for _, it := range l.Items {
		out.Items = append(out.Items, hookon.PopItem{Seq: it.Seq, Item: it.Item})
	}
	return out
}
