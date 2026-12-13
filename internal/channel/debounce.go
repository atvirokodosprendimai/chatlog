// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"sync"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/channel/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// KnowledgeWindowNote is the global note whose first word is the knowledge window, a Go duration (45s, 2m): under the
// hooks prefix, channel/knowledge/window.
func KnowledgeWindowNote(r system.Roles) string { return domain.WindowNote(windowNoteIn(r)).Note }

// defaultWindow is the knowledge window when the note is missing, not read yet, or bad.
const defaultWindow = domain.DefaultWindow

// holder holds the knowledge pieces of one window: the shell around the pure debounce (domain.Take, Fire, End). The
// state is the domain's; the holder adds the lock, the window's timer and the batch counted in flight. Every field below
// mu is read and written only under it (locked); nothing is sent under it. flying counts the timer batches taken and not
// yet sent: end waits for them, so nothing is sent after Run returned.
type holder struct {
	mu     sync.Mutex
	flying sync.WaitGroup
	clock  Clock
	window time.Duration
	send   func(Notification) // the timer's batch goes out through it, after the lock
	state  domain.State
	stop   func() bool // the current window's timer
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
		out := domain.Take(domain.TakeIn{State: h.state, Key: key, Note: n})
		h.state, now = out.State, out.Now
		if out.Arm {
			gen := out.State.Gen
			h.stop = h.clock.AfterFunc(h.window, func() { h.fire(gen) })
		}
	})
	return now
}

// fire ends window gen: it takes what is held, closes the window and sends the batch after the lock. The batch is
// counted in flying under the same lock that takes it, so an end that comes later waits for its send.
func (h *holder) fire(gen int) {
	var out domain.FireOut
	h.locked(func() {
		out = domain.Fire(domain.FireIn{State: h.state, Gen: gen})
		if !out.Taken {
			return
		}
		h.state = out.State
		h.flying.Add(1)
	})
	if !out.Taken {
		return
	}
	defer h.flying.Done()
	if out.Has {
		h.send(out.Batch)
	}
}

// end stops the window's timer, waits for a batch a timer is sending, and gives what is still held as one notification
// (ok false: nothing held); a timer that runs after it finds its window gone.
func (h *holder) end() (Notification, bool) {
	var out domain.EndOut
	h.locked(func() {
		if h.stop != nil {
			h.stop()
		}
		out = domain.End(domain.EndIn{State: h.state})
		h.state = out.State
	})
	h.flying.Wait()
	return out.Batch, out.Has
}
