// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package hook handles Claude Code hook events: it records each one, pushes the transcript into the history as it grows,
// and returns the context to inject. It needs neither the server nor the MCP server: it writes the SQLite file itself.
// The caller never lets an error reach the session: it logs it and exits 0.
package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/attention"
	"github.com/atvirokodosprendimai/chatlog/internal/chunk"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/gate"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/ingest"
	"github.com/atvirokodosprendimai/chatlog/internal/know"
	"github.com/atvirokodosprendimai/chatlog/internal/playbook"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/redact"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
	"github.com/atvirokodosprendimai/chatlog/internal/wake"
)

// Events are the hook events chatlog handles, in the order a session meets them; `chatlog install` wires each one.
var Events = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionDenied", "Stop", "SubagentStop", "PreCompact", "SessionEnd"}

// ToolEvents are the events that take a tool matcher.
var ToolEvents = []string{"PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionDenied"}

// Input is the part of a hook's JSON that is read; fields an event does not send stay empty.
type Input struct {
	Event               string          `json:"hook_event_name"`
	SessionID           string          `json:"session_id"`
	TranscriptPath      string          `json:"transcript_path"`
	AgentTranscriptPath string          `json:"agent_transcript_path"` // SubagentStop: the subagent's own transcript
	Cwd                 string          `json:"cwd"`
	Prompt              string          `json:"prompt"`
	ToolName            string          `json:"tool_name"`
	ToolInput           json.RawMessage `json:"tool_input"`
	ToolResponse        json.RawMessage `json:"tool_response"`
	ToolUseID           string          `json:"tool_use_id"`
	Source              string          `json:"source"`           // SessionStart: startup, resume, clear, compact
	Trigger             string          `json:"trigger"`          // PreCompact: manual, auto
	Reason              string          `json:"reason"`           // SessionEnd; PermissionDenied: the classifier's reason, its rule in brackets first
	AgentID             string          `json:"agent_id"`         // a subagent's call: its id, whose transcript is <session>/subagents/agent-<id>.jsonl
	StopHookActive      bool            `json:"stop_hook_active"` // Stop: a Stop hook already blocked this turn once
	// LastAssistantMessage is Stop's: the turn's last answer as Claude Code sends it; "" when it sends none (then the
	// transcript's is read: know.Turn.Answer)
	LastAssistantMessage string `json:"last_assistant_message"`
	Error                string `json:"error"`        // PostToolUseFailure: why the call failed (a Bash exit not 0 among them)
	IsInterrupt          bool   `json:"is_interrupt"` // PostToolUseFailure: the person stopped the call (Esc), no failure of its own
}

// Deps is what a handler works with, so a test can give its own store and clock.
type Deps struct {
	Store  *store.Store
	Config config.File
	Now    func() time.Time
	Spool  string // a file for records the database refused (locked past the wait); the next hook writes them; "" drops them
	// Recall finds notes by meaning through the server's embedder; nil: no such search (the other pieces do not need it)
	Recall func(ctx context.Context, project, query string, limit int) ([]search.KVHit, error)
	// The knowledge lines (piece knowledge): the events file the server appends them to and the directory of the sessions'
	// cursors into it, "" either: off; KnowHook and Entrypoint are CHATLOG_KNOW_HOOK and CLAUDE_CODE_ENTRYPOINT as read.
	EventsPath, CursorDir string
	KnowHook, Entrypoint  string
	// Project, when set, is the project every read and write of this event acts for, as the caller named it: a hook
	// forwarded to the server was resolved on the client from its own cwd, which need not exist where the store is.
	// "": the project of the event's cwd (project.Resolve), as before.
	Project string
	// roles is what this call read of the system notes (handle reads them once): every shelf and text the pieces ask
	// (docs/system.md); the zero value reads the defaults.
	roles system.Roles
	// FirstTools is the first-use help registry's prefix (internal/hookon/firsttools_words.md); "": the role first_tools
	// of the system notes. The piece reads nothing when both are off. It only plans: its runs go back in Out.Runs for the
	// caller to make on its own host (internal/helprun); the hook never starts a program.
	FirstTools string
	firstStore firstStore  // the first-use help's store; nil: Store (a test gives one that counts or fails)
	seen       *seenReader // the event's one transcript reader for the seen counts (handle makes it); nil: each ask reads
}

// project is the project a hook call acts for: the one resolver, which the MCP server's tail default and notes use too;
// a caller that named the project (Deps.Project) is taken at its word.
func (d Deps) project(in Input) string {
	if d.Project != "" {
		return d.Project
	}
	return project.Resolve(in.Cwd, d.Store).Key
}

// record writes one row; when the database refuses it the row goes to the spool, so a lock held longer than a hook may
// wait costs a delay, not a record.
func (d Deps) record(ctx context.Context, ev store.Event) error {
	_, err := d.Store.AddEvent(ctx, ev)
	if err == nil || d.Spool == "" {
		return err
	}
	b, _ := json.Marshal(ev)
	f, ferr := os.OpenFile(d.Spool, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if ferr != nil {
		return errors.Join(err, ferr)
	}
	defer f.Close()
	// the lock orders this append against a drain reading the file: no line lands in a file already read
	if ferr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); ferr != nil {
		return errors.Join(err, ferr)
	}
	if _, ferr := f.Write(append(b, '\n')); ferr != nil {
		return errors.Join(err, ferr)
	}
	return fmt.Errorf("spooled, to be written by the next hook: %w", err)
}

// drain writes what the spool holds, under the spool's lock, and leaves in it only the rows the database still
// refuses. A spooled PreToolUse whose call was meanwhile recorded by its PostToolUse alone joins that row instead of
// opening a second one.
func (d Deps) drain(ctx context.Context) error {
	if d.Spool == "" {
		return nil
	}
	f, err := os.OpenFile(d.Spool, os.O_RDWR, 0o600)
	if err != nil {
		return nil // nothing spooled
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	b, err := io.ReadAll(f)
	if err != nil || len(b) == 0 {
		return err
	}
	var left []string
	var errs []error
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var ev store.Event
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		var err error
		if ev.Event == "PreToolUse" {
			_, err = d.Store.AdoptPre(ctx, ev)
		} else {
			_, err = d.Store.AddEvent(ctx, ev)
		}
		if err != nil {
			left = append(left, line)
			errs = append(errs, err)
		}
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if len(left) > 0 {
		if _, err := f.WriteAt([]byte(strings.Join(left, "\n")+"\n"), 0); err != nil {
			return err
		}
	}
	return errors.Join(errs...)
}

// Answer is what one event prints and the first-use runs the caller makes (internal/helprun).
type Answer struct {
	Out  []byte
	Runs []hookon.Run
}

// RunAnswer reads one event's JSON from r, handles it, and returns what to print, as Claude Code reads it, with the
// first-use runs (PreToolUse only, and only when nothing refused the call) for the caller to make on its own host.
// event is the name given on the command line; empty takes the one in the JSON. Out is made even when the recording
// failed: the returned error is for the log. A gate's refusal (PreToolUse) or block (Stop) is printed in the shape
// Claude Code reads for it; with no gate on, the output is what it always was.
func RunAnswer(ctx context.Context, event string, r io.Reader, d Deps) (Answer, error) {
	var in Input
	if err := json.NewDecoder(io.LimitReader(r, 64<<20)).Decode(&in); err != nil {
		return Answer{}, fmt.Errorf("hook input: %w", err)
	}
	if event != "" {
		in.Event = event
	}
	o, err := handle(ctx, in, d)
	var out any
	switch {
	case o.Block != "":
		out = map[string]string{"decision": "block", "reason": o.Block}
	case o.Deny != "":
		h := map[string]string{"hookEventName": in.Event, "permissionDecision": "deny", "permissionDecisionReason": o.Deny}
		if o.Context != "" {
			h["additionalContext"] = o.Context
		}
		out = map[string]any{"hookSpecificOutput": h}
	case o.Context != "":
		out = map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": in.Event, "additionalContext": o.Context}}
	}
	a := Answer{Runs: o.Runs}
	if out != nil {
		var b bytes.Buffer
		if werr := json.NewEncoder(&b).Encode(out); werr != nil {
			err = errors.Join(err, werr)
		} else {
			a.Out = b.Bytes()
		}
	}
	return a, err
}

// Run is RunAnswer writing what to print to w; the first-use runs are dropped (a caller that makes them, the hook
// client on the caller's host, uses RunAnswer). What is printed is written even when the recording failed: the
// returned error is for the log.
func Run(ctx context.Context, event string, r io.Reader, w io.Writer, d Deps) error {
	a, err := RunAnswer(ctx, event, r, d)
	if len(a.Out) > 0 {
		if _, werr := w.Write(a.Out); werr != nil {
			err = errors.Join(err, werr)
		}
	}
	return err
}

// Out is what one event answers: the context to inject; for PreToolUse a gate's refusal, for Stop a gate's block; for
// PreToolUse, when nothing refused the call, the first-use runs the caller makes on its own host (internal/helprun).
type Out struct {
	Context, Deny, Block string
	Runs                 []hookon.Run
}

// Handle records one event and returns the context to inject, "" for none.
func Handle(ctx context.Context, in Input, d Deps) (string, error) {
	o, err := handle(ctx, in, d)
	return o.Context, err
}

// handle records one event and returns what it answers.
func handle(ctx context.Context, in Input, d Deps) (Out, error) {
	// the key every read and write of this event acts for is the hook's own default: the one project it may meet new
	ctx = store.WithOwn(ctx, d.project(in))
	d.seen = &seenReader{path: in.TranscriptPath} // gates and notes of this event read the transcript once, if at all

	now := d.Now()
	h := d.Config.Hooks
	ev := store.Event{Time: now, Event: in.Event, Session: in.SessionID, Cwd: in.Cwd}
	var text, block string
	errs := []error{d.drain(ctx)}
	if roles, err := d.Store.RolesOut(ctx); err != nil {
		errs = append(errs, fmt.Errorf("the system roles are not read, the defaults hold: %w", err))
	} else {
		d.roles = roles.Roles
		for _, w := range roles.Warnings { // logged with the event's errors; the event goes on
			errs = append(errs, errors.New("system note: "+w))
		}
	}
	if d.FirstTools == "" {
		d.FirstTools = d.roles.Prefix("first_tools")
	}
	switch in.Event {
	case "UserPromptSubmit":
		prev, ok, err := d.Store.LastEvent(ctx, in.SessionID, in.Event)
		errs = append(errs, err)
		var parts []string
		if h.On(config.PieceTime) {
			parts = append(parts, clock(now, d.Config.Location(), prev, ok)+" | "+playbook.FirstLine)
		}
		on, err := d.hookOn(ctx, in, nil, false) // first: its bad notes are named with the others'
		errs = append(errs, err)
		more, kerrs := d.promptParts(ctx, in, on.Bad)
		errs = append(errs, kerrs...)
		know, err := d.knowledge(ctx, in)
		errs = append(errs, err)
		if know != "" {
			more = append(more, know)
		}
		if on.Context != "" {
			more = append(more, on.Context)
		}
		text = strings.Join(append(parts, more...), "\n")
		ev.Input = Field(in.Prompt, h.Max())
	case "PreToolUse":
		// the call is not in the transcript yet, and this hook must stay the cheapest: no ingest
		if h.On(config.PieceTools) {
			ev.Tool, ev.ToolUseID, ev.Input = in.ToolName, in.ToolUseID, inputField(in.ToolInput, h.Max())
			errs = append(errs, d.record(ctx, ev))
		}
		// one read serves all: karma's situations, the gates' and the hook notes, the owed wakes. The gates have no piece of
		// their own (an older chatlog would refuse its name in hooks.off): with no hook/gate/ note on, they answer nothing.
		kvs, err := d.kv(ctx, in, d.shelves().Sit(), gate.PrefixOf(d.roles), hookon.PrefixOf(d.roles))
		errs = append(errs, err)
		if h.On(config.PieceKarma) {
			var err error
			text, err = d.karma(ctx, in, kvs)
			errs = append(errs, err)
		}
		// one search deadline for the event: act's autorecall and the hook notes' rags share recallBudget from here
		// (searchCtx), so together they never outlast it, whatever the embedder does
		sctx, cancel := context.WithTimeout(ctx, recallBudget)
		defer cancel()
		ctx = withSearch(ctx, sctx)
		var o Out
		{
			dec, err := d.preGates(ctx, in, kvs)
			errs = append(errs, err)
			o.Deny = dec.Deny
			if dec.Context != "" {
				text = strings.TrimPrefix(text+"\n"+dec.Context, "\n")
			}
			if o.Deny == "" { // a call a gate refused never runs: the hook notes do not see it
				on, err := d.hookOn(ctx, in, kvs, true)
				errs = append(errs, err)
				o.Deny = on.Deny
				if on.Context != "" {
					text = strings.TrimPrefix(text+"\n"+on.Context, "\n")
				}
			}
			// the first-use help: after the notes, and only for a call nothing refused: a refused call reaches it not at
			// all, no registry read (firsttools_words.md). It only plans: the caller runs the help on its own host
			if o.Deny == "" {
				runs, err := d.firstTools(ctx, in, false)
				errs = append(errs, err)
				o.Runs = runs
			}
			if o.Deny != "" && h.On(config.PieceTools) && in.ToolUseID != "" {
				// a refused call never runs, so no PostToolUse closes its row: close it here, saying why
				_, _, err := d.Store.FinishTool(ctx, in.ToolUseID, now, Field(attention.RefusedMark+strings.SplitN(o.Deny, ":", 2)[0]+"]", h.Max()))
				errs = append(errs, err)
			}
		}
		o.Context = text
		return o, errors.Join(errs...)
	case "PostToolUse", "PostToolUseFailure":
		resp := in.ToolResponse
		if in.Event == "PostToolUseFailure" { // the call failed: its error is its output
			resp, _ = json.Marshal(in.Error)
		}
		out := outputField(resp, in.ToolInput, h.Max())
		if in.Event == "PostToolUseFailure" && !in.IsInterrupt { // marked, so a reader of the rows knows the call failed
			// the mark goes on before the cap: one cut, and its "+N bytes" count stays true
			out = attention.FailedMark + redact.DotenvOutput
			if !touchesEnv(in.ToolInput) {
				out = Field(attention.FailedMark+in.Error, h.Max())
			}
		}
		var start time.Time
		ok := false
		if h.On(config.PieceTools) {
			var err error
			start, ok, err = d.Store.FinishTool(ctx, in.ToolUseID, now, out)
			errs = append(errs, err)
			if !ok { // no open PreToolUse row (or the database refused): keep the call anyway, its duration unknown
				ev.Tool, ev.ToolUseID, ev.Input, ev.Output = in.ToolName, in.ToolUseID, inputField(in.ToolInput, h.Max()), out
				errs = append(errs, d.record(ctx, ev))
			}
		}
		if h.On(config.PieceTime) {
			text = "now " + now.UTC().Format(time.RFC3339) + " UTC"
			if ok {
				loc := d.Config.Location()
				text += fmt.Sprintf(" | call started %s %s, took %.3f s", start.In(loc).Format("15:04:05"), zone(start, loc), now.Sub(start).Seconds())
			}
		}
		on, err := d.hookOn(ctx, in, nil, false)
		errs = append(errs, err)
		if on.Context != "" {
			text = strings.TrimPrefix(text+"\n"+on.Context, "\n")
		}
	case "PermissionDenied":
		// auto mode's classifier refused the call (internal/hookon/hookon_words.md, "PermissionDenied"): it never runs, so
		// no PostToolUse closes its row: close it here with the reason. Nothing is printed: 2.1.309 reads only retry at
		// this event (no additionalContext), and chatlog never asks for a retry; a note's say is owed to the next hook.
		reason := in.Reason
		if touchesEnv(in.ToolInput) {
			reason = redact.DotenvOutput
		}
		out := attention.DeniedMark + "]"
		if reason != "" {
			out = attention.DeniedMark + ": " + reason + "]"
		}
		out = Field(out, h.Max())
		if h.On(config.PieceTools) {
			_, ok, err := d.Store.FinishTool(ctx, in.ToolUseID, now, out)
			errs = append(errs, err)
			if !ok { // no open PreToolUse row: keep the call anyway
				ev.Tool, ev.ToolUseID, ev.Input, ev.Output = in.ToolName, in.ToolUseID, inputField(in.ToolInput, h.Max()), out
				errs = append(errs, d.record(ctx, ev))
			}
		}
		if in.ToolUseID == "" || in.Reason == "" {
			errs = append(errs, errors.New("PermissionDenied without tool_use_id or reason (a shape this chatlog does not know): recorded as it came"))
		}
		on, err := d.hookOn(ctx, in, nil, false)
		owed := on.Context
		if kt := tei.Clip(strings.Join(strings.Fields(know.ToolText(in.ToolName, in.ToolInput)), " "), 200); kt != "" && touchesEnv(in.ToolInput) {
			// the owed text is stored: a say's {key} (the command, cut as {key} expands it) names a dotenv file, so it
			// keeps only the file names, as the call's own row does
			owed = strings.ReplaceAll(owed, kt, envNames(in.ToolInput))
		}
		errs = append(errs, err, d.owe(ctx, in, owed))
		return Out{}, errors.Join(errs...)
	case "SessionStart":
		ev.Input = in.Source // the digest is made below, after the transcript is pushed, so it holds the latest turn
	case "PreCompact":
		ev.Input = in.Trigger
	case "SessionEnd":
		ev.Input = in.Reason
	case "Stop":
		// the turn's answer: the attention T reads the points it names; the transcript's when Claude Code sends none
		answer := in.LastAssistantMessage
		if answer == "" {
			if t, err := d.turnOf(in); err == nil { // a transcript that does not read leaves it empty; the notes log why
				answer = t.Answer
			}
		}
		ev.Input = Field(answer, h.Max())
		if h.On(config.PieceCheck) {
			errs = append(errs, d.check(ctx, in))
		}
		{
			b, err := d.stopGates(ctx, in)
			errs = append(errs, err)
			block = b
		}
		// the notes come after the gates: a gate that blocks is the one reason given, and the notes see this stop as one a
		// Stop hook already blocked, so no block note acts on it (never twice in a row, never two reasons)
		sin := in
		sin.StopHookActive = in.StopHookActive || block != ""
		on, err := d.hookOn(ctx, sin, nil, false)
		errs = append(errs, err)
		text = on.Context
		if block == "" {
			block = on.Block
		}
	case "SubagentStop":
		on, err := d.hookOn(ctx, in, nil, false)
		errs = append(errs, err)
		text = on.Context
	default:
		return Out{}, fmt.Errorf("unknown hook event %q", in.Event)
	}
	post := in.Event == "PostToolUse" || in.Event == "PostToolUseFailure" // its row was closed or written above
	if !post {
		errs = append(errs, d.record(ctx, ev))
	}
	if in.Event == "SessionStart" && h.On(config.PiecePrompt) {
		errs = append(errs, d.arm(ctx, in, now))
	}
	if in.Event == "SessionStart" || in.Event == "SessionEnd" {
		_, err := d.knowledge(ctx, in) // these two only set or remove the cursor: their text is always ""
		errs = append(errs, err)
	}
	// The transcript is read once a turn, not at every tool call: re-reading a growing exchange re-indexes its whole text
	// (measured 150 ms for a turn of a few MB), while the tool rows above already hold each call as it happens.
	if h.On(config.PieceIngest) && !post {
		since, err := search.ParseSince(d.Config.Since)
		errs = append(errs, err, push(ctx, d.Store, since, in.TranscriptPath), push(ctx, d.Store, since, in.AgentTranscriptPath))
	}
	if in.Event == "SessionStart" && h.On(config.PieceRecall) {
		digest, err := wake.DigestFor(ctx, d.Store, wake.DigestIn{Kind: wake.KindOf(in.Source), Project: d.project(in), Now: now, Limit: h.Wake(), Roles: d.roles})
		if err != nil { // the rule still goes in: a session must never start without it
			digest = playbook.Rule
		}
		text = digest
		errs = append(errs, err)
	}
	return Out{Context: text, Block: block}, errors.Join(errs...)
}

// push reads what a transcript gained since its cursor into the history: the same idempotent step the server runs.
// pushMax is the most a hook reads of one transcript: about one turn. A larger backlog (a transcript older than the
// install, a turn with huge tool output) is left to the server's next scan or `chatlog ingest --all`, so no hook waits on it.
const pushMax = 8 << 20

func push(ctx context.Context, st *store.Store, since time.Time, path string) error {
	if path == "" {
		return nil
	}
	in := &ingest.Ingester{Store: st, Limit: chunk.DefaultLimit, MaxBehind: pushMax, Since: since}
	err := in.File(ctx, path)
	switch {
	case err == nil || errors.Is(err, fs.ErrNotExist):
		return nil
	case errors.Is(err, ingest.ErrBehind):
		return fmt.Errorf("%s has over %d MB not yet read: left to the server or `chatlog ingest --all`", path, pushMax>>20)
	}
	return fmt.Errorf("ingest %s: %w", path, err)
}

// clock is the prompt's timestamp: UTC, the local time with its zone, and the time since the session's previous prompt.
func clock(now time.Time, loc *time.Location, prev time.Time, hasPrev bool) string {
	s := fmt.Sprintf("now %s UTC | %s %s", now.UTC().Format(time.RFC3339), now.In(loc).Format("2006-01-02T15:04:05-07:00"), zone(now, loc))
	if hasPrev {
		return s + " | previous prompt " + age(now.Sub(prev)) + " ago"
	}
	return s + " | first prompt of this session"
}

// zone names a location for a reader: its IANA name when it has one, else its abbreviation.
func zone(t time.Time, loc *time.Location) string {
	if n := loc.String(); n != "Local" && n != "" {
		return n
	}
	abbr, _ := t.In(loc).Zone()
	return abbr
}

// age rounds a duration to what a person reads: seconds under an hour, minutes above.
func age(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Hour {
		return d.Round(time.Second).String()
	}
	return d.Round(time.Minute).String()
}

// Field is a stored text: secrets redacted by shape first, then capped at max bytes on a rune boundary, with a marker
// saying how much was left out. Redacting before the cut means a secret is never stored half, past the redactor's reach.
func Field(s string, max int) string {
	s = redact.String(s)
	if len(s) <= max {
		return s
	}
	kept := tei.Clip(s, max)
	return kept + fmt.Sprintf("…[+%d bytes]", len(s)-len(kept))
}

// inputField is a tool's input as stored. When the call touches a dotenv file only the file names are kept, not even
// the command: such a file is all values, and value shapes are not enough to find every secret in it.
func inputField(input json.RawMessage, max int) string {
	if touchesEnv(input) {
		return Field(envNames(input), max)
	}
	return Field(text(input), max)
}

// outputField is a tool's output as stored; nothing of it when the input touches a dotenv file.
func outputField(output, input json.RawMessage, max int) string {
	if touchesEnv(input) {
		return redact.DotenvOutput
	}
	return Field(text(output), max)
}

// touchesEnv says whether any string in a tool's input names a dotenv file.
func touchesEnv(input json.RawMessage) bool {
	found := false
	walkStrings(input, func(s string) {
		if len(redact.DotenvNames(s)) > 0 {
			found = true
		}
	})
	return found
}

// envNames is the dotenv file names in the input, so the call stays findable by its file.
func envNames(input json.RawMessage) string {
	var keep []string
	walkStrings(input, func(s string) {
		for _, m := range redact.DotenvNames(s) {
			keep = append(keep, m)
		}
	})
	return redact.DotenvCall(keep)
}

func walkStrings(raw json.RawMessage, f func(string)) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return
	}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			f(x)
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
}

// text is a JSON value as a person reads it: a string's own text, anything else compact JSON.
func text(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}

// LogPath is the file a failing hook writes to, in the data dir.
func LogPath(dataDir string) string { return filepath.Join(dataDir, "hooks.log") }

// Rotate moves a log over 1 MB aside to <path>.1, replacing the one before: a log never takes more than about 2 MB.
func Rotate(p string) {
	if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 {
		os.Rename(p, p+".1")
	}
}

// Log appends one line to the hook log, keeping it under about 1 MB by moving a full log aside once.
func Log(dataDir string, now time.Time, format string, args ...any) {
	p := LogPath(dataDir)
	Rotate(p)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", now.UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
}
