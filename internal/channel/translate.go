// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/channel/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/knowpush"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The roles, knowpush and the store are not pure, so the domain never sees them: these funcs map them into its In values.

// translateIn maps the session's filter (with its roles and follow lines) and what knowpush and the store say into the
// words the pure T decides from.
func translateIn(in TranslateIn) domain.TranslateIn {
	f := in.Filter
	return domain.TranslateIn{
		Line:            in.Line,
		Filter:          domain.Filter{Projects: f.Projects, Prefixes: f.Prefixes, Knowledge: f.Knowledge, Mode: f.Mode},
		KnowledgePrefix: knowpush.Prefix,
		GlobalPrefix:    store.GlobalPrefix,
		GlobalProject:   store.GlobalProject,
		Followed:        func(scope string) bool { return knowpush.Followed(f.Roles, f.Follows, scope) },
		KnowledgeLine:   func(key string) string { return knowpush.Line(key, "") },
		OwnNode:         func(scope string) bool { return ownNode(f.Roles, f.OwnFollows, scope) },
		Session:         f.Session,
		Coord:           in.Coord,
		Born:            in.Born,
	}
}

// ownNode is the domain's OwnNode over the scope role's prefix and the store's global prefix.
func ownNode(r system.Roles, follows []string, name string) bool {
	in := domain.OwnNodeIn{ScopePrefix: r.Prefix("scope"), GlobalPrefix: store.GlobalPrefix, Follows: follows, Name: name}
	return domain.OwnNode(in).Own
}

// windowNoteIn maps the roles' hooks prefix and the store's global prefix into the window note's In.
func windowNoteIn(r system.Roles) domain.WindowNoteIn {
	return domain.WindowNoteIn{GlobalPrefix: store.GlobalPrefix, HooksPrefix: r.Prefix("hooks")}
}

// parseWindow is the domain's ParseWindow over the note's name and the value read.
func parseWindow(note, v string) (time.Duration, string) {
	out := domain.ParseWindow(domain.ParseWindowIn{Note: note, Value: v})
	return out.Window, out.Warn
}
