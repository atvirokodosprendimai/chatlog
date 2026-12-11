// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
)

// sessionCmd is `chatlog session start|restore [NAME] [--wake] [-- ARGS]` (docs/session.md; step 02 fills it).
func sessionCmd(cfg config.File) *cli.Command {
	_ = cfg
	return &cli.Command{Name: "session", Usage: "start or restore a named Claude Code session in tmux (docs/session.md)", Hidden: true}
}
