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

// kvRelIn is one committed write the relations step looks at: the keys it changed and their values, in Project.
// Parent is the request's context: the step outlives a client gone (the write is committed) but not its own bound.
type kvRelIn struct {
	Parent     context.Context
	Svc        *search.Service
	Project    string
	Changed    []store.KVChanged
	Set        map[string]string
	Classifier func(url, model string) rel.Classifier
	Timer      rel.Timer
}

// kvRelMaxKeys is how many watched keys of one write are judged.
const kvRelMaxKeys = 3

// kvRelations returns the lines that tell how each watched key of a write relates to its nearest notes (package rel),
// when the hook/rel note turns it on. A write that changed no watched key reads nothing. Any failure is a line, never an
// error; the whole step (nearest and classifier) ends within rel.Budget.
func kvRelations(in kvRelIn) []string {
	var keys []string
	for _, c := range in.Changed {
		if _, ok := in.Set[c.Key]; ok && rel.Watched(c.Key) { // an inc key is a counter, not a note to judge
			keys = append(keys, c.Key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	slices.Sort(keys)
	var skipped []string // past the cap: named in a line, never dropped in silence
	if len(keys) > kvRelMaxKeys {
		keys, skipped = keys[:kvRelMaxKeys], keys[kvRelMaxKeys:]
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(in.Parent), rel.Budget) // an OS wait: wall time is right here
	defer cancel()
	notes, err := in.Svc.Store.KVRead(ctx, in.Project, []string{rel.KeyOn, rel.KeyURL, rel.KeyModel}, []string{rel.KeyAsk}, time.Time{})
	if err != nil {
		return []string{"relations: notes not read: " + err.Error()}
	}
	byKey := map[string]string{}
	for _, n := range notes {
		byKey[n.Key] = n.Value
	}
	cfg := rel.ReadConfig(byKey)
	if len(cfg.Bad) > 0 {
		return []string{"relations: off, these notes do not read: " + strings.Join(cfg.Bad, ", ") + " (" + rel.KeyOn + ": on or off; " +
			rel.KeyURL + ": http(s)://host/v1; " + rel.KeyModel + ": a name; " + rel.KeyAsk + "<label>, label one of " + strings.Join(rel.Asked, " ") + ")"}
	}
	if !cfg.On {
		return nil
	}

	written := make([]search.KVNearNote, len(keys))
	for i, k := range keys {
		written[i] = search.KVNearNote{Key: k, Value: in.Set[k]}
	}
	near, err := in.Svc.KVNear(ctx, search.KVNearIn{Project: in.Project, Notes: written, Limit: rel.NearMax, Prefixes: rel.Shelves})
	if err != nil {
		return []string{"relations: nearest notes not read: " + err.Error()}
	}
	factory := in.Classifier
	if factory == nil {
		factory = func(url, model string) rel.Classifier { return rel.HTTP{URL: url, Model: model} }
	}
	classifier := factory(cfg.URL, cfg.Model)

	type judged struct {
		i     int
		lines []string
	}
	done := make(chan judged, len(keys)) // buffered for every key: a judge never blocks on its send
	asked := 0
	byIndex := make([][]string, len(keys))
	for i, k := range keys {
		hits := near.Near[k]
		if len(hits) == 0 { // said, so an empty answer never reads as a step that did not run
			byIndex[i] = []string{k + ": no note near it under " + strings.Join(rel.Shelves, " ")}
			continue
		}
		old := make([]rel.Note, len(hits))
		for j, h := range hits {
			old[j] = rel.Note{Key: h.Key, Value: h.Value, Score: h.Score}
		}
		asked++
		go func() {
			out := rel.Judge(ctx, rel.JudgeIn{New: rel.Note{Key: k, Value: in.Set[k]}, Near: old, Asks: cfg.Asks, Classifier: classifier, Timer: in.Timer})
			done <- judged{i: i, lines: rel.Lines(k, out)}
		}()
	}
	for range asked {
		j := <-done
		byIndex[j.i] = j.lines
	}
	var lines []string
	for _, l := range byIndex {
		lines = append(lines, l...)
	}
	if near.By == search.RankedByFTS {
		lines = append(lines, "relations: nearest by words, "+strings.Join(near.Why, "; "))
	}
	if len(skipped) > 0 {
		lines = append(lines, fmt.Sprintf("relations: not judged (at most %d keys a write): %s", kvRelMaxKeys, strings.Join(skipped, " ")))
	}
	return lines
}
