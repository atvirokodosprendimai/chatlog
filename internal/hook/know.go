// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/hook/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// Events the knowledge pieces write beside the hooks' own rows, so `chatlog events` shows them.
const (
	EventSituation    = "Situation"    // a situation recognised at a tool call: tool = the tool, input = <situations><g>; a situation never seen is a candidate to drop
	EventSituationLib = "SituationLib" // a library printed in a session: input = the prefix its lines are under, so it is printed once
	EventSituationKey = "SituationKey" // a linked note printed whole in a session: input = know.KeyMark (key@hash of value and body), so it is printed once while its value stands
	EventCheck        = "Check"        // a turn's misses, input = the text; an empty input is the same cleared
)

// shelves are the key shapes the knowledge pieces read, from the roles this hook call read.
func (d Deps) shelves() know.Shelves { return know.Shelves{Roles: d.roles} }

// recallBudget is the longest a prompt waits for the notes' search, which needs the server's embedder. Past it the
// search is skipped and logged; the always-on notes and the situations are read from the file and never wait on it.
var recallBudget = 1500 * time.Millisecond

func (d Deps) kv(ctx context.Context, in Input, prefixes ...string) ([]store.KV, error) {
	return d.Store.KVRead(ctx, d.project(in), nil, prefixes, time.Time{})
}

// promptParts are what the knowledge pieces add to a prompt, in their order: notes, last turn's misses, context, recall.
// onBad are the hook notes that do not read (the prompt's own read of hook/on/), named with the other rules that do not.
func (d Deps) promptParts(ctx context.Context, in Input, onBad []string) (parts []string, errs []error) {
	h := d.Config.Hooks
	k := d.shelves()
	var kvs []store.KV
	if h.On(config.PieceNotes) || h.On(config.PiecePrompt) {
		var err error
		if kvs, err = d.kv(ctx, in, k.Prompt(), k.Sit(), k.Check(), gate.PrefixOf(d.roles)); err != nil {
			errs = append(errs, err)
		}
	}
	printed := map[string]bool{} // the owed situations the reminder prints whole
	if h.On(config.PiecePrompt) {
		owed, err := wake.OwedWith(ctx, d.Store, d.roles, kvs, in.SessionID) // a global done counts too: the merged read hides it behind a project's older one
		errs = append(errs, err)
		if len(owed) > 0 {
			parts = append(parts, wake.RemindersFor(d.roles, owed, wake.DumpDir(d.project(in))))
			for _, a := range owed[:min(len(owed), wake.MaxReminders)] {
				line, err := d.situation(ctx, in, kvs, a.Group)
				errs = append(errs, err)
				parts = append(parts, line)
				printed[a.Group] = true
			}
		}
	}
	if h.On(config.PieceNotes) {
		if t := k.Notes(kvs); t != "" {
			parts = append(parts, t)
		}
	}
	if h.On(config.PieceCheck) {
		missed, ok, err := d.Store.LastInput(ctx, in.SessionID, EventCheck)
		errs = append(errs, err)
		if ok && missed != "" {
			parts = append(parts, missed)
			errs = append(errs, d.record(ctx, store.Event{Time: d.Now(), Event: EventCheck, Session: in.SessionID, Cwd: in.Cwd})) // shown: cleared
		}
	}
	if h.On(config.PieceContext) && in.TranscriptPath != "" {
		used, err := know.Used(in.TranscriptPath)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
		if line := k.Meter(used, h.Window(), h.SleepShare()); line != "" {
			parts = append(parts, line)
		}
	}
	if h.On(config.PiecePrompt) {
		p, es := d.recall(ctx, in, kvs, printed, onBad)
		parts = append(parts, p...)
		errs = append(errs, es...)
	}
	return parts, errs
}

// recall is the notes found by the prompt's words, then the situations its words name. The search needs the embedder
// and so the server: when that does not answer in time it is skipped and logged, the situations stay.
func (d Deps) recall(ctx context.Context, in Input, kvs []store.KV, printed map[string]bool, onBad []string) (parts []string, errs []error) {
	k := d.shelves()
	if d.Recall != nil && know.WantRecall(in.Prompt) {
		rctx, cancel := context.WithTimeout(ctx, recallBudget)
		start := time.Now()
		hits, err := d.Recall(rctx, d.project(in), in.Prompt, 30)
		cancel()
		if err != nil {
			errs = append(errs, fmt.Errorf("prompt recall skipped after %d ms: %w", time.Since(start).Milliseconds(), err))
		} else if t := know.Recall(k.PickRecall(hits)); t != "" {
			parts = append(parts, t)
		}
	}
	words, badW := k.ParseWords(kvs)
	_, badS := k.ParseSigs(kvs)
	_, badC := k.ParseRules(kvs)
	_, badO := k.ParseOns(kvs)
	shown := map[string]bool{} // an object two situations name is printed once
	for _, g := range know.MatchWords(words, in.Prompt) {
		if printed[g] {
			continue // already printed whole with its reminder
		}
		line, err := d.situation(ctx, in, kvs, g)
		errs = append(errs, err)
		parts = append(parts, line)
		if obj := strings.TrimSpace(value(kvs, k.RecallKey(g))); obj != "" && !shown[obj] {
			shown[obj] = true
			t, err := d.linkedNotes(ctx, in, obj)
			errs = append(errs, err)
			if t != "" {
				parts = append(parts, t)
			}
		}
	}
	badG := gate.Parse(gate.ParseIn{KVs: kvs, Roles: d.roles}).Bad
	if line := domain.BadRules(domain.BadRulesIn{Bad: append(append(append(append(append(badW, badS...), badC...), badO...), badG...), onBad...)}).Line; line != "" {
		parts = append(parts, line)
	}
	return parts, errs
}

// situation is the line of one situation as a prompt prints it: its note and the keys linked to it.
func (d Deps) situation(ctx context.Context, in Input, kvs []store.KV, g string) (string, error) {
	k := d.shelves()
	linked, err := d.Store.KVLinkedTo(ctx, d.project(in), k.Sit()+g, time.Time{})
	return "situation " + k.Situation(g, value(kvs, k.Sit()+g), linked), err
}

// linkedNotes is what the notes linked to obj say, values and all, for a situation that names obj in <situations><g>/recall:
// what is known about the thing the prompt named arrives before the first act. "" when nothing is linked to it.
func (d Deps) linkedNotes(ctx context.Context, in Input, obj string) (string, error) {
	keys, err := d.Store.KVLinkedTo(ctx, d.project(in), obj, time.Time{})
	if err != nil || len(keys) == 0 {
		return "", err
	}
	c := domain.LinkedCap(domain.LinkedCapIn{Keys: keys, Obj: obj})
	keys, more := c.Keys, c.More
	rows, err := d.Store.KVRead(ctx, d.project(in), keys, nil, time.Time{})
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return know.Linked(obj, rows) + more, nil
}

// arm owes every event situation whose pattern fits the SessionStart source to the starting session: it writes
// <situations><g>/armed/<S> (S the session's segment), and each prompt of that session says so until
// <situations><g>/done/<S> is written later (docs/wake.md). A session of the project that did not start is never owed it.
func (d Deps) arm(ctx context.Context, in Input, now time.Time) error {
	k := d.shelves()
	kvs, err := d.kv(ctx, in, k.Sit())
	if err != nil {
		return err
	}
	ons, _ := k.ParseOns(kvs) // a bad one is reported at the next prompt
	set, expires := map[string]string{}, map[string]string{}
	for _, g := range know.MatchOns(ons, in.Source) {
		key := k.ArmedKey(g, in.SessionID)
		set[key] = know.ArmValue(in.Source, now)
		if know.SessionSeg(in.SessionID) != "" {
			expires[key] = know.SessionStateExpiry
		}
	}
	if len(set) == 0 {
		return nil
	}
	_, err = d.Store.KVWritePlan(ctx, store.KVPlan{Project: d.project(in), Set: set, Expires: expires})
	return err
}

func value(kvs []store.KV, key string) string {
	for _, e := range kvs {
		if e.Key == key {
			return e.Value
		}
	}
	return ""
}

// karma is a tool call that fits a situation's signature: the situation, its rules by key, a linked library whole, once a
// session, and the linked notes whole, each once a session while its value stands, said in the situation-call text. Each
// recognition is a row, so `chatlog events` can say which situations ever fire.
func (d Deps) karma(ctx context.Context, in Input, kvs []store.KV) (string, error) {
	k := d.shelves()
	sigs, _ := k.ParseSigs(kvs) // a bad one is reported at the next prompt, not at every call
	groups := know.MatchSigs(sigs, in.ToolName, know.ToolText(in.ToolName, in.ToolInput))
	if len(groups) == 0 {
		return "", nil
	}
	var out []string
	var errs []error
	var whole []string // the linked notes to print whole, once across the situations
	listed := map[string]bool{}
	for _, g := range groups {
		linked, err := d.Store.KVLinkedTo(ctx, d.project(in), k.Sit()+g, time.Time{})
		errs = append(errs, err)
		out = append(out, k.Situation(g, value(kvs, k.Sit()+g), linked))
		errs = append(errs, d.record(ctx, store.Event{Time: d.Now(), Event: EventSituation, Session: in.SessionID, Cwd: in.Cwd, Tool: in.ToolName, Input: k.Sit() + g}))
		for _, key := range linked {
			if k.ValueKey(key) && !listed[key] {
				listed[key] = true
				whole = append(whole, key)
			}
		}
		for _, lib := range k.Libs(linked) {
			if in.SessionID == "" {
				continue
			}
			seen, err := d.Store.HasEvent(ctx, in.SessionID, EventSituationLib, lib.Under)
			errs = append(errs, err)
			if seen {
				continue
			}
			rows, err := d.kv(ctx, in, lib.Under)
			errs = append(errs, err)
			if len(rows) == 0 {
				continue
			}
			out = append(out, k.LibText(lib, rows))
			errs = append(errs, d.record(ctx, store.Event{Time: d.Now(), Event: EventSituationLib, Session: in.SessionID, Cwd: in.Cwd, Input: lib.Under}))
		}
	}
	block, es := d.karmaWhole(ctx, in, whole)
	errs = append(errs, es...)
	if block != "" {
		out = append(out, block)
	}
	return k.SituationCall(out), errors.Join(errs...)
}

// karmaWhole reads the linked notes with their bodies, leaves out the ones this session already printed with the same
// value, and records the ones it prints; the cap's leftovers are not recorded, so they come at the next match. No session:
// nothing, the names stay in the rules: list (as a library).
func (d Deps) karmaWhole(ctx context.Context, in Input, keys []string) (string, []error) {
	if in.SessionID == "" || len(keys) == 0 {
		return "", nil
	}
	rows, err := d.Store.KVReadFull(ctx, d.project(in), keys, nil, time.Time{}, false, true)
	if err != nil {
		return "", []error{err}
	}
	var errs []error
	seen := map[string]bool{}
	for _, e := range rows {
		mark := know.KeyMark(e)
		ok, err := d.Store.HasEvent(ctx, in.SessionID, EventSituationKey, mark)
		errs = append(errs, err) // a failed read prints the note again: more context, never less
		seen[mark] = ok
	}
	v := d.shelves().LinkedValues(know.LinkedIn{Rows: rows, Seen: seen, Cap: d.Config.Hooks.Karma()})
	for _, mark := range v.Printed {
		errs = append(errs, d.record(ctx, store.Event{Time: d.Now(), Event: EventSituationKey, Session: in.SessionID, Cwd: in.Cwd, Input: mark}))
	}
	return v.Text, errs
}

// check audits the turn that just ended and stores what it missed, to be printed at the next prompt. It never blocks.
func (d Deps) check(ctx context.Context, in Input) error {
	if in.TranscriptPath == "" {
		return nil
	}
	got, err := know.TurnOf(know.TurnIn{Path: in.TranscriptPath, Machine: d.machine()})
	turn, ok := got.Turn, got.OK
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !ok) {
		return nil
	}
	if err != nil {
		return err
	}
	k := d.shelves()
	kvs, err := d.kv(ctx, in, k.Check())
	if err != nil {
		return err
	}
	rules, _ := k.ParseRules(kvs)
	missed := know.Missed(k.Audit(turn, rules))
	// the transcript's tail can still end in an earlier turn (an injected prompt is a meta entry the walk passes over):
	// the prompt this session's hook was given last says which turn just ended
	if p, ok, err := d.Store.LastInput(ctx, in.SessionID, "UserPromptSubmit"); err == nil && ok && rules.Skipped(p) {
		missed = ""
	}
	if missed == "" {
		// a miss not yet shown is superseded by this clean turn
		if prev, ok, err := d.Store.LastInput(ctx, in.SessionID, EventCheck); err != nil || !ok || prev == "" {
			return err
		}
	}
	return d.record(ctx, store.Event{Time: d.Now(), Event: EventCheck, Session: in.SessionID, Cwd: in.Cwd, Input: Field(missed, d.Config.Hooks.Max())})
}
