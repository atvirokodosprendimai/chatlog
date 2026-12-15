// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/hook/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
	tscript "github.com/atvirokodosprendimai/chatlog/internal/transcript"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// actorTranscript is the transcript of whoever makes the call: the subagent's own when the call is a subagent's (the
// hook is given the main session's), else the main one. "" when a subagent's own cannot be named: its gates then pass,
// rather than judge it by the main thread's turn (domain.Actor).
func actorTranscript(in Input) (path string, agent bool) {
	a := domain.Actor(domain.ActorIn{AgentID: in.AgentID, TranscriptPath: in.TranscriptPath, AgentTranscriptPath: in.AgentTranscriptPath})
	return a.Path, a.Agent
}

// turnOf reads the actor's turn. A main transcript that is not there is no turn; a subagent's that is not there is no turn
// too (its gates pass), and the error says so, for the log: a wrong path must not pass in silence.
func (d Deps) turnOf(in Input) (know.TurnOut, error) {
	p, agent := actorTranscript(in)
	if p == "" {
		if agent {
			return know.TurnOut{}, fmt.Errorf("subagent %q: its own transcript cannot be named, its gates pass", in.AgentID)
		}
		return know.TurnOut{}, nil
	}
	t, err := know.TurnOf(know.TurnIn{Path: p, Agent: agent, Machine: d.machine()})
	if errors.Is(err, fs.ErrNotExist) {
		if agent {
			return know.TurnOut{}, fmt.Errorf("subagent transcript %s is not there, its gates pass", p)
		}
		return know.TurnOut{}, nil
	}
	return t, err
}

// turnEvents are the session rows a turn is built from (know.TurnFrom): the prompts, the stops that end a turn, and the
// tool rows.
var turnEvents = []string{"UserPromptSubmit", "Stop", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionDenied"}

// turnRowsLimit is how many of the session's latest such rows a turn is read from: a turn longer than that is read from
// its newest 2000 rows, so one read stays bounded however long the session is.
const turnRowsLimit = 2000

// turn is the one reader of the turn every verdict judges (know.TurnFrom, domain/turnsrc_words.md): the transcript's
// turn (turnOf) and, when the tools piece is on, the session's own hook rows. The rows are read for every verdict kind
// when the tools piece is on; the store turn wins when it holds a typed prompt row (or preferRows: a stop note's tools),
// the transcript otherwise. A subagent's call is judged by its own transcript only, the rows carry no agent. A read that
// fails is returned for the log and the turn then comes from the transcript alone. Nothing else is logged but TurnFrom's
// Note (an empty session id), and only when preferRows wanted the rows: a turn that comes from the transcript is not
// logged.
func (d Deps) turn(ctx context.Context, in Input, preferRows bool) (know.TurnFromOut, error) {
	tr, err := d.turnOf(in)
	errs := []error{err}
	_, agent := actorTranscript(in)
	var rows []know.Row
	read := false
	if in.SessionID != "" && !agent && d.Config.Hooks.On(config.PieceTools) {
		evs, rerr := d.Store.SessionTail(ctx, store.SessionTailIn{Session: in.SessionID, Events: turnEvents, Limit: turnRowsLimit})
		if rerr != nil {
			errs = append(errs, fmt.Errorf("the turn's rows not read, the transcript's turn is used: %w", rerr))
		} else {
			read = true
			machine := d.machine()
			for _, e := range evs {
				// a Stop row whose stop a hook blocked ended no turn: the hook marked its output
				r := know.Row{Event: e.Event, Tool: e.Tool, ToolUseID: e.ToolUseID, Input: e.Input,
					Blocked: e.Event == "Stop" && e.Output == know.StopBlockedMark}
				if e.Event == "UserPromptSubmit" {
					r.Injected = tscript.Injected(tscript.InjectedIn{Text: e.Input, Machine: machine})
				}
				rows = append(rows, r)
			}
		}
	}
	tprompt := ""
	if tr.OK {
		tprompt = Field(tr.Turn.Prompt, d.Config.Hooks.Max()) // as the hook stores a prompt row (hook.go, UserPromptSubmit)
	}
	out := know.TurnFrom(know.TurnFromIn{Session: in.SessionID, Rows: rows, RowsRead: read, Transcript: tr, PreferRows: preferRows, TranscriptPromptRow: tprompt})
	if out.Note != "" && preferRows {
		errs = append(errs, fmt.Errorf("the turn's rows not used: %s", out.Note))
	}
	return out, errors.Join(errs...)
}

// machine are other harnesses' text prefixes (the system text machine-prefixes): their user entries are no prompt.
func (d Deps) machine() []string {
	return tscript.MachinePrefixes(d.roles.Text("machine-prefixes", nil))
}

// usedPct is the percent of the context the main thread holds, -1 when the transcript has no usage yet.
func (d Deps) usedPct(in Input) (int, error) {
	if in.TranscriptPath == "" {
		return -1, nil
	}
	used, err := know.Used(in.TranscriptPath)
	if errors.Is(err, fs.ErrNotExist) {
		return -1, nil
	}
	if err != nil {
		return -1, err
	}
	return domain.UsedPct(domain.UsedPctIn{Used: used, Window: d.Config.Hooks.Window()}).Pct, nil
}

// preGates answers the PreToolUse gates the notes kvs turned on (kvs: the call's read of the situations shelf and <hooks>gate/). A call no
// gate looks at reads nothing more; one that a gate looks at reads only what that gate needs.
func (d Deps) preGates(ctx context.Context, in Input, kvs []store.KV) (gate.Decision, error) {
	g := gate.Parse(gate.ParseIn{KVs: kvs, Roles: d.roles}).Gates // a bad note is named at the next prompt
	if !g.AnyPre() {
		return gate.Decision{}, nil
	}
	sub := in.AgentID != ""
	var errs []error
	call := gate.CallIn{Tool: in.ToolName, Input: in.ToolInput, ToolUseID: in.ToolUseID, UsedPct: -1, Subagent: sub,
		Seen: d.seenPort(in, &errs)}
	needTurn, needPct, needOwed := g.Needs(in.ToolName, in.ToolInput, sub)
	if needOwed {
		owed, err := wake.OwedWith(ctx, d.Store, d.roles, kvs, in.SessionID)
		errs = append(errs, err)
		call.Session = know.SessionSeg(in.SessionID)
		for _, a := range owed {
			call.Owed = append(call.Owed, a.Group)
		}
	}
	if needPct && (len(call.Owed) > 0 || len(g.Look) > 0) {
		pct, err := d.usedPct(in)
		errs = append(errs, err)
		call.UsedPct = pct
	}
	if needTurn {
		t, err := d.turn(ctx, in, false)
		errs = append(errs, err)
		call.Turn, call.HasTurn = t.Turn, t.OK
	}
	dec := g.PreToolUse(call)
	if dec.Recall != "" {
		line, err := d.actRecall(ctx, in, dec.Recall)
		errs = append(errs, err)
		dec.Context = strings.TrimSuffix(line+"\n"+dec.Context, "\n")
	}
	return dec, errors.Join(errs...)
}

// ActRecallLine opens the line the act gate's autorecall injects (internal/gate/autorecall_words.md).
const ActRecallLine = domain.ActRecallLine

// actRecallPrefixes are the shelves the act gate's autorecall searches: the knowledge role's and the tools shelf; none
// set: every shelf (the words are searched once with no prefix, the pick keeps every shelf but the hook notes).
func (d Deps) actRecallPrefixes() []string {
	return domain.RecallPrefixes(domain.RecallPrefixesIn{Knowledge: d.roles.List("knowledge"), Tools: d.roles.Prefix("tools")}).Prefixes
}

// searchKey carries the search context one event's searches share (withSearch, searchCtx).
type searchKey struct{}

// withSearch hands ctx's searches one shared context s: its deadline is theirs, together.
func withSearch(ctx, s context.Context) context.Context {
	return context.WithValue(ctx, searchKey{}, s)
}

// searchCtx is the context a search runs on: the event's shared one when withSearch set it, else ctx.
func searchCtx(ctx context.Context) context.Context {
	if s, ok := ctx.Value(searchKey{}).(context.Context); ok {
		return s
	}
	return ctx
}

// actRecall searches memory with an action's text the way a rag does (ragFind: words in the store per prefix, scored by
// hookon.WordScore; meaning through Recall; hookon.Pick at hookon.DefaultMinScore) and returns the one line to inject.
// It runs on the event's shared search context (PreToolUse: recallBudget, 1500 ms, for act and the rags together), and
// within recallBudget when there is none; its meaning search takes at most half (750 ms), so the rags after it keep the
// rest. It reads this project's notes and the global ones only: no store.WithUses, no RecallAsksUses. A search that
// fails is returned for the log; the line then says what was not searched.
func (d Deps) actRecall(ctx context.Context, in Input, text string) (string, error) {
	ctx, cancel := context.WithTimeout(searchCtx(ctx), recallBudget)
	defer cancel()
	q := tei.Clip(text, hookon.MaxQuery)
	project := d.project(in)
	prefixes := d.actRecallPrefixes()
	var found []hookon.Found
	var errs []error
	var reasons []string
	answered := false
	if len(store.Terms(q)) > 0 {
		searched := prefixes
		if len(searched) == 0 {
			searched = []string{""}
		}
		for _, p := range searched {
			kvs, err := d.Store.KVFind(ctx, store.KVFindIn{Project: project, Query: q, Prefix: p, Limit: ragLimit})
			if err != nil {
				errs = append(errs, fmt.Errorf("act gate recall: words not searched under %q, the call passes: %w", p, err))
				reasons = append(reasons, "words: "+err.Error())
				continue
			}
			answered = true
			for _, k := range kvs {
				found = append(found, hookon.Found{Key: k.Key, Score: hookon.WordScore(q, k.Key, k.Value)})
			}
		}
	}
	if d.Recall != nil && strings.TrimSpace(q) != "" {
		start := d.Now()
		mctx, mcancel := context.WithTimeout(ctx, recallBudget/2)
		ks, err := d.Recall(mctx, project, q, ragLimitPrefixed)
		mcancel()
		if err != nil {
			errs = append(errs, fmt.Errorf("act gate recall: meaning search skipped after %d ms, the call passes: %w", d.Now().Sub(start).Milliseconds(), err))
			reasons = append(reasons, "meaning: "+err.Error())
		} else {
			answered = true
			for _, k := range ks {
				found = append(found, hookon.Found{Key: k.Key, Score: hookon.Score32(k.Score)})
			}
		}
	}
	err := errors.Join(errs...)
	if !answered {
		return domain.RecallLine(domain.RecallLineIn{Reasons: reasons}).Line, err
	}
	keys := hookon.Pick(found, prefixes, hookon.DefaultMinScore, d.roles)
	return domain.RecallLine(domain.RecallLineIn{Answered: true, Keys: keys}).Line, err
}

// stopGates answers the Stop gates: a reason to block the turn's end, or "".
func (d Deps) stopGates(ctx context.Context, in Input) (string, error) {
	kvs, err := d.kv(ctx, in, gate.PrefixOf(d.roles))
	if err != nil {
		return "", err
	}
	g := gate.Parse(gate.ParseIn{KVs: kvs, Roles: d.roles}).Gates
	if g.Recall == nil || in.StopHookActive {
		return "", nil
	}
	t, err := d.turn(ctx, in, false)
	errs := []error{err}
	block := g.Stop(gate.StopIn{Turn: t.Turn, HasTurn: t.OK, StopHookActive: in.StopHookActive, Seen: d.seenPort(in, &errs)})
	return block, errors.Join(errs...)
}

// seenTranscript is the session's transcript for the seen counts (tscript.Seen), from the event's one reader (seenReader)
// when handle made one, else read here: nil when the event names none or it is not there; an error for the log when it
// cannot be read, and the counts then start at 1: a message is never dropped.
func (d Deps) seenTranscript(in Input) ([]byte, error) {
	if d.seen != nil {
		return d.seen.bytes()
	}
	return readTranscript(in.TranscriptPath)
}

// seenReader is the one reader of an event's transcript for the seen counts (the Q in of tscript.Seen): it reads the
// file at the first ask and gives every later ask the same bytes, so the gates and the notes of one event read it once,
// and an event where nothing speaks reads it never. One event runs on one goroutine: no lock.
type seenReader struct {
	path string
	read bool
	b    []byte
}

func (r *seenReader) bytes() ([]byte, error) {
	if r.read {
		return r.b, nil // its error, if any, went to the log with the first ask
	}
	r.read = true
	b, err := readTranscript(r.path)
	r.b = b
	return b, err
}

// readTranscript reads a transcript whole: nil for no path or no file, an error when it cannot be read.
func readTranscript(path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("seen count: the transcript not read, the count starts at 1: %w", err)
	}
	return b, nil
}

// seenPort is the gates' Seen port: at the first text it reads the session's transcript (once; its error goes to errs),
// then appends each text's seen count, its marker the text up to its first ": " (tscript.SeenHead).
func (d Deps) seenPort(in Input, errs *[]error) func(string) string {
	var tr []byte
	read := false
	return func(s string) string {
		if !read {
			var err error
			tr, err = d.seenTranscript(in)
			*errs, read = append(*errs, err), true
		}
		return tscript.Seen(tscript.SeenLineIn{Line: s, Marker: tscript.SeenHead(s), Transcript: tr})
	}
}
