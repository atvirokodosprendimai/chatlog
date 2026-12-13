// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 13, 1, 0, 0, 0, time.UTC)

func TestParseOns(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ParseIn
		want parsed
	}{
		{"a pattern, a bad one named, a words key ignored", ParseIn{"situation/", notes("situation/example/on/1", "startup|compact|clear", "situation/x/on/1", "(", "situation/y/words/1", "clear")},
			parsed{Groups: []string{"example"}, Bad: []string{"situation/x/on/1"}}},
		{"a value that closes its own group cannot escape the whole-source wrapper", ParseIn{"situation/", notes("situation/g/on/1", "resume)|(.*", "situation/g/on/2", "q)|(p")},
			parsed{Bad: []string{"situation/g/on/1", "situation/g/on/2"}}},
		{"a blank pattern is bad", ParseIn{"situation/", notes("situation/g/on/1", " ")}, parsed{Bad: []string{"situation/g/on/1"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := ParseOns(c.in)
			var groups []string
			for _, o := range out.Ons {
				groups = append(groups, o.Group)
			}
			if got := (parsed{groups, out.Bad}); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestMatchOns(t *testing.T) {
	ons := ParseOns(ParseIn{"situation/", notes("situation/example/on/1", "startup|compact|clear")}).Ons
	for _, c := range []struct {
		name   string
		source string
		want   MatchOut
	}{
		{"startup", "startup", MatchOut{[]string{"example"}}},
		{"compact", "compact", MatchOut{[]string{"example"}}},
		{"clear", "clear", MatchOut{[]string{"example"}}},
		{"another source", "resume", MatchOut{}},
		{"empty", "", MatchOut{}},
		{"a suffix is not the source", "startupx", MatchOut{}},
		{"a prefix is not the source", "xcompact", MatchOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MatchOns(MatchOnsIn{ons, c.source}); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestArmValue(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ArmValueIn
		want ArmValueOut
	}{
		{"source and nanosecond time", ArmValueIn{"compact", t0.Add(5 * time.Nanosecond)}, ArmValueOut{"compact 2026-11-13T01:00:00.000000005Z"}},
		{"a zone is UTC", ArmValueIn{"clear", t0.In(time.FixedZone("EET", 2*3600))}, ArmValueOut{"clear 2026-11-13T01:00:00Z"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ArmValue(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestOwed(t *testing.T) {
	arm := func(g, src string, at time.Time) Note {
		return Note{Key: "situation/" + g + "/armed", Value: ArmValue(ArmValueIn{src, at}).Value, Time: at}
	}
	done := func(g string, at time.Time) Note {
		return Note{Key: "situation/" + g + "/done", Value: "LOADED files=9/9", Time: at}
	}
	for _, c := range []struct {
		name  string
		notes []Note
		want  []Arm
	}{
		{"armed, never done", []Note{arm("a", "compact", t0)}, []Arm{{"a", "compact", t0}}},
		{"done before the arm: a second event re-arms", []Note{arm("a", "clear", t0), done("a", t0.Add(-time.Second))}, []Arm{{"a", "clear", t0}}},
		{"done at the same stamp is not later", []Note{arm("a", "clear", t0), done("a", t0)}, []Arm{{"a", "clear", t0}}},
		{"done after", []Note{arm("a", "clear", t0), done("a", t0.Add(time.Nanosecond))}, nil},
		{"one group's done does not finish another", []Note{arm("a", "clear", t0), arm("b", "clear", t0), done("a", t0.Add(time.Second))}, []Arm{{"b", "clear", t0}}},
		{"done alone is nothing", []Note{done("a", t0)}, nil},
		{"not armed keys are ignored", []Note{{Key: "situation/a/armed/x", Value: "compact x", Time: t0}, {Key: "situation/a", Value: "what", Time: t0}}, nil},
		{"a done of the other scope counts, the later of two done rows wins whichever comes first",
			[]Note{arm("a", "clear", t0), done("a", t0.Add(time.Second)), done("a", t0.Add(-time.Hour))}, nil},
		{"armed in two scopes is one owed situation, from the later row",
			[]Note{arm("a", "clear", t0), arm("a", "compact", t0.Add(time.Minute))}, []Arm{{"a", "compact", t0.Add(time.Minute)}}},
		{"armed in two scopes, the earlier row last", []Note{arm("a", "compact", t0.Add(time.Minute)), arm("a", "clear", t0)}, []Arm{{"a", "compact", t0.Add(time.Minute)}}},
		{"groups in key order", []Note{arm("b", "x", t0), arm("a", "y", t0)}, []Arm{{"b", "x", t0}, {"a", "y", t0}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Owed(OwedIn{"situation/", c.notes}); !reflect.DeepEqual(got, OwedOut{c.want}) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
