// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// fakeClock is the test's Clock: time moves only in Advance, which runs every timer due by then, earliest first, on the
// caller's goroutine, so what a timer sends is there when Advance returns.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Duration
	timers []*fakeTimer
}

type fakeTimer struct {
	at   time.Duration
	f    func()
	done bool
}

func (c *fakeClock) locked(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() bool {
	t := &fakeTimer{f: f}
	c.locked(func() { t.at = c.now + d; c.timers = append(c.timers, t) })
	return func() bool {
		stopped := false
		c.locked(func() { stopped = !t.done; t.done = true })
		return stopped
	}
}

func (c *fakeClock) Advance(d time.Duration) {
	var end time.Duration
	c.locked(func() { end = c.now + d })
	for {
		var due *fakeTimer
		c.locked(func() {
			for _, t := range c.timers {
				if !t.done && t.at <= end && (due == nil || t.at < due.at) {
					due = t
				}
			}
			if due == nil {
				c.now = end
				return
			}
			due.done, c.now = true, due.at
		})
		if due == nil {
			return
		}
		due.f()
	}
}

// knowRun is Run joined to fakes: a memory file, a watcher the test wakes, the fake clock, and channels for what is
// sent and logged.
type knowRun struct {
	file   *memFile
	wake   chan struct{}
	clock  *fakeClock
	sent   chan Notification
	logs   chan string
	cancel context.CancelFunc
	done   chan error
}

func startKnow(t *testing.T, window func(context.Context) (string, error)) *knowRun {
	r := &knowRun{file: newMemFile(""), wake: make(chan struct{}), clock: &fakeClock{},
		sent: make(chan Notification, 200), logs: make(chan string, 10), done: make(chan error, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	r.cancel = cancel
	t.Cleanup(cancel)
	go func() {
		r.done <- Run(ctx, RunIn{File: r.file, Watch: chanWatcher{r.wake}, Clock: r.clock, Window: window,
			Filter: Filter{Projects: []string{"KEY"}, Prefixes: []string{"team/"}, Knowledge: true},
			Log:    func(s string) { r.logs <- s },
			Send:   func(n Notification) error { r.sent <- n; return nil }})
	}()
	<-r.file.sized
	return r
}

// push appends the lines and returns when Run has read and sent them: Run takes the second wake only when it waits again.
func (r *knowRun) push(lines ...string) {
	r.file.append(strings.Join(lines, ""))
	r.wake <- struct{}{}
	r.wake <- struct{}{}
}

// got takes what was sent so far.
func (r *knowRun) got() []Notification {
	var out []Notification
	for {
		select {
		case n := <-r.sent:
			out = append(out, n)
		default:
			return out
		}
	}
}

// stop ends Run and takes what it sent on the way out.
func (r *knowRun) stop(t *testing.T) []Notification {
	r.cancel()
	if err := <-r.done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run ends with its context: %v", err)
	}
	return r.got()
}

func know(key, head string) string {
	return `{"project":"global","prefix":"knowledge","key":"` + key + `","item":"knowledge: ` + key + ` - ` + head + `","kind":"memo"}` + "\n"
}

func single(key, head string) Notification {
	return Notification{Content: "knowledge: " + key + " - " + head, Meta: map[string]string{"key": key, "kind": "memo"}}
}

// One piece of knowledge in a quiet session is one event, at once, byte for byte as Translate made it before the
// debounce; the window it opens ends with nothing more.
func TestDebounceOnePieceIsOneEventAsBefore(t *testing.T) {
	r := startKnow(t, nil)
	r.push(know("memo/a", "h"))
	if got := r.got(); !reflect.DeepEqual(got, []Notification{single("memo/a", "h")}) {
		t.Fatalf("one piece: %+v", got)
	}
	r.clock.Advance(time.Hour)
	if got := r.stop(t); len(got) != 0 {
		t.Fatalf("nothing after the window or at the end: %+v", got)
	}
}

// 50 keys in 10 s are two events: the first at once, the other 49 as one batch at the window's end (30 s after the
// first), naming ten keys in the order they came and the count of the rest.
func TestDebounceFiftyKeysInTenSecondsAreTwoEvents(t *testing.T) {
	r := startKnow(t, nil)
	for i := range 50 {
		r.push(know(fmt.Sprintf("memo/k%02d", i), "h"))
		r.clock.Advance(200 * time.Millisecond)
	}
	if got := r.got(); !reflect.DeepEqual(got, []Notification{single("memo/k00", "h")}) {
		t.Fatalf("within the window only the first: %+v", got)
	}
	r.clock.Advance(19 * time.Second) // 29 s after the first
	if got := r.got(); len(got) != 0 {
		t.Fatalf("nothing before the window ends: %+v", got)
	}
	r.clock.Advance(time.Second)
	keys := make([]string, 10)
	for i := range keys {
		keys[i] = fmt.Sprintf("memo/k%02d", i+1)
	}
	want := Notification{Content: "knowledge: 49 new/changed notes: " + strings.Join(keys, " ") + " (+39 more)",
		Meta: map[string]string{"kind": "batch", "count": "49"}}
	if got := r.got(); !reflect.DeepEqual(got, []Notification{want}) {
		t.Fatalf("one batch at the window's end:\n got %+v\nwant %+v", got, want)
	}
	if got := r.stop(t); len(got) != 0 {
		t.Fatalf("nothing at the end: %+v", got)
	}
}

// A key counts once in a window: the opener's key written again is not sent again; a held key written three times is
// one piece, and a batch of one piece is that piece's own event with its newest head.
func TestDebounceTheSameKeyInAWindowCountsOnce(t *testing.T) {
	r := startKnow(t, nil)
	r.push(know("memo/x", "h0"), know("memo/a", "h1"))
	r.clock.Advance(time.Second)
	r.push(know("memo/a", "h2"), know("memo/x", "h9"), know("memo/a", "h3"))
	if got := r.got(); !reflect.DeepEqual(got, []Notification{single("memo/x", "h0")}) {
		t.Fatalf("at once only the opener: %+v", got)
	}
	r.clock.Advance(29 * time.Second)
	if got := r.got(); !reflect.DeepEqual(got, []Notification{single("memo/a", "h3")}) {
		t.Fatalf("one held piece in its own form, newest head: %+v", got)
	}
	if got := r.stop(t); len(got) != 0 {
		t.Fatalf("nothing at the end: %+v", got)
	}
}

// A queue push in the middle of a window goes out at once, never held with the knowledge.
func TestDebounceAQueuePushInAWindowGoesAtOnce(t *testing.T) {
	r := startKnow(t, nil)
	r.push(know("memo/a", "h"))
	r.clock.Advance(5 * time.Second)
	r.push(know("memo/b", "h"), evLine("KEY", "team/x", 1))
	got := r.got()
	if len(got) != 2 || got[0].Meta["key"] != "memo/a" || got[1].Content != "team/x 1 step 1" {
		t.Fatalf("the opener and the queue push at once, memo/b held: %+v", got)
	}
	r.clock.Advance(25 * time.Second)
	if got := r.got(); !reflect.DeepEqual(got, []Notification{single("memo/b", "h")}) {
		t.Fatalf("the held piece at the window's end: %+v", got)
	}
}

// What is held when Run ends is sent then: those lines were read past the offset and nothing else would send them.
func TestDebounceAHeldBatchIsSentWhenRunEnds(t *testing.T) {
	r := startKnow(t, nil)
	r.push(know("memo/a", "h"), know("memo/b", "h"), know("memo/c", "h"))
	if got := r.got(); len(got) != 1 {
		t.Fatalf("the opener only: %+v", got)
	}
	want := Notification{Content: "knowledge: 2 new/changed notes: memo/b memo/c", Meta: map[string]string{"kind": "batch", "count": "2"}}
	if got := r.stop(t); !reflect.DeepEqual(got, []Notification{want}) {
		t.Fatalf("the held batch at the end: %+v", got)
	}
	r.clock.Advance(time.Hour)
	if got := r.got(); len(got) != 0 {
		t.Fatalf("the window's timer sends nothing after the end: %+v", got)
	}
}

// The window note: empty is the default; a Go duration (its first word) is the window; a bad one is the default and a
// warning naming the value, never a stop.
func TestDebounceTheWindowNote(t *testing.T) {
	for v, want := range map[string]struct {
		d    time.Duration
		warn bool
	}{"": {30 * time.Second, false}, "45s": {45 * time.Second, false}, " 2m note 01-01": {2 * time.Minute, false}, "1s": {time.Second, false},
		"abc": {30 * time.Second, true}, "0": {30 * time.Second, true}, "-5s": {30 * time.Second, true}, "500ms": {30 * time.Second, true}} {
		d, warn := parseWindow("the-note", v)
		if d != want.d || (warn != "") != want.warn || (want.warn && !strings.Contains(warn, v)) {
			t.Errorf("%q: %v %q, want %v warn=%v", v, d, warn, want.d, want.warn)
		}
	}
	for raw, end := range map[string]time.Duration{"10s": 10 * time.Second, "bogus": 30 * time.Second} {
		r := startKnow(t, func(context.Context) (string, error) { return raw, nil })
		r.push(know("memo/a", "h"), know("memo/b", "h"))
		r.clock.Advance(end - time.Millisecond)
		if got := r.got(); len(got) != 1 {
			t.Fatalf("%s: before %v only the opener: %+v", raw, end, got)
		}
		r.clock.Advance(time.Millisecond)
		if got := r.got(); len(got) != 1 || got[0].Meta["key"] != "memo/b" {
			t.Fatalf("%s: the held piece at %v: %+v", raw, end, got)
		}
		select {
		case l := <-r.logs:
			if raw != "bogus" || !strings.Contains(l, "bogus") {
				t.Fatalf("%s: log %q", raw, l)
			}
		default:
			if raw == "bogus" {
				t.Fatalf("a bad window is logged")
			}
		}
		r.stop(t)
	}
}

// The window note sits under the hooks prefix: a made-up one, and the general default with no role note.
func TestKnowledgeWindowNoteIsUnderTheHooksPrefix(t *testing.T) {
	for _, c := range []struct {
		roles system.Roles
		want  string
	}{
		{madeRoles(map[string]string{"hooks": "ctl/"}), "global/ctl/channel/knowledge/window"},
		{system.Roles{}, "global/" + system.Defaults().Prefix("hooks") + "channel/knowledge/window"},
	} {
		if got := KnowledgeWindowNote(c.roles); got != c.want {
			t.Errorf("KnowledgeWindowNote = %q, want %q", got, c.want)
		}
	}
	if _, warn := parseWindow("global/ctl/channel/knowledge/window", "bogus"); !strings.Contains(warn, "global/ctl/channel/knowledge/window") {
		t.Errorf("a bad value's warning names the note it read: %q", warn)
	}
}

// heldFixture is a holder on the fake clock whose sends are recorded.
func heldFixture(window time.Duration) (*holder, *fakeClock, func() []string) {
	clock := &fakeClock{}
	var mu sync.Mutex
	var sent []string
	h := &holder{clock: clock, window: window, send: func(n Notification) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, n.Content)
	}}
	return h, clock, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := sent
		sent = nil
		return out
	}
}

// A window closed by its timer leaves the holder quiet: the next piece opens a second window and goes at once.
func TestDebounceASecondWindowOpensAfterTheFirstCloses(t *testing.T) {
	h, clock, sent := heldFixture(10 * time.Second)
	if !h.take("memo/a", single("memo/a", "h")) || h.take("memo/b", single("memo/b", "h")) {
		t.Fatal("the first piece goes at once, the second is held")
	}
	clock.Advance(10 * time.Second)
	if got := sent(); !reflect.DeepEqual(got, []string{"knowledge: memo/b - h"}) {
		t.Fatalf("the first window's batch: %q", got)
	}
	if !h.take("memo/a", single("memo/a", "h2")) {
		t.Fatal("after the window closed, a piece (even the first window's opener key) goes at once")
	}
}

// A window changed while one is open applies to the next window; the open one keeps its end.
func TestDebounceAWindowChangeKeepsTheOpenWindowsEnd(t *testing.T) {
	h, clock, sent := heldFixture(10 * time.Second)
	h.take("memo/a", single("memo/a", "h"))
	h.take("memo/b", single("memo/b", "h"))
	h.setWindow(time.Minute)
	clock.Advance(10 * time.Second)
	if got := sent(); len(got) != 1 {
		t.Fatalf("the open window ends at its own end: %q", got)
	}
	h.take("memo/c", single("memo/c", "h"))
	h.take("memo/d", single("memo/d", "h"))
	clock.Advance(59 * time.Second)
	if got := sent(); len(got) != 0 {
		t.Fatalf("the next window is a minute: %q", got)
	}
	clock.Advance(time.Second)
	if got := sent(); !reflect.DeepEqual(got, []string{"knowledge: memo/d - h"}) {
		t.Fatalf("the second window's batch at a minute: %q", got)
	}
}

// A batch in flight (its timer took the pieces and is sending) when Run ends is waited for: end returns only after the
// send, so nothing is sent after Run returned.
func TestDebounceEndWaitsForABatchInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered, release := make(chan struct{}), make(chan struct{})
		clock := &fakeClock{}
		h := &holder{clock: clock, window: time.Second, send: func(Notification) { close(entered); <-release }}
		h.take("memo/a", single("memo/a", "h"))
		h.take("memo/b", single("memo/b", "h"))
		go clock.Advance(time.Second)
		<-entered
		ended := make(chan bool)
		go func() { _, ok := h.end(); ended <- ok }()
		synctest.Wait()
		select {
		case <-ended:
			close(release) // let the sender end, or the bubble reports a deadlock over the failure
			t.Fatal("end returned while the batch was still being sent")
		default:
		}
		close(release)
		if ok := <-ended; ok {
			t.Fatal("the batch in flight took the pieces: end has nothing left")
		}
	})
}
