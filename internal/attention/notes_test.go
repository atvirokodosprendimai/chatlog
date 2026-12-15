// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package attention

import (
	"reflect"
	"testing"
)

// pointView is a Point with its regex as text, so two outs compare by value.
type pointView struct {
	Name string
	Cons int
	RX   string
}

type notesView struct {
	Points []pointView
	Src    map[string]int
	Bad    []string
}

func viewNotes(o NotesOut) notesView {
	v := notesView{Src: o.Src, Bad: o.Bad}
	for _, p := range o.Points {
		v.Points = append(v.Points, pointView{p.Name, p.Cons, p.RX.String()})
	}
	return v
}

func TestParseNotes(t *testing.T) {
	for _, c := range []struct {
		name  string
		notes []Note
		want  notesView
	}{
		{"good notes, sorted, split on the first separator", []Note{
			{"00", "index text"},
			{"p/gamma", "10 :: a :: b"},
			{"p/beta", " 5 ::  x y "},
			{"p/alpha", "20 :: foo|bar"},
			{"src/his", "40"},
			{"src/deny", " 25 "},
			{"other/x", "junk"},
		}, notesView{
			Points: []pointView{{"alpha", 20, "(?i)foo|bar"}, {"beta", 5, "(?i)x y"}, {"gamma", 10, "(?i)a :: b"}},
			Src:    map[string]int{"his": 40, "deny": 25},
		}},
		{"bad cons", []Note{{"p/a", "abc :: x"}, {"p/b", "101 :: x"}, {"p/c", "-1 :: x"}},
			notesView{Src: map[string]int{}, Bad: []string{"p/a", "p/b", "p/c"}}},
		{"bad regex", []Note{{"p/a", "10 :: (open"}}, notesView{Src: map[string]int{}, Bad: []string{"p/a"}}},
		{"missing separator", []Note{{"p/a", "10 x"}, {"p/b", "10::x"}, {"p/c", "10 ::  "}},
			notesView{Src: map[string]int{}, Bad: []string{"p/a", "p/b", "p/c"}}},
		{"bad name", []Note{{"p/Alpha", "10 :: x"}, {"p/", "10 :: x"}, {"p/a_b", "10 :: x"}, {"p/ok-1", "10 :: x"}},
			notesView{Points: []pointView{{"ok-1", 10, "(?i)x"}}, Src: map[string]int{}, Bad: []string{"p/Alpha", "p/", "p/a_b"}}},
		{"bad src", []Note{{"src/his", "x"}, {"src/error", "101"}, {"src/Hi", "10"}, {"src/deny", "0"}},
			notesView{Src: map[string]int{"deny": 0}, Bad: []string{"src/his", "src/error", "src/Hi"}}},
		{"00 ignored", []Note{{"00", "anything :: ("}}, notesView{Src: map[string]int{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ParseNotes(NotesIn{Notes: c.notes})
			if got.Src == nil {
				t.Fatal("Src is nil, want an empty map")
			}
			if v := viewNotes(got); !reflect.DeepEqual(v, c.want) {
				t.Errorf("ParseNotes() = %+v, want %+v", v, c.want)
			}
		})
	}
}
