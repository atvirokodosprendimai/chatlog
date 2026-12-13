// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// onPreCompact is the PreCompact: with hooks.compact clear it blocks the compaction and types the clear command (the
// text clear-command), then the resume command for NAME (the text resume-command, NAME the tmux session of pane) when
// one is set, into pane. The block's reason is the text compact-blocked. A tmux that does not answer for pane (a stale
// $TMUX_PANE, a server gone) blocks nothing: nothing typed there would arrive. A name that breaks NameRule fills the
// resume command with no name; the block still holds. When the typing cannot start nothing is blocked: a block with
// nothing typed would leave the session stuck.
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
	cmds := clearCommands(in.Roles, name)
	lines := []Line{{After: in.Settings.Clear(), Text: cmds[0]}}
	if len(cmds) > 1 {
		lines = append(lines, Line{After: in.Settings.ClearWake(), Text: cmds[1]})
	}
	if err := in.Tmux.TypeLater(TypeIn{Target: pane, Lines: lines}); err != nil {
		return HookOut{}, err
	}
	return HookOut{Block: true, Reason: in.Roles.Text("compact-blocked", map[string]string{"typed": strings.Join(cmds, " and ")})}, nil
}

// clearCommands are what hooks.compact clear types into a session: the clear command, then the resume command for name
// when one is set (its default is none: nothing is typed after the clear).
func clearCommands(r system.Roles, name string) []string {
	cmds := []string{r.Text("clear-command", nil)}
	if resume := r.Text("resume-command", map[string]string{"name": name}); resume != "" {
		cmds = append(cmds, resume)
	}
	return cmds
}
