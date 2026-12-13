// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// ErrBadName is a NAME that breaks NameRule; Plan's error wraps it with the name and the rule.
var ErrBadName = errors.New("bad session name")

// PlanIn is what `chatlog session start|restore` was asked, and what it reads to answer.
type PlanIn struct {
	Name     string                            // the NAME given; "" is DefaultName(Cwd)
	Cwd      string                            // the directory the session runs in
	Restore  bool                              // resume the id recorded for NAME when there is one
	Wake     bool                              // type the resume command (the text resume-command) for the session
	Inside   bool                              // the caller runs in tmux ($TMUX set): switch to the session, not attach
	Extra    []string                          // the arguments after --: they reach the program after the session's own
	Dir      string                            // the state dir: Dir(data dir)
	ReadFile func(path string) ([]byte, error) // reads IDFile (os.ReadFile); any error is no record
	Settings config.Session
	Roles    system.Roles // the resume command; zero reads the defaults
}

// PlanOut is what to do on the Tmux port, in Start's order, and what to tell the user.
type PlanOut struct {
	Name   string
	New    NewIn
	Wake   TypeIn // no Lines without --wake
	Attach AttachIn
	Notes  []string
}

// Plan decides a start or restore without running anything: the NAME (refused, wrapping ErrBadName, when it breaks
// NameRule), the program's arguments (settings.Program() + settings.Args, then --resume ID when restoring a recorded
// id, then -n NAME, then the extra arguments), its environment (settings.Env), for --wake the resume command for NAME
// (the text resume-command) after settings.Wake(), or a note that nothing is typed when it is none, and attach or switch.
func Plan(in PlanIn) (PlanOut, error) {
	name := in.Name
	if name == "" {
		name = DefaultName(in.Cwd)
	}
	if !ValidName(name) {
		return PlanOut{}, fmt.Errorf("%w %q: %s", ErrBadName, name, NameRule)
	}
	var notes []string
	argv := append([]string{in.Settings.Program()}, in.Settings.Args...)
	if in.Restore {
		if id, ok := recordedID(in.ReadFile, IDFile(in.Dir, name)); ok {
			argv = append(argv, "--resume", id)
		} else {
			notes = append(notes, fmt.Sprintf("no recorded session for %s, starting a new one", name))
		}
	}
	argv = append(append(argv, "-n", name), in.Extra...)
	notes = append(notes, fmt.Sprintf("%s runs: %s", name, strings.Join(argv, " ")))
	out := PlanOut{Name: name, New: NewIn{Name: name, Dir: in.Cwd, Argv: argv, Env: in.Settings.Env},
		Attach: AttachIn{Name: name, Inside: in.Inside}}
	if in.Wake {
		if resume := in.Roles.Text("resume-command", map[string]string{"name": name}); resume != "" {
			out.Wake = TypeIn{Target: "=" + name + ":", Lines: []Line{{After: in.Settings.Wake(), Text: resume}}}
			notes = append(notes, fmt.Sprintf("%s will be typed in %s", resume, in.Settings.Wake()))
		} else {
			notes = append(notes, "--wake types nothing: no resume command is set ("+system.TextRoot+"resume-command)")
		}
	}
	out.Notes = notes
	return out, nil
}

// recordedID is the id recorded in the file p: its first line (a missing newline is fine), when read and ValidID.
func recordedID(read func(string) ([]byte, error), p string) (string, bool) {
	b, err := read(p)
	if err != nil {
		return "", false
	}
	id, _, _ := strings.Cut(string(b), "\n")
	return id, ValidID(id)
}

// StartIn is a plan to run on a Tmux, and where the notes go.
type StartIn struct {
	Plan PlanOut
	Tmux Tmux
	Out  io.Writer // the notes, one a line, each after "chatlog session: "
}

// StartOut is what Start found: Killed says an older tmux session NAME was ended.
type StartOut struct {
	Killed bool
}

// Start runs a plan: a tmux session NAME that runs is killed, the new one started, the resume command's typist queued
// (with --wake and a resume command), then the terminal attached (switched inside tmux). It returns when Attach does, at
// the first error.
func Start(in StartIn) (StartOut, error) {
	p := in.Plan
	say := func(s string) { fmt.Fprintf(in.Out, "chatlog session: %s\n", s) }
	var out StartOut
	has, err := in.Tmux.Has(p.Name)
	if err != nil {
		return out, err
	}
	if has {
		if err := in.Tmux.Kill(p.Name); err != nil {
			return out, err
		}
		out.Killed = true
		say("stopped tmux session " + p.Name)
	}
	for _, n := range p.Notes {
		say(n)
	}
	if err := in.Tmux.New(p.New); err != nil {
		return out, err
	}
	if len(p.Wake.Lines) > 0 {
		if err := in.Tmux.TypeLater(p.Wake); err != nil {
			return out, err
		}
	}
	return out, in.Tmux.Attach(p.Attach)
}
