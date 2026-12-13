// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var clockRE = regexp.MustCompile(`^\d\d:\d\d:\d\dZ$`)

// DayEntryIn is one stored exchange as `chatlog day` prints it.
type DayEntryIn struct {
	Time, End                         time.Time
	Session, Cwd, Words, Text, Answer string
}

// DayEntryOut is the entry in three parts: the prompt block, one line per tool call (the shell clips each to its
// byte limit and ends it with a newline, since the clip is internal/tei's), and the answer block ("" when there is none).
type DayEntryOut struct {
	Head  string
	Tools []string
	Tail  string
}

// DayEntry is one exchange in the shape the daily log had: the prompt, a line per tool call, the answer when there is one.
func DayEntry(in DayEntryIn) DayEntryOut {
	clock := func(t time.Time) string { return t.UTC().Format("15:04:05Z") }
	sid := in.Session[:min(8, len(in.Session))]
	out := DayEntryOut{Head: fmt.Sprintf("\n===== %s %s [%s] YOU =====\n%s\n", clock(in.Time), sid, in.Cwd[strings.LastIndex(in.Cwd, "/")+1:], in.Words)}
	for _, c := range dayCalls(in.Text) {
		at := c.at
		if at == "" {
			at = clock(in.Time)
		}
		l := fmt.Sprintf("%s %s   tool %s", at, sid, c.head)
		if c.input != "" {
			l += " " + c.input
		}
		out.Tools = append(out.Tools, l)
	}
	if in.Answer != "" {
		end := in.End
		if end.IsZero() {
			end = in.Time
		}
		out.Tail = fmt.Sprintf("----- %s %s CLAUDE -----\n%s\n", clock(end), sid, in.Answer)
	}
	return out
}

// dayCall is a tool call of a stored text: its head ("Bash 09:00:01Z 2.5s error"), the time in it, its input's first line.
type dayCall struct{ head, at, input string }

// dayCalls reads the lines "[tool <head>]" of an exchange text and the line after each, unless that line is empty or
// the next label.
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
