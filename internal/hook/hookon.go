// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"strings"
	"time"
)

// EventHookOn is a hook note that acted: tool = <event>/<name>, input = "<action> key=<hash> count=<n>", and for a rag
// (action rag or miss) " found=<keys said>".
const EventHookOn = "HookOn"

// onOut is what the hook notes answer one event: a text for its context, a refusal (PreToolUse), and the notes that do
// not read, for the prompt to name.
type onOut struct {
	Context, Deny string
	Bad           []string
}

// hookOn answers the hook notes of one event (docs/hooks.md, "Hook notes"). kvs is the event's own read when it read
// hook/on/ already (read true: PreToolUse's one read); else hook/on/ is read here, once. With no note of the event on it
// reads nothing more and answers nothing. A read or a write that fails is returned for the log and the call passes.
func (d Deps) hookOn(ctx context.Context, in Input, kvs []store.KV, read bool) (onOut, error) {
	event := hookon.Events[in.Event]
	if event == "" || in.IsInterrupt { // an interrupt is the person's stop, not the call's failure: no note sees it
		return onOut{}, nil
	}
	if !read {
		var err error
		if kvs, err = d.kv(ctx, in, hookon.Prefix); err != nil {
			return onOut{}, err
		}
	}
	p := hookon.Parse(hookon.ParseIn{KVs: kvs})
	out := onOut{Bad: p.Bad}
	var notes []hookon.Note
	for _, n := range p.Notes {
		if n.Event == event {
			notes = append(notes, n)
		}
	}
	if len(notes) == 0 {
		return out, nil
	}
	var errs []error
	m := hookon.MatchIn{Event: event, Tool: in.ToolName, Input: in.ToolInput, Prompt: in.Prompt, Session: in.SessionID, Notes: notes}
	switch in.Event {
	case "PostToolUse":
		m.Result = text(in.ToolResponse)
	case "PostToolUseFailure":
		m.Result, m.Failed = in.Error, true
	case "Stop", "SubagentStop":
		t, err := turnOf(in) // the turn's prompt is what in is matched against
		errs = append(errs, err)
		m.Prompt = t.Turn.Prompt
	}
	hits := hookon.Match(m)
	if len(hits.Hits) == 0 {
		return out, errors.Join(errs...)
	}
	project := d.project(in)
	if len(hits.Resets) > 0 { // a reset of a counter at 0 (or absent) writes nothing and logs nothing: most calls succeed
		s, err := d.Store.KVSum(ctx, store.KVSumIn{Project: project, Paths: hits.Resets})
		if err != nil {
			return out, errors.Join(append(errs, fmt.Errorf("hook notes: counts not read, the call passes: %w", err))...)
		}
		idle := func(k string) bool { return s.Sums[k].Total == 0 }
		hits.Resets = slices.DeleteFunc(hits.Resets, idle)
		hits.Keys = slices.DeleteFunc(hits.Keys, func(k string) bool {
			return idle(k) && !slices.ContainsFunc(hits.Hits, func(h hookon.Hit) bool { return h.Key == k && h.Note.Action != "reset" })
		})
		hits.Hits = slices.DeleteFunc(hits.Hits, func(h hookon.Hit) bool { return h.Note.Action == "reset" && idle(h.Key) })
		if len(hits.Hits) == 0 {
			return out, errors.Join(errs...)
		}
	}
	if len(hits.Moves)+len(hits.Resets) > 0 {
		var set map[string]string
		for _, k := range hits.Resets {
			if set == nil {
				set = map[string]string{}
			}
			set[k] = "0"
		}
		if _, err := d.Store.KVWriteOut(ctx, store.KVPlan{Project: project, Inc: hits.Moves, Set: set}); err != nil {
			return out, errors.Join(append(errs, fmt.Errorf("hook notes: counters not written, the call passes: %w", err))...)
		}
	}
	counts := map[string]int64{}
	if len(hits.Keys) > 0 {
		s, err := d.Store.KVSum(ctx, store.KVSumIn{Project: project, Paths: hits.Keys})
		if err != nil {
			return out, errors.Join(append(errs, fmt.Errorf("hook notes: counts not read, the call passes: %w", err))...)
		}
		for k, v := range s.Sums {
			counts[k] = v.Total
		}
	}
	act := hookon.ActIn{Hits: hits.Hits, Counts: counts, ToolUseID: in.ToolUseID}
	if slices.ContainsFunc(hits.Hits, func(h hookon.Hit) bool { return h.Note.Action == "deny" }) {
		t, err := turnOf(in) // a deny passes after a recall in the actor's turn
		errs = append(errs, err)
		act.Turn, act.HasTurn = t.Turn, t.OK
	}
	found, ferrs := d.ragFind(ctx, project, hits.Hits, counts)
	act.Found, errs = found, append(errs, ferrs...)
	a := hookon.Act(act)
	for _, f := range a.Fired {
		input := fmt.Sprintf("%s key=%s count=%d", f.Action, f.Hash, f.Count)
		if k, ok := a.Found[f.Name]; ok {
			input += fmt.Sprintf(" found=%d", k)
		}
		errs = append(errs, d.record(ctx, store.Event{Time: d.Now(), Event: EventHookOn, Session: in.SessionID, Cwd: in.Cwd,
			Tool: f.Event + "/" + f.Name, Input: input}))
	}
	out.Context, out.Deny = a.Context, a.Deny
	return out, errors.Join(errs...)
}

// ragLimit is how many notes each search of a rag reads (a word search per prefix, the meaning search once).
const ragLimit = 30

// ragFind searches memory for each rag hit whose count holds, by the note's name: by words in the store always (scored
// by hookon.WordScore, never bm25), by meaning through Recall when it answers within recallBudget (its cosine). A search
// that fails is returned for the log and that part is empty; the call passes. A rag none of whose searches answered is
// left out of the map: it says nothing, not its miss.
func (d Deps) ragFind(ctx context.Context, project string, hits []hookon.Hit, counts map[string]int64) (map[string][]hookon.Found, []error) {
	var found map[string][]hookon.Found
	var errs []error
	for _, h := range hits {
		if h.Note.Action != "rag" || !h.Acts(counts) {
			continue
		}
		var fs []hookon.Found
		answered := false
		prefixes := h.Note.Rag
		if len(prefixes) == 0 {
			prefixes = []string{""}
		}
		for _, p := range prefixes {
			kvs, err := d.Store.KVFind(ctx, store.KVFindIn{Project: project, Query: h.Query, Prefix: p, Limit: ragLimit})
			if err != nil {
				errs = append(errs, fmt.Errorf("hook notes: rag %s: words not searched under %q, the call passes: %w", h.Note.Name, p, err))
				continue
			}
			answered = true
			for _, k := range kvs {
				fs = append(fs, hookon.Found{Key: k.Key, Score: hookon.WordScore(h.Query, k.Key, k.Value)})
			}
		}
		if d.Recall != nil && strings.TrimSpace(h.Query) != "" {
			rctx, cancel := context.WithTimeout(ctx, recallBudget)
			start := time.Now()
			ks, err := d.Recall(rctx, project, h.Query, ragLimit)
			cancel()
			if err != nil {
				errs = append(errs, fmt.Errorf("hook notes: rag %s: meaning search skipped after %d ms, the call passes: %w", h.Note.Name, time.Since(start).Milliseconds(), err))
			} else {
				answered = true
				for _, k := range ks {
					fs = append(fs, hookon.Found{Key: k.Key, Score: float64(k.Score)})
				}
			}
		}
		if !answered {
			continue
		}
		if found == nil {
			found = map[string][]hookon.Found{}
		}
		found[h.Note.Name] = fs
	}
	return found, errs
}
