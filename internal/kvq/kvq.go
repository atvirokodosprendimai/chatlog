// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package kvq uses a kv prefix as a log of notes, one per item: keys are only added (never reused, never deleted by an op
// other than archive), each item's head is rewritten in place as its state moves. Two kinds of reader: a queue (claim takes
// an item, done marks it, so the prefix is a task list) and pub/sub (each subscriber reads from its own cursor). Every write
// goes through the store's one kv writer with its conditions, so a lost race is a refused condition and the op reads again.
// Design: docs/kv-queue.md.
package kvq

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The limits of one item, so its head (state, item, who, time, note) stays one line under store.KVHard.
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
	cursorPre   = "cursor-"
	sep         = " | "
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

// Signatures is the op table in one line, "push(prefix item [body]); claim(...)": the short form a tool text has room for.
func Signatures() string {
	s := make([]string, len(Ops))
	for i, o := range Ops {
		s[i] = o.Name + "(" + o.Args + ")"
	}
	return strings.Join(s, "; ")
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

// SetArg sets the Request field an Args name stands for, from its text (the CLI's positional arguments).
func (r *Request) SetArg(name, v string) error {
	switch name {
	case "prefix":
		r.Prefix = v
	case "item":
		r.Item = v
	case "body":
		r.Body = v
	case "order":
		r.Order = v
	case "who":
		r.Who = v
	case "note":
		r.Note = v
	case "cursor":
		r.Cursor = v
	case "seq", "limit":
		n, err := strconv.Atoi(v)
		if err != nil {
			return refuse("%s %q: a whole number", name, v)
		}
		if name == "seq" {
			r.Seq = n
		} else {
			r.Limit = n
		}
	case "force":
		b, err := strconv.ParseBool(v)
		if v == "force" {
			b, err = true, nil
		}
		if err != nil {
			return refuse("force %q: force, true or false", v)
		}
		r.Force = b
	default:
		return fmt.Errorf("argument %q names no Request field", name)
	}
	return nil
}

// Store is what a queue needs of the notes: the read and the conditional write (store.Store has both).
type Store interface {
	KVReadFull(ctx context.Context, project string, keys, prefixes []string, at time.Time, withDeleted, full bool) ([]store.KV, error)
	KVWritePlan(ctx context.Context, p store.KVPlan) ([]string, error)
}

// Event says that something new is under a prefix: one per successful push. Project is the request's project as the
// queue was given it; the server's /kv/queue resolves it to the key first (an alias and the root sha of one repository
// give the same key), so a reader of the events file can keep to its own project. Item is the pushed line, so a reader
// can show it without a read back.
type Event struct {
	Project string    `json:"project"`
	Prefix  string    `json:"prefix"`
	Seq     int       `json:"seq"`
	Key     string    `json:"key"`
	Item    string    `json:"item,omitempty"`
	At      time.Time `json:"at"`
	// Kind and Scopes are set on a knowledge line only (package knowpush, prefix "knowledge"): the kind of note, and the
	// scope nodes it belongs to (none: every session). The JSON key stays "islands": it is the events file's wire name,
	// and lines written before keep reading.
	Kind   string   `json:"kind,omitempty"`
	Scopes []string `json:"islands,omitempty"`
}

// Notifier is the one port an event leaves by. FileNotifier is the real one, Recorder the fake.
type Notifier interface {
	Notify(Event) error
}

// Queue runs the ops. Now is its clock (nil: time.Now); Notify takes the push events (nil: none are sent).
type Queue struct {
	Store  Store
	Now    func() time.Time
	Notify Notifier
	// beforeWrite runs between an op's read and its conditional write; a test puts a rival op here to lose a race on purpose.
	beforeWrite func()
}

// Request is one op on a prefix. Only the fields the op names are read.
type Request struct {
	Op      string `json:"op"`
	Project string `json:"project"`
	Cwd     string `json:"cwd,omitempty"` // the caller's directory, read as the CLI reads it when Project is empty
	Prefix  string `json:"prefix"`
	Item    string `json:"item,omitempty"`
	Body    string `json:"body,omitempty"`
	Order   string `json:"order,omitempty"`
	Who     string `json:"who,omitempty"`
	Seq     int    `json:"seq,omitempty"`
	Note    string `json:"note,omitempty"`
	Cursor  string `json:"cursor,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Force   bool   `json:"force,omitempty"`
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

// Answer is what an op returns; only the fields it sets are filled.
type Answer struct {
	Op        string   `json:"op"`
	Prefix    string   `json:"prefix"`
	Seq       int      `json:"seq,omitempty"`
	Key       string   `json:"key,omitempty"`
	Item      *Item    `json:"item,omitempty"`
	Items     []Item   `json:"items,omitempty"`
	Counts    *Counts  `json:"counts,omitempty"`
	Empty     bool     `json:"empty,omitempty"`
	Archived  bool     `json:"archived,omitempty"`
	CursorSeq int      `json:"cursor_seq,omitempty"`
	Deleted   int      `json:"deleted,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{store.ErrRefused}, a...)...)
}

func (q *Queue) clock() time.Time {
	if q.Now == nil {
		return time.Now().UTC()
	}
	return q.Now().UTC()
}

func (q *Queue) now() string { return q.clock().Format(time.RFC3339) }

func (q *Queue) race() {
	if q.beforeWrite != nil {
		q.beforeWrite()
	}
}

// Do runs one op.
func (q *Queue) Do(ctx context.Context, r Request) (Answer, error) {
	prefix, err := checkPrefix(r.Prefix)
	if err != nil {
		return Answer{}, err
	}
	r.Prefix = prefix
	var a Answer
	switch r.Op {
	case "push":
		a, err = q.push(ctx, r)
	case "claim":
		a, err = q.claim(ctx, r)
	case "done":
		a, err = q.done(ctx, r)
	case "release":
		a, err = q.release(ctx, r)
	case "ls":
		a, err = q.ls(ctx, r)
	case "read":
		a, err = q.read(ctx, r)
	case "ack":
		a, err = q.ack(ctx, r)
	case "archive":
		a, err = q.archive(ctx, r)
	default:
		names := make([]string, len(Ops))
		for i, o := range Ops {
			names[i] = o.Name
		}
		return Answer{}, refuse("op %q: one of %s", r.Op, strings.Join(names, ", "))
	}
	a.Op, a.Prefix = r.Op, prefix
	return a, err
}

// checkPrefix drops one trailing slash and checks that an item key under the prefix fits the store's key rules.
func checkPrefix(p string) (string, error) {
	p = strings.TrimSuffix(p, "/")
	bare := strings.TrimPrefix(p, store.GlobalPrefix)
	switch {
	case bare == "" || p == store.GlobalProject:
		return "", refuse("prefix: name one, e.g. agent/chatq")
	case strings.ContainsAny(p, " \t\r\n"):
		return "", refuse("prefix %q: no spaces", p)
	case strings.Count(bare, "/") >= store.KVDepth-1:
		return "", refuse("prefix %q: at most %d segments, so <prefix>/<seq> fits the %d-segment key", p, store.KVDepth-1, store.KVDepth)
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

// head writes an item's one-line head in the form a todo/ reader already knows.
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

// parseHead reads a head back. A claimed or done head carries its state after the last separator; a done head without it
// (an older todo/ note, "[x] step") is done all the same. A head with no marker is StateOther, its whole text the item.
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

// entries reads the items and cursors directly under prefix (deeper keys are not this list's). Items come in seq order.
func (q *Queue) entries(ctx context.Context, project, prefix string, withDeleted, full bool) (items []Item, cursors map[string]store.KV, err error) {
	kv, err := q.Store.KVReadFull(ctx, project, nil, []string{prefix + "/"}, time.Time{}, withDeleted, full)
	if err != nil {
		return nil, nil, err
	}
	stored := strings.TrimPrefix(prefix, store.GlobalPrefix) + "/"
	cursors = map[string]store.KV{}
	seen := map[string]bool{}
	// A project read also returns global rows (and the other way round); only rows of the prefix's own scope are this list's.
	wantGlobal := strings.HasPrefix(prefix, store.GlobalPrefix) || project == store.GlobalProject
	for _, e := range kv {
		rest, ok := strings.CutPrefix(e.Key, stored)
		if !ok || rest == "" || strings.Contains(rest, "/") || seen[rest] || (e.Project == store.GlobalProject) != wantGlobal {
			continue
		}
		seen[rest] = true
		if name, ok := strings.CutPrefix(rest, cursorPre); ok {
			cursors[name] = e
			continue
		}
		seq, ok := seqOf(rest)
		if !ok {
			continue
		}
		it := parseHead(e.Value)
		it.Seq, it.Key, it.Body, it.Deleted = seq, prefix+"/"+rest, e.Body, e.DeletedAt != nil
		items = append(items, it)
	}
	slices.SortFunc(items, func(a, b Item) int { return a.Seq - b.Seq })
	return items, cursors, nil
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

func live(items []Item) []Item {
	return slices.DeleteFunc(slices.Clone(items), func(it Item) bool { return it.Deleted })
}

func bodyOf(key, body string) map[string]string {
	if body == "" {
		return nil
	}
	return map[string]string{key: body}
}

// lost says whether a write lost a race: its condition was refused, so the op may read again.
func lost(err error) bool { return errors.Is(err, store.ErrCondition) }

func (q *Queue) push(ctx context.Context, r Request) (Answer, error) {
	if err := checkText("item", r.Item, ItemMax, true); err != nil {
		return Answer{}, err
	}
	for try := 0; try < Tries; try++ {
		all, _, err := q.entries(ctx, r.Project, r.Prefix, true, false)
		if err != nil {
			return Answer{}, err
		}
		seq := 1
		if len(all) > 0 {
			seq = all[len(all)-1].Seq + 1 // deleted (archived) items count: a seq is never reused
		}
		key := fmt.Sprintf("%s/%0*d", r.Prefix, seqWidth, seq)
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, store.KVPlan{Project: r.Project, Set: map[string]string{key: head(Item{State: StateOpen, Item: r.Item})},
			IfAbsent: []string{key}, Body: bodyOf(key, r.Body)})
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		a := Answer{Seq: seq, Key: key, Warnings: warn}
		if q.Notify != nil {
			if err := q.Notify.Notify(Event{Project: r.Project, Prefix: r.Prefix, Seq: seq, Key: key, Item: r.Item, At: q.clock()}); err != nil {
				a.Warnings = append(a.Warnings, "pushed, but the event was not sent: "+err.Error())
			}
		}
		return a, nil
	}
	return Answer{}, refuse("push %s: lost the race %d times in a row; try again", r.Prefix, Tries)
}
