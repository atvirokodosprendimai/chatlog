// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// dateSuffix is a made-up stem suffix: a 4-digit time with an optional letter, or a date.
const dateSuffix = `-(?:[0-9]{4}[a-z]?|[0-9]{4}-[0-9]{2}-[0-9]{2})$`

// fi is a FindIn under made-up roles: three folders of state never linked, the repeat word "again", the date suffix and
// the default superseded word; tweaks change it per row.
func fi(notes []Note, tw ...func(*FindIn)) FindIn {
	in := FindIn{Notes: notes, Never: []string{"now/", "waits/", "todo/"}, Suffix: regexp.MustCompile(dateSuffix), RepeatWord: "again",
		SupersededWord: "SUPERSEDED", GlobalPrefix: "global/", SupersedesPred: "supersedes", PointerMax: 256}
	for _, f := range tw {
		f(&in)
	}
	return in
}

// noRoles is the defaults of an unset role set: no never, no stem suffix, the repeat word "repeats".
func noRoles(in *FindIn) { in.Never, in.Suffix, in.RepeatWord = nil, nil, "repeats" }

func aliases(a ...string) func(*FindIn) { return func(in *FindIn) { in.Aliases = a } }

func linkedPairs(ps ...Pair) func(*FindIn) {
	return func(in *FindIn) {
		in.Linked = map[Pair]bool{}
		for _, p := range ps {
			in.Linked[p] = true
		}
	}
}

func l(s, p, o, rule string) Found { return Found{Link: Link{S: s, P: p, O: o}, Rule: rule} }

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func at(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

func manyFamily() []Note {
	var many []Note
	for i := range familyMax + 1 {
		many = append(many, Note{Key: fmt.Sprintf("known/w-12%02d", i+1), Value: "w", Time: at(i)})
	}
	return many
}

func repeatNotes() []Note {
	notes := []Note{{Key: "lesson/k7", Value: "again 7: lesson/z lesson/y lesson/x lesson/w lesson/v lesson/u lesson/t"}}
	for _, k := range []string{"t", "u", "v", "w", "x", "y", "z"} {
		notes = append(notes, Note{Key: "lesson/" + k, Value: k})
	}
	return notes
}

// One case per rule of docs/kv-linkgen.md, one per never, and one per role knob: each gives exactly these edges.
func TestFind(t *testing.T) {
	type want struct {
		links   []Found
		already int
	}
	for _, c := range []struct {
		name string
		in   FindIn
		want want
	}{
		{"keys, chat ids and commits inside values", fi([]Note{
			{Key: "rule/a", Value: "RULE x -> fact/b, see chat:12 and chatlog@abc1234f; also (rule/a) and lib/none."},
			{Key: "fact/b", Value: "SUPERSEDED by rule/a, fact/b."},
			{Key: "tool/c", Value: "built at webshop@abc1234 and tools@abcdef1, chat:7 chat:7"}}, noRoles, aliases("chatlog", "webshop")),
			want{[]Found{l("rule/a", "decided_by", "chat:12", RuleChat), l("rule/a", "see_also", "chatlog@abc1234f", RuleCommit),
				l("rule/a", "supersedes", "fact/b", RuleNamed), // the pair's see_also gives way to it
				l("tool/c", "decided_by", "chat:7", RuleChat), l("tool/c", "see_also", "webshop@abc1234", RuleCommit)}, 0}},
		{"with no alias known, alias@sha names nothing", fi([]Note{{Key: "rule/a", Value: "webshop@abc1234"}}, noRoles), want{}},
		{"replaces X: the note supersedes X", fi([]Note{{Key: "rule/b2", Value: "a person said; replaces rule/b1"}, {Key: "rule/b1", Value: "old"}}),
			want{[]Found{l("rule/b2", "supersedes", "rule/b1", RuleWording)}, 0}},
		{"superseded by X: X supersedes the note", fi([]Note{{Key: "rule/c1", Value: "old way, superseded by rule/c2"}, {Key: "rule/c2", Value: "new"}}),
			want{[]Found{l("rule/c2", "supersedes", "rule/c1", RuleWording)}, 0}},
		{"the repeat word: the named repeats link each other", fi([]Note{{Key: "lesson/k", Value: "again 3 (lesson/a, lesson/b)"},
			{Key: "lesson/a", Value: "x"}, {Key: "lesson/b", Value: "y"}}),
			want{[]Found{l("lesson/k", "see_also", "lesson/a", RuleNamed), l("lesson/k", "see_also", "lesson/b", RuleNamed),
				l("lesson/a", "see_also", "lesson/b", RuleRepeats)}, 0}},
		{"chat: is where it was decided", fi([]Note{{Key: "rule/d", Value: "a person 01-01 'x' chat:1"}}),
			want{[]Found{l("rule/d", "decided_by", "chat:1", RuleChat)}, 0}},
		{"family: older members to the newest by write time", fi([]Note{{Key: "lesson/cut-1203", Value: "c", Time: at(2)},
			{Key: "lesson/cut-1202", Value: "b", Time: at(1)}, {Key: "lesson/cut", Value: "a", Time: at(0)},
			{Key: "now/x-1201", Value: "s", Time: at(0)}, {Key: "now/x-1202", Value: "s", Time: at(1)}}),
			want{[]Found{l("lesson/cut", "see_also", "lesson/cut-1203", RuleFamily), l("lesson/cut-1202", "see_also", "lesson/cut-1203", RuleFamily)}, 0}},
		{"never an edge to now/", fi([]Note{{Key: "rule/e", Value: "see now/state-1200 and rule/f"}, {Key: "now/state-1200", Value: "s"}, {Key: "rule/f", Value: "f"}}),
			want{[]Found{l("rule/e", "see_also", "rule/f", RuleNamed)}, 0}},
		{"global/X names the global key X", fi([]Note{{Key: "rule/g", Value: "see global/rule/h"}, {Key: "rule/h", Value: "h"}}),
			want{[]Found{l("rule/g", "see_also", "rule/h", RuleNamed)}, 0}},
		{"a pair already linked either way gets nothing", fi([]Note{{Key: "rule/i", Value: "see rule/j"}, {Key: "rule/j", Value: "j"}}, linkedPairs(pairOf("rule/j", "rule/i"))),
			want{nil, 1}},
		{"the strongest edge of a pair wins across notes", fi([]Note{{Key: "rule/m", Value: "see rule/n"}, {Key: "rule/n", Value: "SUPERSEDED by rule/m"}}),
			want{[]Found{l("rule/m", "supersedes", "rule/n", RuleNamed)}, 0}},
		{"a key not among the notes is no target", fi([]Note{{Key: "rule/o", Value: "see rule/nowhere and itself rule/o"}}), want{}},
		{"a self edge is never written", fi([]Note{{Key: "rule/s", Value: "replaces rule/s"}}), want{}},
		{"a negated wording links but supersedes nothing", fi([]Note{{Key: "rule/p1", Value: "no longer supersedes rule/p2"}, {Key: "rule/p2", Value: "x"},
			{Key: "rule/p3", Value: "x; not superseded by rule/p4"}, {Key: "rule/p4", Value: "y"}}),
			want{[]Found{l("rule/p1", "see_also", "rule/p2", RuleNamed), l("rule/p3", "see_also", "rule/p4", RuleNamed)}, 0}},
		{"waits/ and todo/ are no families", fi([]Note{{Key: "waits/x-1201", Value: "a", Time: at(0)}, {Key: "waits/x-1202", Value: "b", Time: at(1)},
			{Key: "todo/y-1201", Value: "a", Time: at(0)}, {Key: "todo/y-1202", Value: "b", Time: at(1)}}), want{}},
		{"a letter suffix and a date suffix join the family", fi([]Note{{Key: "lesson/q-2026-11-21", Value: "c", Time: at(2)},
			{Key: "lesson/q-1130b", Value: "b", Time: at(1)}, {Key: "lesson/q", Value: "a", Time: at(0)}}),
			want{[]Found{l("lesson/q", "see_also", "lesson/q-2026-11-21", RuleFamily), l("lesson/q-1130b", "see_also", "lesson/q-2026-11-21", RuleFamily)}, 0}},
		{"chat: to an already linked pair gets nothing", fi([]Note{{Key: "rule/d", Value: "chat:7"}}, linkedPairs(pairOf("rule/d", "chat:7"))), want{nil, 1}},
		{"a stem of more than familyMax keys is a word, not a family", fi(manyFamily()), want{}},
		{"the repeat word takes the first repeatsMax keys in the order the value names them", fi(repeatNotes(), linkedPairs(
			pairOf("lesson/k7", "lesson/t"), pairOf("lesson/k7", "lesson/u"), pairOf("lesson/k7", "lesson/v"), pairOf("lesson/k7", "lesson/w"),
			pairOf("lesson/k7", "lesson/x"), pairOf("lesson/k7", "lesson/y"), pairOf("lesson/k7", "lesson/z"))),
			want{[]Found{l("lesson/z", "see_also", "lesson/y", RuleRepeats), l("lesson/z", "see_also", "lesson/x", RuleRepeats), l("lesson/z", "see_also", "lesson/w", RuleRepeats),
				l("lesson/z", "see_also", "lesson/v", RuleRepeats), l("lesson/z", "see_also", "lesson/u", RuleRepeats), l("lesson/y", "see_also", "lesson/x", RuleRepeats),
				l("lesson/y", "see_also", "lesson/w", RuleRepeats), l("lesson/y", "see_also", "lesson/v", RuleRepeats), l("lesson/y", "see_also", "lesson/u", RuleRepeats),
				l("lesson/x", "see_also", "lesson/w", RuleRepeats), l("lesson/x", "see_also", "lesson/v", RuleRepeats), l("lesson/x", "see_also", "lesson/u", RuleRepeats),
				l("lesson/w", "see_also", "lesson/v", RuleRepeats), l("lesson/w", "see_also", "lesson/u", RuleRepeats), l("lesson/v", "see_also", "lesson/u", RuleRepeats)}, 7}},
		{"the default repeat word", fi([]Note{{Key: "zone/k", Value: "repeats: memo/a memo/b"}, {Key: "memo/a", Value: "x"}, {Key: "memo/b", Value: "y"}}, noRoles),
			want{[]Found{l("zone/k", "see_also", "memo/a", RuleNamed), l("zone/k", "see_also", "memo/b", RuleNamed), l("memo/a", "see_also", "memo/b", RuleRepeats)}, 0}},
		{"the repeat word empty: the rule is off", fi([]Note{{Key: "zone/k", Value: "again: memo/a memo/b"}, {Key: "memo/a", Value: "x"}, {Key: "memo/b", Value: "y"}},
			func(in *FindIn) { in.RepeatWord = "" }),
			want{[]Found{l("zone/k", "see_also", "memo/a", RuleNamed), l("zone/k", "see_also", "memo/b", RuleNamed)}, 0}},
		{"no stem suffix: no family", fi([]Note{{Key: "memo/x-v1", Value: "a", Time: at(0)}, {Key: "memo/x-v2", Value: "b", Time: at(1)}}, noRoles), want{}},
		{"a made-up stem suffix makes a family", fi([]Note{{Key: "memo/x-v1", Value: "a", Time: at(0)}, {Key: "memo/x-v2", Value: "b", Time: at(1)}},
			func(in *FindIn) { in.Suffix = regexp.MustCompile(`-v[0-9]+$`) }),
			want{[]Found{l("memo/x-v1", "see_also", "memo/x-v2", RuleFamily)}, 0}},
		{"a never folder makes no family", fi([]Note{{Key: "memo/x-v1", Value: "a", Time: at(0)}, {Key: "memo/x-v2", Value: "b", Time: at(1)}},
			func(in *FindIn) { in.Suffix, in.Never = regexp.MustCompile(`-v[0-9]+$`), []string{"memo/"} }), want{}},
		{"a made-up superseded word", fi([]Note{{Key: "zone/a", Value: "OLD, see memo/b"}, {Key: "memo/b", Value: "b"}}, func(in *FindIn) { in.SupersededWord = "OLD" }),
			want{[]Found{l("memo/b", "supersedes", "zone/a", RuleNamed)}, 0}},
		{"the superseded word empty: a leading SUPERSEDED is plain text", fi([]Note{{Key: "zone/a", Value: "SUPERSEDED, see memo/b"}, {Key: "memo/b", Value: "b"}},
			func(in *FindIn) { in.SupersededWord = "" }),
			want{[]Found{l("zone/a", "see_also", "memo/b", RuleNamed)}, 0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Find(c.in)
			if !slices.Equal(got.Links, c.want.links) || got.Already != c.want.already {
				t.Fatalf("got %v (already %d)\nwant %v (already %d)", got.Links, got.Already, c.want.links, c.want.already)
			}
		})
	}
}

// The counts Find keeps beside the edges: the keys, each predicate, each rule.
func TestFindCounts(t *testing.T) {
	long := "https://example.com/" + strings.Repeat("x", 250)
	type counts struct {
		Keys, Links, Supersedes, DecidedBy, SeeAlso int
		ByRule                                      map[string]int
	}
	for _, c := range []struct {
		name string
		in   FindIn
		want counts
	}{
		{"keys, chat ids and commits", fi([]Note{
			{Key: "rule/a", Value: "RULE x -> fact/b, see chat:12 and chatlog@abc1234f; also (rule/a) and lib/none."},
			{Key: "fact/b", Value: "SUPERSEDED by rule/a, fact/b."},
			{Key: "tool/c", Value: "built at webshop@abc1234 and tools@abcdef1, chat:7 chat:7"}}, noRoles, aliases("chatlog", "webshop")),
			counts{3, 5, 1, 2, 2, map[string]int{RuleChat: 2, RuleCommit: 2, RuleNamed: 1}}},
		{"the repeat class", fi(repeatNotes()), counts{8, 22, 0, 0, 22, map[string]int{RuleRepeats: 15, RuleNamed: 7}}},
		{"file lines and URLs: a path.ext:N and an http(s) URL each give (k see_also it)", fi([]Note{
			{Key: "rule/a", Value: "at ~/tools/example.sh:104 and internal/store/kv.go:32-34, see https://os.example.dev/releases/a.md:5)."},
			{Key: "tool/b", Value: "addr 10.73.188.66:8090 at 12:18, v0.0.31:2, chat:7; file:docs/x.md:3, git:eng@abc1234:kernel/q.go:9; " + long},
			{Key: "fact/c", Value: "(https://gist.example/x?y=1&z=2), projd/README.md:12."}}, noRoles),
			counts{3, 7, 0, 1, 6, map[string]int{RuleFile: 4, RuleURL: 2, RuleChat: 1}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := Find(c.in)
			got := counts{f.Keys, len(f.Links), f.Supersedes, f.DecidedBy, f.SeeAlso, f.ByRule}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

// R7 file and R8 url: a file inside a URL is the URL's, an IP:port, a time and a version are no files, a pointer over
// the bound is skipped; file:path:N reads as path:N, a repo's git:alias@sha:path:N is left to the commit rule; what
// pointers does not take: a sentence's closing bracket and punctuation (a URL's own bracket stays), a bare scheme,
// brackets and braces around a URL, an address's host:port, the tail of a Windows path.
func TestPointers(t *testing.T) {
	type out struct{ files, urls []string }
	over := "https://x.dev/" + strings.Repeat("a", 256-len("https://x.dev/"))
	for _, c := range []struct {
		name string
		in   string
		want out
	}{
		{"a URL keeps its own bracket", "see https://en.wikipedia.org/wiki/Foo_(bar).", out{nil, []string{"https://en.wikipedia.org/wiki/Foo_(bar)"}}},
		{"a sentence's bracket is dropped", "(see https://x.dev/a), then", out{nil, []string{"https://x.dev/a"}}},
		{"a bare scheme is no URL", "see https://. or https://)", out{}},
		{"brackets and braces around URLs", "[https://a.dev/b] {https://a.dev/c}|x", out{nil, []string{"https://a.dev/b", "https://a.dev/c"}}},
		{"a host:port and a Windows path are no files", "mail bob@b.co:5 or C:\\src\\kv.go:32", out{}},
		{"a file once, a range too", "a.md:1 a.md:1, b.yml:2-3", out{[]string{"a.md:1", "b.yml:2-3"}, nil}},
		{"a pointer over the bound is skipped", over + " and https://y.dev/" + strings.Repeat("b", 257-len("https://y.dev/")), out{nil, []string{over}}},
		{"a comma list of URLs is several", "http://a.dev,https://b.dev/x, http://c.dev", out{nil, []string{"http://a.dev", "https://b.dev/x", "http://c.dev"}}},
		{"a file inside a URL is the URL's", "https://x.dev/a.md:5 and b.md:6", out{[]string{"b.md:6"}, []string{"https://x.dev/a.md:5"}}},
		{"an IP:port, a time and a version are no files", "10.73.188.66:8090 at 12:18, v0.0.31:2", out{}},
		{"file:path:N names path:N, a git pointer is left to the commit rule", "file:docs/x.md:3, git:eng@abc1234:kernel/q.go:9", out{[]string{"docs/x.md:3"}, nil}},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, urls := pointers(c.in, 256)
			if got := (out{files, urls}); !slices.Equal(got.files, c.want.files) || !slices.Equal(got.urls, c.want.urls) {
				t.Fatalf("files %q urls %q, want %q %q", files, urls, c.want.files, c.want.urls)
			}
		})
	}
}

func TestNewPair(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PairIn
		want PairOut
	}{
		{"in order", PairIn{"rule/a", "rule/b"}, PairOut{Pair{"rule/a", "rule/b"}}},
		{"reversed", PairIn{"rule/b", "rule/a"}, PairOut{Pair{"rule/a", "rule/b"}}},
		{"a pointer sorts before a key", PairIn{"rule/a", "chat:1"}, PairOut{Pair{"chat:1", "rule/a"}}},
		{"the same key", PairIn{"rule/a", "rule/a"}, PairOut{Pair{"rule/a", "rule/a"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := NewPair(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestNeighbours(t *testing.T) {
	for _, c := range []struct {
		name string
		in   EdgesIn
		want NeighboursOut
	}{
		{"out and in edges", EdgesIn{Keys: []string{"rule/a"},
			Out: map[string][]Edge{"rule/a": {{P: "see_also", O: "rule/b"}, {P: "x", O: "chat:1"}}},
			In:  map[string][]Edge{"rule/a": {{S: "rule/c", P: "p"}}}},
			NeighboursOut{map[string][]string{"rule/a": {"rule/b", "chat:1", "rule/c"}}}},
		{"an edge into another project's key names the key with @project", EdgesIn{Keys: []string{"rule/a"},
			Out: map[string][]Edge{"rule/a": {{P: "see_also", O: "rule/b", OProject: "q"}}}},
			NeighboursOut{map[string][]string{"rule/a": {"rule/b@q"}}}},
		{"a key with no edges is not named", EdgesIn{Keys: []string{"rule/a", "rule/z"}, In: map[string][]Edge{"rule/a": {{S: "rule/c"}}}},
			NeighboursOut{map[string][]string{"rule/a": {"rule/c"}}}},
		{"no keys", EdgesIn{}, NeighboursOut{map[string][]string{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Neighbours(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestLinked(t *testing.T) {
	for _, c := range []struct {
		name string
		in   LinkedIn
		want LinkedOut
	}{
		{"a pair whatever the direction", LinkedIn{map[string][]string{"rule/a": {"rule/b", "chat:1"}, "rule/b": {"rule/a"}}},
			LinkedOut{map[Pair]bool{{"rule/a", "rule/b"}: true, {"chat:1", "rule/a"}: true}}},
		{"none", LinkedIn{}, LinkedOut{map[Pair]bool{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Linked(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestReport(t *testing.T) {
	type view struct {
		lines      int
		head, tail string
	}
	var many []Found
	for i := range 21 {
		many = append(many, l(fmt.Sprintf("fact/n%02d", i), "see_also", fmt.Sprintf("a.md:%d", i+1), RuleFile))
	}
	two := FindOut{Keys: 2, Links: []Found{l("rule/a", "supersedes", "fact/b", RuleNamed), l("fact/b", "decided_by", "chat:5", RuleChat)}, Supersedes: 1, DecidedBy: 1,
		ByRule: map[string]int{RuleNamed: 1, RuleChat: 1}}
	twentyOne := FindOut{Keys: 21, Links: many, SeeAlso: 21, ByRule: map[string]int{RuleFile: 21}}
	for _, c := range []struct {
		name string
		in   ReportIn
		want view
	}{
		{"not dry: the counts and a line per rule", ReportIn{Found: two},
			view{9, "keys 2, edges found 2 (supersedes 1, decided_by 1, see_also 0), already linked 0", "rule url: 0"}},
		{"dry: the edges follow", ReportIn{Found: two, Dry: true},
			view{11, "keys 2, edges found 2 (supersedes 1, decided_by 1, see_also 0), already linked 0", "fact/b\tdecided_by\tchat:5\tchat"}},
		{"dry shows the first 20 edges", ReportIn{Found: twentyOne, Dry: true},
			view{1 + 8 + 20, "keys 21, edges found 21 (supersedes 0, decided_by 0, see_also 21), already linked 0", "fact/n19\tsee_also\ta.md:20\tfile"}},
		{"dry with All shows every edge", ReportIn{Found: twentyOne, Dry: true, All: true},
			view{1 + 8 + 21, "keys 21, edges found 21 (supersedes 0, decided_by 0, see_also 21), already linked 0", "fact/n20\tsee_also\ta.md:21\tfile"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			lines := strings.Split(strings.TrimSuffix(Report(c.in).Text, "\n"), "\n")
			if got := (view{len(lines), lines[0], lines[len(lines)-1]}); got != c.want {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}
