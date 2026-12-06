// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"context"
	"strings"
)

// RunIn is everything the emitter is joined to: the ports, the filter, and when to start.
type RunIn struct {
	File  File
	Watch Watcher
	// Send writes one notification to the session (the MCP server's stdout); an error is logged, the loop goes on.
	Send func(Notification) error
	// Filter is this session's; Projects, when set, adds the names it returns to Filter.Projects once Ready is closed
	// (the key the server resolves this project to: an error there leaves the filter as given).
	Filter   Filter
	Projects func(context.Context) ([]string, error)
	// Ready is closed when the client has finished initializing; nothing is sent before it.
	Ready <-chan struct{}
	// Log takes one line about what went wrong (stderr in the server); nil drops it.
	Log func(string)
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
	select {
	case <-in.Ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	filter := in.Filter
	if in.Projects != nil {
		names, err := in.Projects(ctx)
		if err != nil {
			log("channel: this project's key is not known (" + err.Error() + "): only events naming " + strings.Join(filter.Projects, ", ") + " are sent")
		}
		filter.Projects = append(append([]string(nil), filter.Projects...), names...)
	}
	for {
		for more := true; more; {
			got, err := follow.Lines(in.File)
			if err != nil {
				log("channel: read: " + err.Error())
				break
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
