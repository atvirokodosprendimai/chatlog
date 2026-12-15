// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/session/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The compact command is the text compact-command: the default is /compact, a note words it, and both the Stop that
// types it and the compact-now line that names it say the same.
func TestCompactCommandIsTheRolesText(t *testing.T) {
	note := func(v string) system.Roles {
		return system.Resolve(system.ResolveIn{Notes: []system.Note{{Key: system.Root + "text/compact-command", Value: v}}}).Roles
	}
	for _, c := range []struct {
		name  string
		roles system.Roles
		want  string
	}{
		{"no note: the default", system.Roles{}, "/compact"},
		{"a made-up note", note("/made-up-compact"), "/made-up-compact"},
	} {
		s := domain.Stop(domain.StopIn{Now: cnNow, ModTime: cnNow, Fresh: time.Hour, Delay: time.Second, Compact: c.roles.Text("compact-command", nil)})
		if len(s.Lines) != 1 || s.Lines[0].Text != c.want {
			t.Errorf("%s: stop typed %+v, want %q", c.name, s.Lines, c.want)
		}
		in, _ := cnIn(t, "work", nil, &cursorFake{at: cnNow, found: true})
		in.Roles = c.roles
		q, err := CompactNow(in)
		if want := "compact-now: queued for work: when this turn ends, " + c.want + " (with hooks.compact clear: /clear instead)"; err != nil || q.Message != want {
			t.Errorf("%s: queued %q %v, want %q", c.name, q.Message, err, want)
		}
	}
}
