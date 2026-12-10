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
	// Send writes one notification to the session (the MCP server's stdout); an error is logged, the loop goes on.
	Send func(Notification) error
	// Filter is this session's. Projects, when set, is asked for more names of this project (the key the server resolves
	// it to) after Ready, and again at each turn until it answers: a server down at the start must not keep the key out
	// of the filter for the session's life. Follows, when set, is asked the same way for the prefixes of the project's
	// wake follow lines (the islands whose knowledge this session hears).
	Filter   Filter
	Projects func(context.Context) ([]string, error)
	Follows  func(context.Context) ([]string, error)
	// Ready is closed when the client has finished initializing; nothing is read or sent before it. nil: at once.
	Ready <-chan struct{}
	// Log takes one line about what went wrong (stderr in the server); nil drops it.
	Log func(string)
	// Window, when set, is asked like Follows for the raw value of the KnowledgeWindowNote ("" when there is none); until
	// it answers, and when it is empty or bad, the window is 30s. Clock times the window; nil: RealClock.
	Window func(context.Context) (string, error)
	Clock  Clock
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
	filter := in.Filter
	resolve, said := in.Projects, false
	follows, saidFollows := in.Follows, false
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
			prefixes, err := follows(ctx)
			switch {
			case err == nil:
				filter.Follows = append(slices.Clone(filter.Follows), prefixes...)
				follows = nil
			case !saidFollows:
				log("channel: this project's wake follow lines are not known yet (" + err.Error() + "); until they are, island knowledge is not sent")
				saidFollows = true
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
				out := Translate(TranslateIn{Line: line, Filter: filter})
				if !out.Send {
					continue
				}
				if err := in.Send(out.Note); err != nil {
					log("channel: send: " + err.Error())
				}
			}
			more = got.More
		}
		if err := in.Watch.Wait(ctx); err != nil {
			return err
		}
	}
}
