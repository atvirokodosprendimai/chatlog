// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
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
	text = Field(owedMark+d.Now().UTC().Format(time.RFC3339)+": "+text, d.Config.Hooks.Max()) // when it was denied
	return d.Store.AppendInput(ctx, store.Event{Time: d.Now(), Event: EventHookOnSay, Session: in.SessionID, Cwd: in.Cwd},
		func(prev string) string { return owedJoin(prev, text, d.Config.Hooks.Max()) })
}

// owedJoin puts text under the owed text prev; past max the oldest lines go first, never the newest text's own (it is
// cut alone by Field already), so the newest denial's text is the one kept.
func owedJoin(prev, text string, max int) string {
	s := text
	if prev != "" {
		s = prev + "\n" + text
	}
	for len(s) > max && len(s) > len(text) {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			break
		}
		s = s[i+1:]
	}
	return s
}

// owed is the session's owed text, "" for none; a text returned is marked paid in the same write transaction, so of
// two hooks at once only one prints it. Most events owe nothing: a plain read comes first, and only a text found there
// opens the write transaction (which reads again inside it), so a hook takes no write lock for nothing.
func (d Deps) owed(ctx context.Context, in Input) (string, error) {
	if text, ok, err := d.Store.LastInput(ctx, in.SessionID, EventHookOnSay); err != nil || !ok || text == "" {
		return "", err
	}
	text, err := d.Store.TakeInput(ctx, store.Event{Time: d.Now(), Event: EventHookOnSay, Session: in.SessionID, Cwd: in.Cwd})
	text, dropped := owedFresh(text, d.Now())
	if dropped > 0 {
		err = errors.Join(err, fmt.Errorf("hook notes: %d owed text(s) older than %v dropped, not printed", dropped, owedTTL))
	}
	return text, err
}

// owedMark begins each owed text, then its time (RFC 3339, UTC, with the date: a session may resume days later) and ": ".
const owedMark = "denied at "

// owedTTL is the age past which an owed text is dropped when taken: a resumed session hears no stale denial as now.
const owedTTL = 12 * time.Hour

// owedFresh drops the owed texts older than owedTTL at now: a text is its marked line and the lines under it up to the
// next mark. Lines above the first mark (the cap cut their mark away) have no time and are kept.
func owedFresh(text string, now time.Time) (string, int) {
	if text == "" {
		return "", 0
	}
	var kept []string
	keep, dropped := true, 0
	for _, line := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(line, owedMark); ok {
			stamp, _, _ := strings.Cut(rest, ": ")
			at, err := time.Parse(time.RFC3339, stamp)
			if keep = err != nil || now.Sub(at) <= owedTTL; !keep {
				dropped++
			}
		}
		if keep {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n"), dropped
}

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
	m := hookon.MatchIn{Event: event, Tool: in.ToolName, Input: in.ToolInput, Prompt: in.Prompt, Session: in.SessionID, Notes: notes}
	switch in.Event {
	case "PostToolUse":
		m.Result = text(in.ToolResponse)
	case "PostToolUseFailure":
		m.Result, m.Failed = in.Error, true
	case "PermissionDenied":
		m.Result = in.Reason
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
	act := hookon.ActIn{Hits: hits.Hits, Counts: counts, Windowed: windowed, Before: before, ToolUseID: in.ToolUseID}
	if slices.ContainsFunc(hits.Hits, func(h hookon.Hit) bool { return h.Note.Action == "deny" }) {
		t, err := turnOf(in) // a deny passes after a recall in the actor's turn
		errs = append(errs, err)
		act.Turn, act.HasTurn = t.Turn, t.OK
	}
	found, ferrs := d.ragFind(ctx, project, hits.Hits, counts, windowed, before)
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
	out.Deny = a.Deny
	if a.Context != "" {
		out.Context = strings.TrimPrefix(out.Context+"\n"+a.Context, "\n")
	}
	return out, errors.Join(errs...)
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
// left out of the map: it says nothing, not its miss.
func (d Deps) ragFind(ctx context.Context, project string, hits []hookon.Hit, counts map[string]int64, windowed map[hookon.Read]int64, before map[string]int64) (map[string][]hookon.Found, []error) {
	var found map[string][]hookon.Found
	var errs []error
	said := d.ragSaid(ctx, project)
	for _, h := range hits {
		if h.Note.Action != "rag" || !h.Acts(counts, windowed, before) {
			continue
		}
		var fs []hookon.Found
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
				fs = append(fs, hookon.Found{Key: said(k.KV), Score: hookon.WordScore(h.Query, k.Key, k.Value)})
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
					fs = append(fs, hookon.Found{Key: said(k.KV), Score: hookon.Score32(k.Score)})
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
