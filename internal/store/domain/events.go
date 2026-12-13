// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "time"

// EventDurationIn is the start and the end of a tool call.
type EventDurationIn struct{ Start, End time.Time }

// EventDurationOut is the call's duration in milliseconds.
type EventDurationOut struct{ Ms int64 }

// EventDuration is the duration of a call, never negative: a clock that went back, or a spool that delivered the end
// first, gives 0.
func EventDuration(in EventDurationIn) EventDurationOut {
	return EventDurationOut{Ms: max(in.End.Sub(in.Start).Milliseconds(), 0)}
}
