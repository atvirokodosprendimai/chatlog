// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package attention

import "strings"

// FromRows turns the session's hook rows, oldest first, into its events: a prompt row (UserPromptSubmit) starts the
// next turn and is the person's (KindHis, its input); a Stop row is the turn's last answer (KindSaid, its input; an
// empty one is skipped); any other row is a tool call: an output that begins with FailedMark is KindError, one that
// begins with DeniedMark or RefusedMark is KindDeny, any other is no event (an output that only mentions a refusal,
// such as a file about hooks, is not one). A row before the first prompt is at turn 0. Turn is the turn of the last row.
// A prompt in.Skip says is machine text still starts its turn but is no event.
func FromRows(in RowsIn) RowsOut {
	var out RowsOut
	for _, r := range in.Rows {
		switch {
		case r.Event == "UserPromptSubmit":
			out.Turn++
			if in.Skip == nil || !in.Skip(r.Input) {
				out.Events = append(out.Events, Event{Kind: KindHis, Text: r.Input, Turn: out.Turn})
			}
		case r.Event == "Stop":
			if r.Input != "" {
				out.Events = append(out.Events, Event{Kind: KindSaid, Text: r.Input, Turn: out.Turn})
			}
		case strings.HasPrefix(r.Output, FailedMark):
			out.Events = append(out.Events, Event{Kind: KindError, Text: r.Output, Turn: out.Turn})
		case strings.HasPrefix(r.Output, DeniedMark), strings.HasPrefix(r.Output, RefusedMark):
			out.Events = append(out.Events, Event{Kind: KindDeny, Text: r.Output, Turn: out.Turn})
		}
	}
	return out
}
