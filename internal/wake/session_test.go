// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package wake

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

func TestDoneSetSession(t *testing.T) {
	for _, c := range []struct {
		name    string
		session string
		groups  []string
		want    DoneSetSessionOut
	}{
		{"a session: its done keys, each with an expiry", "AB12CD34-0000-4000-8000-000000000001", []string{"b", "a", "a"},
			DoneSetSessionOut{Set: map[string]string{"situation/a/done/ab12cd34": "L", "situation/b/done/ab12cd34": "L"},
				Expires: map[string]string{"situation/a/done/ab12cd34": "7d", "situation/b/done/ab12cd34": "7d"}}},
		{"no session: the legacy keys, no expiry", "", []string{"a"},
			DoneSetSessionOut{Set: map[string]string{"situation/a/done": "L"}, Expires: map[string]string{}}},
		{"an id that cannot key a session: the legacy keys", "not hex at all", []string{"a"},
			DoneSetSessionOut{Set: map[string]string{"situation/a/done": "L"}, Expires: map[string]string{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := DoneSetSession(DoneSetSessionIn{Roles: system.Roles{}, Session: c.session, Groups: c.groups, Loaded: "L"})
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestFinishSessionNamesTheSessionsKey(t *testing.T) {
	for _, c := range []struct {
		name, session string
		groups        []string
		want          string
	}{
		{"a session", "ab12cd34", []string{"g"}, `== THEN: kv_write situation/g/done/ab12cd34 = "<that LOADED line>"; that ends the reminder` + "\n"},
		{"no session", "", []string{"g"}, `== THEN: kv_write situation/g/done = "<that LOADED line>"; that ends the reminder` + "\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := FinishSession(FinishSessionIn{Roles: system.Roles{}, Session: c.session, Groups: c.groups}).Text; got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestReminderNamesTheSessionsDoneKey(t *testing.T) {
	arm := know.Arm{Group: "g", Source: "startup", Since: time.Unix(0, 0), Session: "ab12cd34"}
	if m := Reminder(system.Roles{}, arm, "d"); !strings.Contains(m, "kv_write situation/g/done/ab12cd34 =") {
		t.Errorf("the reminder does not name the session's key: %q", m)
	}
}
