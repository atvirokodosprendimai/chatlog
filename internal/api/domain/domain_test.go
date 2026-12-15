// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestShape(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ShapeIn
		want ShapeOut
	}{
		{"nothing asked: the plain array", ShapeIn{}, ShapeOut{ShapePlain}},
		{"follow 1 is still plain", ShapeIn{Follow: 1}, ShapeOut{ShapePlain}},
		{"follow 2 walks", ShapeIn{Follow: 2}, ShapeOut{ShapeWalk}},
		{"a walk beats a limit and sums", ShapeIn{Follow: 3, Limit: 5, Sums: true}, ShapeOut{ShapeWalk}},
		{"a limit pages", ShapeIn{Limit: 5}, ShapeOut{ShapePage}},
		{"a negative limit pages too (the read refuses it)", ShapeIn{Limit: -1}, ShapeOut{ShapePage}},
		{"a page beats sums", ShapeIn{Limit: 1, Sums: true}, ShapeOut{ShapePage}},
		{"sums alone", ShapeIn{Sums: true}, ShapeOut{ShapeSums}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Shape(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestReadsWith(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ReadsWithIn
		want RefusalOut
	}{
		{"the shape it reads", ReadsWithIn{Want: ShapePlain}, RefusalOut{}},
		{"a walk read as a page", ReadsWithIn{Want: ShapePage, Shape: ShapeIn{Follow: 2}},
			RefusalOut{"follow 2 answers {keys, reached}: read it with KVReadWalk"}},
		{"a page read as plain", ReadsWithIn{Want: ShapePlain, Shape: ShapeIn{Limit: 7}},
			RefusalOut{"limit 7 answers {keys, truncated, total}: read it with KVReadPage"}},
		{"sums read as plain", ReadsWithIn{Want: ShapePlain, Shape: ShapeIn{Sums: true}},
			RefusalOut{"sums answers {keys, sums}: read it with KVReadSums"}},
		{"plain read as a page", ReadsWithIn{Want: ShapePage},
			RefusalOut{"no limit answers the plain array: read it with KVRead"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ReadsWith(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestCheckFollow(t *testing.T) {
	refused := func(got string) RefusalOut {
		return RefusalOut{"follow is a depth 0..4 (2 recommended), got " + got +
			": 0 no edges, 1 each key's edges, 2 or more also walks the links that far and returns each key met with its head"}
	}
	for _, c := range []struct {
		name string
		in   FollowIn
		want RefusalOut
	}{
		{"zero", FollowIn{Follow: 0, Max: 4, Recommended: 2}, RefusalOut{}},
		{"the deepest", FollowIn{Follow: 4, Max: 4, Recommended: 2}, RefusalOut{}},
		{"past the deepest", FollowIn{Follow: 5, Max: 4, Recommended: 2}, refused("5")},
		{"negative", FollowIn{Follow: -1, Max: 4, Recommended: 2}, refused("-1")},
		{"not whole", FollowIn{Follow: 1.5, Max: 4, Recommended: 2}, refused("1.5")},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CheckFollow(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestCheckRead(t *testing.T) {
	base := CheckReadIn{MaxFollow: 4, RecommendedFollow: 2, RankLimit: 20}
	with := func(f func(*CheckReadIn)) CheckReadIn {
		in := base
		f(&in)
		return in
	}
	for _, c := range []struct {
		name string
		in   CheckReadIn
		want RefusalOut
	}{
		{"an empty request agrees", base, RefusalOut{}},
		{"a walk ranked by a context", with(func(i *CheckReadIn) { i.Follow, i.Context, i.Rerank, i.Limit = 2, "q", true, 5 }), RefusalOut{}},
		{"a follow out of range comes first", with(func(i *CheckReadIn) { i.Follow, i.Rerank, i.Stale = 9, true, 7 }),
			CheckFollow(FollowIn{Follow: 9, Max: 4, Recommended: 2})},
		{"rerank without a context", with(func(i *CheckReadIn) { i.Rerank = true }),
			RefusalOut{"rerank orders keys by a context: give context too (limit alone needs none: it caps the plain answer)"}},
		{"a context without a walk", with(func(i *CheckReadIn) { i.Context, i.Follow = "q", 1 }),
			RefusalOut{"context ranks the keys a walk reached: give follow 2 or more (2 recommended)"}},
		{"a negative limit", with(func(i *CheckReadIn) { i.Limit = -1 }),
			RefusalOut{"limit is 1 or more (with context: default 20 ranked keys; without: leave it out to read every key)"}},
		{"linked_to_project alone", with(func(i *CheckReadIn) { i.LinkedToProject = "p" }),
			RefusalOut{"linked_to_project names the project of linked_to: give linked_to too"}},
		{"linked_to_project with linked_to", with(func(i *CheckReadIn) { i.LinkedToProject, i.LinkedTo = "p", "o" }), RefusalOut{}},
		{"stale 1", with(func(i *CheckReadIn) { i.Stale = 1 }), RefusalOut{}},
		{"stale 2", with(func(i *CheckReadIn) { i.Stale = 2 }), RefusalOut{"stale is 0 or 1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CheckRead(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestDeltas(t *testing.T) {
	const max = 1000000000
	n := func(kv ...string) map[string]json.Number {
		m := map[string]json.Number{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = json.Number(kv[i+1])
		}
		return m
	}
	plain := func(v string) DeltasIn { return DeltasIn{Inc: n("c/a", v), Max: max} }
	refused := func(side, k, got string) DeltasOut {
		return DeltasOut{Refusal: side + "." + k + `: N is a whole number from 1 to 1000000000, got "` + got + `"`}
	}
	for _, c := range []struct {
		name string
		in   DeltasIn
		want DeltasOut
	}{
		{"both empty: nil", DeltasIn{Max: max}, DeltasOut{}},
		{"inc and dec, dec negated", DeltasIn{Inc: n("c/a", "5"), Dec: n("c/b", "1000000000"), Max: max},
			DeltasOut{Deltas: map[string]int64{"c/a": 5, "c/b": -1000000000}}},
		{"plus sign", plain("+5"), refused("inc", "c/a", "+5")},
		{"leading zeros", plain("007"), refused("inc", "c/a", "007")},
		{"negative zero", plain("-0"), refused("inc", "c/a", "-0")},
		{"a fraction", plain("1.0"), refused("inc", "c/a", "1.0")},
		{"an exponent", plain("1e3"), refused("inc", "c/a", "1e3")},
		{"a leading space", plain(" 5"), refused("inc", "c/a", " 5")},
		{"empty", plain(""), refused("inc", "c/a", "")},
		{"zero", plain("0"), refused("inc", "c/a", "0")},
		{"over the bound", plain("1000000001"), refused("inc", "c/a", "1000000001")},
		{"dec is judged too", DeltasIn{Dec: n("c/a", "-1"), Max: max}, refused("dec", "c/a", "-1")},
		{"a key in both", DeltasIn{Inc: n("k", "1"), Dec: n("k", "1"), Max: max},
			DeltasOut{Refusal: `key "k" is in both inc and dec: nothing written`}},
		{"the first bad key by name order", DeltasIn{Inc: n("b", "x", "a", "y"), Max: max}, refused("inc", "a", "y")},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Deltas(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestLooksLikeGuard(t *testing.T) {
	for _, c := range []struct {
		name string
		in   GuardIn
		want GuardOut
	}{
		{"if-absent", GuardIn{"if-absent"}, GuardOut{true}},
		{"IfValue", GuardIn{"IfValue"}, GuardOut{true}},
		{"if value with a space", GuardIn{"if value"}, GuardOut{true}},
		{"absent alone", GuardIn{"Absent_keys"}, GuardOut{true}},
		{"an ordinary field", GuardIn{"expires"}, GuardOut{}},
		{"empty", GuardIn{}, GuardOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LooksLikeGuard(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestUnknownFields(t *testing.T) {
	known := []string{"project", "cwd", "set", "del", "if_absent"}
	for _, c := range []struct {
		name string
		in   UnknownIn
		want UnknownOut
	}{
		{"all known", UnknownIn{[]byte(`{"project":"p","set":{}}`), known}, UnknownOut{}},
		{"case is not told apart", UnknownIn{[]byte(`{"Project":"p","SET":{}}`), known}, UnknownOut{}},
		{"unknown ones, sorted", UnknownIn{[]byte(`{"zeta":1,"project":"p","if-absent":[]}`), known}, UnknownOut{[]string{"if-absent", "zeta"}}},
		{"not an object", UnknownIn{[]byte(`[1]`), known}, UnknownOut{}},
		{"not JSON", UnknownIn{[]byte(`{`), known}, UnknownOut{}},
		{"no known names", UnknownIn{[]byte(`{"a":1}`), nil}, UnknownOut{[]string{"a"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := UnknownFields(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestOwnShaped(t *testing.T) {
	for _, c := range []struct {
		name string
		in   OwnIn
		want OwnOut
	}{
		{"a name", OwnIn{"agent-x", 8}, OwnOut{true}},
		{"empty", OwnIn{"", 8}, OwnOut{true}},
		{"at the bound", OwnIn{"xxxxxxxx", 8}, OwnOut{true}},
		{"past the bound", OwnIn{"xxxxxxxxx", 8}, OwnOut{}},
		{"a control character", OwnIn{"a\x01x", 8}, OwnOut{}},
		{"a tab", OwnIn{"a\tx", 8}, OwnOut{}},
		{"not UTF-8", OwnIn{"a\xffx", 8}, OwnOut{}},
		{"a zero-width space", OwnIn{"a​x", 8}, OwnOut{}},
		{"a direction override", OwnIn{"a‮x", 8}, OwnOut{}},
		{"a letter outside ASCII", OwnIn{"a-éx", 8}, OwnOut{true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := OwnShaped(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestPageLen(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PageLenIn
		want PageLenOut
	}{
		{"missing", PageLenIn{"", 30000}, PageLenOut{30000}},
		{"less", PageLenIn{"100", 30000}, PageLenOut{100}},
		{"zero", PageLenIn{"0", 30000}, PageLenOut{30000}},
		{"negative", PageLenIn{"-5", 30000}, PageLenOut{30000}},
		{"a word", PageLenIn{"x", 30000}, PageLenOut{30000}},
		{"more", PageLenIn{"999999", 30000}, PageLenOut{30000}},
		{"exactly the default", PageLenIn{"30000", 30000}, PageLenOut{30000}},
		{"one under", PageLenIn{"29999", 30000}, PageLenOut{29999}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := PageLen(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestPaginate(t *testing.T) {
	two := "àéèêîôûü" // two bytes per rune
	for _, c := range []struct {
		name string
		in   PaginateIn
		want PaginateOut
	}{
		{"starts and ends inside a rune", PaginateIn{two, 1, 3}, PaginateOut{Text: "é", TotalBytes: 16, Offset: 2, NextOffset: 4}},
		{"the whole text", PaginateIn{"abc", 0, 10}, PaginateOut{Text: "abc", TotalBytes: 3}},
		{"the first part", PaginateIn{"abcdef", 0, 2}, PaginateOut{Text: "ab", TotalBytes: 6, NextOffset: 2}},
		{"a middle part", PaginateIn{"abcdef", 2, 2}, PaginateOut{Text: "cd", TotalBytes: 6, Offset: 2, NextOffset: 4}},
		{"the end exactly", PaginateIn{"abcdef", 4, 2}, PaginateOut{Text: "ef", TotalBytes: 6, Offset: 4}},
		{"an offset at the end", PaginateIn{"abc", 3, 5}, PaginateOut{TotalBytes: 3, Offset: 3}},
		{"an offset past the end", PaginateIn{"abc", 9, 5}, PaginateOut{TotalBytes: 3, Offset: 9}},
		{"an offset inside the last rune", PaginateIn{"aé", 2, 5}, PaginateOut{TotalBytes: 3, Offset: 3}},
		{"empty text", PaginateIn{"", 0, 5}, PaginateOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Paginate(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestCutAt(t *testing.T) {
	for _, c := range []struct {
		name string
		in   CutAtIn[int]
		want CutAtOut[int]
	}{
		{"fewer than the limit", CutAtIn[int]{[]int{1, 2}, 3}, CutAtOut[int]{[]int{1, 2}, false}},
		{"exactly the limit", CutAtIn[int]{[]int{1, 2}, 2}, CutAtOut[int]{[]int{1, 2}, false}},
		{"more than the limit", CutAtIn[int]{[]int{1, 2, 3}, 2}, CutAtOut[int]{[]int{1, 2}, true}},
		{"no limit", CutAtIn[int]{[]int{1, 2, 3}, 0}, CutAtOut[int]{[]int{1, 2, 3}, false}},
		{"a negative limit keeps all", CutAtIn[int]{[]int{1, 2, 3}, -1}, CutAtOut[int]{[]int{1, 2, 3}, false}},
		{"nothing", CutAtIn[int]{nil, 2}, CutAtOut[int]{nil, false}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := CutAt(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestReadsUses(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ReadsUsesIn
		want ReadsUsesOut
	}{
		{"uses not asked", ReadsUsesIn{Uses: false, LinkedTo: "o", Names: []string{"a/"}, GlobalPrefix: "global/"}, ReadsUsesOut{}},
		{"linked_to", ReadsUsesIn{Uses: true, LinkedTo: "o", GlobalPrefix: "global/"}, ReadsUsesOut{true}},
		{"a project key", ReadsUsesIn{Uses: true, Names: []string{"global/x", "a/b"}, GlobalPrefix: "global/"}, ReadsUsesOut{true}},
		{"only global keys", ReadsUsesIn{Uses: true, Names: []string{"global/x", "global/y/"}, GlobalPrefix: "global/"}, ReadsUsesOut{}},
		{"nothing named", ReadsUsesIn{Uses: true, GlobalPrefix: "global/"}, ReadsUsesOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ReadsUses(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestParseUses(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      ParseUsesIn
		want    ParseUsesOut
		wantErr string
	}{
		{"absent", ParseUsesIn{"Chatlog-Uses", ""}, ParseUsesOut{}, ""},
		{"two labels", ParseUsesIn{"Chatlog-Uses", `["a","b"]`}, ParseUsesOut{[]string{"a", "b"}}, ""},
		{"an empty array", ParseUsesIn{"Chatlog-Uses", `[]`}, ParseUsesOut{[]string{}}, ""},
		{"cut short", ParseUsesIn{"Chatlog-Uses-Unknown", `["a"`}, ParseUsesOut{}, `the Chatlog-Uses-Unknown header "[\"a\"": unexpected end of JSON input`},
		{"an object", ParseUsesIn{"Chatlog-Uses", `{}`}, ParseUsesOut{}, `the Chatlog-Uses header "{}": json: cannot unmarshal object into Go value of type []string`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseUses(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestStated(t *testing.T) {
	for _, c := range []struct {
		name string
		in   StatedIn
		want StatedOut
	}{
		{"no links", StatedIn{}, StatedOut{}},
		{"none says who", StatedIn{[]string{"", ""}}, StatedOut{}},
		{"some say who", StatedIn{[]string{"owner", "", "agent"}}, StatedOut{2}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Stated(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestNearSelect(t *testing.T) {
	for _, c := range []struct {
		name string
		in   NearSelectIn
		want NearSelectOut
	}{
		{"sorted, under the cap", NearSelectIn{[]string{"b", "a"}, 3}, NearSelectOut{Keys: []string{"a", "b"}}},
		{"at the cap", NearSelectIn{[]string{"c", "b", "a"}, 3}, NearSelectOut{Keys: []string{"a", "b", "c"}}},
		{"past the cap", NearSelectIn{[]string{"d", "b", "a", "c"}, 3}, NearSelectOut{[]string{"a", "b", "c"}, []string{"d"}}},
		{"nothing", NearSelectIn{nil, 3}, NearSelectOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := NearSelect(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestNearTail(t *testing.T) {
	for _, c := range []struct {
		name string
		in   NearTailIn
		want NearTailOut
	}{
		{"nothing to say", NearTailIn{Max: 3}, NearTailOut{}},
		{"by words", NearTailIn{ByWords: true, Why: []string{"no embedder", "timeout"}, Max: 3},
			NearTailOut{[]string{"near: by words, no embedder; timeout"}}},
		{"skipped keys", NearTailIn{Skipped: []string{"d", "e"}, Max: 3},
			NearTailOut{[]string{"near: not looked up (at most 3 keys a write): d e"}}},
		{"both, words first", NearTailIn{ByWords: true, Why: []string{"w"}, Skipped: []string{"d"}, Max: 3},
			NearTailOut{[]string{"near: by words, w", "near: not looked up (at most 3 keys a write): d"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := NearTail(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}
