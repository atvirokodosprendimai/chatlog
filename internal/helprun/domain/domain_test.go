// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

func TestDeadline(t *testing.T) {
	for _, c := range []struct {
		name string
		in   DeadlineIn
		want DeadlineOut
	}{
		{"no Until: Now plus Budget", DeadlineIn{Now: t0}, DeadlineOut{At: t0.Add(Budget)}},
		{"an earlier Until wins", DeadlineIn{Now: t0, Until: t0.Add(time.Second)}, DeadlineOut{At: t0.Add(time.Second)}},
		{"a later Until: Budget holds", DeadlineIn{Now: t0, Until: t0.Add(time.Hour)}, DeadlineOut{At: t0.Add(Budget)}},
		{"an Until equal to the Budget end", DeadlineIn{Now: t0, Until: t0.Add(Budget)}, DeadlineOut{At: t0.Add(Budget)}},
		{"an Until already past is the deadline", DeadlineIn{Now: t0, Until: t0.Add(-time.Second)}, DeadlineOut{At: t0.Add(-time.Second)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Deadline(c.in); !got.At.Equal(c.want.At) {
				t.Errorf("got %v, want %v", got.At, c.want.At)
			}
		})
	}
}

func TestTurn(t *testing.T) {
	const notHelp = "not a help line"
	fromHome := HomePrefix + "bin" + Sep + "x"
	deadline := t0.Add(Budget)
	help := TurnIn{Argv: []string{"x", "--help"}, Help: true, NotHelp: notHelp, Now: t0, Deadline: deadline}
	with := func(f func(*TurnIn)) TurnIn {
		in := help
		f(&in)
		return in
	}
	for _, c := range []struct {
		name string
		in   TurnIn
		want TurnOut
	}{
		{"a help line before the deadline runs as it is", help, TurnOut{Argv: []string{"x", "--help"}}},
		{"the plan's NotRun is kept", with(func(i *TurnIn) { i.PlanNotRun = NoHome }), TurnOut{Argv: []string{"x", "--help"}, NotRun: NoHome}},
		{"the plan's NotRun beats not-a-help-line", with(func(i *TurnIn) { i.PlanNotRun, i.Help = "planned", false }),
			TurnOut{Argv: []string{"x", "--help"}, NotRun: "planned"}},
		{"not in the help shape is not run", with(func(i *TurnIn) { i.Argv, i.Help = []string{"rm", "-rf", "/"}, false }),
			TurnOut{Argv: []string{"rm", "-rf", "/"}, NotRun: notHelp}},
		{"an empty argv is not run, even when Help is said", with(func(i *TurnIn) { i.Argv = nil }), TurnOut{NotRun: notHelp}},
		{"not a help line beats the deadline", with(func(i *TurnIn) { i.Help, i.Now = false, deadline.Add(time.Second) }),
			TurnOut{Argv: []string{"x", "--help"}, NotRun: notHelp}},
		{"a turn one nanosecond before the deadline runs", with(func(i *TurnIn) { i.Now = deadline.Add(-time.Nanosecond) }),
			TurnOut{Argv: []string{"x", "--help"}}},
		{"a turn at the deadline never starts", with(func(i *TurnIn) { i.Now = deadline }), TurnOut{Argv: []string{"x", "--help"}, NotRun: Late}},
		{"a turn after the deadline never starts", with(func(i *TurnIn) { i.Now = deadline.Add(time.Second) }), TurnOut{Argv: []string{"x", "--help"}, NotRun: Late}},
		{"too late beats no home", with(func(i *TurnIn) { i.Argv, i.Now = []string{fromHome, "help"}, deadline }), TurnOut{Argv: []string{fromHome, "help"}, NotRun: Late}},
		{"a program from home is made the caller's home", with(func(i *TurnIn) { i.Argv, i.Home = []string{fromHome, "instructions", "--core"}, Sep+"h"+Sep+"u" }),
			TurnOut{Argv: []string{Sep + "h" + Sep + "u" + Sep + "bin" + Sep + "x", "instructions", "--core"}}},
		{"a trailing separator of the home is dropped", with(func(i *TurnIn) { i.Argv, i.Home = []string{fromHome, "help"}, Sep+"h"+Sep }),
			TurnOut{Argv: []string{Sep + "h" + Sep + "bin" + Sep + "x", "help"}}},
		{"no home: a program from home is not run and says why", with(func(i *TurnIn) { i.Argv = []string{fromHome, "help"} }),
			TurnOut{Argv: []string{fromHome, "help"}, NotRun: NoHome}},
		{"no home: another program runs", with(func(i *TurnIn) { i.Argv = []string{"x", "help"} }), TurnOut{Argv: []string{"x", "help"}}},
		{"an argument that starts with the home prefix is left", with(func(i *TurnIn) { i.Argv, i.Home = []string{"x", fromHome}, Sep+"h" }),
			TurnOut{Argv: []string{"x", fromHome}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := append([]string(nil), c.in.Argv...)
			got := Turn(c.in)
			if got.NotRun != c.want.NotRun || !reflect.DeepEqual(got.Argv, c.want.Argv) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
			if !reflect.DeepEqual(c.in.Argv, before) {
				t.Errorf("the input argv was changed: %q, was %q", c.in.Argv, before)
			}
		})
	}
}

// nl is the newline json.Encoder ends a line with.
const nl = string(rune(10))

// Lines the hook prints, for TestMerge.
const (
	ctxLine    = `{"hookSpecificOutput":{"additionalContext":"memory","hookEventName":"PreToolUse"}}` + nl
	denyLine   = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no"}}` + nl
	helpLine   = `{"hookSpecificOutput":{"additionalContext":"help","hookEventName":"PreToolUse"}}` + nl
	blockLine  = `{"decision":"block","reason":"recall first"}` + nl
	bothLine   = `{"hookSpecificOutput":{"additionalContext":"memory\nhelp","hookEventName":"PreToolUse"}}` + nl
	emptyLine  = `{"hookSpecificOutput":{"additionalContext":"","hookEventName":"PreToolUse"}}` + nl
	denyHelp   = `{"hookSpecificOutput":{"additionalContext":"help","hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no"}}` + nl
	noHSOLine  = `{"x":1}`
	notStrLine = `{"hookSpecificOutput":{"additionalContext":7}}`
	notJSON    = `{oops`
	arrayLine  = `[1]`
)

func TestMerge(t *testing.T) {
	for _, c := range []struct {
		name, out, ctx, want, err string
	}{
		{name: `no context: the output unchanged, even one that is no JSON`, out: notJSON, want: notJSON},
		{name: `no context, empty output: still empty`},
		{name: `empty output: one line of the context`, ctx: `help`, want: helpLine},
		{name: `white space only is empty`, out: nl, ctx: `help`, want: helpLine},
		{name: `a context there: the help after it on a new line`, out: ctxLine, ctx: `help`, want: bothLine},
		{name: `an empty context there: the help alone`, out: emptyLine, ctx: `help`, want: helpLine},
		{name: `a deny keeps its decision and reason`, out: denyLine, ctx: `help`, want: denyHelp},
		{name: `not JSON: unchanged, an error`, out: notJSON, ctx: `help`, want: notJSON, err: `not one JSON object`},
		{name: `a JSON array: unchanged, an error`, out: arrayLine, ctx: `help`, want: arrayLine, err: `not one JSON object`},
		{name: `JSON null: unchanged, an error`, out: `null`, ctx: `help`, want: `null`, err: `not one JSON object`},
		{name: `a block: unchanged, an error`, out: blockLine, ctx: `help`, want: blockLine, err: `decision`},
		{name: `no hookSpecificOutput: unchanged, an error`, out: noHSOLine, ctx: `help`, want: noHSOLine, err: `no hookSpecificOutput`},
		{name: `a context that is no string: unchanged, an error`, out: notStrLine, ctx: `help`, want: notStrLine, err: `not a string`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Merge(MergeIn{Out: []byte(c.out), Event: `PreToolUse`, Context: c.ctx})
			if string(got.Out) != c.want {
				t.Errorf(`out: got %q, want %q`, got.Out, c.want)
			}
			switch {
			case len(c.err) == 0 && err != nil:
				t.Errorf(`error: %v`, err)
			case len(c.err) > 0 && err == nil:
				t.Errorf(`no error, want one saying %q`, c.err)
			case len(c.err) > 0 && !strings.Contains(err.Error(), c.err):
				t.Errorf(`error: got %v, want one saying %q`, err, c.err)
			}
		})
	}
}
