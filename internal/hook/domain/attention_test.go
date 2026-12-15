// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"testing"
)

func TestNoteKey(t *testing.T) {
	for _, c := range []struct {
		name string
		in   NoteKeyIn
		want string
	}{
		{"a project note", NoteKeyIn{"hook/attn/a", "global/", "hook/attn/"}, "a"},
		{"a global note", NoteKeyIn{"global/hook/attn/a", "global/", "hook/attn/"}, "a"},
		{"another prefix is left", NoteKeyIn{"other/a", "global/", "hook/attn/"}, "other/a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := NoteKey(c.in).Key; got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestBadKeys(t *testing.T) {
	for _, c := range []struct {
		name string
		in   BadKeysIn
		want BadKeysOut
	}{
		{"none", BadKeysIn{Prefix: "p/"}, BadKeysOut{}},
		{"two", BadKeysIn{"p/", []string{"a", "b"}}, BadKeysOut{[]string{"p/a", "p/b"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := BadKeys(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRowInput(t *testing.T) {
	for _, c := range []struct {
		name string
		in   RowInputIn
		want RowInputOut
	}{
		{"a prompt", RowInputIn{"UserPromptSubmit", "p", "a"}, RowInputOut{"p", true}},
		{"a stop", RowInputIn{"Stop", "p", "a"}, RowInputOut{"a", true}},
		{"any other event adds no row", RowInputIn{"PreToolUse", "p", "a"}, RowInputOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := RowInput(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
