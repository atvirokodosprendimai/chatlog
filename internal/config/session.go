// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package config

import (
	"fmt"

	"github.com/atvirokodosprendimai/chatlog/internal/config/domain"
)

// CompactClear is hooks.compact's one word: inside tmux PreCompact blocks the compaction and the session's own pane
// gets /clear, then the resume command (docs/session.md).
const CompactClear = domain.CompactClear

// Session tunes the named sessions (docs/session.md): `chatlog session start|restore`, compact-now and the hook parts
// that type into a session's tmux pane. Every field is optional; the zero value is the default. A duration is Go's
// form ("20s", "10m").
type Session = domain.Session

// The defaults of Session.
const (
	DefaultSessionCommand = domain.DefaultSessionCommand
	DefaultWakeDelay      = domain.DefaultWakeDelay
	DefaultClearDelay     = domain.DefaultClearDelay
	DefaultClearWakeDelay = domain.DefaultClearWakeDelay
	DefaultCompactDelay   = domain.DefaultCompactDelay
	DefaultCursorFresh    = domain.DefaultCursorFresh
)

// SessionFile is session.json.
type SessionFile struct {
	Session Session `json:"session"`
}

// SessionPath is session.json, beside the config file.
func SessionPath() string { return resolve().SessionFile }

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
	if out := domain.CheckSession(domain.CheckSessionIn{Session: f.Session}); out.Err != "" {
		return Session{}, "", fmt.Errorf("%s: %s", p, out.Err)
	}
	return f.Session, warning, nil
}
