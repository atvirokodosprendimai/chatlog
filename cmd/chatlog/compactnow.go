// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
)

// compactNowCmd is `chatlog compact-now [NAME]` (docs/session.md; step 05 fills it).
func compactNowCmd(cfg config.File) *cli.Command {
	_ = cfg
	return &cli.Command{Name: "compact-now", Usage: "queue /compact for when this turn ends (docs/session.md)", Hidden: true}
}
