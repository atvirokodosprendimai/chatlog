// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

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
	clock := func(t time.Time) string { return t.UTC().Format("15:04:05Z") }
	sid := r.Session[:min(8, len(r.Session))]
	var b strings.Builder
	fmt.Fprintf(&b, "\n===== %s %s [%s] YOU =====\n%s\n", clock(r.Time), sid, r.Cwd[strings.LastIndex(r.Cwd, "/")+1:], r.Words)
	for _, c := range dayCalls(r.Text) {
		at := c.at
		if at == "" {
			at = clock(r.Time)
		}
		l := fmt.Sprintf("%s %s   tool %s", at, sid, c.head)
		if c.input != "" {
			l += " " + c.input
		}
		b.WriteString(tei.Clip(l, dayLineMax) + "\n")
	}
	if r.Answer != "" {
		end := r.End
		if end.IsZero() {
			end = r.Time
		}
		fmt.Fprintf(&b, "----- %s %s CLAUDE -----\n%s\n", clock(end), sid, r.Answer)
	}
	return b.String()
}

// dayCall is a tool call of a stored text: its head ("Bash 09:00:01Z 2.5s error"), the time in it, its input's first line.
type dayCall struct{ head, at, input string }

var clockRE = regexp.MustCompile(`^\d\d:\d\d:\d\dZ$`)

// dayCalls reads the lines "[tool <head>]" of an exchange text (see chunk.CallInfo) and the line after each, unless that
// line is empty or the next label.
func dayCalls(text string) []dayCall {
	var out []dayCall
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		head, ok := strings.CutPrefix(l, "[tool ")
		if !ok || !strings.HasSuffix(head, "]") {
			continue
		}
		c := dayCall{head: strings.TrimSuffix(head, "]")}
		if f := strings.Fields(c.head); len(f) > 1 && clockRE.MatchString(f[1]) {
			c.at = f[1]
		}
		if i+1 < len(lines) && !isLabel(lines[i+1]) {
			c.input = lines[i+1]
		}
		out = append(out, c)
	}
	return out
}

// isLabel says whether a line of a stored text is empty or one of the labels chunk writes before a part.
func isLabel(l string) bool {
	switch l {
	case "", "[output]", "[output error]", "[assistant]", "[machine]":
		return true
	}
	return strings.HasPrefix(l, "[tool ") && strings.HasSuffix(l, "]")
}
