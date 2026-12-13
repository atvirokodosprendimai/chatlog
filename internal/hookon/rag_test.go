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
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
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
	if miss := Similar(sample(t, "missing1.txt")); miss != "--- FAIL: TestMissing () sim_test.go: open conf.json: no such file or directory FAIL FAIL sim FAIL" {
		t.Fatalf("another cause, its own key: %q", miss)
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
	found := []Found{{"known/a", 0.71, ""}, {"known/b", 0.9, ""}, {"lesson/c", 0.8, ""}, {"known/a", 0.95, ""}, {"sit/x", 0.99, ""}, {"global/known/g", 0.8, ""},
		{"known/low", 0.69, ""}, {"known/z", 0.8, ""}, {"known/at", 0.7, ""}}
	if got := Pick(found, []string{"known/", "lesson/"}, 0.7, system.Roles{}); !slices.Equal(got, []string{"known/a", "known/b", "global/known/g"}) {
		t.Fatalf("best first, each once, global/ under its bare prefix, ties by key: %v", got)
	}
	if got := Pick(found, nil, 0.85, system.Roles{}); !slices.Equal(got, []string{"sit/x", "known/a", "known/b"}) {
		t.Fatalf("no prefix: every shelf: %v", got)
	}
	if got := Pick(found, []string{"known/"}, 0.96, system.Roles{}); got != nil {
		t.Fatalf("none at or over minscore: %v", got)
	}
	if got := Pick([]Found{{"known/at", 0.7, ""}}, []string{"known/"}, 0.7, system.Roles{}); !slices.Equal(got, []string{"known/at"}) {
		t.Fatalf("a score equal to minscore passes: %v", got)
	}
}

func TestWordScoreIsTheShareOfTheQueryTermsHeld(t *testing.T) {
	for _, c := range []struct {
		q, key, head string
		want         float64
	}{
		{"bash: rv: unbound variable", "lesson/human-sync-rv-unbound-1111", "set -u: 'rv: unbound variable'", 0.75},
		{"RV Unbound", "x/y", "rv unbound", 0.5},
		{"rv unbound rv", "x/rv", "nothing", 0.25},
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
	found := map[string][]Found{"r": {{"known/bind", 0.8, ""}, {"lesson/x", 0.99, ""}, {"known/low", 0.5, ""}}}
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
		{"none found: the miss", ActIn{Hits: m.Hits, Counts: map[string]int64{key: 5}, Found: map[string][]Found{"r": {{"known/low", 0.5, ""}}}},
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
	got := Act(ActIn{Hits: m.Hits, Found: map[string][]Found{"other": {{"known/x", 0.9, ""}}}})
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
	want := "--- FAIL: TestMissing () sim_test.go: open conf.json: no such file or directory FAIL FAIL sim FAIL"
	if len(m.Hits) != 1 || m.Hits[0].Query != want {
		t.Fatalf("query %q, want %q", m.Hits[0].Query, want)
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
	for in, want := range map[string]string{"addr 0xdeadbeef": "addr", "addr 0xc0ffee12": "addr", "id deadbeef": "id", "id 9f8e7d6c": "id", "a decade": "a decade"} {
		if got := Similar(in); got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}

// A minscore that does not read is not kept on the note (the note is off and named; its value stays the default).
func TestABadMinscoreIsNotKept(t *testing.T) {
	n, bad := read(Prefix, "prompt", "r", map[string]string{"action": "rag", "minscore": "1.5"})
	if n.MinScore != DefaultMinScore || len(bad) != 1 {
		t.Fatalf("%v %v", n.MinScore, bad)
	}
	if n, _ := read(Prefix, "prompt", "r", map[string]string{"action": "say x", "minscore": "0.8", "miss": "y"}); n.MinScore != 0 || n.Text != "x" {
		t.Fatalf("a say keeps no minscore and no miss: %+v", n)
	}
}

// An error whose Similar text is empty (only numbers or ids) is keyed and searched by the call's own text: else every
// such error shares the hash of "" and searches with nothing (adversary review).
func TestAnErrorOfOnlyNumbersFallsBackToTheInput(t *testing.T) {
	n := notes(t, "hook/on/posttool/r", "on", "hook/on/posttool/r/key", "similar", "hook/on/posttool/r/action", "rag")
	for _, res := range []string{"12345", "0xdeadbeef 42"} {
		m := Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("go test ./x"), Result: res, Failed: true, Session: "s1", Notes: n})
		if len(m.Hits) != 1 || m.Hits[0].Query != "go test x" || m.Hits[0].KeyText != "go test x" {
			t.Fatalf("error %q: %+v", res, m.Hits)
		}
	}
}

// A query of one or two words is no cause: a note holding them scores under 0.70; a real error's words still pass
// (adversary review: 'Killed', 'permission denied').
func TestWordScoreCountsAtLeastFourTerms(t *testing.T) {
	if got := WordScore("Killed", "known/oom", "Killed by the OOM killer"); got != 0.25 {
		t.Fatalf("Killed: %v", got)
	}
	if got := WordScore("permission denied", "known/perm", "permission denied on /var/run"); got != 0.5 {
		t.Fatalf("permission denied: %v", got)
	}
	// sampled 2026-12-10: ls /tmp/hrA/nope/app.conf
	q := Similar("ls: cannot access '/tmp/hrA/nope/app.conf': No such file or directory")
	if got := WordScore(q, "known/app-conf-missing", "ls cannot access app.conf: no such file or directory, the deploy did not copy it"); got < DefaultMinScore {
		t.Fatalf("%q: %v", q, got)
	}
}

// An id of hex letters only is an id too when it is long: two runs of one cause with such ids give one key.
func TestSimilarTakesALetterOnlyHexIdOfEight(t *testing.T) {
	a, b := Similar("ERROR request failed id=ab12cd34ef"), Similar("ERROR request failed id=deadbeefcafe")
	if a != b || a != "ERROR request failed id=" {
		t.Fatalf("%q %q", a, b)
	}
}

// A cosine comes as float32; widened as is, 0.7 is 0.69999998 and misses a minscore of 0.70.
func TestScore32KeepsTheCosineAsWritten(t *testing.T) {
	if got := Pick([]Found{{"known/x", Score32(0.7), ""}}, nil, 0.70, system.Roles{}); !slices.Equal(got, []string{"known/x"}) {
		t.Fatalf("a cosine 0.7 at minscore 0.70: %v (%v)", got, Score32(0.7))
	}
}

// minscore at its two ends reads; a window on a deny note (a reading note) reads.
func TestParseTakesMinscoreAtItsEndsAndAWindowOnADeny(t *testing.T) {
	for _, v := range []string{"0", "1"} {
		if n := notes(t, "hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag", "hook/on/prompt/r/minscore", v); len(n) != 1 || n[0].MinScore != map[string]float64{"0": 0, "1": 1}[v] {
			t.Fatalf("minscore %s: %+v", v, n)
		}
	}
	d := notes(t, "hook/on/pretool/d", "on", "hook/on/pretool/d/count", "3", "hook/on/pretool/d/window", "1h", "hook/on/pretool/d/action", "deny no")
	if len(d) != 1 || d[0].Window != time.Hour {
		t.Fatalf("window on a deny: %+v", d)
	}
}

// With no prefix (every shelf) a rag never says a hook note or a counter: its own miss text or a counter is no memory
// (Sonnet review); under a prefix the note's author chose the shelf.
func TestPickWithNoPrefixSaysNoHookNoteOrCounter(t *testing.T) {
	found := []Found{{"hook/on/posttool/r/miss", 0.99, ""}, {"counter/hook/fail/s1/ab", 0.98, ""}, {"global/hook/on/x", 0.97, ""}, {"known/x", 0.8, ""}}
	if got := Pick(found, nil, 0.7, system.Roles{}); !slices.Equal(got, []string{"known/x"}) {
		t.Fatalf("%v", got)
	}
}

// A rag with no counter (count 0) says `memory: k1 k2`, not `memory x0: ...`.
func TestARagLineWithNoCountOmitsIt(t *testing.T) {
	n := notes(t, "hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag")
	m := Match(MatchIn{Event: "prompt", Prompt: "rv unbound variable", Notes: n})
	if got := Act(ActIn{Hits: m.Hits, Found: map[string][]Found{"r": {{"known/x", 0.9, ""}}}}).Context; got != "memory: known/x" {
		t.Fatalf("%q", got)
	}
}

// A rag whose links were read says its solved keys first, one SOLVED line per solution (at most MaxSolved, the head's
// first line cut to SolvedHead bytes, none for a name with no head), then the rest marked open; a rag absent from Solved
// says its keys as found (TestARagLineWithNoCountOmitsIt), never open.
func TestARagSaysSolvedThenOpen(t *testing.T) {
	n := notes(t, "hook/on/prompt/r", "on", "hook/on/prompt/r/action", "rag")
	m := Match(MatchIn{Event: "prompt", Prompt: "rv unbound variable", Notes: n})
	long := strings.Repeat("é", 150) // 300 bytes: cut to 200 on a character
	solved := map[string]map[string][]Solution{"r": {"known/b": {{"rule/1", long + "\nsecond line"}, {"chat:7", ""}, {"rule/3", "three"}, {"rule/4", "past the cap"}}}}
	got := Act(ActIn{Hits: m.Hits, Found: map[string][]Found{"r": {{"known/a", 0.9, ""}, {"known/b", 0.95, ""}}}, Solved: solved}).Context
	want := "SOLVED: known/b -> rule/1: " + strings.Repeat("é", 100) + "\nSOLVED: known/b -> chat:7\nSOLVED: known/b -> rule/3: three\nmemory open: known/a"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	solved["r"]["known/a"] = []Solution{{"rule/a", "a's"}}
	if got := Act(ActIn{Hits: m.Hits, Found: map[string][]Found{"r": {{"known/a", 0.9, ""}}}, Solved: solved}).Context; got != "SOLVED: known/a -> rule/a: a's" {
		t.Fatalf("every key solved: no open line, got %q", got)
	}
}

// Similar reads at most MaxSimilar bytes of a text, for the key and the query: two errors alike in their first 64 KB
// are one key, and a huge error costs the regexes no more than that (Sonnet review).
func TestSimilarReadsAtMost64KB(t *testing.T) {
	head := strings.Repeat("panic: boom ", MaxSimilar/12+1)
	n := notes(t, "hook/on/posttool/r", "on", "hook/on/posttool/r/key", "similar", "hook/on/posttool/r/action", "rag")
	key := func(tail string) string {
		return Match(MatchIn{Event: "posttool", Tool: "Bash", Input: bash("x"), Result: head + tail, Failed: true, Session: "s1", Notes: n}).Hits[0].KeyText
	}
	if a, b := key(" tail one"), key(" another tail"); a != b || len(a) > MaxSimilar {
		t.Fatalf("keys differ past %d bytes or too long: %d %d", MaxSimilar, len(a), len(b))
	}
}
