// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
)

func TestValueKey(t *testing.T) {
	know := []string{"fact-x/", "note-v/"}
	for _, c := range []struct {
		name string
		in   ValueKeyIn
		want ValueKeyOut
	}{
		{"a knowledge shelf", ValueKeyIn{"fact-x/a", "tool-z/", know}, ValueKeyOut{true}},
		{"its global form", ValueKeyIn{"global/note-v/b", "tool-z/", know}, ValueKeyOut{true}},
		{"the tools shelf", ValueKeyIn{"tool-z/c", "tool-z/", know}, ValueKeyOut{true}},
		{"any other key stays a name", ValueKeyIn{"rule/d", "tool-z/", know}, ValueKeyOut{}},
		{"no tools shelf", ValueKeyIn{"tool-z/c", "", know}, ValueKeyOut{}},
		{"no shelves at all", ValueKeyIn{Key: "fact-x/a"}, ValueKeyOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ValueKey(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestKeyMark(t *testing.T) {
	a := KeyMark(KeyMarkIn{"k", "v", "b"}).Mark
	for _, c := range []struct {
		name string
		in   KeyMarkIn
		same bool
	}{
		{"the same note is the same mark", KeyMarkIn{"k", "v", "b"}, true},
		{"a changed value is a new mark", KeyMarkIn{"k", "v2", "b"}, false},
		{"a changed body is a new mark", KeyMarkIn{"k", "v", "b2"}, false},
		{"value and body do not run together", KeyMarkIn{"k", "vb", ""}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := KeyMark(c.in).Mark; (got == a) != c.same || !strings.HasPrefix(got, "k@") || len(got) != len("k@")+12 {
				t.Errorf("mark %q against %q, want same %v", got, a, c.same)
			}
		})
	}
}

func TestLinkedValues(t *testing.T) {
	know := []string{"rule-q/", "lesson-q/", "fact-q/"}
	long := strings.Repeat("é", LinkedBodyMax)
	rows := []Note{
		{Key: "global/rule-q/a", Value: "ra"},
		{Key: "legend-q/x", Value: "a legend"},
		{Key: "lesson-q/b", Value: "lb", Body: long},
		{Key: "case-q/other", Value: "a situation"},
		{Key: "tool-q/c", Value: "tc"},
		{Key: "fact-q/d", Value: strings.Repeat("x", 9000)},
	}
	mark := func(n Note) string { return KeyMark(KeyMarkIn{n.Key, n.Value, n.Body}).Mark }
	head := "linked notes, whole (each once a session while its value stands):"
	cut := strings.Repeat("é", LinkedBodyMax/2) + "[body cut: kv_read lesson-q/b full 1]"
	changed := Note{Key: "tool-q/c", Value: "tc2"}
	for _, c := range []struct {
		name string
		in   LinkedValuesIn
		want LinkedValuesOut
	}{
		{"the knowledge and tools shelves, not the seen, a long body cut, the cap names what it left",
			LinkedValuesIn{rows, map[string]bool{mark(rows[4]): true}, 8192, "tool-q/", know},
			LinkedValuesOut{
				Text: head + "\nglobal/rule-q/a: ra\nlesson-q/b: lb\n" + cut +
					"\nleft out by hooks.karma_bytes (8192 bytes; printed at the next match): kv_read keys [\"fact-q/d\"] full 1",
				Printed: []string{mark(rows[0]), mark(rows[2])}, Left: []string{"fact-q/d"}}},
		{"a changed value is a new mark, printed again", LinkedValuesIn{[]Note{changed}, map[string]bool{mark(rows[4]): true}, 8192, "tool-q/", know},
			LinkedValuesOut{Text: head + "\ntool-q/c: tc2", Printed: []string{mark(changed)}}},
		{"nothing to print: no block", LinkedValuesIn{Rows: rows[3:4], Cap: 8192, Tools: "tool-q/", Knowledge: know}, LinkedValuesOut{}},
		{"a note past a zero cap is only named", LinkedValuesIn{Rows: rows[:1], Cap: 0, Tools: "tool-q/", Knowledge: know},
			LinkedValuesOut{Text: head + "\nleft out by hooks.karma_bytes (0 bytes; printed at the next match): kv_read keys [\"global/rule-q/a\"] full 1", Left: []string{"global/rule-q/a"}}},
		{"no shelves print none whole", LinkedValuesIn{Rows: rows, Cap: 8192}, LinkedValuesOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LinkedValues(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v\nwant %+v", got, c.want)
			}
		})
	}
}
