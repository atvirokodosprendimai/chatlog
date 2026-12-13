// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/cmd/chatlog/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/tei"
)

func dayCmd() *cli.Command { return dayCmdWith(time.Now) }

// dayCmdWith is dayCmd on a given clock: its zone is the local one, its date today's.
func dayCmdWith(now func() time.Time) *cli.Command {
	return &cli.Command{
		Name: "day", ArgsUsage: "[YYYY-MM-DD]",
		Usage: "one day's exchanges as a readable log, oldest first: each prompt, its tool calls, the answer (default: today, local time)",
		Flags: []cli.Flag{&cli.StringFlag{Name: "project", Usage: "one project: " + projectUsage + "; default: every project"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.NArg() > 1 {
				return errors.New("give one DATE, YYYY-MM-DD")
			}
			t := now()
			day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
			if a := cmd.Args().First(); a != "" {
				d, err := time.ParseInLocation("2006-01-02", a, t.Location())
				if err != nil {
					return fmt.Errorf("DATE is YYYY-MM-DD, not %q", a)
				}
				day = d
			}
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			cwd, _ := os.Getwd()
			ctx, _ = cwdOwn(ctx, st, cwd) // a relative --project is read from the cwd's root, as through the server
			w := bufio.NewWriter(cmd.Root().Writer)
			_, err = st.Window(ctx, store.WindowIn{Since: day.UTC(), Until: day.AddDate(0, 0, 1).UTC(), Project: projectFlag(cmd),
				Each: func(r store.Row) error {
					_, err := w.WriteString(dayEntry(r))
					return err
				}})
			return errors.Join(err, w.Flush())
		},
	}
}

// dayLineMax is the most a tool line of the day may hold, in bytes.
const dayLineMax = 300

// dayEntry is one exchange in the shape the daily log had: the prompt, a line per tool call, the answer when there is one.
func dayEntry(r store.Row) string {
	o := domain.DayEntry(domain.DayEntryIn{Time: r.Time, End: r.End, Session: r.Session, Cwd: r.Cwd, Words: r.Words, Text: r.Text, Answer: r.Answer})
	var b strings.Builder
	b.WriteString(o.Head)
	for _, l := range o.Tools {
		b.WriteString(tei.Clip(l, dayLineMax) + "\n")
	}
	b.WriteString(o.Tail)
	return b.String()
}
