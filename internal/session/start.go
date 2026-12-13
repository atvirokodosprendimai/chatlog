// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package session

import (
	"fmt"
	"io"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/session/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// ErrBadName is a NAME that breaks NameRule; Plan's error wraps it with the name and the rule.
var ErrBadName = domain.ErrBadName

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
type PlanOut = domain.PlanOut

// Plan decides a start or restore without running anything: the NAME (refused, wrapping ErrBadName, when it breaks
// NameRule), the program's arguments (settings.Program() + settings.Args, then --resume ID when restoring a recorded
// id, then -n NAME, then the extra arguments), its environment (settings.Env), for --wake the resume command for NAME
// (the text resume-command) after settings.Wake(), or a note that nothing is typed when it is none, and attach or switch.
// It reads the settings and the record, and hands them to the domain.
func Plan(in PlanIn) (PlanOut, error) {
	name, err := domain.PlanName(in.Name, in.Cwd)
	if err != nil {
		return PlanOut{}, err
	}
	d := domain.PlanIn{Name: name, Cwd: in.Cwd, Restore: in.Restore, Wake: in.Wake, Inside: in.Inside, Extra: in.Extra,
		Program: in.Settings.Program(), Args: in.Settings.Args, Env: in.Settings.Env, WakeDelay: in.Settings.Wake(),
		ResumeKey: system.TextRoot + "resume-command"}
	if in.Restore {
		if b, err := in.ReadFile(IDFile(in.Dir, name)); err == nil {
			d.Record, d.HasRecord = b, true
		}
	}
	if in.Wake {
		d.Resume = in.Roles.Text("resume-command", map[string]string{"name": name})
	}
	return domain.Plan(d)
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
