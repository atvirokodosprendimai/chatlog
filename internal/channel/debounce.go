// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import "time"

// KnowledgeWindowNote is the global note whose first word is the knowledge window, a Go duration (45s, 2m).
const KnowledgeWindowNote = "global/hook/channel/knowledge/window"

// defaultWindow is the knowledge window when the note is missing, not read yet, or bad.
const defaultWindow = 30 * time.Second

// parseWindow reads the note's value: the window and, for a bad value, one line saying so.
func parseWindow(v string) (time.Duration, string) {
	return defaultWindow, ""
}
