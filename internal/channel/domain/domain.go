// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of the channel: over plain values (an event line, the session's filter, the held
// knowledge state, the bytes of the events file) it decides what notification a line makes, how the knowledge debounce
// moves, what the knowledge window is, and where the finished lines of the file end. It reads no file, clock, role set
// or store and starts no goroutine: the shell (internal/channel) holds those ports and the sibling packages, and
// translate.go there maps them into the In values here.
//
// Intent: the decisions of the channel are testable offline, one In -> one Out. Invariants: every exported func takes
// one In by value and returns one Out; the same In gives the same Out; time comes in as a value. Promise: the shell's
// exported API and the bytes of every notification are as before the split.
package domain

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Notification is the params of one notifications/claude/channel: Content is the body of the <channel> tag, each Meta
// entry an attribute (keys are identifiers: letters, digits and underscores).
type Notification struct {
	Content string            `json:"content"`
	Meta    map[string]string `json:"meta"`
}

// Filter is what this session wants: its own project's events and the global ones, under one of the prefixes; and, when
// Knowledge is on, the knowledge lines.
type Filter struct {
	// Projects are the names this session's project goes by.
	Projects []string
	// Prefixes are queue prefixes; "team/" takes team/x and team/x/y, never teamx.
	Prefixes []string
	// Knowledge takes the knowledge lines.
	Knowledge bool
	// Mode narrows the knowledge lines: ModeScoped takes only a line scoped to the session's own node; any other value,
	// the zero one too, is ModeAll.
	Mode Mode
}

// TranslateIn is one line of the events file, the session's filter and what the sibling packages said that the decision
// needs: the knowledge queue's prefix, the store's global prefix and project name, whether a scope is one this session's
// wake follows, and the line a knowledge note with no item is told as.
type TranslateIn struct {
	Line   []byte
	Filter Filter

	KnowledgePrefix, GlobalPrefix, GlobalProject string
	// Followed says whether the session's wake follows a scope; asked only for a knowledge line that names scopes, and
	// not in ModeScoped (there the own node alone decides).
	Followed func(scope string) bool
	// OwnNode says whether a scope is the session's own node; asked only for a knowledge line in ModeScoped, where it alone
	// decides (Followed is not asked); nil: no scope is own.
	OwnNode func(scope string) bool
	// KnowledgeLine is the line of a knowledge note of this key with no head.
	KnowledgeLine func(key string) string
	// Session is this session's own id ("" when the server does not know it); Coord is asked for the id of the session
	// that coordinates agent <name> in a project (the note CoordNotePrefix+name; "" when none), only for an agent/ line
	// that passed the prefix and project checks; nil: no coordinator (see Deliver). Born is asked for the SessionStart
	// source of that coordinator session ("" when unknown), only when the coordinator differs from Session; nil: "".
	Session string
	Coord   func(project, agent string) string
	Born    func(session string) string
}

// TranslateOut is the notification to send, or why the line is not sent (Skip is set and Send is false). Knowledge says
// the note is a knowledge piece, which the emitter may hold for a batch.
type TranslateOut struct {
	Send      bool
	Note      Notification
	Skip      string
	Knowledge bool
}

// Translate turns one event line into a notification when the filter wants it.
func Translate(in TranslateIn) TranslateOut {
	if len(bytes.TrimSpace(in.Line)) == 0 {
		return TranslateOut{Skip: "an empty line"}
	}
	var e event
	if err := json.Unmarshal(in.Line, &e); err != nil {
		return TranslateOut{Skip: "not an event line: " + err.Error()}
	}
	if e.Prefix == "" {
		return TranslateOut{Skip: "the line names no prefix"}
	}
	// a knowledge line carries its kind; a queue a user named "knowledge" has none and stays a queue push
	if e.Prefix == in.KnowledgePrefix && e.Kind != "" {
		return knowledge(e, in)
	}
	if !slices.ContainsFunc(in.Filter.Prefixes, func(p string) bool { return under(e.Prefix, p) }) {
		return TranslateOut{Skip: "prefix " + e.Prefix + " is not listed"}
	}
	global := strings.HasPrefix(e.Prefix, in.GlobalPrefix) || e.Project == in.GlobalProject
	// an empty project names no project: a filter that holds "" (a resolver that answered nothing) never takes it
	if !global && (e.Project == "" || !slices.Contains(in.Filter.Projects, e.Project)) {
		return TranslateOut{Skip: "another project's event (" + e.Project + ")"}
	}
	// an agent's push goes to the session that coordinates the agent; the note is read only when this session knows its id
	coord := ""
	if name, ok := agentName(e.Prefix); ok && in.Coord != nil && strings.TrimSpace(in.Session) != "" {
		coord = in.Coord(e.Project, name)
	}
	d := Deliver(DeliverIn{Prefix: e.Prefix, Coord: coord, Own: in.Session})
	if !d.Send && in.Born != nil {
		// a mismatch: the coordinator may be this session's successor after a clear or compaction, so ask how it began
		d = Deliver(DeliverIn{Prefix: e.Prefix, Coord: coord, Own: in.Session, CoordBorn: in.Born(strings.TrimSpace(coord))})
	}
	if !d.Send {
		return TranslateOut{Skip: d.Skip}
	}
	item := e.Item
	if item == "" {
		item = e.Key // a line from a server that did not write the item yet
	}
	seq := strconv.Itoa(e.Seq)
	return TranslateOut{Send: true, Note: Notification{
		Content: content(e.Prefix + " " + seq + " " + item),
		Meta:    map[string]string{"prefix": attr(e.Prefix), "seq": seq, "key": attr(e.Key), "project": attr(e.Project)},
	}}
}

// knowledge translates a knowledge line: "knowledge: <key> - <head>" with the key and the kind as meta.
func knowledge(e event, in TranslateIn) TranslateOut {
	switch {
	case !in.Filter.Knowledge:
		return TranslateOut{Skip: "knowledge is off"}
	case e.Project != in.GlobalProject:
		return TranslateOut{Skip: "a knowledge line of a project (" + e.Project + "): only global notes are pushed"}
	case e.Key == "":
		return TranslateOut{Skip: "a knowledge line names no key"}
	case in.Filter.Mode == ModeScoped:
		if in.OwnNode == nil || !slices.ContainsFunc(e.Scopes, in.OwnNode) {
			return TranslateOut{Skip: "knowledge mode scoped: the line is not scoped to this session's own node (scopes: " + strings.Join(e.Scopes, ", ") + ")"}
		}
	case len(e.Scopes) > 0 && !slices.ContainsFunc(e.Scopes, in.Followed):
		return TranslateOut{Skip: "scoped knowledge (" + strings.Join(e.Scopes, ", ") + ") this session's wake does not follow"}
	}
	item := e.Item
	if item == "" {
		item = in.KnowledgeLine(e.Key)
	}
	return TranslateOut{Send: true, Knowledge: true, Note: Notification{
		Content: content(item),
		Meta:    map[string]string{"key": attr(e.Key), "kind": attr(e.Kind)},
	}}
}

// event is one line of the events file as this package reads it (kvq writes it; an unknown field is ignored). The
// scopes travel under kvq's field name.
type event struct {
	Project string   `json:"project"`
	Prefix  string   `json:"prefix"`
	Seq     int      `json:"seq"`
	Key     string   `json:"key"`
	Item    string   `json:"item"`
	Kind    string   `json:"kind"`
	Scopes  []string `json:"islands"`
}

// under says whether prefix is p or below it, on a segment boundary; an empty p names nothing.
func under(prefix, p string) bool {
	p = strings.TrimSuffix(p, "/")
	return p != "" && (prefix == p || strings.HasPrefix(prefix, p+"/"))
}

// DefaultWindow is the knowledge window when the note is missing, not read yet, or bad.
const DefaultWindow = 30 * time.Second

// MinWindow is the shortest window a note may set: a shorter one debounces nothing. A note under it is bad: the default.
const MinWindow = time.Second

// BatchKeys is how many keys a batch names: ten keys of a typical 20-50 bytes keep the line well under ContentMax and
// readable at a glance; the count says how many there are, and kv_read finds the rest.
const BatchKeys = 10

// WindowNoteIn is the store's global prefix and the hooks prefix of the roles.
type WindowNoteIn struct{ GlobalPrefix, HooksPrefix string }

// WindowNoteOut is the global note whose first word is the knowledge window.
type WindowNoteOut struct{ Note string }

// WindowNote is the key of the knowledge window note: channel/knowledge/window under the hooks prefix, global.
func WindowNote(in WindowNoteIn) WindowNoteOut {
	return WindowNoteOut{Note: in.GlobalPrefix + in.HooksPrefix + "channel/knowledge/window"}
}

// ParseWindowIn is the name of the note and its value as read.
type ParseWindowIn struct{ Note, Value string }

// ParseWindowOut is the window and, for a bad value, one line saying so.
type ParseWindowOut struct {
	Window time.Duration
	Warn   string
}

// ParseWindow reads the value of the note, its first word (the rest may say why): the window and, for a bad value, one
// line saying so. Empty is the default; a value that is not a Go duration of at least MinWindow is the default too (not
// clamped: a value that low is a mistake, and the default is the one tested), never a stop.
func ParseWindow(in ParseWindowIn) ParseWindowOut {
	word := strings.Fields(in.Value)
	if len(word) == 0 {
		return ParseWindowOut{Window: DefaultWindow}
	}
	if d, err := time.ParseDuration(word[0]); err == nil && d >= MinWindow {
		return ParseWindowOut{Window: d}
	}
	return ParseWindowOut{Window: DefaultWindow, Warn: "channel: the knowledge window " + in.Note + " = " + strconv.Quote(in.Value) + " is not a Go duration of at least " + MinWindow.String() + " (45s, 2m): " + DefaultWindow.String() + " is used"}
}

// Piece is one held knowledge note and its key.
type Piece struct {
	Key  string
	Note Notification
}

// State is the knowledge debounce between two steps: the first piece of a quiet session goes at once and opens a window
// (Open, Opener is its key); the pieces that come in it are held (Held, in the order their keys first came) and go as
// one batch when it ends. Gen is the current window's number: a timer of another window does nothing.
type State struct {
	Open   bool
	Gen    int
	Opener string
	Held   []Piece
}

// TakeIn is the state and a knowledge piece that came.
type TakeIn struct {
	State State
	Key   string
	Note  Notification
}

// TakeOut is the new state; Now says the piece goes at once (it opened a window), and Arm that the window's timer must
// be armed for State.Gen.
type TakeOut struct {
	State State
	Now   bool
	Arm   bool
}

// Take says whether a knowledge piece goes now (it opens a window); otherwise it is held. A key counts once per window:
// the opener's key again is dropped, a held key again keeps its place and takes the newest note.
func Take(in TakeIn) TakeOut {
	s := in.State
	if !s.Open {
		return TakeOut{State: State{Open: true, Gen: s.Gen + 1, Opener: in.Key}, Now: true, Arm: true}
	}
	held := slices.Clone(s.Held)
	i := slices.IndexFunc(held, func(p Piece) bool { return p.Key == in.Key })
	switch {
	case i >= 0:
		held[i].Note = in.Note
	case in.Key != s.Opener:
		held = append(held, Piece{Key: in.Key, Note: in.Note})
	}
	s.Held = held
	return TakeOut{State: s}
}

// FireIn is the state and the number of the window whose timer fired.
type FireIn struct {
	State State
	Gen   int
}

// FireOut is the new state; Taken says the window was the current one and was closed, Batch the notification of what it
// held (Has false: nothing held).
type FireOut struct {
	State State
	Taken bool
	Batch Notification
	Has   bool
}

// Fire ends window Gen: it takes what is held and closes the window; a window that is not the current one does nothing.
func Fire(in FireIn) FireOut {
	s := in.State
	if in.Gen != s.Gen {
		return FireOut{State: s}
	}
	b := Batch(BatchIn{Held: s.Held})
	s.Held, s.Open, s.Opener = nil, false, ""
	return FireOut{State: s, Taken: true, Batch: b.Note, Has: b.Ok}
}

// EndIn is the state when the session ends.
type EndIn struct{ State State }

// EndOut is the new state (closed, a next window's number: a timer of the old one finds its window gone) and what was
// still held as one notification (Has false: nothing held).
type EndOut struct {
	State State
	Batch Notification
	Has   bool
}

// End closes the window and gives what is still held.
func End(in EndIn) EndOut {
	s := in.State
	b := Batch(BatchIn{Held: s.Held})
	s.Held, s.Open, s.Opener, s.Gen = nil, false, "", s.Gen+1
	return EndOut{State: s, Batch: b.Note, Has: b.Ok}
}

// BatchIn is the held pieces.
type BatchIn struct{ Held []Piece }

// BatchOut is the pieces as one notification (Ok false: nothing held).
type BatchOut struct {
	Note Notification
	Ok   bool
}

// Batch is the held pieces as one notification: one piece is its own; more are "knowledge: N new/changed notes: k1 k2 ..."
// naming the first BatchKeys keys and how many more, with meta kind=batch and count=N.
func Batch(in BatchIn) BatchOut {
	held := in.Held
	switch len(held) {
	case 0:
		return BatchOut{}
	case 1:
		return BatchOut{Note: held[0].Note, Ok: true}
	}
	keys := make([]string, 0, BatchKeys)
	for _, p := range held[:min(len(held), BatchKeys)] {
		keys = append(keys, p.Key)
	}
	line := "knowledge: " + strconv.Itoa(len(held)) + " new/changed notes: " + strings.Join(keys, " ")
	if more := len(held) - len(keys); more > 0 {
		line += " (+" + strconv.Itoa(more) + " more)"
	}
	return BatchOut{Note: Notification{Content: content(line), Meta: map[string]string{"kind": "batch", "count": strconv.Itoa(len(held))}}, Ok: true}
}

// ReadMax bounds one read of the file: what was appended past it is read on the next turn of the loop.
const ReadMax = 1 << 20

// PlanIn is where the follower is (its offset) and the file's length now.
type PlanIn struct{ Off, Size int64 }

// PlanOut is the offset to read from; Reset says the file got shorter (was replaced), so the unfinished part is
// dropped; Read says there is something to read.
type PlanOut struct {
	Off   int64
	Reset bool
	Read  bool
}

// Plan says whether the file has bytes past the offset. A file shorter than the offset was replaced (rotated, removed
// and made again): it is read from its start.
func Plan(in PlanIn) PlanOut {
	off, reset := in.Off, false
	if in.Size < off {
		off, reset = 0, true
	}
	return PlanOut{Off: off, Reset: reset, Read: in.Size != off}
}

// SplitIn is the offset the bytes were read from, the unfinished part kept from before, the bytes and the file's length.
type SplitIn struct {
	Off     int64
	Partial []byte
	Data    []byte
	Size    int64
}

// LinesOut is what one read found: the finished lines, More when the read stopped at ReadMax with more to read, and
// Dropped, the bytes of an unfinished line thrown away because it grew past ReadMax without a newline (no push writes
// such a line; the rest of it, when its newline comes, is read as a line that is not an event and skipped).
type LinesOut struct {
	Lines   [][]byte
	More    bool
	Dropped int
}

// SplitOut is the new offset, the unfinished part to keep and what the read found.
type SplitOut struct {
	Off     int64
	Partial []byte
	Lines   LinesOut
}

// Split joins the kept part and the new bytes and returns the finished lines; an unfinished last line waits for its
// newline.
func Split(in SplitIn) SplitOut {
	off := in.Off + int64(len(in.Data))
	buf := append(bytes.Clone(in.Partial), in.Data...)
	end := bytes.LastIndexByte(buf, '\n')
	var out LinesOut
	if end >= 0 {
		for line := range bytes.SplitSeq(buf[:end], []byte{'\n'}) {
			out.Lines = append(out.Lines, line)
		}
	}
	partial := bytes.Clone(buf[end+1:]) // end is -1 without a newline: all of buf
	if len(partial) > ReadMax {
		out.Dropped, partial = len(partial), nil
	}
	out.More = off < in.Size
	return SplitOut{Off: off, Partial: partial, Lines: out}
}

// ContentMax bounds the content in bytes: a push's item is at most 300, a line written by other hands is cut here.
const ContentMax = 1024

// attrMax bounds a meta value in bytes.
const attrMax = 200

// content is the tag's body as the model reads it: one line, no control characters, no angle brackets that could read as
// the tag's own end or a new tag (they become ‹ ›), at most ContentMax bytes (cut on a character, marked …). The line in
// the file is not trusted to have come through a push, which refuses line breaks already.
func content(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '<':
			r = '‹'
		case r == '>':
			r = '›'
		case unicode.IsControl(r) || r == ' ' || r == ' ':
			r = ' '
		}
		if b.Len()+utf8.RuneLen(r) > ContentMax {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// attr is a meta value as an attribute of the tag: the characters a prefix, key or project is made of (letters, digits and
// . _ : / @ -), any other one becomes _, at most attrMax bytes. A global push's project is any name the pusher gave.
func attr(s string) string {
	out := []byte(s)
	for i, c := range out {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("._:/@-", c) >= 0) {
			out[i] = '_'
		}
	}
	return string(out[:min(len(out), attrMax)])
}
