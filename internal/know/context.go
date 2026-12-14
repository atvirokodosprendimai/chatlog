// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import "github.com/atvirokodosprendimai/chatlog/internal/know/domain"

// Meter is the context line for one prompt: how much is used, how much is left, where the sleep is. At or past the sleep
// share it is the context-checkpoint text with the line as its {meter}. "" when nothing is used yet.
func (s Shelves) Meter(used, window int, sleep float64) string {
	out := domain.Meter(domain.MeterIn{Used: used, Window: window, Sleep: sleep})
	if out.AtSleep {
		return s.Roles.Text("context-checkpoint", map[string]string{"meter": out.Line})
	}
	return out.Line
}
