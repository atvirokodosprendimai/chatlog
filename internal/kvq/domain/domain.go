// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/kvq: a kv prefix used as an append-only queue. Over plain values (the rows a
// read returned, the request's fields, a time already formatted) it checks an op's arguments, reads and writes the item
// heads ("[ ] item", "[~] item | claimed by=.. at=..", "[x] item | done .."), numbers the keys, picks the next item to
// claim, moves an item between states, counts them, windows a cursor read and plans an ack and an archive. It reads no
// store, clock or file; the store and the clock reach it through internal/kvq/translate.go and the shell's calls.
//
// Intent: the logic of the queue is decided on values, so it is tested offline. Invariants: no outside call here; every
// exported func takes one In by value and returns one Out (and an error when it can fail); a refusal is a *Refusal,
// which the shell maps to its store's refused error. Promise: the same In gives the same Out.
package domain

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// The limits of one item, so its head (state, item, who, time, note) stays one line under the store's hard limit.
const (
	ItemMax = 300
	NoteMax = 100
	WhoMax  = 40
	// Tries is how many times an op reads again after losing a race (a refused condition) before it gives up.
	Tries = 8
	// ReadDefault and ReadMax bound the items one read returns.
	ReadDefault = 50
	ReadMax     = 500
	seqWidth    = 6
	// CursorPre starts the last key segment of a subscriber's cursor.
	CursorPre = "cursor-"
	sep       = " | "
)

// The states of an item, as its head shows them; StateOther is a head in none of these forms (an older note under the prefix).
const (
	StateOpen    = "open"
	StateClaimed = "claimed"
	StateDone    = "done"
	StateOther   = "other"
)

// The orders of a claim.
const (
	FIFO = "fifo"
	LIFO = "lifo"
)

// Refusal is a request the queue will not take (a bad argument, a wrong state). The shell makes it its store's refused error.
type Refusal struct{ Msg string }

func (r *Refusal) Error() string { return r.Msg }

func refuse(format string, a ...any) error { return &Refusal{Msg: fmt.Sprintf(format, a...)} }

// Op is one method on a prefix: its name, its arguments (the Request fields it reads, in order; [x] optional: the CLI takes
// them as positional arguments) and what it does. Ops is the one table the MCP tool text and the CLI help are written from.
type Op struct{ Name, Args, Does string }

// Ops lists every method.
var Ops = []Op{
	{"push", "prefix item [body]", "append item as <prefix>/<seq> (seq never reused), emit one event; answers seq"},
	{"claim", "prefix who [order]", "take an open item atomically: order fifo (default) the oldest, lifo the newest; empty when none"},
	{"done", "prefix seq [note] [who]", "mark the item done; it stays (history), never deleted"},
	{"release", "prefix seq", "put a claimed item back to open"},
	{"ls", "prefix", "the task list: items in seq order, open/claimed/done/other, progress done/total; archived when only deleted items remain"},
	{"read", "prefix cursor [limit]", "the items after this subscriber's cursor, any state; moves nothing"},
	{"ack", "prefix cursor seq", "move this cursor to seq (forward only); other cursors untouched"},
	{"archive", "prefix [force]", "soft-delete every item and cursor (kv_read with_deleted 1 still reads them); refused while one is open or claimed unless force"},
}

// ArgNames splits an op's Args into the field names, in order, and says how many come first and are required.
func (o Op) ArgNames() (names []string, required int) {
	for _, a := range strings.Fields(o.Args) {
		name := strings.Trim(a, "[]")
		if name == a {
			required++
		}
		names = append(names, name)
	}
	return names, required
}

// Item is one entry of the log as its head reads.
type Item struct {
	Seq     int    `json:"seq"`
	Key     string `json:"key"`
	State   string `json:"state"`
	Item    string `json:"item"`
	Who     string `json:"who,omitempty"`
	At      string `json:"at,omitempty"`
	Note    string `json:"note,omitempty"`
	Body    string `json:"body,omitempty"`
	Head    string `json:"head"`
	Deleted bool   `json:"deleted,omitempty"`
}

// Counts are a list's items by state; Progress is done/total.
type Counts struct {
	Open     int    `json:"open"`
	Claimed  int    `json:"claimed"`
	Done     int    `json:"done"`
	Other    int    `json:"other"`
	Total    int    `json:"total"`
	Progress string `json:"progress"`
}

// ParseArgIn is an argument's name (a Request field) and its text, as the CLI takes it.
type ParseArgIn struct{ Name, Value string }

// ParseArgOut is the number or the flag the text holds; a text field (prefix, item, body, order, who, note, cursor) holds neither.
type ParseArgOut struct {
	Int  int
	Bool bool
}

// ParseArg reads one positional argument: seq and limit are whole numbers, force is force, true or false.
func ParseArg(in ParseArgIn) (ParseArgOut, error) {
	switch in.Name {
	case "prefix", "item", "body", "order", "who", "note", "cursor":
		return ParseArgOut{}, nil
	case "seq", "limit":
		n, err := strconv.Atoi(in.Value)
		if err != nil {
			return ParseArgOut{}, refuse("%s %q: a whole number", in.Name, in.Value)
		}
		return ParseArgOut{Int: n}, nil
	case "force":
		b, err := strconv.ParseBool(in.Value)
		if in.Value == "force" {
			b, err = true, nil
		}
		if err != nil {
			return ParseArgOut{}, refuse("force %q: force, true or false", in.Value)
		}
		return ParseArgOut{Bool: b}, nil
	}
	return ParseArgOut{}, fmt.Errorf("argument %q names no Request field", in.Name)
}

// CheckIn is a request's fields the checks read, and the store's rules the prefix must fit: the global prefix and project
// names and the key depth.
type CheckIn struct {
	Op, Prefix, Item, Who, Order, Note, Cursor string
	Seq, Limit                                 int
	GlobalPrefix, GlobalProject                string
	Depth                                      int
}

// CheckOut is what the checks decided: the prefix without a trailing slash, whether a claim takes the newest (lifo), and
// the number of items a read returns (the default for 0, at most ReadMax).
type CheckOut struct {
	Prefix string
	Lifo   bool
	Limit  int
}

// Check validates the op and its arguments before anything is read: the prefix first, then the op's own fields in the
// order the op reads them. The first fault is a *Refusal.
func Check(in CheckIn) (CheckOut, error) {
	prefix, err := checkPrefix(in)
	if err != nil {
		return CheckOut{}, err
	}
	out := CheckOut{Prefix: prefix}
	switch in.Op {
	case "push":
		err = checkText("item", in.Item, ItemMax, true)
	case "claim":
		if err = checkWho(in.Who, true); err != nil {
			return CheckOut{}, err
		}
		switch in.Order {
		case "", FIFO:
		case LIFO:
			out.Lifo = true
		default:
			err = refuse("order %q: %s or %s", in.Order, FIFO, LIFO)
		}
	case "done":
		if err = checkText("note", in.Note, NoteMax, false); err != nil {
			return CheckOut{}, err
		}
		if err = checkWho(in.Who, false); err != nil {
			return CheckOut{}, err
		}
		if in.Seq <= 0 {
			err = refuse("seq: the item's number, 1 or more")
		}
	case "release":
		if in.Seq <= 0 {
			err = refuse("seq: the item's number, 1 or more")
		}
	case "ls", "archive":
	case "read":
		if err = checkCursor(in.Cursor); err != nil {
			return CheckOut{}, err
		}
		switch {
		case in.Limit < 0:
			err = refuse("limit: 0 (default %d) or more", ReadDefault)
		case in.Limit == 0:
			out.Limit = ReadDefault
		default:
			out.Limit = min(in.Limit, ReadMax)
		}
	case "ack":
		if err = checkCursor(in.Cursor); err != nil {
			return CheckOut{}, err
		}
		if in.Seq <= 0 {
			err = refuse("seq: the item read last, 1 or more")
		}
	default:
		names := make([]string, len(Ops))
		for i, o := range Ops {
			names[i] = o.Name
		}
		err = refuse("op %q: one of %s", in.Op, strings.Join(names, ", "))
	}
	if err != nil {
		return CheckOut{}, err
	}
	return out, nil
}

// checkPrefix drops one trailing slash and checks that an item key under the prefix fits the store's key rules.
func checkPrefix(in CheckIn) (string, error) {
	p := strings.TrimSuffix(in.Prefix, "/")
	bare := strings.TrimPrefix(p, in.GlobalPrefix)
	switch {
	case bare == "" || p == in.GlobalProject:
		return "", refuse("prefix: name one, e.g. agent/chatq")
	case strings.ContainsAny(p, " \t\r\n"):
		return "", refuse("prefix %q: no spaces", p)
	case strings.Count(bare, "/") >= in.Depth-1:
		return "", refuse("prefix %q: at most %d segments, so <prefix>/<seq> fits the %d-segment key", p, in.Depth-1, in.Depth)
	case slices.Contains(strings.Split(bare, "/"), ""):
		return "", refuse("prefix %q: an empty segment", p)
	}
	return p, nil
}

func checkText(field, v string, max int, required bool) error {
	switch {
	case v == "" && required:
		return refuse("%s: required", field)
	case len(v) > max:
		return refuse("%s: %d bytes, over %d: keep a pointer, the long text goes in body", field, len(v), max)
	case strings.ContainsAny(v, "\r\n"):
		return refuse("%s: one line", field)
	case strings.Contains(v, sep):
		return refuse("%s: no %q (it separates the item from its state)", field, sep)
	}
	return nil
}

func checkWho(who string, required bool) error {
	if err := checkText("who", who, WhoMax, required); err != nil {
		return err
	}
	if strings.ContainsAny(who, " \t|") {
		return refuse("who %q: one word, no spaces or |", who)
	}
	return nil
}

func checkCursor(name string) error {
	if name == "" || len(name) > WhoMax {
		return refuse("cursor: a name of 1 to %d characters", WhoMax)
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return refuse("cursor %q: letters, digits, . _ -", name)
		}
	}
	return nil
}

// HeadIn is an item to write as a head.
type HeadIn struct{ Item Item }

// HeadOut is the item's one-line head.
type HeadOut struct{ Head string }

// Head writes an item's one-line head in the form a todo/ reader already knows.
func Head(in HeadIn) HeadOut { return HeadOut{Head: head(in.Item)} }

func head(it Item) string {
	switch it.State {
	case StateClaimed:
		return fmt.Sprintf("[~] %s%sclaimed by=%s at=%s", it.Item, sep, it.Who, it.At)
	case StateDone:
		meta := "done"
		if it.Who != "" {
			meta += " by=" + it.Who
		}
		meta += " at=" + it.At
		if it.Note != "" {
			meta += " note=" + it.Note
		}
		return fmt.Sprintf("[x] %s%s%s", it.Item, sep, meta)
	}
	return "[ ] " + it.Item
}

// ParseHeadIn is a head as stored.
type ParseHeadIn struct{ Head string }

// ParseHeadOut is the item the head reads as (Head holds the text it was read from).
type ParseHeadOut struct{ Item Item }

// ParseHead reads a head back. A claimed or done head carries its state after the last separator; a done head without it
// (an older todo/ note, "[x] step") is done all the same. A head with no marker is StateOther, its whole text the item.
func ParseHead(in ParseHeadIn) ParseHeadOut { return ParseHeadOut{Item: parseHead(in.Head)} }

func parseHead(v string) Item {
	it := Item{Head: v}
	// The marker holds a space itself ("[ ]"), so it is matched as a prefix with the space after it, never cut at a space.
	var rest string
	switch {
	case strings.HasPrefix(v, "[ ] "):
		it.State, it.Item = StateOpen, v[4:]
		return it
	case strings.HasPrefix(v, "[~] "):
		it.State, rest = StateClaimed, v[4:]
	case strings.HasPrefix(v, "[x] "):
		it.State, rest = StateDone, v[4:]
	default:
		it.State, it.Item = StateOther, v
		return it
	}
	it.Item = rest
	i := strings.LastIndex(rest, sep)
	if i < 0 {
		return it
	}
	meta := rest[i+len(sep):]
	verb, fields, _ := strings.Cut(meta, " ")
	if verb != it.State {
		return it
	}
	it.Item = rest[:i]
	if n, after, ok := strings.Cut(fields, " note="); ok {
		fields, it.Note = n, after
	} else if after, ok := strings.CutPrefix(fields, "note="); ok {
		fields, it.Note = "", after
	}
	for _, f := range strings.Fields(fields) {
		if w, ok := strings.CutPrefix(f, "by="); ok {
			it.Who = w
		} else if t, ok := strings.CutPrefix(f, "at="); ok {
			it.At = t
		}
	}
	return it
}

// Row is one note the store returned: its key as stored, head, body, the project it belongs to and whether it is deleted.
type Row struct {
	Key, Value, Body, Project string
	Deleted                   bool
}

// IndexIn is the rows a prefix read returned, the prefix and project asked for, and the store's global names.
type IndexIn struct {
	Prefix, Project             string
	GlobalPrefix, GlobalProject string
	Rows                        []Row
}

// IndexOut is the items in seq order and the cursors by name.
type IndexOut struct {
	Items   []Item
	Cursors map[string]Row
}

// Index sorts the rows directly under the prefix into items and cursors (deeper keys are not this list's). A project read
// also returns global rows (and the other way round); only rows of the prefix's own scope are this list's.
func Index(in IndexIn) IndexOut {
	stored := strings.TrimPrefix(in.Prefix, in.GlobalPrefix) + "/"
	out := IndexOut{Cursors: map[string]Row{}}
	seen := map[string]bool{}
	wantGlobal := strings.HasPrefix(in.Prefix, in.GlobalPrefix) || in.Project == in.GlobalProject
	for _, e := range in.Rows {
		rest, ok := strings.CutPrefix(e.Key, stored)
		if !ok || rest == "" || strings.Contains(rest, "/") || seen[rest] || (e.Project == in.GlobalProject) != wantGlobal {
			continue
		}
		seen[rest] = true
		if name, ok := strings.CutPrefix(rest, CursorPre); ok {
			out.Cursors[name] = e
			continue
		}
		seq, ok := seqOf(rest)
		if !ok {
			continue
		}
		it := parseHead(e.Value)
		it.Seq, it.Key, it.Body, it.Deleted = seq, in.Prefix+"/"+rest, e.Body, e.Deleted
		out.Items = append(out.Items, it)
	}
	slices.SortFunc(out.Items, func(a, b Item) int { return a.Seq - b.Seq })
	return out
}

// seqOf reads a last segment of 1 to 9 digits with a value of at least 1 as a seq (push starts at 1, so "00" is no item).
func seqOf(s string) (int, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 1
}

// PushIn is the prefix, the item's text and every item the prefix holds, deleted ones too.
type PushIn struct {
	Prefix, Item string
	All          []Item
}

// PushOut is the new item's seq, its key <prefix>/<seq padded> and its open head.
type PushOut struct {
	Seq       int
	Key, Head string
}

// PushPlan names the next item: one seq after the last, archived items counting (a seq is never reused).
func PushPlan(in PushIn) PushOut {
	seq := 1
	if len(in.All) > 0 {
		seq = in.All[len(in.All)-1].Seq + 1
	}
	return PushOut{Seq: seq, Key: fmt.Sprintf("%s/%0*d", in.Prefix, seqWidth, seq), Head: head(Item{State: StateOpen, Item: in.Item})}
}

// ClaimIn is the live items, whether to take the newest, who claims and the time as text.
type ClaimIn struct {
	Items    []Item
	Lifo     bool
	Who, Now string
}

// ClaimOut is the open item picked and the same item as claimed; Empty when none is open.
type ClaimOut struct {
	Empty      bool
	Pick, Next Item
}

// PickClaim takes the oldest (fifo) or newest (lifo) open item and says what it becomes.
func PickClaim(in ClaimIn) ClaimOut {
	var open []Item
	for _, it := range in.Items {
		if it.State == StateOpen {
			open = append(open, it)
		}
	}
	if len(open) == 0 {
		return ClaimOut{Empty: true}
	}
	pick := open[0]
	if in.Lifo {
		pick = open[len(open)-1]
	}
	next := pick
	next.State, next.Who, next.At = StateClaimed, in.Who, in.Now
	next.Head = head(next)
	return ClaimOut{Pick: pick, Next: next}
}

// ChangeIn is a done or release of one item: the op, the prefix, the item's seq, the live items, the time as text and,
// for done, who (empty keeps the claimer) and the note.
type ChangeIn struct {
	Op, Prefix, Who, Note, Now string
	Seq                        int
	Items                      []Item
}

// ChangeOut is the item as it stood and as it becomes, its new head written.
type ChangeOut struct{ Cur, Next Item }

// Change moves one item between states: done takes an open or claimed item, release a claimed one (back to open).
func Change(in ChangeIn) (ChangeOut, error) {
	var from []string
	switch in.Op {
	case "done":
		from = []string{StateOpen, StateClaimed}
	case "release":
		from = []string{StateClaimed}
	default:
		return ChangeOut{}, fmt.Errorf("change: op %q is neither done nor release", in.Op)
	}
	var cur *Item
	for i := range in.Items {
		if in.Items[i].Seq == in.Seq {
			cur = &in.Items[i]
		}
	}
	if cur == nil {
		return ChangeOut{}, refuse("%s: no live item seq %d", in.Prefix, in.Seq)
	}
	if !slices.Contains(from, cur.State) {
		return ChangeOut{}, refuse("%s seq %d is %s: %s takes an item that is %s", in.Prefix, in.Seq, cur.State, in.Op, strings.Join(from, " or "))
	}
	next := *cur
	if in.Op == "release" {
		next = Item{Seq: cur.Seq, Key: cur.Key, State: StateOpen, Item: cur.Item, Body: cur.Body}
	} else {
		if in.Who != "" {
			next.Who = in.Who
		}
		next.State, next.At, next.Note = StateDone, in.Now, in.Note
	}
	next.Head = head(next)
	return ChangeOut{Cur: *cur, Next: next}, nil
}

func count(items []Item) Counts {
	c := Counts{Total: len(items)}
	for _, it := range items {
		switch it.State {
		case StateOpen:
			c.Open++
		case StateClaimed:
			c.Claimed++
		case StateDone:
			c.Done++
		default:
			c.Other++
		}
	}
	c.Progress = fmt.Sprintf("%d/%d", c.Done, c.Total)
	return c
}

// LsIn is every item of the prefix, deleted ones too.
type LsIn struct{ All []Item }

// LsOut is the task list: the items shown, their counts, and whether the list is archived.
type LsOut struct {
	Items    []Item
	Counts   Counts
	Archived bool
}

// Ls is the task list. With no live item but deleted ones, the list was archived: it says so and shows them as they stood.
func Ls(in LsIn) LsOut {
	items := slices.DeleteFunc(slices.Clone(in.All), func(it Item) bool { return it.Deleted })
	if len(items) == 0 && len(in.All) > 0 {
		return LsOut{Items: in.All, Counts: count(in.All), Archived: true}
	}
	return LsOut{Items: items, Counts: count(items)}
}

// cursorSeq reads a cursor head "seq=<n> at=<time>".
func cursorSeq(v string) (int, error) {
	f, _, _ := strings.Cut(v, " ")
	n, ok := strings.CutPrefix(f, "seq=")
	if !ok {
		return 0, fmt.Errorf("cursor head %q is not seq=<n>", v)
	}
	return strconv.Atoi(n)
}

// ReadIn is the live items, the subscriber's cursor head when it has one, and how many items to return at most.
type ReadIn struct {
	Items      []Item
	CursorHead string
	HasCursor  bool
	Limit      int
}

// ReadOut is the items after the cursor, in seq order, and the seq the cursor stood at (0: none).
type ReadOut struct {
	Items     []Item
	CursorSeq int
}

// ReadWindow returns the items after the cursor, in seq order, at most Limit; it moves nothing.
func ReadWindow(in ReadIn) (ReadOut, error) {
	at := 0
	if in.HasCursor {
		n, err := cursorSeq(in.CursorHead)
		if err != nil {
			return ReadOut{}, err
		}
		at = n
	}
	out := []Item{}
	for _, it := range in.Items {
		if it.Seq > at && len(out) < in.Limit {
			out = append(out, it)
		}
	}
	return ReadOut{Items: out, CursorSeq: at}, nil
}

// AckIn is the cursor's name and the seq to move it to, the live items, the cursor's head when it has one and the time.
type AckIn struct {
	Prefix, Cursor, Now string
	Seq                 int
	Items               []Item
	CursorHead          string
	HasCursor           bool
}

// AckOut is the cursor's key, the head to write, the seq it stood at, and Noop when it already stands at Seq.
type AckOut struct {
	Key, Value string
	At         int
	Noop       bool
}

// AckPlan moves one cursor forward to a live item's seq; backward is refused, the same seq is a no-op.
func AckPlan(in AckIn) (AckOut, error) {
	found := false
	for _, it := range in.Items {
		found = found || it.Seq == in.Seq
	}
	if !found {
		return AckOut{}, refuse("%s: no live item seq %d to ack", in.Prefix, in.Seq)
	}
	key := in.Prefix + "/" + CursorPre + in.Cursor
	at := 0
	if in.HasCursor {
		n, err := cursorSeq(in.CursorHead)
		if err != nil {
			return AckOut{}, err
		}
		at = n
	}
	switch {
	case in.Seq < at:
		return AckOut{}, refuse("cursor %s is at %d: ack %d would move it back", in.Cursor, at, in.Seq)
	case in.Seq == at:
		return AckOut{Key: key, At: at, Noop: true}, nil
	}
	return AckOut{Key: key, At: at, Value: fmt.Sprintf("seq=%d at=%s", in.Seq, in.Now)}, nil
}

// ArchiveIn is the live items, the live cursors' heads by name, and whether to archive an unfinished list.
type ArchiveIn struct {
	Prefix  string
	Items   []Item
	Cursors map[string]string
	Force   bool
}

// ArchiveOut is the keys to delete (items, then cursors by name), the head each must still hold, and the items' counts.
type ArchiveOut struct {
	Del     []string
	IfValue map[string]string
	Counts  Counts
}

// ArchivePlan plans the soft delete of every live item and cursor. Refused while an item is open or claimed, or a cursor
// has not reached the last item (a subscriber would lose what it has not read), unless Force.
func ArchivePlan(in ArchiveIn) (ArchiveOut, error) {
	if len(in.Items)+len(in.Cursors) == 0 {
		return ArchiveOut{}, refuse("%s: nothing live to archive", in.Prefix)
	}
	var busy []string
	out := ArchiveOut{IfValue: map[string]string{}}
	for _, it := range in.Items {
		if it.State == StateOpen || it.State == StateClaimed {
			busy = append(busy, fmt.Sprintf("%d %s", it.Seq, it.State))
		}
		out.Del = append(out.Del, it.Key)
		out.IfValue[it.Key] = it.Head
	}
	last := 0
	if len(in.Items) > 0 {
		last = in.Items[len(in.Items)-1].Seq
	}
	for _, name := range slices.Sorted(maps.Keys(in.Cursors)) {
		v := in.Cursors[name]
		if at, err := cursorSeq(v); err != nil || at < last {
			busy = append(busy, "cursor "+name+" behind")
		}
		key := in.Prefix + "/" + CursorPre + name
		out.Del = append(out.Del, key)
		out.IfValue[key] = v
	}
	if len(busy) > 0 && !in.Force {
		return ArchiveOut{}, refuse("%s: %d item(s) or cursor(s) not done (%s): finish them, or archive with force", in.Prefix, len(busy), strings.Join(busy, ", "))
	}
	out.Counts = count(in.Items)
	return out, nil
}
