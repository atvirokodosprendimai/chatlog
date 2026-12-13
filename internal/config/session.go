// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package config

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// CompactClear is hooks.compact's one word: inside tmux PreCompact blocks the compaction and the session's own pane
// gets /clear, then the resume command (docs/session.md).
const CompactClear = "clear"

// Session tunes the named sessions (docs/session.md): `chatlog session start|restore`, compact-now and the hook parts
// that type into a session's tmux pane. Every field is optional; the zero value is the default. A duration is Go's
// form ("20s", "10m").
type Session struct {
	Command        string            `json:"command,omitempty"`          // the program a session runs; default DefaultSessionCommand
	Args           []string          `json:"args,omitempty"`             // its arguments before the session's own (-n NAME, --resume ID)
	Env            map[string]string `json:"env,omitempty"`              // its environment on top of the caller's
	WakeDelay      string            `json:"wake_delay,omitempty"`       // start --wake: how long before the resume command is typed
	ClearDelay     string            `json:"clear_delay,omitempty"`      // PreCompact clear: how long before /clear is typed
	ClearWakeDelay string            `json:"clear_wake_delay,omitempty"` // PreCompact clear: how long after /clear before the resume command
	CompactDelay   string            `json:"compact_delay,omitempty"`    // Stop with the compact-now marker: how long before /compact
	CursorFresh    string            `json:"cursor_fresh,omitempty"`     // compact-now: how recent the cursor note (the cursor role's prefix + NAME) must be
}

// The defaults of Session.
const (
	DefaultSessionCommand = "claude"
	DefaultWakeDelay      = 20 * time.Second
	DefaultClearDelay     = 2 * time.Second
	DefaultClearWakeDelay = 4 * time.Second
	DefaultCompactDelay   = 2 * time.Second
	DefaultCursorFresh    = 10 * time.Minute
)

// SessionFile is session.json.
type SessionFile struct {
	Session Session `json:"session"`
}

// SessionPath is session.json, beside the config file.
func SessionPath() string { return filepath.Join(filepath.Dir(Path()), "session.json") }

// LoadSession reads session.json: missing is the defaults; a file that does not parse or a bad duration is an error, an
// unknown key a warning (readSide).
func LoadSession() (Session, string, error) { return LoadSessionFrom(SessionPath()) }

// LoadSessionFrom reads a session file at p: the section, a warning (empty: none), an error.
func LoadSessionFrom(p string) (Session, string, error) {
	var f SessionFile
	_, warning, err := readSide(p, &f)
	if err != nil {
		return Session{}, "", fmt.Errorf("%s does not read (%v); it holds {\"session\": {command, args, env, wake_delay, clear_delay, clear_wake_delay, compact_delay, cursor_fresh}}; fix or move the file", p, err)
	}
	if err := f.Session.check(); err != nil {
		return Session{}, "", fmt.Errorf("%s: %v", p, err)
	}
	return f.Session, warning, nil
}

// check says what is wrong with the section, nil when nothing.
func (s Session) check() error {
	if strings.HasPrefix(s.Command, "-") || strings.Contains(s.Command, "=") {
		return fmt.Errorf("session.command is %q: a program, not starting with - and holding no =", s.Command)
	}
	for k := range s.Env {
		if !envKey.MatchString(k) {
			return fmt.Errorf("session.env key %q: letters, digits and _, not starting with a digit", k)
		}
	}
	for _, d := range []struct{ name, v string }{{"wake_delay", s.WakeDelay}, {"clear_delay", s.ClearDelay},
		{"clear_wake_delay", s.ClearWakeDelay}, {"compact_delay", s.CompactDelay}, {"cursor_fresh", s.CursorFresh}} {
		if d.v == "" {
			continue
		}
		if v, err := time.ParseDuration(d.v); err != nil || v < 0 {
			return fmt.Errorf("session.%s is %q: a duration of 0 or more, as 20s or 10m", d.name, d.v)
		}
	}
	return nil
}

// envKey is a variable name env(1) takes as NAME=VALUE.
var envKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// duration is v as read (check has passed), else def.
func duration(v string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(v); v != "" && err == nil && d >= 0 {
		return d
	}
	return def
}

// Program is the command a session runs.
func (s Session) Program() string {
	if s.Command != "" {
		return s.Command
	}
	return DefaultSessionCommand
}

// Wake is the pause before start --wake types the resume command.
func (s Session) Wake() time.Duration { return duration(s.WakeDelay, DefaultWakeDelay) }

// Clear is the pause before PreCompact clear types /clear.
func (s Session) Clear() time.Duration { return duration(s.ClearDelay, DefaultClearDelay) }

// ClearWake is the pause after /clear before the resume command.
func (s Session) ClearWake() time.Duration { return duration(s.ClearWakeDelay, DefaultClearWakeDelay) }

// Compact is the pause before the Stop hook types /compact.
func (s Session) Compact() time.Duration { return duration(s.CompactDelay, DefaultCompactDelay) }

// Fresh is how recent the cursor note must be for compact-now.
func (s Session) Fresh() time.Duration { return duration(s.CursorFresh, DefaultCursorFresh) }
