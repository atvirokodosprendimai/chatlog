// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import "fmt"

// MeterIn is the context used and the window, in tokens, and the share of the window where the sleep is.
type MeterIn struct {
	Used, Window int
	Sleep        float64
}

// MeterOut is the context line; AtSleep says the used context is at or past the sleep share, where the shell tells it
// in the checkpoint text of the roles with Line as its {meter}. Line is "" when nothing is used yet.
type MeterOut struct {
	Line    string
	AtSleep bool
}

// Meter is the context line for one prompt: how much is used, how much is left, where the sleep is.
func Meter(in MeterIn) MeterOut {
	if in.Used <= 0 || in.Window <= 0 {
		return MeterOut{}
	}
	at := int(float64(in.Window) * in.Sleep)
	line := fmt.Sprintf("context: %dk of ~%dk (%.0f%%), ~%dk left; sleep at %.0f%% (~%dk).",
		in.Used/1000, in.Window/1000, 100*float64(in.Used)/float64(in.Window), max(in.Window-in.Used, 0)/1000, in.Sleep*100, at/1000)
	return MeterOut{Line: line, AtSleep: in.Used >= at}
}
