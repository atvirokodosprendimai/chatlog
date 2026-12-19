// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"errors"
	"fmt"
	"regexp"
)

// Wake tunes `chatlog wake --dump` and `chatlog wake done`. Every field but RecentMinutes and RecentKeys is off at its
// zero value: a dump is then what it always was, but for the recent keys. The commands live here and never in the notes:
// the notes can be written by an agent through MCP, and a command taken from them would run whatever such an agent wrote.
type Wake struct {
	MaxBytes  int           `json:"max_bytes,omitempty"`  // cap of the whole dump (list, recent keys, runs, chat); the oldest chat goes first; 0: no cap
	ChatBytes int           `json:"chat_bytes,omitempty"` // the newest exchanges put in the dump, oldest first; 0: no chat part
	Commands  []WakeCommand `json:"commands,omitempty"`   // each run at --dump, its output a part of the dump
	// RecentMinutes puts in the dump every kv key written or deleted in the N minutes before it; missing:
	// DefaultRecentMinutes, 0: no such part. A pointer, so a missing key and 0 differ.
	RecentMinutes *int `json:"recent_minutes,omitempty"`
	// RecentKeys makes that part hold at least the N newest keys, written or deleted, when the window holds fewer;
	// missing: DefaultRecentKeys, 0: the window alone. A pointer, so a missing key and 0 differ.
	RecentKeys *int `json:"recent_keys,omitempty"`
}

// The window of the recent keys a dump carries: its default and its most, in minutes.
const (
	DefaultRecentMinutes = 20
	MaxRecentMinutes     = 7 * 24 * 60
)

// The newest keys the recent part holds at least: its default and its most.
const (
	DefaultRecentKeys = 200
	MaxRecentKeys     = 100000
)

// Recent is the window of the recent keys in force, in minutes; 0: none.
func (w Wake) Recent() int {
	if w.RecentMinutes == nil {
		return DefaultRecentMinutes
	}
	return *w.RecentMinutes
}

// RecentKeyCount is the newest keys the recent part holds at least, in force; 0: the window alone.
func (w Wake) RecentKeyCount() int {
	if w.RecentKeys == nil {
		return DefaultRecentKeys
	}
	return *w.RecentKeys
}

// WakeCommand is one command whose output goes into the dump as "=== RUN <name>". It is not run by a shell: Argv[0] is
// the program; a pipe is ["sh", "-c", "..."].
type WakeCommand struct {
	Name    string   `json:"name"`                      // the part's name: letters, digits, - and _
	Argv    []string `json:"argv"`                      // the program and its arguments
	Dir     string   `json:"dir,omitempty"`             // the directory it runs in (~ expands); default the current one
	Timeout int      `json:"timeout_seconds,omitempty"` // default DefaultCommandTimeout, at most MaxCommandTimeout
}

// The bounds of a wake command.
const (
	DefaultCommandTimeout = 60
	MaxCommandTimeout     = 300
)

// Seconds is the command's time bound in force.
func (c WakeCommand) Seconds() int {
	if c.Timeout > 0 {
		return min(c.Timeout, MaxCommandTimeout)
	}
	return DefaultCommandTimeout
}

var commandName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// CheckWakeIn is the wake section as decoded.
type CheckWakeIn struct{ Wake Wake }

// CheckWakeOut says what is wrong with the wake section; Err is empty when nothing.
type CheckWakeOut struct{ Err string }

// CheckWake says what is wrong with the wake section.
func CheckWake(in CheckWakeIn) CheckWakeOut {
	if err := in.Wake.check(); err != nil {
		return CheckWakeOut{Err: err.Error()}
	}
	return CheckWakeOut{}
}

func (w Wake) check() error {
	if w.MaxBytes < 0 || w.ChatBytes < 0 {
		return errors.New("wake.max_bytes and wake.chat_bytes are bytes, 0 or more")
	}
	if m := w.Recent(); m < 0 || m > MaxRecentMinutes {
		return fmt.Errorf("wake.recent_minutes is minutes, 0 (off) to %d", MaxRecentMinutes)
	}
	if n := w.RecentKeyCount(); n < 0 || n > MaxRecentKeys {
		return fmt.Errorf("wake.recent_keys is a count of keys, 0 (the window alone) to %d", MaxRecentKeys)
	}
	seen := map[string]bool{}
	for i, c := range w.Commands {
		switch {
		case !commandName.MatchString(c.Name):
			return fmt.Errorf("wake.commands[%d].name %q: 1 to 40 letters, digits, - or _", i, c.Name)
		case seen[c.Name]:
			return fmt.Errorf("wake.commands[%d].name %q is given twice", i, c.Name)
		case len(c.Argv) == 0 || c.Argv[0] == "":
			return fmt.Errorf("wake.commands[%d] (%s): argv names the program and its arguments", i, c.Name)
		case c.Timeout < 0 || c.Timeout > MaxCommandTimeout:
			return fmt.Errorf("wake.commands[%d] (%s): timeout_seconds between 0 and %d", i, c.Name, MaxCommandTimeout)
		}
		seen[c.Name] = true
	}
	return nil
}
