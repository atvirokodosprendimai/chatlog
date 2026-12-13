// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// EventHookOnPop is a pop note's block: tool = stop/<name>, input = the mark (hookon.PopMark: the plan's prefix, the
// agent's two cursors and the urgent list's top when it blocked). A stop with stop_hook_active reads the mark of this
// turn only (store.TurnInput: rows after the session's last UserPromptSubmit): it passes when that mark shows nothing
// moved, and blocks when there is none (another block won the first stop) or a cursor or the urgent top moved
// (docs/hooks.md, "pop PREFIX").
const EventHookOnPop = "HookOnPop"

// popUrgent is the list under the plan read before it: work pushed there is the next step, whatever the plan says.
const popUrgent = "/now"

// popNote answers a pop hit at Stop for the agent the hook's environment names (Deps.Agent, CHATLOG_AGENT): it reads
// the agent's two lists and cursors (kvq.List, one read each) and this turn's pop mark, asks hookon.Pop, and on a block
// records the new mark and returns the reason. No agent named: nothing to pop, it passes; the directory is never read,
// since a directory's name can belong to anyone. A list the queue refuses (a name that is no cursor name, a prefix too
// deep) passes silently. A stop after a block with no session id passes, since no mark can be kept for it; a mark not
// recorded passes too, so a failing store never loops a turn. A read or write that fails is returned for the log.
func (d Deps) popNote(ctx context.Context, in Input, project string, h hookon.Hit) (string, error) {
	agent := d.Agent
	if agent == "" || in.StopHookActive && in.SessionID == "" {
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
	if in.StopHookActive { // only a stop after a block compares: the first stop of a turn reads no mark
		s, ok, err := d.Store.TurnInput(ctx, in.SessionID, EventHookOnPop)
		if err != nil {
			return "", fmt.Errorf("hook notes: pop %s: this turn's block not read, the turn ends: %w", h.Note.Name, err)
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
		return "", fmt.Errorf("hook notes: pop %s: its mark not recorded, the turn ends: %w", h.Note.Name, err)
	}
	return "chatlog " + hookon.PrefixOf(d.roles) + h.Note.Event + "/" + h.Note.Name + ": " + out.Text, nil
}

// popList translates a kvq list into the pop's shape: the seq and the text of each live item, and the cursor.
func popList(prefix string, l kvq.ListOut) hookon.PopList {
	out := hookon.PopList{Prefix: prefix, Cursor: l.Cursor}
	for _, it := range l.Items {
		out.Items = append(out.Items, hookon.PopItem{Seq: it.Seq, Item: it.Item})
	}
	return out
}
