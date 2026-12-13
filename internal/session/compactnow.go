// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"fmt"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// CursorKeyOf is the note a session writes before compact-now (where the work stands, the next step): the cursor
// role's prefix, then the session's name.
func CursorKeyOf(r system.Roles, name string) string { return r.Prefix("cursor") + name }

// CompactNowIn is one `chatlog compact-now [NAME]`. CursorAt answers when CursorKeyOf(Roles, name) was last written in
// any project, found false when no live note holds it (never written, or deleted).
type CompactNowIn struct {
	Name     string // as given; "" takes the tmux session of $TMUX_PANE
	Env      Env
	Tmux     Tmux
	Dir      string // the state dir: Dir(data dir)
	Settings config.Session
	Roles    system.Roles // the cursor prefix and the texts; zero reads the defaults
	Now      time.Time
	CursorAt func(name string) (at time.Time, found bool, err error)
}

// CompactNowOut is how the command ends: Code is its exit code (0 queued, 1 refused, 2 a usage error), Message its line
// (stdout on 0, stderr else).
type CompactNowOut struct {
	Code    int
	Message string
}

// CompactNow leaves the marker MarkerFile(Dir, NAME), which the Stop hook turns into /compact, only when the cursor
// note CursorKeyOf(Roles, NAME) was written within Settings.Fresh() of Now: a session cleared without a fresh cursor has
// nothing to wake from. The refusal is the text compact-refused. The error is a marker that could not be written (Code 1).
func CompactNow(in CompactNowIn) (CompactNowOut, error) {
	name := in.Name
	if name == "" {
		pane := in.Env("TMUX_PANE")
		if pane == "" {
			return CompactNowOut{2, "compact-now: not in tmux and no NAME: nothing would type /compact"}, nil
		}
		var err error
		if name, err = in.Tmux.SessionOf(pane); err != nil {
			return CompactNowOut{2, fmt.Sprintf("compact-now: no tmux session name for pane %s (%v): give NAME", pane, err)}, nil
		}
	}
	if !ValidName(name) {
		return CompactNowOut{2, fmt.Sprintf("compact-now: bad name '%s': %s", name, NameRule)}, nil
	}
	fresh := in.Settings.Fresh()
	refused := in.Roles.Text("compact-refused", map[string]string{"key": CursorKeyOf(in.Roles, name), "fresh": fresh.String()})
	at, found, err := in.CursorAt(name)
	switch {
	case err != nil:
		return CompactNowOut{1, fmt.Sprintf("%s (the read failed: %v)", refused, err)}, nil
	case !found || in.Now.Sub(at) > fresh || at.Sub(in.Now) > fresh: // a cursor stamped far ahead is a clock to fix, not fresh
		return CompactNowOut{1, refused}, nil
	}
	if err := writeWhole(MarkerFile(in.Dir, name), nil); err != nil {
		return CompactNowOut{1, fmt.Sprintf("compact-now: the marker of %s is not written: %v", name, err)}, err
	}
	return CompactNowOut{0, fmt.Sprintf("compact-now: queued for %s: when this turn ends, /compact (with hooks.compact clear: %s instead)", name, strings.Join(clearCommands(in.Roles, name), " and "))}, nil
}
