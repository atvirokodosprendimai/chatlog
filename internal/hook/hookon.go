// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/hook/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"time"
)

// EventHookOn is a hook note that acted: tool = <event>/<name>, input = "<action> key=<hash> count=<n>", and for a rag
// (action rag or miss) " found=<keys said>".
const EventHookOn = "HookOn"

// EventHookOnSay is a text a note said at an event that cannot inject it (PermissionDenied), owed to the session's next
// hook that can: input = the text; an empty input is the same paid (the Check row's way).
const EventHookOnSay = "HookOnSay"

// owedAt are the events that print an owed text: they inject context, and are no Stop (whose context makes a turn go on).
var owedAt = []string{"UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure"}

// owe keeps a text for the session's next hook that can inject it, under one not yet printed: the read and the write
// are one write transaction, so two denials at once lose neither text.
func (d Deps) owe(ctx context.Context, in Input, text string) error {
	if text == "" || in.SessionID == "" {
		return nil
	}
	text = Field(domain.OwedText(domain.OwedTextIn{At: d.Now(), Text: text}).Text, d.Config.Hooks.Max()) // when it was denied
	return d.Store.AppendInput(ctx, store.Event{Time: d.Now(), Event: EventHookOnSay, Session: in.SessionID, Cwd: in.Cwd},
		func(prev string) string { return owedJoin(prev, text, d.Config.Hooks.Max()) })
}

// owedJoin puts text under the owed text prev; past max the oldest lines go first, never the newest text's own (it is
// cut alone by Field already), so the newest denial's text is the one kept.
func owedJoin(prev, text string, max int) string {
	return domain.OwedJoin(domain.OwedJoinIn{Prev: prev, Text: text, Max: max}).Text
}

// owed is the session's owed text, "" for none; a text returned is marked paid in the same write transaction, so of
// two hooks at once only one prints it. Most events owe nothing: a plain read comes first, and only a text found there
// opens the write transaction (which reads again inside it), so a hook takes no write lock for nothing.
func (d Deps) owed(ctx context.Context, in Input) (string, error) {
	if text, ok, err := d.Store.LastInput(ctx, in.SessionID, EventHookOnSay); err != nil || !ok || text == "" {
		return "", err
	}
	text, err := d.Store.TakeInput(ctx, store.Event{Time: d.Now(), Event: EventHookOnSay, Session: in.SessionID, Cwd: in.Cwd})
	fresh := domain.OwedFresh(domain.OwedFreshIn{Text: text, Now: d.Now()})
	text = fresh.Text
	if fresh.Dropped > 0 {
		err = errors.Join(err, fmt.Errorf("hook notes: %d owed text(s) older than %v dropped, not printed", fresh.Dropped, owedTTL))
	}
	return text, err
}

// owedTTL is the age past which an owed text is dropped when taken: a resumed session hears no stale denial as now.
const owedTTL = domain.OwedTTL

// onOut is what the hook notes answer one event: a text for its context, a refusal (PreToolUse), and the notes that do
// not read, for the prompt to name.
type onOut struct {
	Context, Deny string
	Block         string // Stop: a block note's reason to refuse the turn's end, "" none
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
		if kvs, err = d.kv(ctx, in, hookon.PrefixOf(d.roles)); err != nil {
			return onOut{}, err
		}
	}
	p := hookon.Parse(hookon.ParseIn{KVs: kvs, Roles: d.roles})
	out := onOut{Bad: p.Bad}
	var errs []error
	// a denied note's say waits for this event when it can inject it; with no denied note on nothing is read
	if in.SessionID != "" && slices.Contains(owedAt, in.Event) &&
		slices.ContainsFunc(p.Notes, func(n hookon.Note) bool { return n.Event == hookon.Events["PermissionDenied"] }) {
		text, err := d.owed(ctx, in)
		errs = append(errs, err)
		out.Context = text
	}
	var notes []hookon.Note
	for _, n := range p.Notes {
		if n.Event == event {
			notes = append(notes, n)
		}
	}
	if len(notes) == 0 {
		return out, errors.Join(errs...)
	}
	m := hookon.MatchIn{Event: event, Tool: in.ToolName, Input: in.ToolInput, Prompt: in.Prompt, Session: in.SessionID, Notes: notes,
		Description: hookon.Description(in.ToolName, in.ToolInput), Roles: d.roles}
	switch in.Event {
	case "PostToolUse":
		m.Result = text(in.ToolResponse)
	case "PostToolUseFailure":
		m.Result, m.Failed = in.Error, true
	case "PermissionDenied":
		m.Result = in.Reason
	case "Stop", "SubagentStop":
		t, err := d.turnOf(in) // the turn's prompt is what in is matched against
		errs = append(errs, err)
		m.Prompt = t.Turn.Prompt
		if in.Event == "Stop" { // a stop note's tool reads the turn's calls, answer and notanswer its last answer
			tools, err := d.turnTools(ctx, in, t.Turn)
			errs = append(errs, err)
			m.Tools = tools
			m.Answer = cmp.Or(in.LastAssistantMessage, t.Answer)
		}
	}
	hits := hookon.Match(m)
	if len(hits.Hits) == 0 {
		return out, errors.Join(errs...)
	}
	project := d.project(in)
	before := map[string]int64{} // a note with before reads its count here, before the write
	if pre := slices.Compact(slices.Sorted(slices.Values(slices.Concat(hits.Resets, hits.Before)))); len(pre) > 0 {
		s, err := d.Store.KVSum(ctx, store.KVSumIn{Project: project, Paths: pre})
		if err != nil {
			return out, errors.Join(append(errs, fmt.Errorf("hook notes: counts not read, the call passes: %w", err))...)
		}
		for _, k := range hits.Before {
			before[k] = s.Sums[k].Total
		}
		// a reset of a counter at 0 (or absent) writes nothing and logs nothing: most calls succeed
		idle := func(k string) bool { return s.Sums[k].Total == 0 }
		hits.Resets = slices.DeleteFunc(hits.Resets, idle)
		hits.Keys = slices.DeleteFunc(hits.Keys, func(k string) bool {
			return idle(k) && slices.Contains(pre, k) && !slices.ContainsFunc(hits.Hits, func(h hookon.Hit) bool { return h.Key == k && h.Note.Action != "reset" })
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
	windowed := map[hookon.Read]int64{} // a note with a window counts the key's events of its last DUR, by d.Now
	for _, w := range hits.Windows {
		since := d.Now().Add(-w.Window)
		rows, cut, err := d.Store.KVRowsSince(ctx, project, w.Key, since, hookon.WindowRows)
		if err != nil {
			return out, errors.Join(append(errs, fmt.Errorf("hook notes: counts not read, the call passes: %w", err))...)
		}
		windowed[w] = hookon.Windowed(rows, since, cut)
	}
	act := hookon.ActIn{Hits: hits.Hits, Counts: counts, Windowed: windowed, Before: before, ToolUseID: in.ToolUseID, Roles: d.roles,
		StopHookActive: in.StopHookActive}
	if slices.ContainsFunc(hits.Hits, func(h hookon.Hit) bool { return h.Note.Action == "deny" || h.Note.DenyRag }) {
		t, err := d.turnOf(in) // a deny (and a deny rag) passes after a recall in the actor's turn
		errs = append(errs, err)
		act.Turn, act.HasTurn = t.Turn, t.OK
	}
	found, solved, ferrs := d.ragFind(ctx, project, hits.Hits, counts, windowed, before)
	act.Found, act.Solved, errs = found, solved, append(errs, ferrs...)
	act.Transcript = func() []byte { // each line Act says ends with its seen count (docs/hooks.md, "The seen count")
		tr, err := d.seenTranscript(in)
		errs = append(errs, err)
		return tr
	}
	if slices.ContainsFunc(hits.Hits, func(h hookon.Hit) bool { return h.Note.Action == "attention" }) {
		lines, bad, err := d.attention(ctx, in, m.Answer)
		errs = append(errs, err)
		out.Bad = append(out.Bad, bad...) // named at the prompt with the hook notes that do not read
		act.Attention, act.Answer = lines, m.Answer
	}
	if !in.StopHookActive && slices.ContainsFunc(hits.Hits, func(h hookon.Hit) bool { return h.Note.Action == "kind" }) { // Act discards a verdict on a stop a hook already blocked: nothing to read for it
		k, err := d.kind(ctx, in, project, m.Answer)
		errs = append(errs, err)
		act.Kind = k // nil when the turn or the links were not read: the note then says nothing
	}
	a := hookon.Act(act)
	for _, f := range a.Fired {
		fi := domain.FiredIn{Action: f.Action, Hash: f.Hash, Count: f.Count}
		fi.Found, fi.HasFound = a.Found[f.Name]
		input := domain.Fired(fi).Input
		errs = append(errs, d.record(ctx, store.Event{Time: d.Now(), Event: EventHookOn, Session: in.SessionID, Cwd: in.Cwd,
			Tool: f.Event + "/" + f.Name, Input: input}))
	}
	for _, h := range a.Pushes {
		errs = append(errs, d.pushNote(ctx, in, m, project, h))
	}
	out.Deny, out.Block = a.Deny, a.Block
	if out.Block == "" && len(a.Pops) > 0 && !in.gateBlock { // a gate's or a block note's reason wins: the pop then says nothing
		b, err := d.popNote(ctx, in, project, a.Pops[0])
		errs = append(errs, err)
		out.Block = b
	}
	if a.Context != "" {
		out.Context = strings.TrimPrefix(out.Context+"\n"+a.Context, "\n")
	}
	return out, errors.Join(errs...)
}

// turnTools are the names of the turn's tool calls for a stop note's tool: the session's own hook rows since its last
// UserPromptSubmit row (written by this hook before Stop runs, so a transcript that is missing, empty or behind cannot
// hide this turn's call or lend an older turn's); the transcript's turn only when the store holds no prompt row for the
// session, or the tools piece (the rows) is off, or the read fails (logged). The store's rows count a subagent's calls
// too (they carry no agent); the transcript's do not.
func (d Deps) turnTools(ctx context.Context, in Input, t know.Turn) ([]string, error) {
	var err error
	if d.Config.Hooks.On(config.PieceTools) && in.SessionID != "" {
		var out store.TurnToolsOut
		if out, err = d.Store.TurnTools(ctx, store.TurnToolsIn{Session: in.SessionID}); err == nil && out.HasPrompt {
			return out.Tools, nil
		}
		if err != nil {
			err = fmt.Errorf("hook notes: the turn's tool rows not read, the transcript's turn is used: %w", err)
		}
	}
	var names []string
	for _, u := range t.Uses {
		names = append(names, u.Name)
	}
	return names, err
}

// ragLimit is how many notes each search of a rag reads (a word search per prefix, the meaning search once);
// ragLimitPrefixed is the meaning search's when the rag names prefixes: it knows none, and thirty keys of other shelves
// with a higher cosine would else hide every hit under them.
const (
	ragLimit         = 30
	ragLimitPrefixed = 100
)

// ragSaid is how a rag says a key it found: as it is for a note of the project or a global one; key@<label> (the first
// alias, else the short key) for a note of a project the project uses (store.UsesKey), one token as a rag line needs,
// so the reader knows which project to read it in. Labels are looked up once per project.
func (d Deps) ragSaid(ctx context.Context, project string) func(store.KV) string {
	labels := map[string]string{}
	labelOf := func(p string) string {
		l, ok := labels[p]
		if !ok {
			l = d.Store.Label(ctx, p)
			labels[p] = l
		}
		return l
	}
	own := labelOf(project)
	return func(e store.KV) string {
		if e.Project == "" || e.Project == store.GlobalProject {
			return e.Key
		}
		if l := labelOf(e.Project); l != own {
			return e.Key + "@" + l
		}
		return e.Key
	}
}

// ragRecall marks the context of a rag's meaning search: the one Recall that also searches the projects the project
// uses (store.UsesKey); the prompt's recall does not.
type ragRecall struct{}

// RecallAsksUses says whether a Recall call is a rag's, which also searches the used projects.
func RecallAsksUses(ctx context.Context) bool {
	v, _ := ctx.Value(ragRecall{}).(bool)
	return v
}

// ragFind searches memory for each rag hit whose count holds, by the note's name: by words in the store always (scored
// by hookon.WordScore, never bm25), by meaning through Recall when it answers within recallBudget (its cosine). A search
// that fails is returned for the log and that part is empty; the call passes. A rag none of whose searches answered is
// left out of the map: it says nothing, not its miss. For each rag found it also reads the solutions of the keys it will
// say (ragSolved), by the note's name; a rag whose edges were not read is left out of that map.
func (d Deps) ragFind(ctx context.Context, project string, hits []hookon.Hit, counts map[string]int64, windowed map[hookon.Read]int64, before map[string]int64) (map[string][]hookon.Found, map[string]map[string][]hookon.Solution, []error) {
	var found map[string][]hookon.Found
	var solved map[string]map[string][]hookon.Solution
	var errs []error
	said := d.ragSaid(ctx, project)
	for _, h := range hits {
		if h.Note.Action != "rag" || !h.Acts(counts, windowed, before) {
			continue
		}
		var fs []hookon.Found
		of := map[string]store.KV{} // the note each said key is, for its edges
		answered := false
		prefixes := h.Note.Rag
		if len(prefixes) == 0 {
			prefixes = []string{""}
		}
		if len(store.Terms(h.Query)) == 0 {
			prefixes = nil // KVFind would answer [] without a search: no word search ran, none answered
		}
		for _, p := range prefixes {
			kvs, err := d.Store.KVFind(store.WithUses(searchCtx(ctx)), store.KVFindIn{Project: project, Query: h.Query, Prefix: p, Limit: ragLimit})
			if err != nil {
				errs = append(errs, fmt.Errorf("hook notes: rag %s: words not searched under %q, the call passes: %w", h.Note.Name, p, err))
				continue
			}
			answered = true
			for _, k := range kvs {
				fs = append(fs, hookon.Found{Key: said(k.KV), Score: hookon.WordScore(h.Query, k.Key, k.Value), Head: k.KV.Value})
				of[said(k.KV)] = k.KV
			}
		}
		if d.Recall != nil && strings.TrimSpace(h.Query) != "" {
			rctx, cancel := context.WithTimeout(context.WithValue(searchCtx(ctx), ragRecall{}, true), recallBudget) // the event's shared deadline when set
			start := time.Now()
			limit := ragLimit
			if len(h.Note.Rag) > 0 {
				limit = ragLimitPrefixed
			}
			ks, err := d.Recall(rctx, project, h.Query, limit)
			cancel()
			if err != nil {
				errs = append(errs, fmt.Errorf("hook notes: rag %s: meaning search skipped after %d ms, the call passes: %w", h.Note.Name, time.Since(start).Milliseconds(), err))
			} else {
				answered = true
				for _, k := range ks {
					fs = append(fs, hookon.Found{Key: said(k.KV), Score: hookon.Score32(k.Score), Head: k.KV.Value})
					of[said(k.KV)] = k.KV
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
		s, err := d.ragSolved(ctx, project, hookon.Pick(fs, h.Note.Rag, h.Note.MinScore, d.roles), of)
		if err != nil {
			errs = append(errs, fmt.Errorf("hook notes: rag %s: %w, the call passes", h.Note.Name, err))
		}
		if s != nil {
			if solved == nil {
				solved = map[string]map[string][]hookon.Solution{}
			}
			solved[h.Note.Name] = s
		}
	}
	return found, solved, errs
}

// ragAt is where a rag reads a note's links or head: the project scope and the key as stored there.
type ragAt struct{ scope, key string }

// solTarget is a solution one edge names: its key as the edge has it, and the project label the edge puts it in ("": the
// problem's own scope).
type solTarget struct{ name, project string }

// solRef is a solution as it is said (key, or key@label for a used project's) and where its note is read.
type solRef struct {
	said string
	at   ragAt
}

// solEdges reads, one hop through Store.KVEdges, the edges out of and into each of keys, by where each key is read: the
// project scope and the key as stored there (a said key@label of a used project is read in that project, a global one
// under its bare key). ragSolved reads the out edges only; the kind check reads both (kindSolutions).
func (d Deps) solEdges(ctx context.Context, project string, keys []string, of map[string]store.KV) (where map[string]ragAt, out, in map[ragAt][]store.Edge, err error) {
	where = map[string]ragAt{}
	scopes := map[string][]string{}
	for _, k := range keys {
		at := ragAt{project, k}
		if e, ok := of[k]; ok {
			at.key = strings.TrimPrefix(e.Key, store.GlobalPrefix)
			if e.Project != "" && e.Project != store.GlobalProject {
				at.scope = e.Project
			}
		}
		where[k] = at
		scopes[at.scope] = append(scopes[at.scope], at.key)
	}
	out, in = map[ragAt][]store.Edge{}, map[ragAt][]store.Edge{}
	for _, scope := range slices.Sorted(maps.Keys(scopes)) {
		o, i, err := d.Store.KVEdges(ctx, scope, scopes[scope], time.Time{})
		if err != nil {
			return nil, nil, nil, err
		}
		for k, es := range o {
			out[ragAt{scope, k}] = es
		}
		for k, es := range i {
			in[ragAt{scope, k}] = es
		}
	}
	return where, out, in, nil
}

// solRefs is the solutions the targets name for the key k read at at, in the order given, each said once (solved_by and
// fixed_by to one solution take one place), at most max when max is over 0. A used project's problem (said key@label)
// names its solution in that project: said with the same @label.
func solRefs(k string, at ragAt, project string, targets []solTarget, max int) []solRef {
	var refs []solRef
	for _, t := range targets {
		if max > 0 && len(refs) >= max {
			break
		}
		s := solRef{said: t.name, at: ragAt{at.scope, t.name}}
		switch {
		case t.project != "":
			s.said, s.at.scope = t.name+"@"+t.project, t.project
		case at.scope != project:
			if i := strings.LastIndex(k, "@"); i >= 0 {
				s.said = t.name + k[i:]
			}
		}
		if slices.ContainsFunc(refs, func(o solRef) bool { return o.said == s.said }) {
			continue
		}
		refs = append(refs, s)
	}
	return refs
}

// solNotes reads the notes of the solutions, by where each is read. A read that fails is returned for the log and that
// scope's notes are left out.
func (d Deps) solNotes(ctx context.Context, sols map[string][]solRef) (map[ragAt]store.KV, error) {
	reads := map[string][]string{}
	for _, rs := range sols {
		for _, s := range rs {
			reads[s.at.scope] = append(reads[s.at.scope], s.at.key)
		}
	}
	heads := map[ragAt]store.KV{}
	var errs []error
	for _, scope := range slices.Sorted(maps.Keys(reads)) {
		names := slices.Compact(slices.Sorted(slices.Values(reads[scope])))
		// a name under global/ is read apart: its row comes back as the bare key, which a plain name's row would share
		isGlobal := func(n string) bool { return strings.HasPrefix(n, store.GlobalPrefix) }
		global := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !isGlobal(n) })
		for _, part := range [][]string{slices.DeleteFunc(names, isGlobal), global} {
			if len(part) == 0 {
				continue
			}
			kvs, err := d.Store.KVRead(store.WithUses(ctx), scope, part, nil, time.Time{}) // a plain name read as kv_read reads it
			if err != nil {
				errs = append(errs, fmt.Errorf("solution heads not read in %q, the solutions said without: %w", scope, err))
				continue
			}
			for _, e := range kvs {
				at := ragAt{scope, e.Key}
				if isGlobal(part[0]) {
					at.key = store.GlobalPrefix + e.Key
				}
				// the scope's own row, or global's where it has none, is the note named; a used project's row only when
				// neither came
				if _, ok := heads[at]; ok && e.Used {
					continue
				}
				heads[at] = e
			}
		}
	}
	return heads, errors.Join(errs...)
}

// ragSolved reads the solutions of the keys a rag says, the steps in ragsolved_words.md: their solved_by (fixed_by) links
// one hop through Store.KVEdges, the read kv_read follow 1 answers with, then the solutions' heads. A links read that
// fails returns nil and the error (the rag then says no key open); a heads read that fails returns the solutions without
// heads and the error. The reads run on the event's context, not the search's shared deadline: a slow meaning search
// must not leave them no time.
func (d Deps) ragSolved(ctx context.Context, project string, keys []string, of map[string]store.KV) (map[string][]hookon.Solution, error) {
	where, edges, _, err := d.solEdges(ctx, project, keys, of)
	if err != nil {
		return nil, fmt.Errorf("links not read, no key said open: %w", err)
	}
	sols := map[string][]solRef{}
	for _, k := range keys {
		var ts []solTarget
		for _, e := range edges[where[k]] {
			if store.KVRelation(e.P) == store.KVSolvedBy {
				ts = append(ts, solTarget{name: e.O, project: e.OProject})
			}
		}
		sols[k] = solRefs(k, where[k], project, ts, hookon.MaxSolved)
	}
	heads, err := d.solNotes(ctx, sols)
	out := make(map[string][]hookon.Solution, len(keys))
	for _, k := range keys {
		out[k] = nil
		for _, s := range sols[k] {
			out[k] = append(out[k], hookon.Solution{Key: s.said, Head: heads[s.at].Value})
		}
	}
	return out, err
}
