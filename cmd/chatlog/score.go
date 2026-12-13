// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/score"
)

func scoreCmd() *cli.Command { return scoreCmdWith(time.Now) }

// scoreCmdWith is scoreCmd on a given clock: it dates the score.
func scoreCmdWith(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name: "score", ArgsUsage: "SESSION",
		Usage: "a session's score from its record: the user's prompts, the corrections among them, and their rate",
		Description: "A prompt is an exchange whose words are not a scheduled tick, a system notice or empty; a correction is a prompt with one of\n" +
			"the correction marks. The global notes " + score.MarksKey + " and " + score.SkipKey + " (Go regexps, matched without case) replace the defaults.",
		Flags: []cli.Flag{&cli.BoolFlag{Name: "kv", Usage: "also print the note to write: score/<date>/<session's first 8> = ..."}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.NArg() != 1 || cmd.Args().First() == "" {
				return errors.New("give one SESSION id (chat_search and chatlog events show it)")
			}
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			out, err := score.Session(ctx, score.SessionIn{Store: st, Session: cmd.Args().First(), Now: now()})
			if err != nil {
				return err
			}
			w := cmd.Root().Writer
			fmt.Fprintln(w, out.Line())
			if cmd.Bool("kv") {
				fmt.Fprintln(w, out.KVLine())
			}
			return nil
		},
	}
}
