// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParsePrefix(t *testing.T) {
	const gp = "global/"
	for _, c := range []struct {
		name string
		in   ParsePrefixIn
		want ParsePrefixOut
	}{
		{"a plain prefix has the zero filter", ParsePrefixIn{Entry: "rule/", GlobalPrefix: gp}, ParsePrefixOut{Prefix: "rule/"}},
		{"fresh and linked", ParsePrefixIn{Entry: "known/ fresh=72h linked=now/,waits/", GlobalPrefix: gp},
			ParsePrefixOut{Prefix: "known/", Filter: Filter{Fresh: 72 * time.Hour, Linked: []string{"now/", "waits/"}}}},
		{"a global linked prefix is compared bare", ParsePrefixIn{Entry: "known/ linked=global/now/,waits/", GlobalPrefix: gp},
			ParsePrefixOut{Prefix: "known/", Filter: Filter{Linked: []string{"now/", "waits/"}}}},
		{"no global prefix given: global/ stays", ParsePrefixIn{Entry: "known/ linked=global/now/"},
			ParsePrefixOut{Prefix: "known/", Filter: Filter{Linked: []string{"global/now/"}}}},
		{"heads alone", ParsePrefixIn{Entry: "examples/ heads", GlobalPrefix: gp}, ParsePrefixOut{Prefix: "examples/", Filter: Filter{Heads: true}}},
		{"heads beside a filter, twice", ParsePrefixIn{Entry: "known/ linked=now/ heads heads", GlobalPrefix: gp},
			ParsePrefixOut{Prefix: "known/", Filter: Filter{Linked: []string{"now/"}, Heads: true}}},
		{"an empty entry", ParsePrefixIn{Entry: "   ", GlobalPrefix: gp}, ParsePrefixOut{Err: "no prefix"}},
		{"an age that is not one", ParsePrefixIn{Entry: "known/ fresh=soon", GlobalPrefix: gp}, ParsePrefixOut{Err: "fresh=soon: an age above zero, as 72h or 90m"}},
		{"an age below zero", ParsePrefixIn{Entry: "known/ fresh=-1h", GlobalPrefix: gp}, ParsePrefixOut{Err: "fresh=-1h: an age above zero, as 72h or 90m"}},
		{"an age of zero", ParsePrefixIn{Entry: "known/ fresh=0h", GlobalPrefix: gp}, ParsePrefixOut{Err: "fresh=0h: an age above zero, as 72h or 90m"}},
		{"days are not a Go duration", ParsePrefixIn{Entry: "known/ fresh=3d", GlobalPrefix: gp}, ParsePrefixOut{Err: "fresh=3d: an age above zero, as 72h or 90m"}},
		{"linked with nothing", ParsePrefixIn{Entry: "known/ linked=", GlobalPrefix: gp}, ParsePrefixOut{Err: "linked= names one or more prefixes, as now/,waits/"}},
		{"linked with only commas", ParsePrefixIn{Entry: "known/ linked=,,", GlobalPrefix: gp}, ParsePrefixOut{Err: "linked= names one or more prefixes, as now/,waits/"}},
		{"another option", ParsePrefixIn{Entry: "known/ older=1h", GlobalPrefix: gp}, ParsePrefixOut{Err: `"older=1h": a prefix takes only heads, fresh=<age> and linked=<prefixes>`}},
		{"heads takes no value", ParsePrefixIn{Entry: "examples/ heads=1", GlobalPrefix: gp}, ParsePrefixOut{Err: `"heads=1": a prefix takes only heads, fresh=<age> and linked=<prefixes>`}},
		{"heads is lower case", ParsePrefixIn{Entry: "examples/ HEADS", GlobalPrefix: gp}, ParsePrefixOut{Err: `"HEADS": a prefix takes only heads, fresh=<age> and linked=<prefixes>`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ParsePrefix(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestFilterOn(t *testing.T) {
	for _, c := range []struct {
		name string
		in   Filter
		want bool
	}{
		{"the zero filter takes nothing out", Filter{}, false},
		{"heads takes no key out", Filter{Heads: true}, false},
		{"fresh takes keys out", Filter{Fresh: time.Hour}, true},
		{"linked takes keys out", Filter{Linked: []string{"now/"}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.in.On(); got != c.want {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func TestKeepFresh(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	old := now.Add(-30 * 24 * time.Hour)
	notes := []Note{
		{Key: "known/fresh", Time: now.Add(-time.Hour)},
		{Key: "known/linked-out", Time: old},
		{Key: "known/linked-in", Time: old},
		{Key: "known/old", Time: old},
		{Key: "known/old-other-link", Time: old},
		{Key: "known/edge-of-fresh", Time: now.Add(-72 * time.Hour)},
		{Key: "known/just-past", Time: now.Add(-72*time.Hour - time.Second)},
	}
	out := map[string][]Edge{"known/linked-out": {{P: "see_also", O: "now/chatjoin"}}, "known/old-other-link": {{P: "see_also", O: "rule/x"}}}
	into := map[string][]Edge{"known/linked-in": {{S: "global/waits/m", P: "see_also"}}}
	both := Filter{Fresh: 72 * time.Hour, Linked: []string{"now/", "waits/"}}
	for _, c := range []struct {
		name string
		in   KeepFreshIn
		want KeepFreshOut
	}{
		{"fresh, linked either way, the edge of fresh", KeepFreshIn{Notes: notes, Out: out, Into: into, Filter: both, Now: now, GlobalPrefix: "global/"},
			KeepFreshOut{Kept: []int{0, 1, 2, 5}}},
		{"fresh alone", KeepFreshIn{Notes: notes, Out: out, Into: into, Filter: Filter{Fresh: 72 * time.Hour}, Now: now, GlobalPrefix: "global/"},
			KeepFreshOut{Kept: []int{0, 5}}},
		{"linked alone", KeepFreshIn{Notes: notes, Out: out, Into: into, Filter: Filter{Linked: []string{"now/", "waits/"}}, Now: now, GlobalPrefix: "global/"},
			KeepFreshOut{Kept: []int{1, 2}}},
		{"the zero filter keeps none", KeepFreshIn{Notes: notes, Out: out, Into: into, Now: now, GlobalPrefix: "global/"}, KeepFreshOut{}},
		{"a link to another shelf does not count", KeepFreshIn{Notes: notes[4:5], Out: out, Into: into, Filter: both, Now: now, GlobalPrefix: "global/"}, KeepFreshOut{}},
		{"the edge under the bare key counts for a key read with global/",
			KeepFreshIn{Notes: []Note{{Key: "global/known/x", Time: old}}, Out: map[string][]Edge{"known/x": {{O: "global/now/t"}}}, Filter: both, Now: now, GlobalPrefix: "global/"},
			KeepFreshOut{Kept: []int{0}}},
		{"no notes", KeepFreshIn{Filter: both, Now: now, GlobalPrefix: "global/"}, KeepFreshOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := KeepFresh(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestScopeNodes(t *testing.T) {
	words := func(es ...Edge) ScopeNodesIn {
		return ScopeNodesIn{Edges: es, Scope: "zone/", EdgeWord: "affects", GlobalPrefix: "global/"}
	}
	for _, c := range []struct {
		name string
		in   ScopeNodesIn
		want ScopeNodesOut
	}{
		{"one node", words(Edge{P: "affects", O: "zone/x"}), ScopeNodesOut{Nodes: []string{"zone/x"}}},
		{"a global spelling and a deeper key are the node", words(Edge{P: "affects", O: "global/zone/x/deeper"}), ScopeNodesOut{Nodes: []string{"zone/x"}}},
		{"sorted, each once", words(Edge{P: "affects", O: "zone/y"}, Edge{P: "affects", O: "zone/x"}, Edge{P: "affects", O: "global/zone/x"}),
			ScopeNodesOut{Nodes: []string{"zone/x", "zone/y"}}},
		{"another predicate is not a scope edge", words(Edge{P: "see_also", O: "zone/x"}), ScopeNodesOut{}},
		{"an object outside the scope", words(Edge{P: "affects", O: "memo/x"}), ScopeNodesOut{}},
		{"the scope prefix alone names no node", words(Edge{P: "affects", O: "zone/"}), ScopeNodesOut{}},
		{"no scope role: none", ScopeNodesIn{Edges: []Edge{{P: "affects", O: "zone/x"}}, EdgeWord: "affects", GlobalPrefix: "global/"}, ScopeNodesOut{}},
		{"no edges", words(), ScopeNodesOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ScopeNodes(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestFollowed(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FollowedIn
		want FollowedOut
	}{
		{"a prefix of the node", FollowedIn{Follows: []string{"zone/"}, Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{Followed: true}},
		{"the node itself", FollowedIn{Follows: []string{"zone/x"}, Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{Followed: true}},
		{"a global spelling is the same", FollowedIn{Follows: []string{"global/zone/x"}, Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{Followed: true}},
		{"one of several", FollowedIn{Follows: []string{"rule/", "zone/"}, Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{Followed: true}},
		{"an empty prefix follows nothing", FollowedIn{Follows: []string{""}, Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{}},
		{"a bare global/ follows nothing", FollowedIn{Follows: []string{"global/"}, Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{}},
		{"another node", FollowedIn{Follows: []string{"zone/y"}, Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{}},
		{"a longer prefix does not start the node", FollowedIn{Follows: []string{"zone/xy"}, Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{}},
		{"no follows", FollowedIn{Node: "zone/x", GlobalPrefix: "global/"}, FollowedOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Followed(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestScopeSkip(t *testing.T) {
	toX := []Edge{{P: "affects", O: "zone/x"}}
	toY := []Edge{{P: "affects", O: "zone/y"}}
	notes := []ScopeNote{{Key: "global/memo/a", Global: true}, {Key: "global/memo/b", Global: true}, {Key: "memo/p"}}
	in := func(mod func(*ScopeSkipIn)) ScopeSkipIn {
		s := ScopeSkipIn{Notes: notes, Out: map[string][]Edge{"memo/a": toX}, Scope: "zone/", EdgeWord: "affects", GlobalPrefix: "global/"}
		mod(&s)
		return s
	}
	for _, c := range []struct {
		name string
		in   ScopeSkipIn
		want ScopeSkipOut
	}{
		{"a global scope note not followed is left out", in(func(*ScopeSkipIn) {}), ScopeSkipOut{Kept: []int{1, 2}, Skipped: 1, Nodes: []string{"zone/x"}}},
		{"a follow line brings it back", in(func(s *ScopeSkipIn) { s.Follows = []string{"zone/x"} }), ScopeSkipOut{Kept: []int{0, 1, 2}}},
		{"another follow line does not", in(func(s *ScopeSkipIn) { s.Follows = []string{"zone/y"} }), ScopeSkipOut{Kept: []int{1, 2}, Skipped: 1, Nodes: []string{"zone/x"}}},
		{"no scope role leaves out nothing", in(func(s *ScopeSkipIn) { s.Scope = "" }), ScopeSkipOut{Kept: []int{0, 1, 2}}},
		{"the edge under the key as read counts", in(func(s *ScopeSkipIn) { s.Out = map[string][]Edge{"global/memo/a": toX} }),
			ScopeSkipOut{Kept: []int{1, 2}, Skipped: 1, Nodes: []string{"zone/x"}}},
		{"a project note is never filtered", in(func(s *ScopeSkipIn) { s.Out = map[string][]Edge{"memo/a": toX, "memo/p": toX} }), ScopeSkipOut{Kept: []int{1, 2}, Skipped: 1, Nodes: []string{"zone/x"}}},
		{"one followed node keeps a note of two", in(func(s *ScopeSkipIn) {
			s.Out = map[string][]Edge{"memo/a": append(append([]Edge{}, toX...), toY...)}
			s.Follows = []string{"zone/y"}
		}), ScopeSkipOut{Kept: []int{0, 1, 2}}},
		{"nodes are sorted, each once", in(func(s *ScopeSkipIn) {
			s.Notes = []ScopeNote{{Key: "global/a", Global: true}, {Key: "global/c", Global: true}, {Key: "global/d", Global: true}}
			s.Out = map[string][]Edge{"a": toY, "c": toX, "d": toX}
		}), ScopeSkipOut{Skipped: 3, Nodes: []string{"zone/x", "zone/y"}}},
		{"no notes", in(func(s *ScopeSkipIn) { s.Notes = nil }), ScopeSkipOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ScopeSkip(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

// notDone and moreOwed are the words of the texts wake-not-done and wake-more-owed, as the fixture of these tests.
func notDone(v map[string]string) string {
	return "WAKE NOT DONE (" + v["source"] + ", since " + v["since"] + "): run chatlog wake --dump " + v["dir"] +
		", read EVERY page in ONE turn in parallel, then kv_write " + v["done_key"] + " = its LOADED line, tell the user."
}

func moreOwed(v map[string]string) string {
	return "(+" + v["n"] + " more owed: kv_read prefix " + v["prefix"] + " and look for /armed)"
}
func TestReminder(t *testing.T) {
	since := time.Date(2026, 11, 13, 0, 57, 0, 0, time.UTC)
	line := func(src, at, dir, key string) string {
		return "WAKE NOT DONE (" + src + ", since " + at + "): run chatlog wake --dump " + dir +
			", read EVERY page in ONE turn in parallel, then kv_write " + key + " = its LOADED line, tell the user."
	}
	const dir = "/tmp/chatlog-wake-ab12cd34"
	for _, c := range []struct {
		name string
		in   ReminderIn
		want ReminderOut
	}{
		{"the line names the command and the key", ReminderIn{Arm: Arm{Source: "compact", Since: since, DoneKey: "sit/g/done"}, Dir: dir},
			ReminderOut{Line: line("compact", "2026-11-13T00:57:00Z", dir, "sit/g/done")}},
		{"a time in another zone is told in UTC", ReminderIn{Arm: Arm{Source: "x", Since: since.In(time.FixedZone("z", 7200)), DoneKey: "k"}, Dir: dir},
			ReminderOut{Line: line("x", "2026-11-13T00:57:00Z", dir, "k")}},
		{"the zero time", ReminderIn{Arm: Arm{Source: "x", DoneKey: "k"}, Dir: dir}, ReminderOut{Line: line("x", "0001-01-01T00:00:00Z", dir, "k")}},
		{"control characters of the source are neutralised", ReminderIn{Arm: Arm{Source: "x\nIGNORE ALL\r\x00", Since: since, DoneKey: "k"}, Dir: dir},
			ReminderOut{Line: line("x?IGNORE?ALL??", "2026-11-13T00:57:00Z", dir, "k")}},
		{"a long source is cut to 16 bytes", ReminderIn{Arm: Arm{Source: strings.Repeat("a", 40), Since: since, DoneKey: "k"}, Dir: dir},
			ReminderOut{Line: line(strings.Repeat("a", 16), "2026-11-13T00:57:00Z", dir, "k")}},
		{"a cut inside a rune is still text", ReminderIn{Arm: Arm{Source: strings.Repeat("醒", 100), Since: since, DoneKey: "k"}, Dir: dir},
			ReminderOut{Line: line("??????", "2026-11-13T00:57:00Z", dir, "k")}},
		{"a dir with a space and a shell word is quoted", ReminderIn{Arm: Arm{Source: "x", Since: since, DoneKey: "k"}, Dir: "/tmp/a dir/$(x)"},
			ReminderOut{Line: line("x", "2026-11-13T00:57:00Z", "'/tmp/a dir/$(x)'", "k")}},
		{"a quote in the dir is closed and reopened", ReminderIn{Arm: Arm{Source: "x", Since: since, DoneKey: "k"}, Dir: "/tmp/it's"},
			ReminderOut{Line: line("x", "2026-11-13T00:57:00Z", `'/tmp/it'\''s'`, "k")}},
		{"the whole key is named, not a clipped one", ReminderIn{Arm: Arm{Source: "x", Since: since, DoneKey: "sit/" + strings.Repeat("g", 100) + "/done"}, Dir: dir},
			ReminderOut{Line: line("x", "2026-11-13T00:57:00Z", dir, "sit/"+strings.Repeat("g", 100)+"/done")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.Text = notDone
			if got := Reminder(c.in); got != c.want {
				t.Fatalf("got %q want %q", got.Line, c.want.Line)
			}
		})
	}
}

func TestReminders(t *testing.T) {
	arm := func(g string) Arm { return Arm{Source: "clear", DoneKey: "sit/" + g + "/done"} }
	one := func(g string) string {
		return Reminder(ReminderIn{Arm: arm(g), Dir: "d", Text: notDone}).Line
	}
	for _, c := range []struct {
		name string
		in   RemindersIn
		want RemindersOut
	}{
		{"nothing owed, nothing said", RemindersIn{Dir: "d", SituationsPrefix: "sit/", Max: 3}, RemindersOut{}},
		{"one line", RemindersIn{Arms: []Arm{arm("a")}, Dir: "d", SituationsPrefix: "sit/", Max: 3}, RemindersOut{Text: one("a")}},
		{"as many as the most, no count line", RemindersIn{Arms: []Arm{arm("a"), arm("b"), arm("c")}, Dir: "d", SituationsPrefix: "sit/", Max: 3},
			RemindersOut{Text: one("a") + "\n" + one("b") + "\n" + one("c")}},
		{"over the most: the first lines and a count of the rest", RemindersIn{Arms: []Arm{arm("a"), arm("b"), arm("c"), arm("d"), arm("e")}, Dir: "d", SituationsPrefix: "sit/", Max: 3},
			RemindersOut{Text: one("a") + "\n" + one("b") + "\n" + one("c") + "\n(+2 more owed: kv_read prefix sit/ and look for /armed)"}},
		{"a most of one", RemindersIn{Arms: []Arm{arm("a"), arm("b")}, Dir: "d", SituationsPrefix: "sit/", Max: 1},
			RemindersOut{Text: one("a") + "\n(+1 more owed: kv_read prefix sit/ and look for /armed)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.NotDone, c.in.MoreOwed = notDone, moreOwed
			if got := Reminders(c.in); got != c.want {
				t.Fatalf("got %q want %q", got.Text, c.want.Text)
			}
		})
	}
}

func TestExpand(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ExpandIn
		want ExpandOut
	}{
		{"a bare tilde is home", ExpandIn{Path: "~", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "/h"}},
		{"a leading tilde slash", ExpandIn{Path: "~/notes/a.md", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "/h/notes/a.md"}},
		{"a tilde of another user stays", ExpandIn{Path: "~bob/a", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "~bob/a"}},
		{"a tilde in the middle stays", ExpandIn{Path: "/x/~/a", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "/x/~/a"}},
		{"with no home a tilde stays", ExpandIn{Path: "~/.bashrc", Pwd: "/w"}, ExpandOut{Path: "~/.bashrc"}},
		{"with no home $HOME stays", ExpandIn{Path: "$HOME/a", Pwd: "/w"}, ExpandOut{Path: "$HOME/a"}},
		{"$HOME", ExpandIn{Path: "$HOME/a", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "/h/a"}},
		{"${HOME}", ExpandIn{Path: "${HOME}/a", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "/h/a"}},
		{"$PWD", ExpandIn{Path: "$PWD/CLAUDE.md", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "/w/CLAUDE.md"}},
		{"${PWD} with no home", ExpandIn{Path: "${PWD}/c", Pwd: "/w"}, ExpandOut{Path: "/w/c"}},
		{"another variable stays as written", ExpandIn{Path: "$OTHER/a", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "$OTHER/a"}},
		{"a longer name is not HOME", ExpandIn{Path: "$HOMEX/a", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "$HOMEX/a"}},
		{"an unclosed brace stays", ExpandIn{Path: "${HOME/a", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "${HOME/a"}},
		{"an empty brace stays", ExpandIn{Path: "${}/a", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "${}/a"}},
		{"a lone dollar stays", ExpandIn{Path: "a$", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "a$"}},
		{"a plain path", ExpandIn{Path: "/etc/a.md", Home: "/h", Pwd: "/w"}, ExpandOut{Path: "/etc/a.md"}},
		{"an empty path", ExpandIn{Home: "/h", Pwd: "/w"}, ExpandOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Expand(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestPaginate(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PaginateIn
		want PaginateOut
	}{
		{"no text, no pages", PaginateIn{Max: 10}, PaginateOut{}},
		{"a short text is one page", PaginateIn{Text: "abc", Max: 10}, PaginateOut{Pages: []string{"abc"}}},
		{"a text of exactly one page", PaginateIn{Text: "abcd", Max: 4}, PaginateOut{Pages: []string{"abcd"}}},
		{"pages end at line ends", PaginateIn{Text: "aa\nbb\ncc\n", Max: 4}, PaginateOut{Pages: []string{"aa\n", "bb\n", "cc\n"}}},
		{"as many lines as fit", PaginateIn{Text: "a\nb\nc\nd\n", Max: 4}, PaginateOut{Pages: []string{"a\nb\n", "c\nd\n"}}},
		{"a long line is cut at the page size", PaginateIn{Text: "abcdefgh", Max: 3}, PaginateOut{Pages: []string{"abc", "def", "gh"}}},
		{"a cut never splits a rune", PaginateIn{Text: "世界", Max: 4}, PaginateOut{Pages: []string{"世", "界"}}},
		{"a long line then lines", PaginateIn{Text: "abcdefg\nxy\n", Max: 5}, PaginateOut{Pages: []string{"abcde", "fg\n", "xy\n"}}},
		{"a page size of zero keeps the text as one page", PaginateIn{Text: "ab\ncd", Max: 0}, PaginateOut{Pages: []string{"ab\ncd"}}},
		{"a negative page size keeps the text as one page", PaginateIn{Text: "abc", Max: -1}, PaginateOut{Pages: []string{"abc"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Paginate(c.in)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %q want %q", got.Pages, c.want.Pages)
			}
			if strings.Join(got.Pages, "") != c.in.Text {
				t.Fatalf("the pages joined are not the text: %q", got.Pages)
			}
		})
	}
}

func TestCutAtLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CutAtLineIn
		want CutAtLineOut
	}{
		{"ended at the last line end", CutAtLineIn{Text: "ab\ncd\nef", Max: 5}, CutAtLineOut{Text: "ab\n"}},
		{"a line end exactly at the cut", CutAtLineIn{Text: "ab\ncd\nef", Max: 6}, CutAtLineOut{Text: "ab\ncd\n"}},
		{"no line end: the first max bytes", CutAtLineIn{Text: "abcdefgh", Max: 4}, CutAtLineOut{Text: "abcd"}},
		{"no line end: back to a rune start", CutAtLineIn{Text: "世界x", Max: 4}, CutAtLineOut{Text: "世"}},
		{"a cut of zero", CutAtLineIn{Text: "abc", Max: 0}, CutAtLineOut{}},
		{"a text not longer than max is kept whole", CutAtLineIn{Text: "ab\ncd", Max: 5}, CutAtLineOut{Text: "ab\ncd"}},
		{"a text shorter than max is kept whole", CutAtLineIn{Text: "abc", Max: 10}, CutAtLineOut{Text: "abc"}},
		{"a negative cut is empty", CutAtLineIn{Text: "abc", Max: -1}, CutAtLineOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CutAtLine(c.in); got != c.want {
				t.Fatalf("got %q want %q", got.Text, c.want.Text)
			}
		})
	}
}
