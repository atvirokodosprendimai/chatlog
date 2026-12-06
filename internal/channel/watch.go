// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"context"
	"errors"
)

// Watcher is the port the emitter waits on: Wait returns when the events file may have grown (a hint, never a count:
// the emitter reads the file to see), or with the context's error when it ends. Watch makes the real one.
type Watcher interface {
	Wait(ctx context.Context) error
}

// ErrUnsupported is Watch's answer where the system has no file change events this package uses (only Linux has them
// now): the channel is then off, said once, and never replaced by a poll.
var ErrUnsupported = errors.New("channel: no file change events on this system")

// WatchIn names the file to watch and the context whose end closes the watcher.
type WatchIn struct {
	Ctx  context.Context
	Path string
}
