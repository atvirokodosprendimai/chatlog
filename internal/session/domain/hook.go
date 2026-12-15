// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	system "github.com/atvirokodosprendimai/chatlog/internal/system/domain"
	"regexp"
	"strings"
	"time"
)

// The acts of a hook event.
const (
	ActNone    = ""
	ActStart   = "start"
	ActCompact = "compact"
	ActStop    = "stop"
)

// paneRE is a tmux pane id as $TMUX_PANE holds it: anything else is not given to tmux as a target.
var paneRE = regexp.MustCompile(`^%[0-9]{1,9}$`)

// RouteIn is one hook event: its name and JSON as Claude Code sent them, $TMUX_PANE, and the session's
// CLAUDE_CODE_ENTRYPOINT.
type RouteIn struct {
	Event      string
	Input      []byte
	Pane       string
	Entrypoint string
}

// RouteOut is which act the event asks for (an Act constant) and, for ActStart, the session id the event carries.
type RouteOut struct {
	Act       string
	SessionID string
}

// event is the part of the event's JSON the session part reads.
type event struct {
	SessionID string `json:"session_id"`
}

// Route says which act a hook event asks for. Outside tmux (no pane, or one that is not a pane id) and in a
// non-interactive child (an Entrypoint starting sdk: it inherited the pane) it asks for none; so does an event the
// session part does not act on. A SessionStart whose JSON does not parse is an error.
func Route(in RouteIn) (RouteOut, error) {
	if !paneRE.MatchString(in.Pane) || strings.HasPrefix(in.Entrypoint, "sdk") {
		return RouteOut{}, nil
	}
	switch in.Event {
	case "SessionStart":
		var ev event
		if err := json.Unmarshal(in.Input, &ev); err != nil {
			return RouteOut{}, err
		}
		return RouteOut{Act: ActStart, SessionID: ev.SessionID}, nil
	case "PreCompact":
		return RouteOut{Act: ActCompact}, nil
	case "Stop":
		return RouteOut{Act: ActStop}, nil
	}
	return RouteOut{}, nil
}

// RecordIn is the tmux session name a SessionStart came from and the id it carries.
type RecordIn struct {
	Name string
	ID   string
}

// RecordOut says whether to record the id, and the whole content of the id file.
type RecordOut struct {
	Write   bool
	Content []byte
}

// Record decides the id file of a SessionStart: written whole under the name, one line. A name or an id of the wrong
// shape records nothing.
func Record(in RecordIn) RecordOut {
	if !ValidName(in.Name) || !ValidID(in.ID) {
		return RecordOut{}
	}
	return RecordOut{Write: true, Content: []byte(in.ID + "\n")}
}

// PreCompactIn is what hooks.compact clear types: the commands (the clear command, then the resume command when one
// is set) and the pauses before the first and between the two.
type PreCompactIn struct {
	Cmds           []string
	ClearDelay     time.Duration
	ClearWakeDelay time.Duration
}

// PreCompactOut is the lines to type and the commands as the block's reason names them.
type PreCompactOut struct {
	Lines []Line
	Typed string
}

// PreCompact lays the commands out as lines: the first after ClearDelay, the second after ClearWakeDelay.
func PreCompact(in PreCompactIn) PreCompactOut {
	if len(in.Cmds) == 0 {
		return PreCompactOut{}
	}
	lines := []Line{{After: in.ClearDelay, Text: in.Cmds[0]}}
	if len(in.Cmds) > 1 {
		lines = append(lines, Line{After: in.ClearWakeDelay, Text: in.Cmds[1]})
	}
	return PreCompactOut{Lines: lines, Typed: strings.Join(in.Cmds, " and ")}
}

// StopIn is a compact-now marker found by a Stop: when it was left, the clock, how recent a marker must be, the pause
// before the compact command, and the roles that word it (a zero Roles reads the defaults).
type StopIn struct {
	Now     time.Time
	ModTime time.Time
	Fresh   time.Duration
	Delay   time.Duration
	Roles   system.Roles
}

// StopOut says the marker is stale (its session ended before its Stop: nothing is typed) or the lines to type.
type StopOut struct {
	Stale bool
	Lines []Line
}

// Stop decides what a Stop does with a marker it claimed: older than Fresh it is stale (a zero Now never is), else
// the text compact-command is typed after Delay.
func Stop(in StopIn) StopOut {
	if age := in.Now.Sub(in.ModTime); !in.Now.IsZero() && age > in.Fresh {
		return StopOut{Stale: true}
	}
	return StopOut{Lines: []Line{{After: in.Delay, Text: in.Roles.Text("compact-command", nil)}}}
}
