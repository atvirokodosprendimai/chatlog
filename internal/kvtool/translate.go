// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvtool

import (
	"github.com/atvirokodosprendimai/chatlog/internal/kvtool/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// The store and the roles are not pure, so the domain never sees them: these funcs map them into its In values and
// its Out values back. domain.Link has the fields and tags of store.Link, so a Link converts as it is.

func linksIn(ls []store.Link) []domain.Link {
	if len(ls) == 0 {
		return nil
	}
	out := make([]domain.Link, len(ls))
	for i, l := range ls {
		out[i] = domain.Link(l)
	}
	return out
}

func linksOut(ls []domain.Link) []store.Link {
	if len(ls) == 0 {
		return nil
	}
	out := make([]store.Link, len(ls))
	for i, l := range ls {
		out[i] = store.Link(l)
	}
	return out
}

func notesIn(ns []store.KV) []domain.Note {
	out := make([]domain.Note, len(ns))
	for i, n := range ns {
		out[i] = domain.Note{Key: n.Key, Value: n.Value, Time: n.Time}
	}
	return out
}

func edgesIn(m map[string][]store.Edge) map[string][]domain.Edge {
	out := make(map[string][]domain.Edge, len(m))
	for k, es := range m {
		for _, e := range es {
			out[k] = append(out[k], domain.Edge{S: e.S, P: e.P, O: e.O, OProject: e.OProject})
		}
	}
	return out
}

// chunkIn is the edges one KVEdges call gave for keys.
func chunkIn(keys []string, out, in map[string][]store.Edge) domain.EdgesIn {
	return domain.EdgesIn{Keys: keys, Out: edgesIn(out), In: edgesIn(in)}
}

// findIn maps the notes, the aliases, the linked pairs and the roles Find reads into the domain In.
func findIn(in FindIn) domain.FindIn {
	return domain.FindIn{
		Notes:          notesIn(in.Notes),
		Aliases:        in.Aliases,
		Linked:         in.Linked,
		Never:          NeverLinked(in.Roles),
		Suffix:         in.Roles.Pattern("stem_suffix"),
		RepeatWord:     in.Roles.Word("repeat_word"),
		SupersededWord: in.Roles.Word("superseded_word"),
		GlobalPrefix:   store.GlobalPrefix,
		SupersedesPred: store.KVSupersedes,
		PointerMax:     store.KVObjectMax,
	}
}

func findOut(o domain.FindOut) FindOut {
	out := FindOut{Keys: o.Keys, Supersedes: o.Supersedes, DecidedBy: o.DecidedBy, SeeAlso: o.SeeAlso, ByRule: o.ByRule, Already: o.Already}
	for _, f := range o.Links {
		out.Links = append(out.Links, Found{Link: store.Link(f.Link), Rule: f.Rule})
	}
	return out
}

func foundIn(fs []Found) []domain.Found {
	out := make([]domain.Found, len(fs))
	for i, f := range fs {
		out[i] = domain.Found{Link: domain.Link(f.Link), Rule: f.Rule}
	}
	return out
}

// dangleRoles is a domain DangleIn with what the roles and the store say; the caller sets Live and Edges.
func dangleRoles(r system.Roles) domain.DangleIn {
	return domain.DangleIn{Never: NeverLinked(r), Suffix: r.Pattern("stem_suffix"), GlobalPrefix: store.GlobalPrefix, KeyShape: store.KVKeyShape}
}

func fixesOut(fs []domain.DanglingFix) []DanglingFix {
	var out []DanglingFix
	for _, f := range fs {
		out = append(out, DanglingFix{Link: store.Link(f.Link), Fix: f.Fix, New: store.Link(f.New), Why: f.Why})
	}
	return out
}

func sweepNotesIn(ns []store.KV) []domain.SweepNote {
	out := make([]domain.SweepNote, len(ns))
	for i, n := range ns {
		out[i] = domain.SweepNote{Key: n.Key, Project: n.Project, Stale: n.Stale, Time: n.Time}
	}
	return out
}
