// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"context"
	"slices"
	"strconv"
	"strings"
)

// RunIn is everything the emitter is joined to: the ports, the filter, and when to start.
type RunIn struct {
	File  File
	Watch Watcher
	// Send writes one notification to the session (the MCP server's stdout); an error is logged, the loop goes on. It
	// must be safe for concurrent use: a knowledge batch is sent from its window's timer (the real one only queues).
	Send func(Notification) error
	// Filter is this session's. Projects, when set, is asked for more names of this project (the key the server resolves
	// it to) after Ready, and again at each turn until it answers: a server down at the start must not keep the key out
	// of the filter for the session's life. Follows, when set, is asked the same way for the project's wake follow lines
	// (FollowsOut): the prefixes of both layers' lines (the scopes whose knowledge this session hears) and of the
	// project's own layer alone (the session's own node).
	Filter   Filter
	Projects func(context.Context) ([]string, error)
	Follows  func(context.Context) (FollowsOut, error)
	// Ready is closed when the client has finished initializing; nothing is read or sent before it. nil: at once.
	Ready <-chan struct{}
	// Log takes one line about what went wrong (stderr in the server); nil drops it.
	Log func(string)
	// Window, when set, is asked like Follows for the raw value of the KnowledgeWindowNote of Filter.Roles ("" when there is none); until
	// it answers, and when it is empty or bad, the window is 30s. Clock times the window; nil: RealClock.
	Window func(context.Context) (string, error)
	Clock  Clock
	// Mode, when set, is asked like Window for the raw value of the knowledge mode note (KnowledgeModeNote: the session's
	// project first, then the projects it uses, then the global one; "" when there is none); until it answers, and when it
	// is empty or a word it does not know, the mode is ModeAll.
	Mode func(context.Context) (string, error)
	// Coord, when set, reads the note CoordNotePrefix+<agent> of a project (the id of the session that coordinates the
	// agent; "" when there is none). An error is the same as no note (the push is sent as before) and is logged once.
	Coord func(ctx context.Context, project, agent string) (string, error)
	// Born, when set, reads the SessionStart source of a coordinator session ("" when it recorded none). It is asked
	// only for an agent push whose coordinator is not this session: a coordinator that began by clear or compact may be
	// this session's successor, so its pushes are sent. An error is read as a clear (the push is sent) and logged once.
	Born func(ctx context.Context, session string) (string, error)
}

// Run sends every wanted line appended to the file after Run started, until ctx ends (its error is returned) or the
// watcher fails. It starts at the file's length: what was pushed before the session started is not sent again.
func Run(ctx context.Context, in RunIn) error {
	log := in.Log
	if log == nil {
		log = func(string) {}
	}
	start, err := in.File.Size()
	if err != nil {
		return err
	}
	follow := NewFollower(start)
	if in.Ready != nil {
		select {
		case <-in.Ready:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	send := func(n Notification) {
		if err := in.Send(n); err != nil {
			log("channel: send: " + err.Error())
		}
	}
	clock := in.Clock
	if clock == nil {
		clock = RealClock{}
	}
	hold := &holder{clock: clock, window: defaultWindow, send: send}
	defer func() {
		// what is held was read past the offset already: nothing else would ever send it
		if n, ok := hold.end(); ok {
			send(n)
		}
	}()
	filter := in.Filter
	resolve, said := in.Projects, false
	follows, saidFollows := in.Follows, false
	window, saidWindow := in.Window, false
	mode, saidMode := in.Mode, false
	var coord func(project, agent string) string
	if in.Coord != nil {
		saidCoord := false
		coord = func(project, agent string) string {
			v, err := in.Coord(ctx, project, agent)
			if err != nil && !saidCoord {
				log("channel: the coordinator note of agent " + agent + " is not readable (" + err.Error() + "); its pushes are sent as before")
				saidCoord = true
			}
			if err != nil {
				return ""
			}
			return v
		}
	}
	var born func(session string) string
	if in.Born != nil {
		saidBorn := false
		born = func(session string) string {
			v, err := in.Born(ctx, session)
			if err == nil {
				return v
			}
			if !saidBorn {
				log("channel: how coordinator session " + session + " began is not readable (" + err.Error() + "); its agents' pushes are sent")
				saidBorn = true
			}
			return bornOnError
		}
	}
	for {
		if resolve != nil {
			names, err := resolve(ctx)
			switch {
			case err == nil:
				filter.Projects = append(slices.Clone(filter.Projects), names...)
				resolve = nil
			case !said:
				log("channel: this project's key is not known yet (" + err.Error() + "; an older chatlog server has no /project: restart it); until it is, only events naming " + strings.Join(filter.Projects, ", ") + " are sent")
				said = true
			}
		}
		if follows != nil {
			got, err := follows(ctx)
			switch {
			case err == nil:
				filter.Follows = append(slices.Clone(filter.Follows), got.All...)
				filter.OwnFollows = append(slices.Clone(filter.OwnFollows), got.Own...)
				follows = nil
			case !saidFollows:
				log("channel: this project's wake follow lines are not known yet (" + err.Error() + "); until they are, scoped knowledge is not sent")
				saidFollows = true
			}
		}
		if window != nil {
			raw, err := window(ctx)
			switch {
			case err == nil:
				d, warn := parseWindow(KnowledgeWindowNote(filter.Roles), raw)
				if warn != "" {
					log(warn)
				}
				hold.setWindow(d)
				window = nil
			case !saidWindow:
				log("channel: the knowledge window note " + KnowledgeWindowNote(filter.Roles) + " is not known yet (" + err.Error() + "); until it is, the window is " + defaultWindow.String())
				saidWindow = true
			}
		}
		if mode != nil {
			raw, err := mode(ctx)
			switch {
			case err == nil:
				m, warn := ParseMode(KnowledgeModeNote(filter.Roles), raw)
				if warn != "" {
					log(warn)
				}
				filter.Mode = m
				mode = nil
			case !saidMode:
				log("channel: the knowledge mode note " + KnowledgeModeNote(filter.Roles) + " is not known yet (" + err.Error() + "); until it is, the mode is " + string(ModeAll))
				saidMode = true
			}
		}
		for more := true; more; {
			got, err := follow.Lines(in.File)
			if err != nil {
				log("channel: read: " + err.Error())
				break
			}
			if got.Dropped > 0 {
				log("channel: dropped " + strconv.Itoa(got.Dropped) + " bytes of a line with no newline")
			}
			for _, line := range got.Lines {
				out := Translate(TranslateIn{Line: line, Filter: filter, Coord: coord, Born: born})
				if !out.Send {
					continue
				}
				if out.Knowledge && !hold.take(out.Note.Meta["key"], out.Note) {
					continue // held for its window's batch
				}
				send(out.Note)
			}
			more = got.More
		}
		if err := in.Watch.Wait(ctx); err != nil {
			return err
		}
	}
}
