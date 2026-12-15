// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

// Package domain is the pure part of the first-use help run: the one deadline of a call, what becomes of each planned
// argv (kept as the plan said, not a help line, too late, or made from the caller's home) and the text added to what
// the hook prints. It runs nothing, reads no clock, file or environment: the shell hands it plain values.
package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Budget is the longest all runs of one call may take together; Until may end them sooner.
const Budget = 4 * time.Second

// Sep is the path separator, HomePrefix starts a program path written from the home directory, NoHome is why such a
// path is not run when the caller has no home, and Late is why a line whose turn came after the deadline is not run.
const (
	Sep        = "/"
	HomePrefix = "~" + Sep
	NoHome     = "no home directory"
	Late       = "deadline"
)

// DeadlineIn is the clock read once at the start of a call and the latest end the caller allows (zero: none).
type DeadlineIn struct {
	Now   time.Time
	Until time.Time
}

// DeadlineOut is the one deadline of all the runs of the call.
type DeadlineOut struct {
	At time.Time
}

// Deadline is Now plus Budget, or Until when it is set and earlier: the hook as a whole must end in time.
func Deadline(in DeadlineIn) DeadlineOut {
	at := in.Now.Add(Budget)
	if !in.Until.IsZero() && in.Until.Before(at) {
		at = in.Until
	}
	return DeadlineOut{At: at}
}

// TurnIn is one planned argv at its turn: the argv, the plan's own NotRun for it, whether it is in the help shape, the
// word to say when it is not, the clock now, the call's deadline and the caller's home ("" none).
type TurnIn struct {
	Argv       []string
	PlanNotRun string
	Help       bool
	NotHelp    string
	Now        time.Time
	Deadline   time.Time
	Home       string
}

// TurnOut is what the shell does with the argv: NotRun is why it is not run ("" run it), Argv is what to run (a new
// slice when made from home; the input is never changed).
type TurnOut struct {
	Argv   []string
	NotRun string
}

// Turn decides one argv, in this order: a NotRun of the plan is kept; an argv not in the help shape is NotHelp (only a
// help call runs, whoever planned it); a turn at or after the deadline is Late; an argv[0] written from home is made
// the caller's home, NoHome when there is none; else it runs as it is.
func Turn(in TurnIn) TurnOut {
	out := TurnOut{Argv: in.Argv, NotRun: in.PlanNotRun}
	if out.NotRun == "" && (len(in.Argv) == 0 || !in.Help) {
		out.NotRun = in.NotHelp
	}
	if out.NotRun == "" && !in.Now.Before(in.Deadline) {
		out.NotRun = Late
	}
	if out.NotRun == "" {
		out.Argv, out.NotRun = homed(in.Argv, in.Home)
	}
	return out
}

// homed joins base and an argv[0] that starts with HomePrefix (a new argv), and says why not when base is "". Any other
// argv is returned as it is.
func homed(argv []string, base string) ([]string, string) {
	rest, ok := strings.CutPrefix(argv[0], HomePrefix)
	switch {
	case !ok:
		return argv, ""
	case base == "":
		return argv, NoHome
	}
	return append([]string{strings.TrimSuffix(base, Sep) + Sep + rest}, argv[1:]...), ""
}

// MergeIn is the one JSON line the hook printed (maybe empty), the event's name and the text to add.
type MergeIn struct {
	Out     []byte
	Event   string
	Context string
}

// MergeOut is what the hook prints instead.
type MergeOut struct {
	Out []byte
}

// Merge adds Context to what the hook prints: Context "" leaves Out as it is; an empty Out becomes one
// hookSpecificOutput line; a hookSpecificOutput gets the text after its additionalContext, every other field kept. Out
// of another shape, or a block (decision), is returned unchanged with an error saying why.
func Merge(in MergeIn) (MergeOut, error) {
	if in.Context == "" {
		return MergeOut{Out: in.Out}, nil
	}
	if len(bytes.TrimSpace(in.Out)) == 0 {
		b, err := encode(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": in.Event, "additionalContext": in.Context}})
		if err != nil {
			return MergeOut{Out: in.Out}, err
		}
		return MergeOut{Out: b}, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(in.Out, &top); err != nil {
		return MergeOut{Out: in.Out}, fmt.Errorf("help run: the hook's output is not one JSON object, the help is not added: %w", err)
	} else if top == nil {
		return MergeOut{Out: in.Out}, errors.New("help run: the hook's output is not one JSON object, the help is not added")
	}
	if _, ok := top["decision"]; ok {
		return MergeOut{Out: in.Out}, errors.New("help run: the hook's output is a block (decision), which has no context field: the help is not added")
	}
	var h map[string]json.RawMessage
	if err := json.Unmarshal(top["hookSpecificOutput"], &h); err != nil || h == nil {
		return MergeOut{Out: in.Out}, errors.New("help run: the hook's output has no hookSpecificOutput object, the help is not added")
	}
	text := in.Context
	if raw, ok := h["additionalContext"]; ok {
		var old string
		if err := json.Unmarshal(raw, &old); err != nil {
			return MergeOut{Out: in.Out}, fmt.Errorf("help run: the hook's additionalContext is not a string, the help is not added: %w", err)
		}
		if old != "" {
			text = old + "\n" + in.Context
		}
	}
	b, err := json.Marshal(text)
	if err == nil {
		h["additionalContext"] = b
		b, err = json.Marshal(h)
	}
	if err == nil {
		top["hookSpecificOutput"] = b
		b, err = encode(top)
	}
	if err != nil {
		return MergeOut{Out: in.Out}, err
	}
	return MergeOut{Out: b}, nil
}

// encode writes v as json.Encoder does: one line ending in a newline.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(v); err != nil {
		return nil, fmt.Errorf("help run: the hook's output not encoded: %w", err)
	}
	return b.Bytes(), nil
}
