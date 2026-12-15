// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strconv"
	"strings"
	"time"
)

// Arm is an owed wake situation: the hook's source text, since when it is owed, and the key that finishes it (already
// spelled under the situations role by the shell).
type Arm struct {
	Source  string
	Since   time.Time
	DoneKey string
}

// ReminderIn is one owed situation and the dump directory the reminder points at.
type ReminderIn struct {
	Arm  Arm
	Dir  string
	Text func(vars map[string]string) string // fills the system text wake-not-done; nil fills the built-in words
}

// ReminderOut is the line an owed situation puts on a prompt.
type ReminderOut struct{ Line string }

// Reminder is the line an owed situation puts on a prompt (the text wake-not-done): short, naming the command that loads
// and the key that finishes. The source is the hook's input and the dir free text, so the source is cut and cleaned and
// the dir quoted before they fill the text.
func Reminder(in ReminderIn) ReminderOut {
	a := in.Arm
	vars := map[string]string{"source": plain(a.Source, 16), "since": a.Since.UTC().Format(time.RFC3339), "dir": shellQuote(in.Dir), "done_key": a.DoneKey}
	if in.Text != nil {
		return ReminderOut{Line: in.Text(vars)}
	}
	return ReminderOut{Line: strings.NewReplacer("{source}", vars["source"], "{since}", vars["since"], "{dir}", vars["dir"], "{done_key}", vars["done_key"]).Replace(
		"WAKE NOT DONE ({source}, since {since}): run chatlog wake --dump {dir}, read EVERY page in ONE turn in parallel, then kv_write {done_key} = its LOADED line, tell the user.")}
}

// plain is free text cut to max bytes with anything but letters, digits and . _ - turned into ?: it is the hook's input,
// and a newline in it would be a line of its own in the prompt.
func plain(s string, max int) string {
	if len(s) > max {
		s = s[:max]
	}
	return strings.Map(func(r rune) rune {
		if r == '.' || r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '?'
	}, s)
}

// shellQuote leaves a plain path alone and single-quotes any other.
func shellQuote(s string) string {
	for _, r := range s {
		if !(r == '/' || r == '.' || r == '_' || r == '-' || r == '+' || r == '=' || r == ',' || r == '@' || r == ':' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return s
}

// RemindersIn is the owed situations, the dump directory, the situations prefix (for the count line) and how many
// reminders one prompt names.
type RemindersIn struct {
	Arms             []Arm
	Dir              string
	SituationsPrefix string
	Max              int
	NotDone          func(vars map[string]string) string // fill the system texts wake-not-done and wake-more-owed;
	MoreOwed         func(vars map[string]string) string // nil fills the built-in words
}

// RemindersOut is the lines joined by newlines; "" when nothing is owed.
type RemindersOut struct{ Text string }

// Reminders is the lines for the owed situations, the first Max, then a count of the rest.
func Reminders(in RemindersIn) RemindersOut {
	var lines []string
	for i, a := range in.Arms {
		if i == in.Max {
			vars := map[string]string{"n": strconv.Itoa(len(in.Arms) - in.Max), "prefix": in.SituationsPrefix}
			if in.MoreOwed != nil {
				lines = append(lines, in.MoreOwed(vars))
			} else {
				lines = append(lines, strings.NewReplacer("{n}", vars["n"], "{prefix}", vars["prefix"]).Replace("(+{n} more owed: kv_read prefix {prefix} and look for /armed)"))
			}
			break
		}
		lines = append(lines, Reminder(ReminderIn{Arm: a, Dir: in.Dir, Text: in.NotDone}).Line)
	}
	return RemindersOut{Text: strings.Join(lines, "\n")}
}
