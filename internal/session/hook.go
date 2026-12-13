// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// paneRE is a tmux pane id as $TMUX_PANE holds it: anything else is not given to tmux as a target.
var paneRE = regexp.MustCompile(`^%[0-9]{1,9}$`)

// HookIn is one hook event as the session part sees it. It runs in the hook process (`chatlog hook EVENT`), after the
// event was recorded, never on the server: only the hook process has the session's $TMUX_PANE.
type HookIn struct {
	Event    string // the hook event: SessionStart, PreCompact, Stop act; the rest do nothing
	Input    []byte // the event's JSON as Claude Code sent it
	Env      Env    // TMUX_PANE is read through it
	Tmux     Tmux
	Dir      string // the state dir: Dir(data dir)
	Compact  string // hooks.compact: "" or config.CompactClear
	Settings config.Session
	Roles    system.Roles // the clear and resume commands and the block reason; zero reads the defaults
	// Entrypoint is the session's CLAUDE_CODE_ENTRYPOINT: a non-interactive child (claude -p, an SDK run, sdk-*)
	// started inside a session's pane inherits its $TMUX_PANE, and must not act for that session.
	Entrypoint string
	Now        time.Time // the hook's clock: a compact-now marker older than Settings.Fresh() is stale
}

// HookOut is what the hook does besides what it printed: Block makes it exit 2 with Reason on stderr (PreCompact only).
type HookOut struct {
	Block  bool
	Reason string
}

// event is the part of the event's JSON the session part reads.
type event struct {
	SessionID string `json:"session_id"`
}

// Hook is the session part of a hook event. Outside tmux (no $TMUX_PANE, or one that is not a pane id) and in a
// non-interactive child (Entrypoint sdk-*) it does nothing. An error is for the hook's log; whatever it is, the hook's
// own output and exit stay as they were, but for HookOut.Block.
func Hook(in HookIn) (HookOut, error) {
	pane := in.Env("TMUX_PANE")
	if !paneRE.MatchString(pane) || strings.HasPrefix(in.Entrypoint, "sdk") {
		return HookOut{}, nil
	}
	var ev event
	if in.Event == "SessionStart" {
		if err := json.Unmarshal(in.Input, &ev); err != nil {
			return HookOut{}, err
		}
	}
	switch in.Event {
	case "SessionStart":
		return onSessionStart(in, pane, ev.SessionID)
	case "PreCompact":
		return onPreCompact(in, pane)
	case "Stop":
		return onStop(in, pane)
	}
	return HookOut{}, nil
}
