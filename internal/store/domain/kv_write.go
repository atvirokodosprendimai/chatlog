// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// KvPlanIn is one write as the caller made it, after its project resolved (one project, never "*"). LockRoot is the key
// root of the lock notes (a lock note never goes stale); Now is the moment expiries count from.
type KvPlanIn struct {
	Project                     string
	Set, Expires, IfValue, Body map[string]string
	Del, IfAbsent               []string
	Inc                         map[string]int64
	LockRoot                    string
	Now                         time.Time
}

// KvPlanOut is the verdict on a write. With Reasons empty the write may go on: Keys are the set keys sorted, Warnings the
// soft ones (a value over KvSoft), Expires the stamp of each set key that has one. With Reasons the write is refused,
// whole: each reason is one refusal text; Prefix, when set, is "<prefix>: " in front of the refusal (inc, if_absent,
// if_value); Joined says the reasons are two refusals of one key joined (key and value both wrong).
type KvPlanOut struct {
	Keys     []string
	Warnings []string
	Expires  map[string]string
	Reasons  []string
	Prefix   string
	Joined   bool
}

// KvPlanCheck checks every entry of a write before any of it is written. The order of the checks is the order of the
// refusals: set keys and values, a key set under two spellings, deletes, counters, bodies, expiries, if_absent, if_value.
// Where the caller gave a map, its keys are checked in sorted order.
func KvPlanCheck(in KvPlanIn) KvPlanOut {
	refused := func(prefix string, reasons ...string) KvPlanOut {
		return KvPlanOut{Reasons: reasons, Prefix: prefix}
	}
	stored := func(k string) string { return KvScope(KvScopeIn{Project: in.Project, Key: k}).Stored }
	keys := slices.Sorted(maps.Keys(in.Set))
	var warn []string
	for _, k := range keys {
		var rs []string
		if r := keyReason(stored(k)); r != "" {
			rs = append(rs, r)
		}
		if r := valueReason(k, in.Set[k]); r != "" {
			rs = append(rs, r)
		}
		if len(rs) > 0 {
			return KvPlanOut{Reasons: rs, Joined: true}
		}
		if n := len(in.Set[k]); n > KvSoft {
			warn = append(warn, fmt.Sprintf("%s: %d bytes, over %d: split it, or point to where it lies", k, n, KvSoft))
		}
	}
	setScopes := map[string]bool{} // where each set key lands: the same key set and deleted under two spellings is still both
	for _, k := range keys {
		if setScopes[scopeKey(in.Project, k)] {
			return refused("", fmt.Sprintf("key %q: the same note as another key of set (one spelling with global/, one without); name it once", k))
		}
		setScopes[scopeKey(in.Project, k)] = true
	}
	delScopes := map[string]bool{}
	for _, k := range in.Del {
		if r := keyReason(stored(k)); r != "" {
			return refused("", r)
		}
		if setScopes[scopeKey(in.Project, k)] {
			return refused("", fmt.Sprintf("key %q: both set and deleted", k))
		}
		delScopes[scopeKey(in.Project, k)] = true
	}
	for _, k := range slices.Sorted(maps.Keys(in.Inc)) {
		if r := keyReason(stored(k)); r != "" {
			return refused("inc", r)
		}
		if in.Inc[k] == 0 {
			return refused("", fmt.Sprintf("inc %q: a delta of 0 changes nothing", k))
		}
		if setScopes[scopeKey(in.Project, k)] || delScopes[scopeKey(in.Project, k)] {
			return refused("", fmt.Sprintf("key %q: both counted (inc or dec) and set or deleted; a reset is a set", k))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(in.Body)) {
		b := in.Body[k]
		if _, ok := in.Set[k]; !ok {
			return refused("", fmt.Sprintf("body.%s: the key is not in set; a body goes with a head (the set value, what a reader and the search see)", k))
		}
		switch {
		case b == "": // an explicit drop: the key keeps its head and loses its body
		case len(b) > KvBodyMax:
			return refused("", fmt.Sprintf("body.%s: %d bytes, over %d: keep the rest where it lies and point to it", k, len(b), KvBodyMax))
		case !utf8.ValidString(b) || strings.ContainsRune(b, 0):
			return refused("", fmt.Sprintf("body.%s: not valid text (UTF-8, no NUL)", k))
		}
	}
	exp := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(in.Expires)) {
		if _, ok := in.Set[k]; !ok {
			return refused("", fmt.Sprintf("expires.%s: the key is not in set", k))
		}
		if strings.HasPrefix(stored(k), in.LockRoot+"/") {
			return refused("", fmt.Sprintf("expires.%s: a lock note never goes stale (docs/kv-lock.md); remove it with chatlog kv unlock", k))
		}
		e := KvExpiry(KvExpiryIn{Key: k, V: in.Expires[k], Now: in.Now})
		if e.Reason != "" {
			return refused("", e.Reason)
		}
		exp[k] = e.Stamp
	}
	for _, k := range in.IfAbsent {
		if r := keyReason(stored(k)); r != "" {
			return refused("if_absent", r)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(in.IfValue)) {
		if r := keyReason(stored(k)); r != "" {
			return refused("if_value", r)
		}
		if in.IfValue[k] == "" {
			return refused("", fmt.Sprintf("if_value.%s: the expected value is empty; a key that must not exist goes in if_absent", k))
		}
	}
	return KvPlanOut{Keys: keys, Warnings: warn, Expires: exp}
}

// KvHeld is a key's last row in one scope as a refusal names it: whether there is one, whether it is live (not a delete),
// its value, when it was written and in which project (At and Whose are ready to print).
type KvHeld struct {
	Found, Live      bool
	Value, At, Whose string
}

// By says when and in which project the row was written ("deleted", for a delete).
func (r KvHeld) By(verb string) string {
	return fmt.Sprintf("%s %s in project %s", verb, r.At, r.Whose)
}

// KvCondIn is the conditions of a write and the last row of each key they name, as the write's own transaction sees it.
type KvCondIn struct {
	IfAbsent []string
	IfValue  map[string]string
	Held     map[string]KvHeld
}

// KvCondOut names every key whose condition fails, in the order checked: if_absent keys sorted, then if_value keys sorted.
// Empty means every condition holds.
type KvCondOut struct{ Fails []string }

// KvConditions judges IfAbsent (no live value) and IfValue (exactly that live value) against the rows read.
func KvConditions(in KvCondIn) KvCondOut {
	var out KvCondOut
	for _, k := range slices.Sorted(slices.Values(in.IfAbsent)) {
		r := in.Held[k]
		if r.Live {
			out.Fails = append(out.Fails, fmt.Sprintf("if_absent %q: exists, value %q, %s", k, r.Value, r.By("written")))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(in.IfValue)) {
		r, want := in.Held[k], in.IfValue[k]
		switch {
		case !r.Found:
			out.Fails = append(out.Fails, fmt.Sprintf("if_value %q: expected %q, but the key was never written", k, want))
		case !r.Live:
			out.Fails = append(out.Fails, fmt.Sprintf("if_value %q: expected %q, but the key was %s", k, want, r.By("deleted")))
		case r.Value != want:
			out.Fails = append(out.Fails, fmt.Sprintf("if_value %q: expected %q, current value %q, %s", k, want, r.Value, r.By("written")))
		}
	}
	return out
}

// KvNewProjectIn is what a write knows about its project: the project as the caller wrote it (IsWord: a plain word, no
// alias, sha, path or key form), whether anything knew it before this write's transaction, and whether the write puts at
// least one row in it (not only global/ keys).
type KvNewProjectIn struct {
	Name        string
	IsWord      bool
	KnownBefore bool
	Lands       bool
}

// KvNewProjectOut is the warning, "" for none.
type KvNewProjectOut struct{ Warning string }

// KvNewProject warns when a plain word that nothing knew becomes a project by this write: an alias, a sha, a short sha,
// a path or a path: key never warns (their forms say what they are), nor a write that lands nothing there.
func KvNewProject(in KvNewProjectIn) KvNewProjectOut {
	if !in.IsWord || in.KnownBefore || !in.Lands {
		return KvNewProjectOut{}
	}
	return KvNewProjectOut{Warning: fmt.Sprintf("new project %s: no alias, key or path knew it; created as this caller's own (chatlog project ls)", in.Name)}
}

// KvLandsIn is a write's keys: set, deleted and counted, as the caller wrote them, into the resolved Project.
type KvLandsIn struct {
	Project string
	Set     []string
	Del     []string
	Inc     []string
}

// KvLandsOut says whether the write puts a row in the project itself.
type KvLandsOut struct{ Lands bool }

// KvLands says whether a write puts a row in the project itself: a set, del or inc key not under global/.
func KvLands(in KvLandsIn) KvLandsOut {
	for _, k := range slices.Concat(in.Set, in.Del, in.Inc) {
		if KvScope(KvScopeIn{Project: in.Project, Key: k}).Col != "" {
			return KvLandsOut{Lands: true}
		}
	}
	return KvLandsOut{}
}

// KvShadowKey is one set key as the write found it in its transaction.
type KvShadowKey struct {
	Key        string // as the caller wrote it
	Stored     string // as stored: without global/
	Project    bool   // it lands in a project scope, not the global one
	OwnLive    bool   // the project held a live value of its own under it before this write
	GlobalLive bool   // the global notes hold a live value under it
}

// KvShadowIn is the set keys of one write.
type KvShadowIn struct{ Keys []KvShadowKey }

// KvShadowOut is one warning per key that starts hiding a live global note, in the order of In.
type KvShadowOut struct{ Warnings []string }

// KvShadow names each key whose write starts hiding a live global note: in a project scope, no live value of its own
// before, a live global one. A legal override, so the write goes on; this only says so.
func KvShadow(in KvShadowIn) KvShadowOut {
	var out KvShadowOut
	for _, k := range in.Keys {
		if !k.Project || k.OwnLive || !k.GlobalLive {
			continue
		}
		g := KvGlobalPrefix + k.Stored
		out.Warnings = append(out.Warnings, fmt.Sprintf("%s: shadows %s (live global value); write %s to change the shared note, or keep this as a project override", k.Key, g, g))
	}
	return out
}
