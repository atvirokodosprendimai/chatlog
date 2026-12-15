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
		{"armed, never done", []Note{arm("a", "compact", t0)}, []Arm{{"a", "compact", t0, ""}}},
		{"done before the arm: a second event re-arms", []Note{arm("a", "clear", t0), done("a", t0.Add(-time.Second))}, []Arm{{"a", "clear", t0, ""}}},
		{"done at the same stamp is not later", []Note{arm("a", "clear", t0), done("a", t0)}, []Arm{{"a", "clear", t0, ""}}},
		{"done after", []Note{arm("a", "clear", t0), done("a", t0.Add(time.Nanosecond))}, nil},
		{"one group's done does not finish another", []Note{arm("a", "clear", t0), arm("b", "clear", t0), done("a", t0.Add(time.Second))}, []Arm{{"b", "clear", t0, ""}}},
		{"done alone is nothing", []Note{done("a", t0)}, nil},
		{"not armed keys are ignored", []Note{{Key: "situation/a/armed/x", Value: "compact x", Time: t0}, {Key: "situation/a", Value: "what", Time: t0}}, nil},
		{"a done of the other scope counts, the later of two done rows wins whichever comes first",
			[]Note{arm("a", "clear", t0), done("a", t0.Add(time.Second)), done("a", t0.Add(-time.Hour))}, nil},
		{"armed in two scopes is one owed situation, from the later row",
			[]Note{arm("a", "clear", t0), arm("a", "compact", t0.Add(time.Minute))}, []Arm{{"a", "compact", t0.Add(time.Minute), ""}}},
		{"armed in two scopes, the earlier row last", []Note{arm("a", "compact", t0.Add(time.Minute)), arm("a", "clear", t0)}, []Arm{{"a", "compact", t0.Add(time.Minute), ""}}},
		{"groups in key order", []Note{arm("b", "x", t0), arm("a", "y", t0)}, []Arm{{"b", "x", t0, ""}, {"a", "y", t0, ""}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Owed(OwedIn{Sit: "situation/", Notes: c.notes}); !reflect.DeepEqual(got, OwedOut{c.want}) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestSessionSeg(t *testing.T) {
	for _, c := range []struct {
		name string
		id   string
		want string
	}{
		{"a uuid: its first 8, lower-cased", "AB12CD34-0000-4000-8000-00000000000A", "ab12cd34"},
		{"exactly 8", "ab12cd34", "ab12cd34"},
		{"a segment is its own segment", "ab12cd34", "ab12cd34"},
		{"short", "ab12cd3", ""},
		{"empty", "", ""},
		{"a letter outside hex", "ab12cd3g-0000", ""},
		{"a slash", "ab12cd34/../x", ""},
		{"a space", "ab12cd34 x", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SessionSeg(SessionSegIn{ID: c.id}).Seg; got != c.want {
				t.Errorf("%q: %q, want %q", c.id, got, c.want)
			}
		})
	}
}

func TestSessionKeys(t *testing.T) {
	for _, c := range []struct {
		name, session string
		want          SessionKeysOut
	}{
		{"an id: both keys carry the segment", "AB12CD34-0000", SessionKeysOut{"situation/g/armed/ab12cd34", "situation/g/done/ab12cd34"}},
		{"no session: the legacy keys", "", SessionKeysOut{"situation/g/armed", "situation/g/done"}},
		{"an odd id: the legacy keys", "not hex at all", SessionKeysOut{"situation/g/armed", "situation/g/done"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := SessionKeys(SessionKeysIn{Sit: "situation/", Group: "g", Session: c.session}); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

// TestOwedPerSession is the wake state of two sessions of one project: each is owed its own arm only.
func TestOwedPerSession(t *testing.T) {
	const own, other = "AB12CD34-0000-4000-8000-000000000001", "ffee0011-0000-4000-8000-000000000002"
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	armed := func(g, seg, src string, when time.Time) Note { // armed/<seg>: a new binary's arm
		return Note{Key: "situation/" + g + "/armed/" + seg, Value: ArmValue(ArmValueIn{src, when}).Value, Time: when}
	}
	legacyArmed := func(g, src string, when time.Time) Note {
		return Note{Key: "situation/" + g + "/armed", Value: ArmValue(ArmValueIn{src, when}).Value, Time: when}
	}
	doneBy := func(g, seg string, when time.Time) Note {
		return Note{Key: "situation/" + g + "/done/" + seg, Value: "LOADED", Time: when}
	}
	legacyDone := func(g string, when time.Time) Note {
		return Note{Key: "situation/" + g + "/done", Value: "LOADED", Time: when}
	}
	for _, c := range []struct {
		name    string
		session string
		notes   []Note
		want    []Arm
	}{
		{"own armed is owed", own, []Note{armed("a", "ab12cd34", "startup", t0)}, []Arm{{"a", "startup", t0, "ab12cd34"}}},
		{"another session's armed is not owed", own, []Note{armed("a", "ffee0011", "startup", t0)}, nil},
		{"own armed and own done later: finished", own, []Note{armed("a", "ab12cd34", "startup", t0), doneBy("a", "ab12cd34", at(time.Second))}, nil},
		{"own done with the same stamp is not later", own, []Note{armed("a", "ab12cd34", "startup", t0), doneBy("a", "ab12cd34", t0)}, []Arm{{"a", "startup", t0, "ab12cd34"}}},
		{"another session's done does not finish mine", own, []Note{armed("a", "ab12cd34", "startup", t0), doneBy("a", "ffee0011", at(time.Second))}, []Arm{{"a", "startup", t0, "ab12cd34"}}},
		{"an older binary's armed is owed and carries the session to finish it", own, []Note{legacyArmed("a", "clear", t0)}, []Arm{{"a", "clear", t0, "ab12cd34"}}},
		{"an older binary's armed is finished by own done", own, []Note{legacyArmed("a", "clear", t0), doneBy("a", "ab12cd34", at(time.Second))}, nil},
		{"an older binary's armed is not finished by another session's done", own, []Note{legacyArmed("a", "clear", t0), doneBy("a", "ffee0011", at(time.Second))}, []Arm{{"a", "clear", t0, "ab12cd34"}}},
		{"an older binary's armed and the legacy done later: finished", own, []Note{legacyArmed("a", "clear", t0), legacyDone("a", at(time.Second))}, nil},
		{"own armed and the legacy done later: finished", own, []Note{armed("a", "ab12cd34", "startup", t0), legacyDone("a", at(time.Second))}, nil},
		{"two arms of the group, the later one", own, []Note{armed("a", "ab12cd34", "startup", t0), legacyArmed("a", "clear", at(time.Minute))}, []Arm{{"a", "clear", at(time.Minute), "ab12cd34"}}},
		{"no session: another session's armed is nothing", "", []Note{armed("a", "ffee0011", "startup", t0)}, nil},
		{"no session: the legacy keys as before", "", []Note{legacyArmed("a", "clear", t0)}, []Arm{{"a", "clear", t0, ""}}},
		{"no session: the legacy done finishes", "", []Note{legacyArmed("a", "clear", t0), legacyDone("a", at(time.Second))}, nil},
		{"no session: a session's done does not finish the legacy armed", "", []Note{legacyArmed("a", "clear", t0), doneBy("a", "ab12cd34", at(time.Second))}, []Arm{{"a", "clear", t0, ""}}},
		{"an id that cannot key a session is no session", "not hex at all", []Note{armed("a", "ffee0011", "startup", t0)}, nil},
		{"the other session sees its own", other, []Note{armed("a", "ab12cd34", "startup", t0), armed("a", "ffee0011", "compact", at(time.Second))}, []Arm{{"a", "compact", at(time.Second), "ffee0011"}}},
		{"an armed/<S> row is never a group named after it", own, []Note{armed("a", "ffee0011", "startup", t0), {Key: "situation/a/armed/ab12cd34/x", Value: "startup x", Time: t0}}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Owed(OwedIn{Sit: "situation/", Notes: c.notes, Session: c.session}); !reflect.DeepEqual(got, OwedOut{c.want}) {
				t.Errorf("%+v, want %+v", got, OwedOut{c.want})
			}
		})
	}
}
