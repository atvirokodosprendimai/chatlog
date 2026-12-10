// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package rel

import (
	"reflect"
	"testing"
)

func TestLine(t *testing.T) {
	if got, want := Line("rule/b", []string{"global/rule/a", "known/c", "fact/d"}), "rule/b near: global/rule/a known/c fact/d - link what applies"; got != want {
		t.Fatalf("Line = %q, want %q", got, want)
	}
	if got, want := Line("known/x", nil), "known/x near: none under "+shelfList; got != want {
		t.Fatalf("Line(none) = %q, want %q", got, want)
	}
}

func TestReadConfig(t *testing.T) {
	for _, c := range []struct {
		name  string
		notes map[string]string
		on    bool
		bad   []string
	}{
		{"on", map[string]string{KeyOn: "on"}, true, nil},
		{"ON spaced", map[string]string{KeyOn: " ON "}, true, nil},
		{"off", map[string]string{KeyOn: "off"}, false, nil},
		{"absent", map[string]string{}, false, nil},
		{"empty", map[string]string{KeyOn: " "}, false, nil},
		{"maybe", map[string]string{KeyOn: "maybe"}, false, []string{KeyOn}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ReadConfig(c.notes)
			if got.On != c.on || !reflect.DeepEqual(got.Bad, c.bad) {
				t.Fatalf("ReadConfig = %+v, want on %v bad %v", got, c.on, c.bad)
			}
		})
	}
}

func TestWatched(t *testing.T) {
	for key, want := range map[string]bool{
		"rule/x": true, "global/known/x": true, "lesson/x": true, "global/fact/x": true,
		"now/x": false, "hook/rel": false, "global/now/x": false, "rules/x": false, "tool/x": false,
	} {
		if got := Watched(key); got != want {
			t.Errorf("Watched(%q) = %v, want %v", key, got, want)
		}
	}
}
