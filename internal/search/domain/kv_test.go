// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"math"
	"reflect"
	"testing"
)

func TestFirstPage(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FirstPageIn
		want FirstPageOut
	}{
		{"no limit is the least page", FirstPageIn{Limit: 0}, FirstPageOut{N: PageMin}},
		{"a negative limit is the least page", FirstPageIn{Limit: -3}, FirstPageOut{N: PageMin}},
		{"a small limit is the least page", FirstPageIn{Limit: 5}, FirstPageOut{N: PageMin}},
		{"fifty per hit past the least", FirstPageIn{Limit: 20}, FirstPageOut{N: 1000}},
		{"the last limit that fits", FirstPageIn{Limit: math.MaxInt / PagePerHit}, FirstPageOut{N: math.MaxInt / PagePerHit * PagePerHit}},
		{"one past it is every vector", FirstPageIn{Limit: math.MaxInt/PagePerHit + 1}, FirstPageOut{N: AllVectors}},
		{"the largest limit is every vector", FirstPageIn{Limit: math.MaxInt}, FirstPageOut{N: AllVectors}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := FirstPage(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestWiden(t *testing.T) {
	for _, c := range []struct {
		name string
		in   WidenIn
		want WidenOut
	}{
		{"times four", WidenIn{K: 500}, WidenOut{K: 2000}},
		{"the last size that fits", WidenIn{K: math.MaxInt / WidenBy}, WidenOut{K: math.MaxInt / WidenBy * WidenBy}},
		{"one past it is every vector", WidenIn{K: math.MaxInt/WidenBy + 1}, WidenOut{K: AllVectors}},
		{"every vector stays", WidenIn{K: AllVectors}, WidenOut{K: AllVectors}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Widen(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestAskSize(t *testing.T) {
	for _, c := range []struct {
		name string
		in   AskSizeIn
		want AskSizeOut
	}{
		{"the first page", AskSizeIn{Turn: 1, Page: 2}, AskSizeOut{K: 2}},
		{"no page is the least page", AskSizeIn{Turn: 1, Page: 0}, AskSizeOut{K: PageMin}},
		{"a negative page is the least page", AskSizeIn{Turn: 1, Page: -5}, AskSizeOut{K: PageMin}},
		{"the second turn widens", AskSizeIn{Turn: 2, Page: 2}, AskSizeOut{K: 8}},
		{"the second turn of the least page", AskSizeIn{Turn: 2, Page: 0}, AskSizeOut{K: 2000}},
		{"the third turn asks every vector", AskSizeIn{Turn: 3, Page: 500}, AskSizeOut{K: AllVectors}},
		{"a later turn asks every vector", AskSizeIn{Turn: 9, Page: 7}, AskSizeOut{K: AllVectors}},
		{"widening past the largest int", AskSizeIn{Turn: 2, Page: math.MaxInt}, AskSizeOut{K: AllVectors}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := AskSize(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestUnseen(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UnseenIn
		want UnseenOut
	}{
		{"nothing seen", UnseenIn{Hits: []Ranked{{1, 0.9}, {2, 0.8}}},
			UnseenOut{Hits: []Ranked{{1, 0.9}, {2, 0.8}}, Seen: map[int64]bool{1: true, 2: true}}},
		{"an id read before is dropped", UnseenIn{Hits: []Ranked{{1, 0.9}, {2, 0.8}}, Seen: map[int64]bool{1: true}},
			UnseenOut{Hits: []Ranked{{2, 0.8}}, Seen: map[int64]bool{1: true, 2: true}}},
		{"a repeat in one page is dropped", UnseenIn{Hits: []Ranked{{3, 0.5}, {3, 0.4}}},
			UnseenOut{Hits: []Ranked{{3, 0.5}}, Seen: map[int64]bool{3: true}}},
		{"no hits", UnseenIn{Seen: map[int64]bool{1: true}}, UnseenOut{Seen: map[int64]bool{1: true}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Unseen(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestTake(t *testing.T) {
	c0 := func(ref int, project, key string, used bool) Cand {
		return Cand{Ref: ref, Project: project, Key: key, Used: used, Live: true}
	}
	for _, c := range []struct {
		name string
		in   TakeIn
		want TakeOut
	}{
		{"an own note and a used note", TakeIn{Page: []Cand{c0(0, "p", "a", false), c0(1, "q", "u", true)}, Limit: 5},
			TakeOut{TakeState{Own: []int{0}, Used: []int{1}, Took: map[[2]string]bool{{"p", "a"}: true, {"q", "u"}: true}}}},
		{"a hit with no live note is dropped", TakeIn{Page: []Cand{{Ref: 0, Project: "p", Key: "a"}}, Limit: 5},
			TakeOut{TakeState{Took: map[[2]string]bool{}}}},
		{"own is full: another own note is dropped, a used one is taken", TakeIn{
			State: TakeState{Own: []int{0}, Took: map[[2]string]bool{{"p", "a"}: true}},
			Page:  []Cand{c0(1, "p", "b", false), c0(2, "q", "u", true)}, Limit: 1},
			TakeOut{TakeState{Own: []int{0}, Used: []int{2}, Took: map[[2]string]bool{{"p", "a"}: true, {"q", "u"}: true}}}},
		{"a revision of a taken key is dropped, the same key of another project is taken", TakeIn{
			State: TakeState{Own: []int{0}, Took: map[[2]string]bool{{"p", "k"}: true}},
			Page:  []Cand{c0(1, "p", "k", false), c0(2, "q", "k", false)}, Limit: 5},
			TakeOut{TakeState{Own: []int{0, 2}, Took: map[[2]string]bool{{"p", "k"}: true, {"q", "k"}: true}}}},
		{"a used note taken before is dropped", TakeIn{
			State: TakeState{Used: []int{0}, Took: map[[2]string]bool{{"a", "u"}: true}},
			Page:  []Cand{c0(1, "a", "u", true)}, Limit: 5},
			TakeOut{TakeState{Used: []int{0}, Took: map[[2]string]bool{{"a", "u"}: true}}}},
		{"limit 0 takes no own note", TakeIn{Page: []Cand{c0(0, "p", "a", false)}, Limit: 0},
			TakeOut{TakeState{Took: map[[2]string]bool{}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Take(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestAnswer(t *testing.T) {
	for _, c := range []struct {
		name string
		in   AnswerIn
		want AnswerOut
	}{
		{"own, then used within the limit", AnswerIn{State: TakeState{Own: []int{1, 2}, Used: []int{3, 4}}, Limit: 3}, AnswerOut{Refs: []int{1, 2, 3}}},
		{"used fill only what own leaves", AnswerIn{State: TakeState{Own: []int{1, 2}, Used: []int{3, 4}}, Limit: 2}, AnswerOut{Refs: []int{1, 2}}},
		{"a big limit takes all", AnswerIn{State: TakeState{Own: []int{1, 2}, Used: []int{3, 4}}, Limit: 10}, AnswerOut{Refs: []int{1, 2, 3, 4}}},
		{"no own: used up to the limit", AnswerIn{State: TakeState{Used: []int{3, 4}}, Limit: 1}, AnswerOut{Refs: []int{3}}},
		{"limit 0 answers empty, not nil", AnswerIn{State: TakeState{Used: []int{3}}, Limit: 0}, AnswerOut{Refs: []int{}}},
		{"a negative limit answers empty, not nil", AnswerIn{State: TakeState{Used: []int{3}}, Limit: -1}, AnswerOut{Refs: []int{}}},
		{"own is never cut", AnswerIn{State: TakeState{Own: []int{1, 2}, Used: []int{3}}, Limit: 0}, AnswerOut{Refs: []int{1, 2}}},
		{"nothing taken", AnswerIn{Limit: 5}, AnswerOut{Refs: []int{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Answer(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestDone(t *testing.T) {
	for _, c := range []struct {
		name string
		in   DoneIn
		want DoneOut
	}{
		{"own fills the limit", DoneIn{Own: 5, Limit: 5, Page: 3}, DoneOut{Done: true}},
		{"every vector was seen", DoneIn{Own: 2, Limit: 5, All: true, Page: 3}, DoneOut{Done: true}},
		{"the page was empty", DoneIn{Own: 2, Limit: 5, Page: 0}, DoneOut{Done: true}},
		{"short, more to read", DoneIn{Own: 2, Limit: 5, Page: 3}, DoneOut{}},
		{"limit 0 is done at once", DoneIn{Own: 0, Limit: 0, Page: 3}, DoneOut{Done: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Done(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestQueries(t *testing.T) {
	eight := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	for _, c := range []struct {
		name string
		in   QueriesIn
		want QueriesOut
		err  string
	}{
		{"blank ones dropped, an exact repeat once, the order kept", QueriesIn{Queries: []string{"one", " ", "", "two", "one", "three"}}, QueriesOut{Queries: []string{"one", "two", "three"}}, ""},
		{"blank only", QueriesIn{Queries: []string{"", "  "}}, QueriesOut{Queries: []string{}}, ""},
		{"no phrasing", QueriesIn{}, QueriesOut{Queries: []string{}}, ""},
		{"the most phrasings", QueriesIn{Queries: eight}, QueriesOut{Queries: eight}, ""},
		{"one phrasing too many", QueriesIn{Queries: append(append([]string{}, eight...), "i")}, QueriesOut{},
			"9 phrasings of the question (query and queries, blank and repeated ones not counted), at most 8: send fewer queries"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Queries(c.in)
			if (err == nil) != (c.err == "") || err != nil && err.Error() != c.err {
				t.Fatalf("error %v, want %q", err, c.err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestJoin(t *testing.T) {
	h := func(ref int, project, key string, score float32, used bool) Hit {
		return Hit{Ref: ref, Project: project, Key: key, Score: score, Used: used}
	}
	for _, c := range []struct {
		name string
		in   JoinIn
		want JoinOut
	}{
		{"found only by the second phrasing", JoinIn{Lists: [][]Hit{{h(0, "p", "a", 0.9, false)}, {h(1, "p", "c", 0.7, false)}}, Limit: 10}, JoinOut{Refs: []int{0, 1}}},
		{"a note found twice once at its best score", JoinIn{Lists: [][]Hit{
			{h(0, "p", "a", 0.9, false), h(1, "p", "b", 0.5, false)}, {h(2, "p", "b", 0.8, false), h(3, "p", "a", 0.6, false)}}, Limit: 10}, JoinOut{Refs: []int{0, 2}}},
		{"best score of the later list wins", JoinIn{Lists: [][]Hit{
			{h(0, "p", "b", 0.5, false)}, {h(1, "p", "a", 0.6, false), h(2, "p", "b", 0.95, false)}}, Limit: 10}, JoinOut{Refs: []int{2, 1}}},
		{"an equal score keeps the first", JoinIn{Lists: [][]Hit{{h(0, "p", "a", 0.5, false)}, {h(1, "p", "a", 0.5, false)}}, Limit: 10}, JoinOut{Refs: []int{0}}},
		{"limit after the union", JoinIn{Lists: [][]Hit{
			{h(0, "p", "a", 0.9, false), h(1, "p", "b", 0.5, false)}, {h(2, "p", "c", 0.8, false), h(3, "p", "d", 0.7, false)}}, Limit: 2}, JoinOut{Refs: []int{0, 2}}},
		{"own before used", JoinIn{Lists: [][]Hit{
			{h(0, "p", "u", 0.99, true), h(1, "p", "a", 0.5, false)}, {h(2, "p", "b", 0.6, false)}}, Limit: 3}, JoinOut{Refs: []int{2, 1, 0}}},
		{"used fill only what own leaves", JoinIn{Lists: [][]Hit{
			{h(0, "p", "u", 0.99, true), h(1, "p", "a", 0.5, false)}, {h(2, "p", "b", 0.6, false)}}, Limit: 2}, JoinOut{Refs: []int{2, 1}}},
		{"ties by key", JoinIn{Lists: [][]Hit{{h(0, "p", "b", 0.5, false)}, {h(1, "p", "a", 0.5, false)}}, Limit: 10}, JoinOut{Refs: []int{1, 0}}},
		{"one key in two projects is two notes", JoinIn{Lists: [][]Hit{{h(0, "g", "a", 0.9, false)}, {h(1, "p", "a", 0.8, false)}}, Limit: 10}, JoinOut{Refs: []int{0, 1}}},
		{"ties by key, then project", JoinIn{Lists: [][]Hit{{h(0, "q", "a", 0.5, false)}, {h(1, "p", "a", 0.5, false)}}, Limit: 10}, JoinOut{Refs: []int{1, 0}}},
		{"limit 0 joins to nothing", JoinIn{Lists: [][]Hit{{h(0, "p", "a", 0.9, false)}, {h(1, "p", "u", 0.8, true)}}, Limit: 0}, JoinOut{Refs: []int{}}},
		{"one list as it came", JoinIn{Lists: [][]Hit{{h(0, "p", "b", 0.2, false), h(1, "p", "u", 0.9, true), h(2, "p", "a", 0.8, false)}}, Limit: 1}, JoinOut{Refs: []int{0, 1, 2}}},
		{"two empty lists", JoinIn{Lists: [][]Hit{{}, {}}, Limit: 5}, JoinOut{Refs: []int{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Join(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}
