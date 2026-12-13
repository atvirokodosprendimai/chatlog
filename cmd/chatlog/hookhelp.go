// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"fmt"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/helprun"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
)

// helpEvent is the event a merged answer names when the hook's command line names none: the only event whose answer
// plans first-use runs.
const helpEvent = "PreToolUse"

// clientHelpIn is one event's answer as the hook would print it, the first-use runs planned for it (by the server or by
// the local handler), and what making them on this host needs: the port, the clock, this host's HOME, the event's cwd,
// the field cap and the latest end the hook as a whole allows (zero: helprun.Budget alone).
type clientHelpIn struct {
	Out   []byte
	Runs  []hookon.Run
	Event string
	Exec  helprun.Exec
	Now   func() time.Time
	Home  string
	Dir   string
	Cap   int
	Until time.Time
}

// clientHelpOut is what the hook prints.
type clientHelpOut struct {
	Out []byte
}

// clientHelp is the one step both paths of `chatlog hook` take before they print (internal/helprun): the planned runs
// are made here, on the caller's host with its own PATH and HOME, and their text is merged into Out. No runs: Out byte
// for byte, nothing run. A merge that fails, or a panic in the step, returns Out unchanged with the error, for the log:
// the hook's own answer is never lost to the help. The runs have their own bound (the earlier of helprun.Budget from
// Now and Until, cut by the port), detached from ctx, which the forward may have spent.
func clientHelp(ctx context.Context, in clientHelpIn) (out clientHelpOut, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = clientHelpOut{Out: in.Out}, fmt.Errorf("first-use help: panic, the answer printed without it: %v", r)
		}
	}()
	step := helprun.Step(context.WithoutCancel(ctx), helprun.StepIn{Runs: in.Runs, Exec: in.Exec, Now: in.Now,
		Home: in.Home, Dir: in.Dir, Cap: in.Cap, Until: in.Until})
	event := in.Event
	if event == "" {
		event = helpEvent
	}
	m, err := helprun.Merge(helprun.MergeIn{Out: in.Out, Event: event, Context: step.Context})
	return clientHelpOut{Out: m.Out}, err
}

// runsOf is the first-use runs of a server's answer as helprun takes them; an older server sends none.
func runsOf(fr []api.FirstRun) []hookon.Run {
	var out []hookon.Run
	for _, r := range fr {
		out = append(out, hookon.Run{Tool: r.Tool, Argv: r.Argv, NotRun: r.NotRun})
	}
	return out
}
