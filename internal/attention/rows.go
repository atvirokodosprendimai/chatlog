// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package attention

import (
	"regexp"
	"strings"
)

// denyRX is what makes a tool row's output a refusal.
var denyRX = regexp.MustCompile(`(?i)refused|denied|hook`)

// FromRows turns the session's hook rows, oldest first, into its events: a prompt row (UserPromptSubmit) starts the
// next turn and is the person's (KindHis, its input); a Stop row is the turn's last answer (KindSaid, its input; an
// empty one is skipped); any other row is a tool call: an output starting "[failed]" is KindError, else an output
// naming a refusal (refused, denied, hook; any case) is KindDeny, else it is no event. A row before the first prompt
// is at turn 0. Turn is the turn of the last row.
func FromRows(in RowsIn) RowsOut {
	var out RowsOut
	for _, r := range in.Rows {
		switch {
		case r.Event == "UserPromptSubmit":
			out.Turn++
			out.Events = append(out.Events, Event{Kind: KindHis, Text: r.Input, Turn: out.Turn})
		case r.Event == "Stop":
			if r.Input != "" {
				out.Events = append(out.Events, Event{Kind: KindSaid, Text: r.Input, Turn: out.Turn})
			}
		case strings.HasPrefix(r.Output, "[failed]"):
			out.Events = append(out.Events, Event{Kind: KindError, Text: r.Output, Turn: out.Turn})
		case denyRX.MatchString(r.Output):
			out.Events = append(out.Events, Event{Kind: KindDeny, Text: r.Output, Turn: out.Turn})
		}
	}
	return out
}
