// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"fmt"
	"strings"
	"sync"
)

// Fake is a Tmux that runs nothing: it answers from its fields and records every call as one line, in order
// ("kill work", "type %7 2s /compact"). Safe for use by several goroutines.
type Fake struct {
	mu       sync.Mutex
	panes    map[string]string // pane -> session name
	sessions map[string]bool   // sessions that run
	calls    []string
	err      error // returned by every call when set
	typeErr  error // returned by TypeLater alone when set
}

// NewFake is a Fake where each pane (key) is in a session (value), and those sessions run.
func NewFake(panes map[string]string) *Fake {
	f := &Fake{panes: map[string]string{}, sessions: map[string]bool{}}
	for p, s := range panes {
		f.panes[p], f.sessions[s] = s, true
	}
	return f
}

// Fail makes every later call return err (nil: answer again).
func (f *Fake) Fail(err error) { f.do(func() { f.err = err }) }

// FailType makes TypeLater alone return err: the typist cannot start while tmux still answers.
func (f *Fake) FailType(err error) { f.do(func() { f.typeErr = err }) }

// Calls is every call so far, in order.
func (f *Fake) Calls() []string {
	var out []string
	f.do(func() { out = append([]string(nil), f.calls...) })
	return out
}

// do runs fn under the lock.
func (f *Fake) do(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

func (f *Fake) SessionOf(pane string) (name string, err error) {
	f.do(func() {
		f.calls = append(f.calls, "session-of "+pane)
		if err = f.err; err != nil {
			return
		}
		var ok bool
		if name, ok = f.panes[pane]; !ok {
			err = fmt.Errorf("fake tmux: no pane %s", pane)
		}
	})
	return name, err
}

func (f *Fake) Has(name string) (has bool, err error) {
	f.do(func() {
		f.calls = append(f.calls, "has "+name)
		has, err = f.sessions[name], f.err
	})
	return has, err
}

func (f *Fake) Kill(name string) (err error) {
	f.do(func() {
		f.calls = append(f.calls, "kill "+name)
		if err = f.err; err == nil {
			delete(f.sessions, name)
		}
	})
	return err
}

// New fails when the session already runs, as tmux's new-session does.
func (f *Fake) New(in NewIn) (err error) {
	f.do(func() {
		f.calls = append(f.calls, fmt.Sprintf("new %s dir=%s %s", in.Name, in.Dir, ShellLine(in.Argv, in.Env)))
		switch {
		case f.err != nil:
			err = f.err
		case f.sessions[in.Name]:
			err = fmt.Errorf("fake tmux: duplicate session: %s", in.Name)
		default:
			f.sessions[in.Name] = true
		}
	})
	return err
}

func (f *Fake) Attach(in AttachIn) (err error) {
	f.do(func() {
		verb := "attach"
		if in.Inside {
			verb = "switch"
		}
		f.calls = append(f.calls, verb+" "+in.Name)
		err = f.err
	})
	return err
}

// TypeLater refuses what Real refuses (checkType), and types nothing for no lines, as Real.
func (f *Fake) TypeLater(in TypeIn) (err error) {
	if err := checkType(in); err != nil || len(in.Lines) == 0 {
		return err
	}
	f.do(func() {
		for _, l := range in.Lines {
			f.calls = append(f.calls, fmt.Sprintf("type %s %s %s", in.Target, l.After, l.Text))
		}
		if err = f.err; err == nil {
			err = f.typeErr
		}
	})
	return err
}

// String is the calls one per line, for a test's message.
func (f *Fake) String() string { return strings.Join(f.Calls(), "\n") }
