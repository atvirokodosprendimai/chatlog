// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrBadName is a NAME that breaks NameRule; PlanName's error wraps it with the name and the rule.
var ErrBadName = errors.New("bad session name")

// PlanIn is what `chatlog session start|restore` was asked and what the shell read to answer, every setting already
// resolved: the program, its arguments and environment, the wake pause, the recorded id file as read, the resume
// command already spelled for the name.
type PlanIn struct {
	Name      string // the NAME given; "" is DefaultName(Cwd)
	Cwd       string // the directory the session runs in
	Restore   bool   // resume the id recorded for NAME when there is one
	Wake      bool   // type the resume command for the session
	Inside    bool   // the caller runs in tmux ($TMUX set): switch to the session, not attach
	Extra     []string
	Program   string
	Args      []string
	Env       map[string]string
	WakeDelay time.Duration
	Record    []byte // the id file of the name as read; read only when Restore
	HasRecord bool   // false: the file could not be read
	Resume    string // the resume command text for the name; "" when none is set; set only when Wake
	ResumeKey string // where the resume command is set, for the note that says it is not
}

// PlanOut is what to do on the Tmux port, in Start's order, and what to tell the user.
type PlanOut struct {
	Name   string
	New    NewIn
	Wake   TypeIn // no Lines without Wake
	Attach AttachIn
	Notes  []string
}

// PlanName is the NAME of a start: name, else DefaultName(cwd); refused, wrapping ErrBadName, when it breaks NameRule.
func PlanName(name, cwd string) (string, error) {
	if name == "" {
		name = DefaultName(cwd)
	}
	if !ValidName(name) {
		return "", fmt.Errorf("%w %q: %s", ErrBadName, name, NameRule)
	}
	return name, nil
}

// Plan decides a start or restore without running anything: the NAME, the program's arguments (the program and its
// arguments, then --resume ID when restoring a recorded id, then -n NAME, then the extra arguments), its environment,
// for Wake the resume command after WakeDelay, or a note that nothing is typed when it is none, and attach or switch.
func Plan(in PlanIn) (PlanOut, error) {
	name, err := PlanName(in.Name, in.Cwd)
	if err != nil {
		return PlanOut{}, err
	}
	var notes []string
	argv := append([]string{in.Program}, in.Args...)
	if in.Restore {
		if id, ok := recordedID(in.Record, in.HasRecord); ok {
			argv = append(argv, "--resume", id)
		} else {
			notes = append(notes, fmt.Sprintf("no recorded session for %s, starting a new one", name))
		}
	}
	argv = append(append(argv, "-n", name), in.Extra...)
	notes = append(notes, fmt.Sprintf("%s runs: %s", name, strings.Join(argv, " ")))
	out := PlanOut{Name: name, New: NewIn{Name: name, Dir: in.Cwd, Argv: argv, Env: in.Env},
		Attach: AttachIn{Name: name, Inside: in.Inside}}
	if in.Wake {
		if in.Resume != "" {
			out.Wake = TypeIn{Target: "=" + name + ":", Lines: []Line{{After: in.WakeDelay, Text: in.Resume}}}
			notes = append(notes, fmt.Sprintf("%s will be typed in %s", in.Resume, in.WakeDelay))
		} else {
			notes = append(notes, "--wake types nothing: no resume command is set ("+in.ResumeKey+")")
		}
	}
	out.Notes = notes
	return out, nil
}

// recordedID is the id recorded in the file b: its first line (a missing newline is fine), when read and ValidID.
func recordedID(b []byte, read bool) (string, bool) {
	if !read {
		return "", false
	}
	id, _, _ := strings.Cut(string(b), "\n")
	return id, ValidID(id)
}
