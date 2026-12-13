// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure T of internal/config: over plain values (the hooks, wake and session sections as decoded,
// the environment words, a home directory) it says the defaults in force, what is wrong with a section, which old names
// move to their new ones, and where the files lie. It imports only the std allowlist; internal/config reads the files
// and the environment and hands them in.
//
// Intent: one place for the rules of config.json, wake.json and session.json that need no disk. Invariants: no os, no
// clock, no file; every exported func takes one In by value and returns one Out; an Out's Err is the message the
// package gave before, empty when nothing is wrong. Promise: the same In gives the same Out.
package domain

import (
	"fmt"
	"slices"
	"strings"
)

// Hooks tunes `chatlog hook`.
type Hooks struct {
	Off           []string `json:"off,omitempty"`             // pieces turned off, of Pieces
	MaxFieldBytes int      `json:"max_field_bytes,omitempty"` // cap of a stored prompt, tool input or tool output; default DefaultMaxField
	WakeBytes     int      `json:"wake_bytes,omitempty"`      // cap of the digest injected at session start; default DefaultWakeBytes
	LinkedBytes   int      `json:"linked_bytes,omitempty"`    // cap of the linked notes a matched situation prints whole; default DefaultLinkedBytes
	// KarmaBytes is linked_bytes' old name, read for two releases with a warning (CheckHooks moves it to LinkedBytes).
	//
	// Deprecated: use LinkedBytes.
	KarmaBytes    int     `json:"karma_bytes,omitempty"`
	ContextWindow int     `json:"context_window,omitempty"` // tokens of the model's context, for the meter; default DefaultContextWindow
	Sleep         float64 `json:"sleep,omitempty"`          // share of the window at which the meter says to checkpoint (0..1); default DefaultSleep
	// Compact is what PreCompact does inside tmux: "" (nothing new: the compaction runs) or CompactClear.
	Compact string `json:"compact,omitempty"`
}

// CompactClear is hooks.compact's one word: inside tmux PreCompact blocks the compaction and the session's own pane
// gets /clear, then the resume command (docs/session.md).
const CompactClear = "clear"

// The pieces Hooks.Off may name.
const (
	PieceTime      = "time"      // the clock injected at each prompt and tool result
	PieceTools     = "tools"     // a row per tool call
	PieceIngest    = "ingest"    // the transcript pushed into the history at each turn's end
	PieceRecall    = "recall"    // the recovery digest injected at session start
	PieceNotes     = "notes"     // the always-on lines: every note under hook/prompt/, at each prompt
	PieceCheck     = "check"     // the last turn audited at its end, what it missed printed at the next prompt
	PieceContext   = "context"   // the context meter at each prompt
	PiecePrompt    = "prompt"    // notes found by the prompt's words, and the situations they name
	PieceSituation = "situation" // a tool call that fits a situation's signature brings the situation, before the call
	PieceKnowledge = "knowledge" // new global knowledge since the session's start, at each prompt (sessions without a channel)
)

// oldPieces are the names a piece had before, read for two releases with a warning.
var oldPieces = map[string]string{"karma": PieceSituation}

// Pieces lists them, for validation and messages. A new piece would make an older chatlog refuse a config.json that names
// it, so a new mechanism is turned off by its own notes instead (the gates: hook/gate/<name> = off). knowledge is a piece
// all the same: CHATLOG_KNOW_HOOK=off turns it off without config.json, so a rollback need not refuse the file.
var Pieces = []string{PieceTime, PieceTools, PieceIngest, PieceRecall, PieceNotes, PiecePrompt, PieceSituation, PieceCheck, PieceContext, PieceKnowledge}

// Keys is what config.json may hold, for the message that refuses another key.
const Keys = `sources, since, tei, reranker, timezone, hooks {off, max_field_bytes, wake_bytes, linked_bytes, context_window, sleep, compact} (wake: wake.json; Hermes: hermes.json; named sessions: session.json)`

const (
	// DefaultMaxField is the default cap of a stored field, in bytes.
	DefaultMaxField = 2000
	// DefaultWakeBytes is the default cap of the session-start digest: about 6k tokens at ~4 bytes a token, room for some
	// 40 notes and a dozen turns with their tool calls, small against a 200k-token window; the digest says how to fetch
	// the rest.
	DefaultWakeBytes = 24000
	// DefaultLinkedBytes is the default cap of the notes a matched situation prints whole: a few lessons with their
	// bodies, about 2k tokens; the ones past it are named with the kv_read that gets them.
	DefaultLinkedBytes = 8192
	// DefaultContextWindow is the standard Claude Code context, in tokens; a larger model's is set in hooks.context_window.
	DefaultContextWindow = 200_000
	// DefaultSleep is the share of the window at which the meter says to checkpoint (write the state down): early
	// enough that there is room to do it well, before an automatic compaction decides for the session.
	DefaultSleep = 0.60
)

// On says whether a piece is on.
func (h Hooks) On(piece string) bool { return !slices.Contains(h.Off, piece) }

// Max is the field cap in force.
func (h Hooks) Max() int {
	if h.MaxFieldBytes > 0 {
		return h.MaxFieldBytes
	}
	return DefaultMaxField
}

// Wake is the digest cap in force.
func (h Hooks) Wake() int {
	if h.WakeBytes > 0 {
		return h.WakeBytes
	}
	return DefaultWakeBytes
}

// Linked is the cap in force of the linked notes a matched situation prints whole: linked_bytes, else the old
// karma_bytes, else DefaultLinkedBytes.
func (h Hooks) Linked() int {
	switch {
	case h.LinkedBytes > 0:
		return h.LinkedBytes
	case h.KarmaBytes > 0:
		return h.KarmaBytes
	}
	return DefaultLinkedBytes
}

// Karma is Linked's old name.
//
// Deprecated: use Linked.
func (h Hooks) Karma() int { return h.Linked() }

// Window is the context size the meter counts against.
func (h Hooks) Window() int {
	if h.ContextWindow > 0 {
		return h.ContextWindow
	}
	return DefaultContextWindow
}

// SleepShare is the share of the window at which the meter says to sleep.
func (h Hooks) SleepShare() float64 {
	if h.Sleep > 0 {
		return h.Sleep
	}
	return DefaultSleep
}

// CheckHooksIn is the path of config.json (for the messages) and the hooks section as decoded.
type CheckHooksIn struct {
	Path  string
	Hooks Hooks
}

// CheckHooksOut is the section with every old name moved to its new one and a warning for each old name met; or, when
// the section is refused, only Err (the message, naming the path).
type CheckHooksOut struct {
	Hooks    Hooks
	Warnings []string
	Err      string
}

// CheckHooks refuses a negative cap, an unknown piece, a window or sleep out of range and an unknown compact word, in
// that order, after moving the old names: an old piece in off becomes its new name (once), karma_bytes becomes
// linked_bytes unless that is set too; each with a warning.
func CheckHooks(in CheckHooksIn) CheckHooksOut {
	h := in.Hooks
	if h.KarmaBytes < 0 || h.LinkedBytes < 0 {
		return CheckHooksOut{Err: fmt.Sprintf("%s: hooks.linked_bytes is bytes, 0 (the default %d) or more", in.Path, DefaultLinkedBytes)}
	}
	var warns []string
	var off []string
	for _, p := range h.Off {
		if n, ok := oldPieces[p]; ok {
			warns = append(warns, fmt.Sprintf("hooks.off names %q, the old name of %q: write %q (the old name is read for two releases)", p, n, n))
			p = n
		}
		if !slices.Contains(off, p) {
			off = append(off, p)
		}
	}
	h.Off = off
	if h.KarmaBytes != 0 {
		if h.LinkedBytes == 0 {
			h.LinkedBytes = h.KarmaBytes
			warns = append(warns, "hooks.karma_bytes is the old name of hooks.linked_bytes: write linked_bytes (the old name is read for two releases)")
		} else {
			warns = append(warns, "hooks.karma_bytes and hooks.linked_bytes are both set: linked_bytes holds; drop karma_bytes")
		}
		h.KarmaBytes = 0
	}
	for _, p := range h.Off {
		if !slices.Contains(Pieces, p) {
			return CheckHooksOut{Err: fmt.Sprintf("%s: hooks.off names %q, which is not a piece; the pieces: %s", in.Path, p, strings.Join(Pieces, ", "))}
		}
	}
	if h.ContextWindow < 0 || h.Sleep < 0 || h.Sleep > 1 {
		return CheckHooksOut{Err: fmt.Sprintf("%s: hooks.context_window is tokens (positive) and hooks.sleep a share of it between 0 and 1", in.Path)}
	}
	if c := h.Compact; c != "" && c != CompactClear {
		return CheckHooksOut{Err: fmt.Sprintf("%s: hooks.compact is %q (the compaction runs, as always) or %q (inside tmux: the session is cleared and resumed instead), not %q", in.Path, "", CompactClear, c)}
	}
	return CheckHooksOut{Hooks: h, Warnings: warns}
}
