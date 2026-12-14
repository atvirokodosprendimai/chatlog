// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"testing"
)

// TestLeaks is the unit test of Leaks: an input, the output wanted. The bad samples are built from parts, so the
// tree scan does not flag this file.
func TestLeaks(t *testing.T) {
	han := string(rune(0x5408)) // an ideograph
	who := "own" + "er"         // the role word, built from parts like the other samples
	for _, c := range []struct {
		name string
		in   LeaksIn
		want LeaksOut
	}{
		{"home path outside the allowlist", LeaksIn{Name: "notes.txt", Text: "cd /home/" + "zed/proj"},
			LeaksOut{[]Hit{{1, "home-path", "/home/" + "zed/"}}}},
		{"allowlisted home paths", LeaksIn{Name: "notes.txt", Text: "cd /home/user/proj, /home/u/x and /Users/alice/x"}, LeaksOut{}},
		{"an allowlisted name in another case is not allowlisted", LeaksIn{Name: "notes.txt", Text: "cd /home/" + "User/proj"},
			LeaksOut{[]Hit{{1, "home-path", "/home/" + "User/"}}}},
		{"hit on the second line", LeaksIn{Name: "notes.txt", Text: "first line\nsecond /Users/" + "zed/x here"},
			LeaksOut{[]Hit{{2, "home-path", "/Users/" + "zed/"}}}},
		{"person and date", LeaksIn{Name: "notes.txt", Text: "M" + " 2026-01-02 said x"},
			LeaksOut{[]Hit{{1, "person-date", "M" + " 2026-01-02"}}}},
		{"the owner and a date", LeaksIn{Name: "notes.txt", Text: "as the " + who + " 01-02 wrote"},
			LeaksOut{[]Hit{{1, "person-date", "the " + who + " 01-02"}}}},
		{"The owner, capitalised", LeaksIn{Name: "notes.txt", Text: "The " + who + " 2026-01-02 wrote"},
			LeaksOut{[]Hit{{1, "person-date", "The " + who + " 2026-01-02"}}}},
		{"date without a person, person without a date", LeaksIn{Name: "notes.txt", Text: "released 2026-01-02\nM said hello"}, LeaksOut{}},
		{"ideograph after a key prefix", LeaksIn{Name: "notes.txt", Text: "write sit/" + han + "/done now"},
			LeaksOut{[]Hit{{1, "cjk-key", "sit/" + han}}}},
		{"ideograph in prose is not a key", LeaksIn{Name: "notes.txt", Text: "a word " + han + " in prose"}, LeaksOut{}},
		{"file name that leaks", LeaksIn{Name: "backup/home/" + "zed/notes.md"},
			LeaksOut{[]Hit{{0, "home-path", "/home/" + "zed/"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Leaks(c.in); !slices.Equal(got.Hits, c.want.Hits) {
				t.Errorf("hits %+v, want %+v", got.Hits, c.want.Hits)
			}
		})
	}
}
