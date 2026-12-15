// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/transcript: it turns the lines of a Claude Code transcript into exchanges
// (the user's message, what the assistant did, its answer), and decides which user entries the harness injected. It
// reads no file and calls nothing: the shell reads the lines, hands them in one at a time with the state the last line
// left, and hands the secret redaction in as plain funcs (Redaction), so no sibling package is imported here.
//
// Intent: the parsing, mapping and decisions of a transcript are testable offline. Invariants: std allowlist only; every
// exported func takes one In and returns one Out; no clock (a row's timestamp is parsed, never read from the machine).
// Promise: the same In gives the same Out; Feed and End together give what internal/transcript.Read gave before.
package domain

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
)

// PartKind says what a step inside an exchange is.
type PartKind int

// The kinds of a Part. Only ToolOutput, Machine and ToolCall may ever be cut from the embedded text.
const (
	Text PartKind = iota
	ToolCall
	ToolOutput
	Machine
)

// Part is one step between the user's words and the answer. A ToolCall carries when it started and, once its result
// came, how long it took and whether the tool reported an error; its ToolOutput carries the same Error.
type Part struct {
	Kind  PartKind
	Name  string // the tool's name for a ToolCall
	Text  string
	ID    string        // the tool_use id, joining a call to its result
	Time  time.Time     // a ToolCall's start
	Took  time.Duration // a ToolCall's duration: its result's time minus its start; 0 while no result came
	Error bool          // the tool's result was an error
}

// Exchange is one message of the user's and everything up to the next one. All text is already redacted.
type Exchange struct {
	UUID    string // of the row holding the user's message: stable across re-reads and across a resumed copy
	Session string
	Agent   string // set when the user typed into a subagent's window
	Cwd     string
	Source  string
	Offset  int64 // where the opening line starts in the file
	Time    time.Time
	End     time.Time
	Words   string
	Answer  string // the last assistant text
	Parts   []Part
	Closed  bool // false while no later message of the user's has been seen
}

// Redaction is the secret redaction the shell hands in: String cuts secrets from a text; DotenvNames lists the dotenv
// files a command names (none: nil), DotenvCall is the text kept of such a call and DotenvOutput the text kept of its
// output. A nil func leaves the text as it is.
type Redaction struct {
	String       func(string) string
	DotenvNames  func(string) []string
	DotenvCall   func([]string) string
	DotenvOutput string
}

func (r Redaction) redact(s string) string {
	if r.String == nil {
		return s
	}
	return r.String(s)
}

func (r Redaction) dotenv(s string) (string, bool) {
	if r.DotenvNames == nil || r.DotenvCall == nil {
		return s, false
	}
	names := r.DotenvNames(s)
	if len(names) == 0 {
		return s, false
	}
	return r.DotenvCall(names), true
}

type origin struct {
	Kind string `json:"kind"`
}

func originKind(o *origin) string {
	if o == nil {
		return ""
	}
	return o.Kind
}

type row struct {
	Type            string      `json:"type"`
	UUID            string      `json:"uuid"`
	SessionID       string      `json:"sessionId"`
	AgentID         string      `json:"agentId"`
	Cwd             string      `json:"cwd"`
	Timestamp       string      `json:"timestamp"`
	IsMeta          bool        `json:"isMeta"`
	IsSidechain     bool        `json:"isSidechain"`
	IsCompact       bool        `json:"isCompactSummary"`
	TranscriptOnly  bool        `json:"isVisibleInTranscriptOnly"`
	IsAPIError      bool        `json:"isApiErrorMessage"`
	ScheduledTaskID string      `json:"scheduledTaskId"`
	Origin          *origin     `json:"origin"`
	Message         *message    `json:"message"`
	Attachment      *attachment `json:"attachment"`
}

type message struct {
	Content json.RawMessage `json:"content"`
}

type attachment struct {
	Type        string          `json:"type"`
	Prompt      json.RawMessage `json:"prompt"`
	Origin      *origin         `json:"origin"`
	CommandMode string          `json:"commandMode"`
	IsMeta      bool            `json:"isMeta"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Name      string          `json:"name"`
	ID        string          `json:"id"`          // tool_use
	ToolUseID string          `json:"tool_use_id"` // tool_result
	IsError   bool            `json:"is_error"`    // tool_result
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
}

// machinePrefixes are the texts Claude Code itself puts in the person's role. Older transcripts carry no origin, so the
// text is all there is. Other harnesses' texts come from the reader (Config.Machine: the system text machine-prefixes).
var machinePrefixes = []string{
	"<task-notification", "<agent-message", "<local-command", "<bash-stdout", "<bash-stderr",
	"[Request interrupted", "Another Claude session", "Stop hook feedback", "Base directory for this skill",
	"This session is being continued", "Caveat:",
}

// MachinePrefixesIn is a text of one prefix a line (the system text machine-prefixes).
type MachinePrefixesIn struct{ Text string }

// MachinePrefixesOut is the prefixes: each line trimmed, blank lines left out.
type MachinePrefixesOut struct{ Prefixes []string }

// MachinePrefixes reads a text of one prefix a line: each line trimmed, blank lines left out.
func MachinePrefixes(in MachinePrefixesIn) MachinePrefixesOut {
	var out []string
	for _, l := range strings.Split(in.Text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return MachinePrefixesOut{Prefixes: out}
}

var (
	reminderRE = regexp.MustCompile(`(?s)<system-reminder[^>]*>.*?</system-reminder>`)
	cmdNameRE  = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	cmdArgsRE  = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
)

func clean(s string) string { return strings.TrimSpace(reminderRE.ReplaceAllString(s, "")) }

func isMachineText(s string, more []string) bool {
	for _, p := range slices.Concat(machinePrefixes, more) {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// InjectedIn is one user entry as the harness wrote it: its text and, when the transcript records it, who produced it.
type InjectedIn struct {
	Text      string   // the entry's text; system reminders in it are passed over
	Origin    string   // origin.kind: "human" is the person
	HasOrigin bool     // the entry carries an origin; older transcripts do not, and then only the text can tell
	Scheduled bool     // the entry has a scheduledTaskId
	Machine   []string // text prefixes of other harnesses, beside Claude Code's own (machinePrefixes)
}

// InjectedOut says the entry was put in the person's role by the harness.
type InjectedOut struct{ Injected bool }

// Injected says whether a user entry was put in the person's role by the harness instead of typed by the person: an
// origin that is not human (any other kind is a machine's), a scheduled task, or a text that opens like one of
// machinePrefixes or in.Machine. It is the one answer to "did the person type this", for the exchanges here and for the
// turns the gates count: a new Claude Code shape is one line in machinePrefixes, another harness's a line of the system
// text machine-prefixes.
func Injected(in InjectedIn) InjectedOut {
	if in.HasOrigin && in.Origin != "human" {
		return InjectedOut{Injected: true}
	}
	return InjectedOut{Injected: in.Scheduled || isMachineText(clean(in.Text), in.Machine)}
}

// humanText rewrites a slash command to what the user typed.
func humanText(s string) string {
	if !strings.HasPrefix(s, "<command-") {
		return s
	}
	name := cmdNameRE.FindStringSubmatch(s)
	if name == nil {
		return s
	}
	out := strings.TrimSpace(name[1])
	if args := cmdArgsRE.FindStringSubmatch(s); args != nil && strings.TrimSpace(args[1]) != "" {
		out += " " + strings.TrimSpace(args[1])
	}
	return out
}

// contentText reads a content field that is a string or a list of blocks.
func contentText(raw json.RawMessage) (string, []block) {
	if len(raw) == 0 {
		return "", nil
	}
	var s string
	if raw[0] == '"' {
		if json.Unmarshal(raw, &s) != nil {
			return "", nil
		}
		return s, nil
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) != nil {
		return "", nil
	}
	var b strings.Builder
	for _, bl := range blocks {
		if bl.Type == "text" {
			b.WriteString(bl.Text)
		}
	}
	return b.String(), blocks
}

// toolInput shows a command as itself and anything else as its JSON.
func toolInput(raw json.RawMessage) string {
	var in struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(raw, &in) == nil && in.Command != "" {
		return in.Command
	}
	return string(raw)
}

// toolOutput flattens a tool_result's content; an image is named, not kept.
func toolOutput(raw json.RawMessage) string {
	text, blocks := contentText(raw)
	for _, b := range blocks {
		if b.Type == "image" {
			text += "[image]"
		}
	}
	return clean(text)
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// FinishIn is an exchange whose last text is not yet its answer.
type FinishIn struct{ Exchange Exchange }

// FinishOut is the exchange with the last text moved to Answer.
type FinishOut struct{ Exchange Exchange }

// Finish moves the last text to Answer: one rule for every source of exchanges (Claude transcripts, Hermes sessions).
func Finish(in FinishIn) FinishOut { return FinishOut{Exchange: finish(in.Exchange)} }

func finish(e Exchange) Exchange {
	for i := len(e.Parts) - 1; i >= 0; i-- {
		if e.Parts[i].Kind == Text {
			e.Answer = e.Parts[i].Text
			e.Parts = append(e.Parts[:i:i], e.Parts[i+1:]...)
			break
		}
	}
	return e
}

// Config is what one read of a file knows beside its lines: the file's path as the exchanges name it (Source) and its
// base name (Base), whether it is a subagent's file, the machine prefixes of other harnesses and the redaction.
type Config struct {
	Source  string
	Base    string
	IsSub   bool
	Machine []string
	Redact  Redaction
}

// State is what a read holds between lines: the exchange being read, the assistant uuids seen in this read (a resume
// may repeat them) and the tool_use ids whose input names a dotenv file (their output is not kept). The zero State
// starts a read; the caller hands FeedOut.State to the next Feed.
type State struct {
	Cur  *Exchange
	Seen map[string]bool
	Env  map[string]bool
}

// builder holds the exchange being read.
type builder struct {
	cfg  Config
	cur  *Exchange
	seen map[string]bool
	env  map[string]bool
}

// open starts an exchange from the user's words. It returns the exchange it closes, if any.
func (b *builder) open(r row, words string, offset int64) *Exchange {
	if b.cur != nil && b.cur.Words == words && len(b.cur.Parts) == 0 {
		return nil // the queued copy of a message and its own row, side by side
	}
	var closed *Exchange
	if b.cur != nil {
		e := finish(*b.cur)
		e.Closed = true
		closed = &e
	}
	t := parseTime(r.Timestamp)
	b.cur = &Exchange{UUID: r.UUID, Session: r.SessionID, Cwd: r.Cwd, Source: b.cfg.Source, Offset: offset, Time: t, End: t, Words: words}
	if b.cfg.IsSub {
		b.cur.Agent = r.AgentID
		if b.cur.Agent == "" {
			b.cur.Agent = strings.TrimSuffix(strings.TrimPrefix(b.cfg.Base, "agent-"), ".jsonl")
		}
	}
	if b.cur.Session == "" {
		b.cur.Session = strings.TrimSuffix(b.cfg.Base, ".jsonl")
	}
	return closed
}

func (b *builder) add(r row, p Part) {
	if b.cur == nil {
		return
	}
	p.Text = b.cfg.Redact.redact(p.Text)
	b.cur.Parts = append(b.cur.Parts, p)
	if t := parseTime(r.Timestamp); !t.IsZero() {
		b.cur.End = t
	}
	if b.cur.Cwd == "" {
		b.cur.Cwd = r.Cwd
	}
}

// result closes the call a tool_result answers: its duration and whether it failed.
func (b *builder) result(id string, at time.Time, isError bool) {
	if b.cur == nil || id == "" {
		return
	}
	for i := len(b.cur.Parts) - 1; i >= 0; i-- {
		p := &b.cur.Parts[i]
		if p.Kind == ToolCall && p.ID == id {
			if !p.Time.IsZero() && !at.IsZero() && at.After(p.Time) {
				p.Took = at.Sub(p.Time)
			}
			p.Error = isError
			return
		}
	}
}

// feed takes one row and returns an exchange it closed.
func (b *builder) feed(r row, offset int64) *Exchange {
	if r.IsSidechain && !b.cfg.IsSub {
		return nil
	}
	switch r.Type {
	case "assistant":
		if r.Message == nil || r.IsAPIError || b.seen[r.UUID] {
			return nil
		}
		b.seen[r.UUID] = true
		_, blocks := contentText(r.Message.Content)
		for _, bl := range blocks {
			switch bl.Type {
			case "text":
				if t := strings.TrimSpace(bl.Text); t != "" {
					b.add(r, Part{Kind: Text, Text: t})
				}
			case "tool_use":
				p := Part{Kind: ToolCall, Name: bl.Name, Text: toolInput(bl.Input), ID: bl.ID, Time: parseTime(r.Timestamp)}
				// a dotenv file is all values: keep only its name, here and in the call's output
				if text, ok := b.cfg.Redact.dotenv(p.Text); ok {
					p.Text = text
					b.env[bl.ID] = true
				}
				b.add(r, p)
			}
		}
	case "user":
		return b.feedUser(r, offset)
	case "attachment":
		a := r.Attachment
		if a == nil || a.Type != "queued_command" {
			return nil
		}
		// Origin human is the person, also in a subagent's window; any other origin is an agent's, even when it quotes
		// the person. A queued command with no origin is the person's only when it is a prompt and not meta.
		text, _ := contentText(a.Prompt)
		text = clean(text)
		if text == "" {
			return nil
		}
		injected := Injected(InjectedIn{Text: text, Origin: originKind(a.Origin), HasOrigin: a.Origin != nil, Machine: b.cfg.Machine}).Injected
		if injected || a.Origin == nil && (a.CommandMode != "prompt" || a.IsMeta) {
			b.add(r, Part{Kind: Machine, Text: text})
			return nil
		}
		return b.open(r, b.cfg.Redact.redact(humanText(text)), offset)
	}
	return nil
}

func (b *builder) feedUser(r row, offset int64) *Exchange {
	if r.Message == nil {
		return nil
	}
	text, blocks := contentText(r.Message.Content)
	for _, bl := range blocks {
		if bl.Type == "tool_result" {
			b.result(bl.ToolUseID, parseTime(r.Timestamp), bl.IsError)
			out := toolOutput(bl.Content)
			if b.env[bl.ToolUseID] {
				out = b.cfg.Redact.DotenvOutput
			}
			b.add(r, Part{Kind: ToolOutput, Text: out, ID: bl.ToolUseID, Error: bl.IsError})
		}
	}
	text = clean(text)
	if text == "" {
		return nil
	}
	if r.IsMeta || r.IsCompact || r.TranscriptOnly {
		return nil
	}
	machine := Injected(InjectedIn{Text: text, Origin: originKind(r.Origin), HasOrigin: r.Origin != nil, Scheduled: r.ScheduledTaskID != "", Machine: b.cfg.Machine}).Injected
	if r.Origin == nil && r.IsSidechain {
		machine = true // a subagent's brief: written by the agent that started it
	}
	if machine {
		if !strings.HasPrefix(text, "[Request interrupted") {
			b.add(r, Part{Kind: Machine, Text: text})
		}
		return nil
	}
	return b.open(r, b.cfg.Redact.redact(humanText(text)), offset)
}

// FeedIn is one line of the file (its bytes as read, the newline too), the offset where it starts, the read's Config
// and the State the last line left.
type FeedIn struct {
	Config Config
	State  State
	Line   []byte
	Offset int64
}

// FeedOut is the State after the line, the exchange the line closed (nil when none) and, with it, the offset of the
// exchange now open: where a later read may start from. A complete line that is not JSON is passed over.
type FeedOut struct {
	State  State
	Closed *Exchange
	Next   int64
}

// Feed takes one line and returns the state after it and the exchange it closed, if any.
func Feed(in FeedIn) FeedOut {
	b := &builder{cfg: in.Config, cur: in.State.Cur, seen: in.State.Seen, env: in.State.Env}
	if b.seen == nil {
		b.seen = map[string]bool{}
	}
	if b.env == nil {
		b.env = map[string]bool{}
	}
	var closed *Exchange
	var r row
	if json.Unmarshal(in.Line, &r) == nil {
		closed = b.feed(r, in.Offset)
	}
	out := FeedOut{State: State{Cur: b.cur, Seen: b.seen, Env: b.env}, Closed: closed}
	if closed != nil && b.cur != nil {
		out.Next = b.cur.Offset
	}
	return out
}

// EndIn is the State after the last line and the end of the last complete line.
type EndIn struct {
	State  State
	ReadTo int64
}

// EndOut is what a read leaves behind: the exchange not yet closed by a later message (nil when none) and where the
// next read must start: the opening line of Open, or ReadTo.
type EndOut struct {
	Open   *Exchange
	Cursor int64
}

// End finishes a read: the cursor stands at the line that opens the open exchange, so a later read rebuilds it whole.
func End(in EndIn) EndOut {
	out := EndOut{Cursor: in.ReadTo}
	if in.State.Cur != nil {
		e := finish(*in.State.Cur)
		out.Open = &e
		out.Cursor = e.Offset
	}
	return out
}
