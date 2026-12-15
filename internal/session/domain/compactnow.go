// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"strings"
	"time"
)

// Result is how compact-now ends or goes on: Code is its exit code (0 queued, 1 refused, 2 a usage error), Message its
// line. Done says the command ends here; a Result that is not Done lets it go on.
type Result struct {
	Code    int
	Message string
	Done    bool
}

// NameIn is the NAME compact-now was given and the pane of $TMUX_PANE (read only when no NAME is given).
type NameIn struct {
	Name string
	Pane string
}

// NameOut is the NAME to use, or AskTmux when it is the tmux session of Pane, or a Done Result.
type NameOut struct {
	Name    string
	AskTmux bool
	Result  Result
}

// ResolveName takes NAME as given; without one it needs the pane's tmux session, and without a pane it ends.
func ResolveName(in NameIn) NameOut {
	switch {
	case in.Name != "":
		return NameOut{Name: in.Name}
	case in.Pane == "":
		return NameOut{Result: Result{2, "compact-now: not in tmux and no NAME: nothing would type /compact", true}}
	}
	return NameOut{AskTmux: true}
}

// PaneFailed is the end when tmux does not name the session of pane (err is tmux's error text).
func PaneFailed(pane, err string) Result {
	return Result{2, fmt.Sprintf("compact-now: no tmux session name for pane %s (%s): give NAME", pane, err), true}
}

// CheckName ends with a usage error when name breaks NameRule.
func CheckName(name string) Result {
	if !ValidName(name) {
		return Result{2, fmt.Sprintf("compact-now: bad name '%s': %s", name, NameRule), true}
	}
	return Result{}
}

// CursorIn is what is known of the cursor note: the refusal text (already spelled), how fresh it must be, the clock,
// when it was written (Found false: never, or deleted) and the error text when the read failed.
type CursorIn struct {
	Refused    string
	Fresh      time.Duration
	Now        time.Time
	At         time.Time
	Found      bool
	ReadFailed bool
	ReadErr    string
}

// Cursor refuses (Code 1, Done) unless the cursor note was written within Fresh of Now, either side: a cursor stamped
// far ahead is a clock to fix, not fresh. A failed read refuses with its error.
func Cursor(in CursorIn) Result {
	switch {
	case in.ReadFailed:
		return Result{1, fmt.Sprintf("%s (the read failed: %s)", in.Refused, in.ReadErr), true}
	case !in.Found || in.Now.Sub(in.At) > in.Fresh || in.At.Sub(in.Now) > in.Fresh:
		return Result{1, in.Refused, true}
	}
	return Result{}
}

// MarkerFailed is the end when the marker of name is not written (err is the error text).
func MarkerFailed(name, err string) Result {
	return Result{1, fmt.Sprintf("compact-now: the marker of %s is not written: %s", name, err), true}
}

// Queued is QueuedWith the built-in words and /compact.
func Queued(name string, cmds []string) Result { return QueuedWith(nil, name, "/compact", cmds) }

// QueuedWith is the end when the marker is left: the text compact-queued filled with name, compact (the compact command)
// and typed (cmds joined, what hooks.compact clear types instead of it). text fills the template of the system text; nil
// fills the built-in words, the same as its default.
func QueuedWith(text func(vars map[string]string) string, name, compact string, cmds []string) Result {
	vars := map[string]string{"name": name, "compact": compact, "typed": strings.Join(cmds, " and ")}
	if text == nil {
		text = func(v map[string]string) string {
			return strings.NewReplacer("{name}", v["name"], "{compact}", v["compact"], "{typed}", v["typed"]).Replace("compact-now: queued for {name}: when this turn ends, {compact} (with hooks.compact clear: {typed} instead)")
		}
	}
	return Result{0, text(vars), true}
}
