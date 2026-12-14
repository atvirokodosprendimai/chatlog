// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "time"

// DayCeilSecondIn is a time.
type DayCeilSecondIn struct{ T time.Time }

// DayCeilSecondOut is the time rounded up to a whole second.
type DayCeilSecondOut struct{ T time.Time }

// DayCeilSecond rounds up to a whole second: a row is stored with whole seconds, so "before 00:00:00.5" is "before 00:00:01".
func DayCeilSecond(in DayCeilSecondIn) DayCeilSecondOut {
	if in.T.Nanosecond() == 0 {
		return DayCeilSecondOut{T: in.T}
	}
	return DayCeilSecondOut{T: in.T.Truncate(time.Second).Add(time.Second)}
}

// DayWindowIn is a span of time, [Since, Until).
type DayWindowIn struct{ Since, Until time.Time }

// DayWindowOut is the span as the stored stamps compare it: From inclusive, To exclusive, whole seconds, UTC.
type DayWindowOut struct{ From, To string }

// DayWindow turns a span into the two stamps a window read compares the rows' time with.
func DayWindow(in DayWindowIn) DayWindowOut {
	return DayWindowOut{
		From: in.Since.UTC().Format(time.RFC3339),
		To:   DayCeilSecond(DayCeilSecondIn{T: in.Until}).T.UTC().Format(time.RFC3339),
	}
}
