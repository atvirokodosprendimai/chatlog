// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package helprun

import (
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/helprun/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
)

// hookon is not pure, so the domain never sees it: this func maps a planned run's argv, with what hookon says of it,
// into the domain's In.
func turnIn(r hookon.Run, argv []string, home string, now, deadline time.Time) domain.TurnIn {
	return domain.TurnIn{
		Argv:       argv,
		PlanNotRun: r.NotRun,
		Help:       len(argv) > 0 && hookon.HelpArgs(argv[1:]),
		NotHelp:    hookon.NotHelp,
		Now:        now,
		Deadline:   deadline,
		Home:       home,
	}
}
