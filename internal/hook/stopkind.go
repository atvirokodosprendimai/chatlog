// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/stopkind"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// kind is the thin shell around the kind check T (docs/hooks.md, "kind"; internal/stopkind/stopkind_words.md): it reads
// the turn's calls (the transcript's turn, the port the deny path uses), the problem keys of the answer's blocks and the
// solutions of each key, and pipes them through stopkind.Judge. A turn that was not read, or links that cannot be, give
// nil and the error: the note then says nothing, never a block on a turn not read, nor on a transcript that lags the answer.
func (d Deps) kind(ctx context.Context, in Input, project, answer string) (*stopkind.Out, error) {
	if strings.TrimSpace(answer) == "" {
		return nil, nil // no answer, no blocks: nothing to judge, and no row for it
	}
	t, err := d.turnOf(in)
	if err != nil || !t.OK {
		return nil, err
	}
	if in.LastAssistantMessage != "" && kindLags(t.Answer, in.LastAssistantMessage) {
		// the transcript has not caught up with the answer: its calls are an older turn's, and a verdict on them would block
		// a turn that did its work
		return nil, fmt.Errorf("kind: the transcript lags the answer, nothing said")
	}
	var keys []string
	for _, b := range stopkind.Split(stopkind.SplitIn{Answer: answer}).Blocks {
		if b.Kind == stopkind.Problem && b.Key != "" && !slices.Contains(keys, b.Key) {
			keys = append(keys, b.Key)
		}
	}
	sols, err := d.kindSolutions(ctx, project, keys)
	if sols == nil && err != nil {
		return nil, err // the links were not read: no solution is known, and a problem would be judged as open
	}
	// A read of the heads or the link counts that failed leaves the solutions found, said without them (err is then the
	// log's): the findings that need no memory (a block with no kind, a solution's links and proof) still stand, and a
	// missing head only weakens the rank.
	out := stopkind.Judge(stopkind.In{Answer: answer, Calls: kindCalls(t.Turn.Uses), Solutions: sols})
	return &out, err
}

// kindLags is whether the transcript's answer is not the answer of the stop: it lags when it is empty or is not in the
// stop's last message, both with every run of whitespace collapsed to one space and trimmed. The same text split in
// parts (the transcript joins a turn's text entries with a line break) or set with other whitespace is not lagging; an
// older, different answer is.
func kindLags(transcript, message string) bool {
	collapse := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	t := collapse(transcript)
	return t == "" || !strings.Contains(collapse(message), t)
}

// kindCalls is the turn's calls as the kind check reads them: a kv_read's keys, a kv_write's set and del keys, a
// kv_link's added links; any other call, or an input that does not parse, only by its tool name. A tool is a kv tool by
// the suffix _kv_read, _kv_write or _kv_link, whatever the server's name (mcp__chatlog__kv_read, chatlog_kv_read).
func kindCalls(uses []know.Use) []stopkind.Call {
	out := make([]stopkind.Call, len(uses))
	for i, u := range uses {
		c := stopkind.Call{Tool: u.Name}
		switch {
		case strings.HasSuffix(u.Name, "_kv_read"):
			var v struct {
				Keys []string `json:"keys"`
			}
			if json.Unmarshal(u.Input, &v) == nil {
				c.Read = v.Keys
			}
		case strings.HasSuffix(u.Name, "_kv_write"):
			// set and del are decoded apart: one that does not parse leaves the keys of the other
			var v struct {
				Set json.RawMessage `json:"set"`
				Del json.RawMessage `json:"del"`
			}
			if json.Unmarshal(u.Input, &v) == nil {
				var set map[string]json.RawMessage
				if json.Unmarshal(v.Set, &set) == nil {
					c.Wrote = slices.Sorted(maps.Keys(set))
				}
				var del []string
				if json.Unmarshal(v.Del, &del) == nil {
					c.Wrote = append(c.Wrote, del...)
				}
			}
		case strings.HasSuffix(u.Name, "_kv_link"):
			var v struct {
				Add []struct {
					S string `json:"s"`
					P string `json:"p"`
					O string `json:"o"`
				} `json:"add"`
			}
			if json.Unmarshal(u.Input, &v) == nil {
				for _, l := range v.Add {
					c.Links = append(c.Links, stopkind.Link{S: l.S, P: l.P, O: l.O})
				}
			}
		}
		out[i] = c
	}
	return out
}

// kindMaxSolutions is how many solutions of one problem key kindSolutions reads. The bound is applied before the
// ranking, and the ranking needs every solution a key has (the best, a proven or the newest, can be any of them), so
// the bound is generous: 100 bounds a key with hundreds of links without making every Stop read them. It bounds rows,
// not calls: the edges of the keys, the heads of the solutions and their link counts are each read in one batched call
// per scope.
const kindMaxSolutions = 100

// kindSolutions is the known solutions of each key, by the key: the solved_by (fixed_by) edges out of it (the solution is
// the object, said O@label when the edge names a project) and into it (the solution is the subject), each solution once,
// with its note's head (first line), time (unix seconds) and link count (edges out and in). The kind check reads both
// directions, unlike a rag (ragSolved: out only): a solution is as often written backwards, from the solution to the
// problem, and a problem with a known solution must not be answered as open. A links read that fails returns nil and the
// error; a notes or link counts read that fails returns the solutions found, without those heads or counts, with the error.
func (d Deps) kindSolutions(ctx context.Context, project string, keys []string) (map[string][]stopkind.Sol, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	where, out, in, err := d.solEdges(ctx, project, keys, nil)
	if err != nil {
		return nil, fmt.Errorf("kind: links not read, nothing said: %w", err)
	}
	refs := map[string][]solRef{}
	for _, k := range keys {
		var ts []solTarget
		for _, e := range out[where[k]] {
			if store.KVRelation(e.P) == store.KVSolvedBy {
				ts = append(ts, solTarget{name: e.O, project: e.OProject})
			}
		}
		for _, e := range in[where[k]] {
			if store.KVRelation(e.P) == store.KVSolvedBy {
				ts = append(ts, solTarget{name: e.S})
			}
		}
		refs[k] = solRefs(k, where[k], project, ts, kindMaxSolutions)
	}
	var errs []error
	notes, err := d.solNotes(ctx, refs) // the notes of the scopes that were read come back with the error
	if err != nil {
		errs = append(errs, fmt.Errorf("kind: solution heads not read, the solutions said without: %w", err))
	}
	links, err := d.solLinks(ctx, refs)
	if err != nil {
		errs = append(errs, fmt.Errorf("kind: solution link counts not read, the solutions ranked without: %w", err))
	}
	sols := map[string][]stopkind.Sol{}
	for k, rs := range refs {
		for _, s := range rs {
			n := notes[s.at]
			sol := stopkind.Sol{Key: s.said, Links: links[s.at]}
			sol.Head, _, _ = strings.Cut(n.Value, "\n")
			if !n.Time.IsZero() {
				sol.Time = n.Time.Unix()
			}
			sols[k] = append(sols[k], sol)
		}
	}
	return sols, errors.Join(errs...)
}

// solLinks is how many edges, out and in, each solution has, by where it is read.
func (d Deps) solLinks(ctx context.Context, sols map[string][]solRef) (map[ragAt]int, error) {
	names := map[string][]string{}
	for _, rs := range sols {
		for _, s := range rs {
			names[s.at.scope] = append(names[s.at.scope], s.at.key)
		}
	}
	n := map[ragAt]int{}
	for _, scope := range slices.Sorted(maps.Keys(names)) {
		keys := slices.Compact(slices.Sorted(slices.Values(names[scope])))
		out, in, err := d.Store.KVEdges(ctx, scope, keys, time.Time{})
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			n[ragAt{scope, k}] = len(out[k]) + len(in[k])
		}
	}
	return n, nil
}
