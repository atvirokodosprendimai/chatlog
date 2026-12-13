// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

var (
	t0  = time.Date(2026, 11, 8, 9, 0, 5, 0, time.UTC)
	eet = time.FixedZone("EET", 2*3600)
)

func TestClip(t *testing.T) {
	for _, c := range []struct {
		name string
		s    string
		n    int
		want string
	}{
		{"fits", "abc", 5, "abc"},
		{"cut", "abcdef", 3, "abc"},
		{"never inside a rune", "aéz", 2, "a"},
		{"zero", "abc", 0, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Clip(c.s, c.n); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestOneLine(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"runs and ends", "  a \n\t b  c ", "a b c"},
		{"empty", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := OneLine(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestCut(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CutIn
		want CutOut
	}{
		{"fits", CutIn{"abc", 3}, CutOut{"abc"}},
		{"cut with a marker", CutIn{"abcdef", 4}, CutOut{"abcd…[+2 bytes]"}},
		{"cut on a rune boundary", CutIn{"aéz", 2}, CutOut{"a…[+3 bytes]"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Cut(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestClock(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ClockIn
		want ClockOut
	}{
		{"first prompt", ClockIn{Now: t0, Loc: eet}, ClockOut{"now 2026-11-08T09:00:05Z UTC | 2026-11-08T11:00:05+02:00 EET | first prompt of this session"}},
		{"previous prompt under an hour", ClockIn{Now: t0, Loc: time.UTC, Prev: t0.Add(-30 * time.Second), HasPrev: true},
			ClockOut{"now 2026-11-08T09:00:05Z UTC | 2026-11-08T09:00:05+00:00 UTC | previous prompt 30s ago"}},
		{"previous prompt over an hour is in minutes", ClockIn{Now: t0, Loc: eet, Prev: t0.Add(-90*time.Minute - 20*time.Second), HasPrev: true},
			ClockOut{"now 2026-11-08T09:00:05Z UTC | 2026-11-08T11:00:05+02:00 EET | previous prompt 1h30m0s ago"}},
		{"a previous prompt in the future is zero", ClockIn{Now: t0, Loc: eet, Prev: t0.Add(time.Minute), HasPrev: true},
			ClockOut{"now 2026-11-08T09:00:05Z UTC | 2026-11-08T11:00:05+02:00 EET | previous prompt 0s ago"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Clock(c.in); got != c.want {
				t.Errorf("%q, want %q", got.Text, c.want.Text)
			}
		})
	}
}

func TestPostTime(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PostTimeIn
		want PostTimeOut
	}{
		{"call not open", PostTimeIn{Now: t0, Loc: eet}, PostTimeOut{"now 2026-11-08T09:00:05Z UTC"}},
		{"call open", PostTimeIn{Now: t0, Loc: eet, Start: t0.Add(-1500 * time.Millisecond), Started: true},
			PostTimeOut{"now 2026-11-08T09:00:05Z UTC | call started 11:00:03 EET, took 1.500 s"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := PostTime(c.in); got != c.want {
				t.Errorf("%q, want %q", got.Text, c.want.Text)
			}
		})
	}
}

func TestRender(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RenderIn
		want string
	}{
		{"nothing", RenderIn{Event: "Stop"}, ""},
		{"block", RenderIn{Event: "Stop", Block: "why", Deny: "d", Context: "c"}, `{"decision":"block","reason":"why"}` + "\n"},
		{"deny with context", RenderIn{Event: "PreToolUse", Deny: "d", Context: "c"},
			`{"hookSpecificOutput":{"additionalContext":"c","hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"d"}}` + "\n"},
		{"deny alone", RenderIn{Event: "PreToolUse", Deny: "d"},
			`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"d"}}` + "\n"},
		{"context alone", RenderIn{Event: "UserPromptSubmit", Context: "c"},
			`{"hookSpecificOutput":{"additionalContext":"c","hookEventName":"UserPromptSubmit"}}` + "\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Render(c.in)
			if err != nil || string(got.Out) != c.want || (c.want == "") != (got.Out == nil) {
				t.Errorf("%q err %v, want %q", got.Out, err, c.want)
			}
		})
	}
}

func TestText(t *testing.T) {
	for _, c := range []struct {
		name string
		in   TextIn
		want TextOut
	}{
		{"nothing", TextIn{}, TextOut{}},
		{"a string is its own text", TextIn{json.RawMessage(`"hi"`)}, TextOut{"hi"}},
		{"anything else is compact JSON", TextIn{json.RawMessage(`{ "a" : 1 }`)}, TextOut{`{"a":1}`}},
		{"not JSON stays as it came", TextIn{json.RawMessage(`{a`)}, TextOut{`{a`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Text(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestStrings(t *testing.T) {
	for _, c := range []struct {
		name string
		in   StringsIn
		want StringsOut
	}{
		{"nested, keys in order, numbers skipped", StringsIn{json.RawMessage(`{"b":"two","a":["one",{"z":"three"}],"n":1}`)}, StringsOut{[]string{"one", "three", "two"}}},
		{"a bare string", StringsIn{json.RawMessage(`"x"`)}, StringsOut{[]string{"x"}}},
		{"not JSON", StringsIn{json.RawMessage(`{a`)}, StringsOut{}},
		{"nothing", StringsIn{}, StringsOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Strings(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestDeniedAndRefused(t *testing.T) {
	for _, c := range []struct {
		name string
		got  string
		want string
	}{
		{"denied with a reason", Denied(DeniedIn{"[denied", "no way"}).Text, "[denied: no way]"},
		{"denied without a reason", Denied(DeniedIn{"[denied", ""}).Text, "[denied]"},
		{"refused keeps the text up to the first colon", Refused(RefusedIn{"[refused ", "rule: why: more"}).Text, "[refused rule]"},
		{"refused without a colon", Refused(RefusedIn{"[refused ", "rule"}).Text, "[refused rule]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.want {
				t.Errorf("%q, want %q", c.got, c.want)
			}
		})
	}
}

func TestOwedScrub(t *testing.T) {
	for _, c := range []struct {
		name string
		in   OwedScrubIn
		want OwedScrubOut
	}{
		{"a dotenv call: the command becomes the file names", OwedScrubIn{Owed: "denied at x: cat  .env  now", ToolText: "cat\n .env", Names: "[.env]", TouchesEnv: true},
			OwedScrubOut{"denied at x: cat  .env  now"}},
		{"the one-line command is replaced", OwedScrubIn{Owed: "denied at x: cat .env now", ToolText: "cat\n .env", Names: "[.env]", TouchesEnv: true},
			OwedScrubOut{"denied at x: [.env] now"}},
		{"no dotenv: untouched", OwedScrubIn{Owed: "denied at x: ls now", ToolText: "ls", Names: "", TouchesEnv: false}, OwedScrubOut{"denied at x: ls now"}},
		{"no tool text: untouched", OwedScrubIn{Owed: "denied at x", Names: "[.env]", TouchesEnv: true}, OwedScrubOut{"denied at x"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := OwedScrub(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
