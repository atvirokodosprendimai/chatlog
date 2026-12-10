// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import "time"

// Clock is the time port of the knowledge debounce: AfterFunc runs f once d has passed, on its own goroutine, unless the
// returned stop is called first (stop says whether it kept f from running, as time.Timer.Stop does). RealClock is the
// wall clock; a test gives a fake that fires due timers when it is advanced.
type Clock interface {
	AfterFunc(d time.Duration, f func()) (stop func() bool)
}

// RealClock is time.AfterFunc.
type RealClock struct{}

// AfterFunc is time.AfterFunc's timer, stopped by its Stop.
func (RealClock) AfterFunc(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop }
