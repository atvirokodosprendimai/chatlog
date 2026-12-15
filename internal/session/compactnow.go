// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/session/domain"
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

// ended is a domain Result as the command's end.
func ended(r domain.Result) CompactNowOut { return CompactNowOut{r.Code, r.Message} }

// CompactNow leaves the marker MarkerFile(Dir, NAME), which the Stop hook turns into /compact, only when the cursor
// note CursorKeyOf(Roles, NAME) was written within Settings.Fresh() of Now: a session cleared without a fresh cursor has
// nothing to wake from. The refusal is the text compact-refused. The error is a marker that could not be written (Code 1).
func CompactNow(in CompactNowIn) (CompactNowOut, error) {
	var pane string
	if in.Name == "" {
		pane = in.Env("TMUX_PANE")
	}
	n := domain.ResolveName(domain.NameIn{Name: in.Name, Pane: pane})
	if n.Result.Done {
		return ended(n.Result), nil
	}
	name := n.Name
	if n.AskTmux {
		var err error
		if name, err = in.Tmux.SessionOf(pane); err != nil {
			return ended(domain.PaneFailed(pane, err.Error())), nil
		}
	}
	if r := domain.CheckName(name); r.Done {
		return ended(r), nil
	}
	fresh := in.Settings.Fresh()
	at, found, err := in.CursorAt(name)
	c := domain.CursorIn{Fresh: fresh, Now: in.Now, At: at, Found: found,
		Refused: in.Roles.Text("compact-refused", map[string]string{"key": CursorKeyOf(in.Roles, name), "fresh": fresh.String()})}
	if err != nil {
		c.ReadFailed, c.ReadErr = true, err.Error()
	}
	if r := domain.Cursor(c); r.Done {
		return ended(r), nil
	}
	if err := writeWhole(MarkerFile(in.Dir, name), nil); err != nil {
		return ended(domain.MarkerFailed(name, err.Error())), err
	}
	queued := func(vars map[string]string) string { return in.Roles.Text("compact-queued", vars) }
	return ended(domain.QueuedWith(queued, name, in.Roles.Text("compact-command", nil), clearCommands(in.Roles, name))), nil
}
