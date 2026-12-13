// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/rel"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// kvNearIn is one committed write the near step looks at: the keys it changed and their values, in Project. Parent is
// the request's context: the step outlives a client gone (the write is committed) but not its own bound.
type kvNearIn struct {
	Parent  context.Context
	Svc     *search.Service
	Project string
	Changed []store.KVChanged
	Set     map[string]string
}

// kvNearMaxKeys is how many watched keys of one write are looked up.
const kvNearMaxKeys = 3

// kvNear returns the lines that name each watched key's nearest notes (package rel; internal/rel/rel_words.md, the step
// line by line), when the switch note (the hooks prefix + rel) turns it on; the watched keys are under the role
// knowledge. A write that changed no watched key reads no note. Any failure is a line, never an error; the note read and
// the nearest lookup end within rel.Budget.
func kvNear(in kvNearIn) []string {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(in.Parent), rel.Budget) // an OS wait: wall time is right here
	defer cancel()
	roles, err := in.Svc.Store.Roles(ctx)
	if err != nil {
		return []string{"near: the roles not read: " + err.Error()}
	}
	var keys []string
	for _, c := range in.Changed {
		if _, ok := in.Set[c.Key]; ok && rel.Watched(roles, c.Key) { // an inc key is a counter, not a note
			keys = append(keys, c.Key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	slices.Sort(keys)
	var skipped []string // past the cap: named in a line, never dropped in silence
	if len(keys) > kvNearMaxKeys {
		keys, skipped = keys[:kvNearMaxKeys], keys[kvNearMaxKeys:]
	}

	notes, err := in.Svc.Store.KVRead(ctx, in.Project, []string{rel.KeyOn(roles)}, nil, time.Time{})
	if err != nil {
		return []string{"near: the " + rel.KeyOn(roles) + " note not read: " + err.Error()}
	}
	byKey := map[string]string{}
	for _, n := range notes {
		byKey[n.Key] = n.Value
	}
	cfg := rel.ReadConfig(roles, byKey)
	if len(cfg.Bad) > 0 {
		return []string{"near: off, " + strings.Join(cfg.Bad, ", ") + " (on or off) does not read"}
	}
	if !cfg.On {
		return nil
	}

	written := make([]search.KVNearNote, len(keys))
	for i, k := range keys {
		written[i] = search.KVNearNote{Key: k, Value: in.Set[k]}
	}
	near, err := in.Svc.KVNear(ctx, search.KVNearIn{Project: in.Project, Notes: written, Limit: rel.NearMax, Prefixes: rel.Shelves(roles)})
	if err != nil {
		return []string{"near: nearest notes not read: " + err.Error()}
	}
	var lines []string
	for _, k := range keys {
		var ks []string
		for _, h := range near.Near[k] {
			ks = append(ks, h.Key)
		}
		lines = append(lines, rel.Line(roles, k, ks))
	}
	if near.By == search.RankedByFTS {
		lines = append(lines, "near: by words, "+strings.Join(near.Why, "; "))
	}
	if len(skipped) > 0 {
		lines = append(lines, fmt.Sprintf("near: not looked up (at most %d keys a write): %s", kvNearMaxKeys, strings.Join(skipped, " ")))
	}
	return lines
}
