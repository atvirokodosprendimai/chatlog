// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package kvq uses a kv prefix as a log of notes, one per item: keys are only added (never reused, never deleted by an op
// other than archive), each item's head is rewritten in place as its state moves. Two kinds of reader: a queue (claim takes
// an item, done marks it, so the prefix is a task list) and pub/sub (each subscriber reads from its own cursor). Every write
// goes through the store's one kv writer with its conditions, so a lost race is a refused condition and the op reads again.
// It is the shell: it reads and writes the notes through the store and hands plain values to the pure T in
// internal/kvq/domain (checks, heads, seq and key naming, the pick of a claim, counts, cursor math); translate.go maps the
// store's rows and refusals to and from it. Design: docs/kv-queue.md.
package kvq

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The limits of one item, so its head (state, item, who, time, note) stays one line under store.KVHard.
const (
	ItemMax = domain.ItemMax
	NoteMax = domain.NoteMax
	WhoMax  = domain.WhoMax
	// Tries is how many times an op reads again after losing a race (a refused condition) before it gives up.
	Tries = domain.Tries
	// ReadDefault and ReadMax bound the items one read returns.
	ReadDefault = domain.ReadDefault
	ReadMax     = domain.ReadMax
)

// The states of an item, as its head shows them; StateOther is a head in none of these forms (an older note under the prefix).
const (
	StateOpen    = domain.StateOpen
	StateClaimed = domain.StateClaimed
	StateDone    = domain.StateDone
	StateOther   = domain.StateOther
)

// The orders of a claim.
const (
	FIFO = domain.FIFO
	LIFO = domain.LIFO
)

// Op is one method on a prefix: its name, its arguments (the Request fields it reads, in order; [x] optional: the CLI takes
// them as positional arguments) and what it does. Ops is the one table the MCP tool text and the CLI help are written from.
type Op = domain.Op

// Ops lists every method.
var Ops = domain.Ops

// Signatures is the op table in one line, "push(prefix item [body]); claim(...)": the short form a tool text has room for.
func Signatures() string {
	s := make([]string, len(Ops))
	for i, o := range Ops {
		s[i] = o.Name + "(" + o.Args + ")"
	}
	return strings.Join(s, "; ")
}

// SetArg sets the Request field an Args name stands for, from its text (the CLI's positional arguments).
func (r *Request) SetArg(name, v string) error {
	out, err := domain.ParseArg(domain.ParseArgIn{Name: name, Value: v})
	if err != nil {
		return refusal(err)
	}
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
	case "seq":
		r.Seq = out.Int
	case "limit":
		r.Limit = out.Int
	case "force":
		r.Force = out.Bool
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
type Item = domain.Item

// Counts are a list's items by state; Progress is done/total.
type Counts = domain.Counts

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
	chk, err := domain.Check(checkIn(r))
	if err != nil {
		return Answer{}, refusal(err)
	}
	r.Prefix = chk.Prefix
	var a Answer
	switch r.Op {
	case "push":
		a, err = q.push(ctx, r)
	case "claim":
		a, err = q.claim(ctx, r, chk.Lifo)
	case "done", "release":
		a, err = q.change(ctx, r)
	case "ls":
		a, err = q.ls(ctx, r)
	case "read":
		a, err = q.read(ctx, r, chk.Limit)
	case "ack":
		a, err = q.ack(ctx, r)
	case "archive":
		a, err = q.archive(ctx, r)
	}
	a.Op, a.Prefix = r.Op, chk.Prefix
	return a, err
}

// entries reads the items and cursors directly under prefix (deeper keys are not this list's). Items come in seq order.
func (q *Queue) entries(ctx context.Context, project, prefix string, withDeleted, full bool) ([]Item, map[string]domain.Row, error) {
	kv, err := q.Store.KVReadFull(ctx, project, nil, []string{prefix + "/"}, time.Time{}, withDeleted, full)
	if err != nil {
		return nil, nil, err
	}
	out := domain.Index(indexIn(project, prefix, kv))
	return out.Items, out.Cursors, nil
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
	for try := 0; try < Tries; try++ {
		all, _, err := q.entries(ctx, r.Project, r.Prefix, true, false)
		if err != nil {
			return Answer{}, err
		}
		p := domain.PushPlan(domain.PushIn{Prefix: r.Prefix, Item: r.Item, All: all})
		q.race()
		warn, err := q.Store.KVWritePlan(ctx, store.KVPlan{Project: r.Project, Set: map[string]string{p.Key: p.Head},
			IfAbsent: []string{p.Key}, Body: bodyOf(p.Key, r.Body)})
		if lost(err) {
			continue
		}
		if err != nil {
			return Answer{}, err
		}
		a := Answer{Seq: p.Seq, Key: p.Key, Warnings: warn}
		if q.Notify != nil {
			if err := q.Notify.Notify(Event{Project: r.Project, Prefix: r.Prefix, Seq: p.Seq, Key: p.Key, Item: r.Item, At: q.clock()}); err != nil {
				a.Warnings = append(a.Warnings, "pushed, but the event was not sent: "+err.Error())
			}
		}
		return a, nil
	}
	return Answer{}, refuse("push %s: lost the race %d times in a row; try again", r.Prefix, Tries)
}
