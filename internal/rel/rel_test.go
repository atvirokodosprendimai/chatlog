// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package rel

import (
	"reflect"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// relIn is the roles (system notes; none is every default), a key, the nearest notes of it and the notes read for the
// switch.
type relIn struct {
	System []system.Note
	Key    string
	Near   []string
	Notes  map[string]string
}

// relOut is what the shell makes of them, one field per exported func.
type relOut struct {
	Shelves []string
	Watched bool
	Line    string
	KeyOn   string
	Config  Config
}

func relOf(in relIn) relOut {
	roles := system.Resolve(system.ResolveIn{Notes: in.System}).Roles
	return relOut{
		Shelves: Shelves(roles),
		Watched: Watched(roles, in.Key),
		Line:    Line(roles, in.Key, in.Near),
		KeyOn:   KeyOn(roles),
		Config:  ReadConfig(roles, in.Notes),
	}
}

// The roles -> domain In mapping: the default roles and one set of made-up roles through every exported func.
func TestRolesMapIntoTheDomain(t *testing.T) {
	madeUp := []system.Note{{Key: "system/knowledge", Value: "note/ draft/"}, {Key: "system/hooks", Value: "sw/"}}
	for _, c := range []struct {
		name string
		in   relIn
		want relOut
	}{
		{"default roles: nothing watched, the hooks prefix is hook/", relIn{Key: "note/a", Notes: map[string]string{"hook/rel": "on"}},
			relOut{Watched: false, Line: "note/a near: none under ", KeyOn: "hook/rel", Config: Config{On: true}}},
		{"made-up roles: a plain key is watched", relIn{System: madeUp, Key: "note/a", Near: []string{"global/note/x"}, Notes: map[string]string{"sw/rel": " ON "}},
			relOut{Shelves: []string{"note/", "draft/"}, Watched: true, Line: "note/a near: global/note/x - link what applies", KeyOn: "sw/rel", Config: Config{On: true}}},
		{"made-up roles: a global key is watched under its bare prefix", relIn{System: madeUp, Key: "global/draft/e", Notes: map[string]string{"sw/rel": "maybe"}},
			relOut{Shelves: []string{"note/", "draft/"}, Watched: true, Line: "global/draft/e near: none under note/ draft/", KeyOn: "sw/rel", Config: Config{Bad: []string{"sw/rel"}}}},
		{"made-up roles: a key under no shelf", relIn{System: madeUp, Key: "state/f", Notes: map[string]string{"hook/rel": "on"}},
			relOut{Shelves: []string{"note/", "draft/"}, Line: "state/f near: none under note/ draft/", KeyOn: "sw/rel"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := relOf(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}
