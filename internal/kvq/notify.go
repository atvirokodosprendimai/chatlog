// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package kvq

import (
	"encoding/json"
	"os"
	"slices"
	"sync"
)

// EventsFile is the name of the file, in the server's data directory, that FileNotifier appends the push events to.
const EventsFile = "queue-events.jsonl"

// FileNotifier is the real Notifier: it appends each event as one JSON line to Path. Delivery to sessions reads it later.
type FileNotifier struct {
	Path string
	mu   sync.Mutex
}

// Notify appends one line; the file is opened per event, so a rotated or removed file is made again.
func (f *FileNotifier) Notify(e Event) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return func() error {
		f.mu.Lock()
		defer f.mu.Unlock()
		fh, err := os.OpenFile(f.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err := fh.Write(append(line, '\n')); err != nil {
			_ = fh.Close() // the write error is the one to report
			return err
		}
		return fh.Close()
	}()
}

// Recorder is the fake Notifier: it keeps the events in memory for a test to read.
type Recorder struct {
	mu     sync.Mutex
	events []Event
	// Err, when set, is returned by every Notify (the event is still recorded).
	Err error
}

// Notify records e.
func (r *Recorder) Notify(e Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
	return r.Err
}

// Events returns a copy of what was recorded, in order.
func (r *Recorder) Events() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}
