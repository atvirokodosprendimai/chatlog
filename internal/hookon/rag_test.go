// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hookon

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func sample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "similar", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The samples are real: the same failing go test run 3 times, each in its own mktemp TMPDIR (a unix socket path past
// the kernel's 108 bytes), another test of the same file failing for another cause, and git asked twice for an object
// that does not exist (2026-12-10, /tmp/hrA/sim).
func TestSimilarGivesOneKeyPerCause(t *testing.T) {
	bind := Similar(sample(t, "bind1.txt"))
	want := "--- FAIL: TestBind () sim_test.go: listen unix " + strings.Repeat("s", 60) + ".sock: bind: invalid argument FAIL FAIL sim FAIL"
	if bind != want {
		t.Fatalf("Similar:\n%q\nwant\n%q", bind, want)
	}
	for _, f := range []string{"bind2.txt", "bind3.txt"} {
		if got := Similar(sample(t, f)); got != bind {
			t.Fatalf("%s: %q, want the key of bind1 %q", f, got, bind)
		}
	}
	obj := Similar(sample(t, "object1.txt"))
	if obj != "fatal: Not a valid object name" || Similar(sample(t, "object2.txt")) != obj {
		t.Fatalf("a hex id is taken out: %q %q", obj, Similar(sample(t, "object2.txt")))
	}
	if miss := Similar(sample(t, "missing1.txt")); miss == bind || miss == obj {
		t.Fatalf("another cause, the same key: %q", miss)
	}
	if got := Similar("took 1m2.5s at main.go:12:3 from /tmp/tmp.Ab12Cd34Ef/x.txt pid 4242"); got != "took at main.go from x.txt pid" {
		t.Fatalf("durations, line:col, paths, digits: %q", got)
	}
}

func TestParseReadsRagMinscoreMissAndSimilar(t *testing.T) {
	got := Parse(ParseIn{KVs: kvs("hook/on/posttool/rag", "on", "hook/on/posttool/rag/key", "similar", "hook/on/posttool/rag/count", "4",
		"hook/on/posttool/rag/action", "rag known/ lesson/", "hook/on/posttool/rag/minscore", "0.9", "hook/on/posttool/rag/miss", " none x{count} ",
		"hook/on/prompt/all", "on", "hook/on/prompt/all/action", "rag")})
	if len(got.Bad) != 0 || len(got.Notes) != 2 {
		t.Fatalf("%+v", got)
	}
	r, all := got.Notes[0], got.Notes[1]
	if r.Action != "rag" || !slices.Equal(r.Rag, []string{"known/", "lesson/"}) || r.MinScore != 0.9 || r.Text != "none x{count}" || r.Key != "similar" || r.Count != 4 {
		t.Fatalf("%+v", r)
	}
	if all.Action != "rag" || all.Rag != nil || all.MinScore != DefaultMinScore || all.Text != "" {
		t.Fatalf("defaults: %+v", all)
	}
	for _, c := range []struct {
		name string
		kvs  []string
		bad  string
	}{
		{"a prefix without its slash", []string{"hook/on/prompt/r/action", "rag known"}, "hook/on/prompt/r/action"},
		{"a prefix with an empty segment", []string{"hook/on/prompt/r/action", "rag known//"}, "hook/on/prompt/r/action"},
		{"a prefix deeper than a key", []string{"hook/on/prompt/r/action", "rag a/b/c/d/e/f/"}, "hook/on/prompt/r/action"},
		{"minscore over 1", []string{"hook/on/prompt/r/action", "rag", "hook/on/prompt/r/minscore", "1.5"}, "hook/on/prompt/r/minscore"},
		{"minscore below 0", []string{"hook/on/prompt/r/action", "rag", "hook/on/prompt/r/minscore", "-0.1"}, "hook/on/prompt/r/minscore"},
		{"minscore NaN", []string{"hook/on/prompt/r/action", "rag", "hook/on/prompt/r/minscore", "NaN"}, "hook/on/prompt/r/minscore"},
		{"minscore a word", []string{"hook/on/prompt/r/action", "rag", "hook/on/prompt/r/minscore", "high"}, "hook/on/prompt/r/minscore"},
		{"miss on a say note", []string{"hook/on/prompt/r/action", "say x", "hook/on/prompt/r/miss", "y"}, "hook/on/prompt/r/miss"},
		{"minscore on a say note", []string{"hook/on/prompt/r/action", "say x", "hook/on/prompt/r/minscore", "0.8"}, "hook/on/prompt/r/minscore"},
		{"an empty miss", []string{"hook/on/prompt/r/action", "rag", "hook/on/prompt/r/miss", " "}, "hook/on/prompt/r/miss"},
		{"key a word", []string{"hook/on/prompt/r/action", "rag", "hook/on/prompt/r/key", "alike"}, "hook/on/prompt/r/key"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Parse(ParseIn{KVs: kvs(append([]string{"hook/on/prompt/r", "on"}, c.kvs...)...)})
			if len(p.Notes) != 0 || !slices.Equal(p.Bad, []string{c.bad}) {
				t.Fatalf("on %v bad %v, want bad %s", names(p.Notes), p.Bad, c.bad)
			}
		})
	}
}

func TestPickKeepsAtMostThreeKeysAtOrOverMinscore(t *testing.T) {
	found := []Found{{"known/a", 0.71}, {"known/b", 0.9}, {"lesson/c", 0.8}, {"known/a", 0.95}, {"sit/x", 0.99}, {"global/known/g", 0.8},
		{"known/low", 0.69}, {"known/z", 0.8}, {"known/at", 0.7}}
	if got := Pick(found, []string{"known/", "lesson/"}, 0.7); !slices.Equal(got, []string{"known/a", "known/b", "global/known/g"}) {
		t.Fatalf("best first, each once, global/ under its bare prefix, ties by key: %v", got)
	}
	if got := Pick(found, nil, 0.85); !slices.Equal(got, []string{"sit/x", "known/a", "known/b"}) {
		t.Fatalf("no prefix: every shelf: %v", got)
	}
	if got := Pick(found, []string{"known/"}, 0.96); got != nil {
		t.Fatalf("none at or over minscore: %v", got)
	}
	if got := Pick([]Found{{"known/at", 0.7}}, []string{"known/"}, 0.7); !slices.Equal(got, []string{"known/at"}) {
		t.Fatalf("a score equal to minscore passes: %v", got)
	}
}

func TestWordScoreIsTheShareOfTheQueryTermsHeld(t *testing.T) {
	for _, c := range []struct {
		q, key, head string
		want         float64
	}{
		{"bash: rv: unbound variable", "lesson/human-sync-rv-unbound-1111", "set -u: 'rv: unbound variable'", 0.75},
		{"RV Unbound", "x/y", "rv unbound", 1},
		{"rv unbound rv", "x/rv", "nothing", 0.5},
		{"!!", "x/y", "z", 0},
		{"exit", "x/y", "nothing", 0},
	} {
		if got := WordScore(c.q, c.key, c.head); got != c.want {
			t.Fatalf("%q over %q %q: %v, want %v", c.q, c.key, c.head, got, c.want)
		}
	}
}

func TestActRagSaysTheKeysOrTheMissOrNothing(t *testing.T) {
	rag := notes(t, "hook/on/posttool/r", "on", "hook/on/posttool/r/err", "yes", "hook/on/posttool/r/key", "similar", "hook/on/posttool/r/count", "4",
		"hook/on/posttool/r/action", "rag known/", "hook/on/posttool/r/miss", "you keep failing here ({count} times)")
	quiet := notes(t, "hook/on/posttool/r", "on", "hook/on/posttool/r/err", "yes", "hook/on/posttool/r/key", "similar", "hook/on/posttool/r/action", "rag known/")
	errText := sample(t, "bind1.txt")
	m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./sim"), Result: errText, Failed: true, Session: "s1", Notes: rag})
	if len(m.Hits) != 1 || m.Hits[0].Query != Similar(errText) || m.Hits[0].KeyText != Similar(errText) {
		t.Fatalf("the query is the error, the key its similar text: %+v", m.Hits)
	}
	key := "counter/hook/r/s1/" + sha16(Similar(errText))
	if !slices.Equal(m.Keys, []string{key}) {
		t.Fatalf("keys %v", m.Keys)
	}
	h := sha16(Similar(errText))
	found := map[string][]Found{"r": {{"known/bind", 0.8}, {"lesson/x", 0.99}, {"known/low", 0.5}}}
	for _, c := range []struct {
		name    string
		in      ActIn
		context string
		fired   []Fired
		found   map[string]int
	}{
		{"below the count: nothing, no search used", ActIn{Hits: m.Hits, Counts: map[string]int64{key: 3}, Found: found}, "", nil, nil},
		{"keys found: one line", ActIn{Hits: m.Hits, Counts: map[string]int64{key: 4}, Found: found}, "memory x4: known/bind",
			[]Fired{{"posttool", "r", "rag", h, 4}}, map[string]int{"r": 1}},
		{"none found: the miss", ActIn{Hits: m.Hits, Counts: map[string]int64{key: 5}, Found: map[string][]Found{"r": {{"known/low", 0.5}}}},
			"you keep failing here (5 times)", []Fired{{"posttool", "r", "miss", h, 5}}, map[string]int{"r": 0}},
		{"none found, no miss: nothing said, the row still kept", ActIn{Hits: Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("x"), Result: errText, Failed: true, Session: "s1", Notes: quiet}).Hits,
			Found: map[string][]Found{"r": nil}}, "", []Fired{{"posttool", "r", "rag", h, 0}}, map[string]int{"r": 0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Act(c.in)
			if got.Context != c.context || !reflect.DeepEqual(got.Fired, c.fired) || !reflect.DeepEqual(got.Found, c.found) {
				t.Fatalf("context %q fired %+v found %v\nwant %q %+v %v", got.Context, got.Fired, got.Found, c.context, c.fired, c.found)
			}
		})
	}
	ok := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go  test ./sim"), Result: "PASS", Session: "s1",
		Notes: notes(t, "hook/on/posttool/q", "on", "hook/on/posttool/q/key", "similar", "hook/on/posttool/q/action", "rag")})
	if len(ok.Hits) != 1 || ok.Hits[0].Query != "go test sim" || ok.Hits[0].KeyText != "go test sim" {
		t.Fatalf("no failure: the query is the matched text: %+v", ok.Hits)
	}
	long := strings.Repeat("é", MaxQuery)
	if q := Match(MatchIn{Event: "prompt", Prompt: long, Session: "s1", Notes: notes(t, "hook/on/prompt/q", "on", "hook/on/prompt/q/action", "rag")}).Hits[0].Query; len(q) != MaxQuery || !strings.HasPrefix(long, q) {
		t.Fatalf("the query is cut to %d bytes on a rune: %d", MaxQuery, len(q))
	}
}

// A rag none of whose searches answered (no Found entry under its name) says neither keys nor its miss and keeps no
// row: "no memory holds this error" would be said of a memory never read.
func TestActRagWithNoSearchSaysNothing(t *testing.T) {
	n := notes(t, "hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag known/", "hook/on/prompt/r/miss", "nothing in memory")
	m := Match(MatchIn{Event: "prompt", Prompt: "rv unbound", Session: "s1", Notes: n})
	got := Act(ActIn{Hits: m.Hits, Found: map[string][]Found{"other": {{"known/x", 0.9}}}})
	if got.Context != "" || got.Fired != nil || got.Found != nil {
		t.Fatalf("not searched: %+v", got)
	}
	if got := Act(ActIn{Hits: m.Hits, Found: map[string][]Found{"r": nil}}); got.Context != "nothing in memory" {
		t.Fatalf("searched, nothing found: the miss: %+v", got)
	}
}

// A rag prefix under global/ is refused: the notes are read project over global and a global key counts under its bare
// prefix already; `global/` itself would read as "every key", and `global/known/` would take a project's known/ key.
func TestParseRefusesAGlobalRagPrefix(t *testing.T) {
	for _, words := range []string{"rag global/", "rag known/ global/known/"} {
		p := Parse(ParseIn{KVs: kvs("hook/on/prompt/r", "on", "hook/on/prompt/r/action", words)})
		if len(p.Notes) != 0 || !slices.Equal(p.Bad, []string{"hook/on/prompt/r/action"}) {
			t.Fatalf("%q: on %v bad %v", words, names(p.Notes), p.Bad)
		}
	}
}

// The query a rag searches with is the similar text: a mktemp name or a line number is no term a note can hold, and
// would lower every note's WordScore (review finding 3).
func TestRagQueryIsTheSimilarText(t *testing.T) {
	n := notes(t, "hook/on/posttool/r", "on", "hook/on/posttool/r/action", "rag")
	errText := sample(t, "missing1.txt")
	m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./sim"), Result: errText, Failed: true, Session: "s1", Notes: n})
	if len(m.Hits) != 1 || m.Hits[0].Query != Similar(errText) || strings.Contains(m.Hits[0].Query, "td.") {
		t.Fatalf("query %q, want %q", m.Hits[0].Query, Similar(errText))
	}
}

// A failure with an empty error text is counted and searched by the call's own text: else every such failure of the
// session shares one counter and searches with nothing (review finding 4).
func TestAnEmptyErrorFallsBackToTheInput(t *testing.T) {
	n := notes(t, "hook/on/posttool/r", "on", "hook/on/posttool/r/key", "similar", "hook/on/posttool/r/action", "rag")
	for _, res := range []string{"", " \n "} {
		m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./x"), Result: res, Failed: true, Session: "s1", Notes: n})
		if len(m.Hits) != 1 || m.Hits[0].Query != "go test x" || m.Hits[0].KeyText != "go test x" {
			t.Fatalf("error %q: %+v", res, m.Hits)
		}
	}
}

// A path is a word that starts with /, ./, ../ or ~/, or dirs then a file with an extension; a test name with a
// subtest or a package path is no path: two of them must not merge (review finding 5).
func TestSimilarKeepsTestNamesAndPackagePaths(t *testing.T) {
	for _, c := range [][2]string{{"--- FAIL: TestA/x", "--- FAIL: TestB/x"}, {"cannot find package a/store", "cannot find package b/store"}} {
		if Similar(c[0]) == Similar(c[1]) {
			t.Fatalf("merged: %q %q -> %q", c[0], c[1], Similar(c[0]))
		}
	}
	for in, want := range map[string]string{
		"internal/hook/hookon.go:12: bad": "hookon.go: bad",
		"open ~/x/y.txt: denied":          "open y.txt: denied",
		"cd ../a/b failed":                "cd b failed",
		"--- FAIL: TestA/x (0.01s)":       "--- FAIL: TestA/x ()",
	} {
		if got := Similar(in); got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}

// A hex number written with 0x goes whole, whatever its digits; a bare hex word goes only when it holds a digit
// (review finding 6).
func TestSimilarTakesAHexWithItsPrefixWhole(t *testing.T) {
	for in, want := range map[string]string{"addr 0xdeadbeef": "addr", "addr 0xc0ffee12": "addr", "id deadbeef": "id deadbeef", "id 9f8e7d6c": "id"} {
		if got := Similar(in); got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}

// A minscore that does not read is not kept on the note (the note is off and named; its value stays the default).
func TestABadMinscoreIsNotKept(t *testing.T) {
	n, bad := read("prompt", "r", map[string]string{"action": "rag", "minscore": "1.5"})
	if n.MinScore != DefaultMinScore || len(bad) != 1 {
		t.Fatalf("%v %v", n.MinScore, bad)
	}
	if n, _ := read("prompt", "r", map[string]string{"action": "say x", "minscore": "0.8", "miss": "y"}); n.MinScore != 0 || n.Text != "x" {
		t.Fatalf("a say keeps no minscore and no miss: %+v", n)
	}
}
