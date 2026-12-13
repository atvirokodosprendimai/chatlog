// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package rel

import (
	"reflect"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// relIn is the roles (system notes; none is every default), the keys a write changed, the notes read for the switch,
// and the nearest notes of the first watched key.
type relIn struct {
	System []system.Note
	Keys   []string
	Notes  map[string]string
	Near   []string
}

// relOut is what rel makes of them: the watched keys, the switch's key and what it says, and the first watched key's
// line with its nearest notes and with none.
type relOut struct {
	Watched  []string
	KeyOn    string
	On       bool
	Bad      []string
	Line     string
	LineNone string
}

func relOf(in relIn) relOut {
	roles := system.Resolve(system.ResolveIn{Notes: in.System}).Roles
	cfg := ReadConfig(roles, in.Notes)
	out := relOut{KeyOn: KeyOn(roles), On: cfg.On, Bad: cfg.Bad}
	for _, k := range in.Keys {
		if Watched(roles, k) {
			out.Watched = append(out.Watched, k)
		}
	}
	if len(out.Watched) > 0 {
		out.Line, out.LineNone = Line(roles, out.Watched[0], in.Near), Line(roles, out.Watched[0], nil)
	}
	return out
}

func TestRelReadsTheKnowledgeAndHooksRoles(t *testing.T) {
	keys := []string{"note/a", "global/note/b", "draft/c", "notes/d", "global/draft/e", "state/f"}
	madeUp := []system.Note{{Key: "system/knowledge", Value: "note/ draft/"}, {Key: "system/hooks", Value: "sw/"}}
	for _, c := range []struct {
		name string
		in   relIn
		want relOut
	}{
		{"no notes: no shelf is watched, the switch under the default hooks prefix", relIn{Keys: keys, Notes: map[string]string{"hook/rel": "on"}},
			relOut{KeyOn: "hook/rel", On: true}},
		{"made-up shelves and hooks prefix, the switch on", relIn{System: madeUp, Keys: keys, Notes: map[string]string{"sw/rel": " ON "}, Near: []string{"global/note/x", "draft/y"}},
			relOut{Watched: []string{"note/a", "global/note/b", "draft/c", "global/draft/e"}, KeyOn: "sw/rel", On: true,
				Line: "note/a near: global/note/x draft/y - link what applies", LineNone: "note/a near: none under note/ draft/"}},
		{"made-up roles, the switch off", relIn{System: madeUp, Keys: []string{"note/a"}, Notes: map[string]string{"sw/rel": "off", "hook/rel": "on"}},
			relOut{Watched: []string{"note/a"}, KeyOn: "sw/rel", Line: "note/a near: none under note/ draft/", LineNone: "note/a near: none under note/ draft/"}},
		{"made-up roles, the switch absent or empty", relIn{System: madeUp, Notes: map[string]string{"sw/rel": " "}},
			relOut{KeyOn: "sw/rel"}},
		{"made-up roles, another word", relIn{System: madeUp, Notes: map[string]string{"sw/rel": "maybe"}},
			relOut{KeyOn: "sw/rel", Bad: []string{"sw/rel"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := relOf(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}
