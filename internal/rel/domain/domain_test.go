// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

func TestWatched(t *testing.T) {
	shelves := []string{"note/", "draft/"}
	for _, c := range []struct {
		name string
		in   WatchedIn
		want WatchedOut
	}{
		{"no shelves watch nothing", WatchedIn{Key: "note/a", GlobalPrefix: "global/"}, WatchedOut{}},
		{"a key under the first shelf", WatchedIn{Shelves: shelves, Key: "note/a", GlobalPrefix: "global/"}, WatchedOut{Watched: true}},
		{"a key under the second shelf", WatchedIn{Shelves: shelves, Key: "draft/c", GlobalPrefix: "global/"}, WatchedOut{Watched: true}},
		{"a global key counts under its bare prefix", WatchedIn{Shelves: shelves, Key: "global/note/b", GlobalPrefix: "global/"}, WatchedOut{Watched: true}},
		{"a near word is not a prefix", WatchedIn{Shelves: shelves, Key: "notes/d", GlobalPrefix: "global/"}, WatchedOut{}},
		{"a key under no shelf", WatchedIn{Shelves: shelves, Key: "state/f", GlobalPrefix: "global/"}, WatchedOut{}},
		{"a global key under no shelf", WatchedIn{Shelves: shelves, Key: "global/state/f", GlobalPrefix: "global/"}, WatchedOut{}},
		{"no global prefix given: global/ stays in the key", WatchedIn{Shelves: shelves, Key: "global/note/b"}, WatchedOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Watched(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   LineIn
		want LineOut
	}{
		{"nearest notes, best first", LineIn{Key: "note/a", Near: []string{"global/note/x", "draft/y"}, Shelves: []string{"note/", "draft/"}},
			LineOut{Line: "note/a near: global/note/x draft/y - link what applies"}},
		{"none says the shelves", LineIn{Key: "note/a", Shelves: []string{"note/", "draft/"}},
			LineOut{Line: "note/a near: none under note/ draft/"}},
		{"none and no shelves", LineIn{Key: "note/a"}, LineOut{Line: "note/a near: none under "}},
		{"a global key is named as written", LineIn{Key: "global/draft/e", Near: []string{"note/a"}},
			LineOut{Line: "global/draft/e near: note/a - link what applies"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Line(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestKeyOn(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KeyOnIn
		want KeyOnOut
	}{
		{"the default hooks prefix", KeyOnIn{HooksPrefix: "hook/"}, KeyOnOut{Key: "hook/rel"}},
		{"a made-up hooks prefix", KeyOnIn{HooksPrefix: "sw/"}, KeyOnOut{Key: "sw/rel"}},
		{"no hooks prefix", KeyOnIn{}, KeyOnOut{Key: "rel"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := KeyOn(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestReadConfig(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ReadConfigIn
		want ReadConfigOut
	}{
		{"on", ReadConfigIn{Key: "sw/rel", Notes: map[string]string{"sw/rel": "on"}}, ReadConfigOut{Config: Config{On: true}}},
		{"on, case and spaces ignored", ReadConfigIn{Key: "sw/rel", Notes: map[string]string{"sw/rel": " ON "}}, ReadConfigOut{Config: Config{On: true}}},
		{"off", ReadConfigIn{Key: "sw/rel", Notes: map[string]string{"sw/rel": "off", "hook/rel": "on"}}, ReadConfigOut{}},
		{"absent", ReadConfigIn{Key: "sw/rel", Notes: map[string]string{"hook/rel": "on"}}, ReadConfigOut{}},
		{"nil notes", ReadConfigIn{Key: "sw/rel"}, ReadConfigOut{}},
		{"empty after trimming", ReadConfigIn{Key: "sw/rel", Notes: map[string]string{"sw/rel": " "}}, ReadConfigOut{}},
		{"another word is bad and off", ReadConfigIn{Key: "sw/rel", Notes: map[string]string{"sw/rel": "maybe"}},
			ReadConfigOut{Config: Config{Bad: []string{"sw/rel"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ReadConfig(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}
