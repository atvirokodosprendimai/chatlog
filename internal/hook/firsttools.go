// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// firstTools is the first-use help of one PreToolUse call (internal/hookon/firsttools_words.md): with the registry
// prefix set and a Bash call, it reads the registry and the counts of the tools the call uses (one sum read, before any
// write of its own), writes the counter moves in one write, records a HookOn row per tool moved, and returns the runs
// for the caller to make on its own host (internal/helprun): the server never starts a program. denied: another note
// or a gate refused the call, which then counts nothing. A read or a write that fails is returned for the log and no
// run is returned.
func (d Deps) firstTools(ctx context.Context, in Input, denied bool) ([]hookon.Run, error) {
	var st firstStore = d.Store
	if d.firstStore != nil {
		st = d.firstStore
	}
	return d.firstToolsWith(ctx, st, in, denied)
}

// firstStore is what the first-use help reads and writes: the store, or a test's that fails a step.
type firstStore interface {
	KVReadFull(ctx context.Context, project string, keys, prefixes []string, at time.Time, withDeleted, full bool) ([]store.KV, error)
	KVSum(ctx context.Context, in store.KVSumIn) (store.KVSumOut, error)
	KVWriteOut(ctx context.Context, p store.KVPlan) (store.KVWriteResult, error)
}

// firstToolsWith is firstTools over the store st.
func (d Deps) firstToolsWith(ctx context.Context, st firstStore, in Input, denied bool) ([]hookon.Run, error) {
	if d.FirstTools == "" {
		return nil, nil
	}
	cmd := know.BashCommand(in.ToolName, in.ToolInput)
	if cmd == "" || in.SessionID == "" {
		return nil, nil
	}
	project := d.project(in)
	reg, err := st.KVReadFull(ctx, project, nil, []string{d.FirstTools}, time.Time{}, false, true)
	if err != nil {
		return nil, fmt.Errorf("first tools: registry not read: %w", err)
	}
	p := hookon.Plan(hookon.PlanIn{Registry: reg, Prefix: d.FirstTools, Command: cmd, Session: in.SessionID, Agent: in.AgentID})
	var errs []error
	if len(p.Bad) > 0 {
		errs = append(errs, fmt.Errorf("first tools: notes skipped: %s", strings.Join(p.Bad, "; ")))
	}
	if len(p.Uses) == 0 {
		return nil, errors.Join(errs...)
	}
	s, err := st.KVSum(ctx, store.KVSumIn{Project: project, Paths: p.Keys})
	if err != nil {
		return nil, errors.Join(append(errs, fmt.Errorf("first tools: counts not read, nothing run: %w", err))...)
	}
	counts := map[string]int64{}
	for k, v := range s.Sums {
		counts[k] = v.Total
	}
	dc := hookon.Decide(hookon.DecideIn{Plan: p, Counts: counts, Denied: denied})
	if len(dc.Moves) > 0 {
		if _, err := st.KVWriteOut(ctx, store.KVPlan{Project: project, Inc: dc.Moves}); err != nil {
			return nil, errors.Join(append(errs, fmt.Errorf("first tools: counters not written, nothing run: %w", err))...)
		}
	}
	for _, r := range dc.Rows {
		errs = append(errs, d.record(ctx, store.Event{Time: d.Now(), Event: EventHookOn, Session: in.SessionID, Cwd: in.Cwd, Tool: r.Tool, Input: r.Input}))
	}
	return dc.Runs, errors.Join(errs...)
}
