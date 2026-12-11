// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import "github.com/atvirokodosprendimai/chatlog/internal/config"

// onPreCompact is the PreCompact: with hooks.compact clear it blocks the compaction and types /clear, then /wakeup NAME
// (NAME the tmux session of pane), into pane. A tmux that does not answer for pane (a stale $TMUX_PANE, a server gone)
// blocks nothing: nothing typed there would arrive. A name that breaks NameRule gives /wakeup with no name; the block
// still holds. When the typing cannot start nothing is blocked: a block with nothing typed would leave the session stuck.
func onPreCompact(in HookIn, pane string) (HookOut, error) {
	if in.Compact != config.CompactClear {
		return HookOut{}, nil
	}
	name, err := in.Tmux.SessionOf(pane)
	if err != nil {
		return HookOut{}, err
	}
	if !ValidName(name) {
		name = ""
	}
	if err := in.Tmux.TypeLater(TypeIn{Target: pane, Lines: []Line{
		{After: in.Settings.Clear(), Text: "/clear"},
		{After: in.Settings.ClearWake(), Text: "/wakeup " + name},
	}}); err != nil {
		return HookOut{}, err
	}
	return HookOut{Block: true, Reason: "compaction blocked by chatlog (hooks.compact clear): /clear and /wakeup " + name +
		" follow; write the task cursor now"}, nil
}
