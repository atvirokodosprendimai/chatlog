// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strings"
	"testing"
)

// The samples are real: the same failing go test run 3 times, each in its own mktemp TMPDIR (a unix socket path past the
// kernel's 108 bytes), another test of the same file failing for another cause, and git asked twice for an object that
// does not exist.
func TestSimilar(t *testing.T) {
	bind := "--- FAIL: TestBind () sim_test.go: listen unix " + strings.Repeat("s", 60) + ".sock: bind: invalid argument FAIL FAIL sim FAIL"
	for _, c := range []struct {
		name, in, want string
	}{
		{"bind 1", sample(t, "bind1.txt"), bind},
		{"bind 2 is the same key", sample(t, "bind2.txt"), bind},
		{"bind 3 is the same key", sample(t, "bind3.txt"), bind},
		{"a hex id is taken out 1", sample(t, "object1.txt"), "fatal: Not a valid object name"},
		{"a hex id is taken out 2", sample(t, "object2.txt"), "fatal: Not a valid object name"},
		{"another cause, its own key", sample(t, "missing1.txt"), "--- FAIL: TestMissing () sim_test.go: open conf.json: no such file or directory FAIL FAIL sim FAIL"},
		{"durations, line:col, paths, digits", "took 1m2.5s at main.go:12:3 from /tmp/tmp.Ab12Cd34Ef/x.txt pid 4242", "took at main.go from x.txt pid"},
		{"a path from a package dir", "internal/hook/hookon.go:12: bad", "hookon.go: bad"},
		{"a path from home", "open ~/x/y.txt: denied", "open y.txt: denied"},
		{"a path from ..", "cd ../a/b failed", "cd b failed"},
		{"a test name with a subtest keeps its slash", "--- FAIL: TestA/x (0.01s)", "--- FAIL: TestA/x ()"},
		{"two test names do not merge", "--- FAIL: TestB/x", "--- FAIL: TestB/x"},
		{"a package path is no path", "cannot find package a/store", "cannot find package a/store"},
		{"0x goes whole, whatever its digits", "addr 0xdeadbeef", "addr"},
		{"0x of letters and digits", "addr 0xc0ffee12", "addr"},
		{"a bare hex of letters only, short, stays", "a decade", "a decade"},
		{"a bare hex word of 8 letters goes", "id deadbeef", "id"},
		{"a bare hex word with a digit goes", "id 9f8e7d6c", "id"},
		{"a letter-only hex id of 10 goes", "ERROR request failed id=ab12cd34ef", "ERROR request failed id="},
		{"another such id gives the same key", "ERROR request failed id=deadbeefcafe", "ERROR request failed id="},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Similar(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
	if Similar("--- FAIL: TestA/x") == Similar("--- FAIL: TestB/x") {
		t.Error("two test names merged")
	}
	if Similar("cannot find package a/store") == Similar("cannot find package b/store") {
		t.Error("two package paths merged")
	}
}

func TestPick(t *testing.T) {
	found := []Found{{"known/a", 0.71, ""}, {"known/b", 0.9, ""}, {"lesson/c", 0.8, ""}, {"known/a", 0.95, ""}, {"sit/x", 0.99, ""}, {"global/known/g", 0.8, ""},
		{"known/low", 0.69, ""}, {"known/z", 0.8, ""}, {"known/at", 0.7, ""}}
	hooks := []Found{{"hook/on/posttool/r/miss", 0.99, ""}, {"counter/hook/fail/s1/ab", 0.98, ""}, {"global/hook/on/x", 0.97, ""}, {"known/x", 0.8, ""}}
	for _, c := range []struct {
		name string
		in   PickIn
		want []string
	}{
		{"best first, each once, global/ under its bare prefix, ties by key, at most three", PickIn{Found: found, Prefixes: []string{"known/", "lesson/"}, MinScore: 0.7}, []string{"known/a", "known/b", "global/known/g"}},
		{"no prefix: every shelf", PickIn{Found: found, MinScore: 0.85}, []string{"sit/x", "known/a", "known/b"}},
		{"none at or over minscore", PickIn{Found: found, Prefixes: []string{"known/"}, MinScore: 0.96}, nil},
		{"a score equal to minscore passes", PickIn{Found: []Found{{"known/at", 0.7, ""}}, Prefixes: []string{"known/"}, MinScore: 0.7}, []string{"known/at"}},
		{"a cosine 0.7 as the float32 it came as", PickIn{Found: []Found{{"known/x", Score32(0.7), ""}}, MinScore: 0.70}, []string{"known/x"}},
		{"no prefix: no hook note, no counter", PickIn{Found: hooks, MinScore: 0.7, Hooks: "hook/"}, []string{"known/x"}},
		{"a score that is not a number never passes", PickIn{Found: []Found{{"known/n", nan(), ""}}, MinScore: 0}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.Global, c.in.Hooks = "global/", "hook/"
			if got := Pick(c.in); !slices.Equal(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
}

func nan() float64 {
	zero := 0.0
	return zero / zero
}

func TestScore32(t *testing.T) {
	for _, c := range []struct {
		in   float32
		want float64
	}{{0.7, 0.7}, {0.5, 0.5}, {1, 1}, {0, 0}} {
		if got := Score32(c.in); got != c.want {
			t.Errorf("Score32(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestSolvedLineAndToolList(t *testing.T) {
	long := strings.Repeat("é", 150) // 300 bytes: cut to 200 on a character
	for _, c := range []struct {
		name, got, want string
	}{
		{"a head's first line cut to SolvedHead", SolvedLine("known/b", Solution{"rule/1", long + "\nsecond line"}), "SOLVED: known/b -> rule/1: " + strings.Repeat("é", 100)},
		{"a solution with no head ends at its name", SolvedLine("known/b", Solution{"chat:7", ""}), "SOLVED: known/b -> chat:7"},
		{"a short head", SolvedLine("known/a", Solution{"rule/a", " a's "}), "SOLVED: known/a -> rule/a: a's"},
		{"the first head found for a key, its first line", toolList([]Found{{"k/a", 0.9, "one\ntwo"}, {"k/a", 0.8, "other"}, {"k/b", 0.7, ""}}, []string{"k/a", "k/b"}), "k/a: one | k/b"},
		{"a head cut to toolHead", toolList([]Found{{"k/a", 0.9, strings.Repeat("x", 300)}}, []string{"k/a"}), "k/a: " + strings.Repeat("x", toolHead)},
		{"a later head fills an empty first one", toolList([]Found{{"k/a", 0.9, ""}, {"k/a", 0.8, "late"}}, []string{"k/a"}), "k/a: late"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.want {
				t.Errorf("%q, want %q", c.got, c.want)
			}
		})
	}
}

func TestClip(t *testing.T) {
	for _, c := range []struct {
		name string
		s    string
		n    int
		want string
	}{
		{"short", "abc", 10, "abc"},
		{"exact", "abc", 3, "abc"},
		{"ascii cut", "abcdef", 4, "abcd"},
		{"inside a rune goes back to its start", "aéb", 2, "a"},
		{"on a rune", "aéb", 3, "aé"},
		{"zero", "abc", 0, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Clip(c.s, c.n); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}
