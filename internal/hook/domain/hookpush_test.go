// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strings"
	"testing"
)

// field is the shell's redact-then-cut with nothing to redact.
func field(s string, max int) string { return Cut(CutIn{Text: s, Max: max}).Text }

func TestPush(t *testing.T) {
	base := PushIn{Now: t0, Tool: "Bash", Result: "a | b", InputText: "ls", DotenvOutput: "[dotenv]", Session: "s1", Prefix: "q", ItemMax: 300, Field: field}
	with := func(f func(*PushIn)) PushIn {
		in := base
		f(&in)
		return in
	}
	head := "time: 2026-11-08T09:00:05Z\ntool: Bash\n"
	for _, c := range []struct {
		name string
		in   PushIn
		want PushOut
	}{
		{"a result, its pipe made a slash in the item", base, PushOut{"q/s1", "Bash at 09:00:05Z: a / b", head + "result: a | b\ninput: ls\nsession: s1"}},
		{"a failed call and its call id", with(func(i *PushIn) { i.Failed, i.Result, i.ToolUseID = true, "Exit 1\nboom", "t1" }),
			PushOut{"q/s1", "Bash failed at 09:00:05Z: Exit 1 boom", head + "error: Exit 1 boom\ninput: ls\nsession: s1\ntool_use_id: t1"}},
		{"a long error is cut with a marker", with(func(i *PushIn) { i.Failed, i.Result, i.ItemMax = true, strings.Repeat("e", 400), 1000 }),
			PushOut{"q/s1", "Bash failed at 09:00:05Z: " + strings.Repeat("e", 300) + "…[+100 bytes]", head + "error: " + strings.Repeat("e", 300) + "…[+100 bytes]\ninput: ls\nsession: s1"}},
		{"a denial keeps its rule", with(func(i *PushIn) { i.Denied, i.Reason = true, "[Rule X] removes a tree" }),
			PushOut{"q/s1", "Bash denied at 09:00:05Z [Rule X]: removes a tree", head + "rule: Rule X\nreason: removes a tree\ninput: ls\nsession: s1"}},
		{"a denial without a closed bracket is all reason", with(func(i *PushIn) { i.Denied, i.Reason = true, "[open reason" }),
			PushOut{"q/s1", "Bash denied at 09:00:05Z: [open reason", head + "reason: [open reason\ninput: ls\nsession: s1"}},
		{"a dotenv call keeps no result", with(func(i *PushIn) { i.TouchesEnv, i.Result = true, "TOKEN=x" }),
			PushOut{"q/s1", "Bash at 09:00:05Z: [dotenv]", head + "result: [dotenv]\ninput: ls\nsession: s1"}},
		{"a dotenv call keeps no denial reason", with(func(i *PushIn) { i.TouchesEnv, i.Denied, i.Reason = true, true, "[R] TOKEN=x" }),
			PushOut{"q/s1", "Bash denied at 09:00:05Z [R]: [dotenv]", head + "rule: R\nreason: [dotenv]\ninput: ls\nsession: s1"}},
		{"the item fits the queue, the body does not", with(func(i *PushIn) { i.ItemMax, i.Result = 20, "aaaa" }),
			PushOut{"q/s1", "Bash at 09:00:05Z: a", head + "result: aaaa\ninput: ls\nsession: s1"}},
		{"the list is named by the session's first 8", with(func(i *PushIn) { i.Session = "abcdef12-3456" }),
			PushOut{"q/abcdef12", "Bash at 09:00:05Z: a / b", head + "result: a | b\ninput: ls\nsession: abcdef12-3456"}},
		{"a run of pipes leaves none", with(func(i *PushIn) { i.Result = "a | | b" }),
			PushOut{"q/s1", "Bash at 09:00:05Z: a / / b", head + "result: a | | b\ninput: ls\nsession: s1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Push(c.in); got != c.want {
				t.Errorf("%+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestDenial(t *testing.T) {
	for _, c := range []struct {
		name, in, rule, rest string
	}{
		{"rule and reason", "[A B] why", "A B", "why"},
		{"no bracket", "why", "", "why"},
		{"never closed", "[A why", "", "[A why"},
		{"empty rule", "[] why", "", "why"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if rule, rest := Denial(c.in); rule != c.rule || rest != c.rest {
				t.Errorf("%q %q, want %q %q", rule, rest, c.rule, c.rest)
			}
		})
	}
}
