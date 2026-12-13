// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// KnowledgeWindowNote is the global note whose first word is the knowledge window, a Go duration (45s, 2m): under the
// hooks prefix, channel/knowledge/window.
func KnowledgeWindowNote(r system.Roles) string {
	return store.GlobalPrefix + r.Prefix("hooks") + "channel/knowledge/window"
}

// defaultWindow is the knowledge window when the note is missing, not read yet, or bad.
const defaultWindow = 30 * time.Second

// minWindow is the shortest window a note may set: a shorter one debounces nothing. A note under it is bad: the default.
const minWindow = time.Second

// batchKeys is how many keys a batch names: ten keys of a typical 20-50 bytes keep the line well under ContentMax and
// readable at a glance; the count says how many there are, and kv_read finds the rest.
const batchKeys = 10

// parseWindow reads the value of the note named note, its first word (the rest may say why): the window and, for a bad
// value, one line saying so. Empty is the default; a value that is not a Go duration of at least minWindow is the
// default too (not clamped: a value that low is a mistake, and the default is the one tested), never a stop.
func parseWindow(note, v string) (time.Duration, string) {
	word := strings.Fields(v)
	if len(word) == 0 {
		return defaultWindow, ""
	}
	if d, err := time.ParseDuration(word[0]); err == nil && d >= minWindow {
		return d, ""
	}
	return defaultWindow, "channel: the knowledge window " + note + " = " + strconv.Quote(v) + " is not a Go duration of at least " + minWindow.String() + " (45s, 2m): " + defaultWindow.String() + " is used"
}

// piece is one held knowledge note and its key.
type piece struct {
	key  string
	note Notification
}

// holder holds the knowledge pieces of one window: the first piece of a quiet session goes at once and opens a window;
// the pieces that come in it are held and sent as one batch when it ends. Every field below mu is read and written only
// under it (locked); nothing is sent under it. flying counts the timer batches taken and not yet sent: end waits for
// them, so nothing is sent after Run returned.
type holder struct {
	mu     sync.Mutex
	flying sync.WaitGroup
	clock  Clock
	window time.Duration
	send   func(Notification) // the timer's batch goes out through it, after the lock
	open   bool
	gen    int         // the current window's number: a timer of another window does nothing
	stop   func() bool // the current window's timer
	keys   map[string]bool
	held   []piece // in the order their keys first came
}

func (h *holder) locked(f func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f()
}

// setWindow sets the window; a window already open keeps its end.
func (h *holder) setWindow(d time.Duration) { h.locked(func() { h.window = d }) }

// take says whether a knowledge piece goes now (it opens a window); otherwise it is held. A key counts once per window:
// the opener's key again is dropped, a held key again keeps its place and takes the newest note.
func (h *holder) take(key string, n Notification) (now bool) {
	h.locked(func() {
		switch {
		case !h.open:
			h.open, now, h.gen = true, true, h.gen+1
			h.keys = map[string]bool{key: true}
			gen := h.gen
			h.stop = h.clock.AfterFunc(h.window, func() { h.fire(gen) })
		case h.keys[key]:
			for i := range h.held {
				if h.held[i].key == key {
					h.held[i].note = n
				}
			}
		default:
			h.keys[key] = true
			h.held = append(h.held, piece{key: key, note: n})
		}
	})
	return now
}

// fire ends window gen: it takes what is held, closes the window and sends the batch after the lock. The batch is
// counted in flying under the same lock that takes it, so an end that comes later waits for its send.
func (h *holder) fire(gen int) {
	var held []piece
	taken := false
	h.locked(func() {
		if gen != h.gen {
			return
		}
		held, h.held, h.open, taken = h.held, nil, false, true
		h.flying.Add(1)
	})
	if !taken {
		return
	}
	defer h.flying.Done()
	if n, ok := batch(held); ok {
		h.send(n)
	}
}

// end stops the window's timer, waits for a batch a timer is sending, and gives what is still held as one notification
// (ok false: nothing held); a timer that runs after it finds its window gone.
func (h *holder) end() (Notification, bool) {
	var held []piece
	h.locked(func() {
		if h.stop != nil {
			h.stop()
		}
		held, h.held, h.open, h.gen = h.held, nil, false, h.gen+1
	})
	h.flying.Wait()
	return batch(held)
}

// batch is the held pieces as one notification: one piece is its own; more are "knowledge: N new/changed notes: k1 k2 ..."
// naming the first batchKeys keys and how many more, with meta kind=batch and count=N.
func batch(held []piece) (Notification, bool) {
	switch len(held) {
	case 0:
		return Notification{}, false
	case 1:
		return held[0].note, true
	}
	keys := make([]string, 0, batchKeys)
	for _, p := range held[:min(len(held), batchKeys)] {
		keys = append(keys, p.key)
	}
	line := "knowledge: " + strconv.Itoa(len(held)) + " new/changed notes: " + strings.Join(keys, " ")
	if more := len(held) - len(keys); more > 0 {
		line += " (+" + strconv.Itoa(more) + " more)"
	}
	return Notification{Content: content(line), Meta: map[string]string{"kind": "batch", "count": strconv.Itoa(len(held))}}, true
}
