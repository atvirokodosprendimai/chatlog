// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package attention

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func rx(s string) *regexp.Regexp { return regexp.MustCompile("(?i)" + s) }

// times returns n events of one kind, text and turn.
func times(n int, kind, text string, turn int) []Event {
	var out []Event
	for i := 0; i < n; i++ {
		out = append(out, Event{Kind: kind, Text: text, Turn: turn})
	}
	return out
}

func TestScore(t *testing.T) {
	src := map[string]int{KindHis: 40, KindDeny: 25, KindError: 15}
	alpha := func(cons int) []Point { return []Point{{Name: "alpha", Cons: cons, RX: rx("alpha-word")}} }
	long := strings.Repeat("a", 59)
	for _, c := range []struct {
		name string
		in   In
		want Out
	}{
		{"no hits", In{
			Events: []Event{{KindHis, "plain words here", 1}},
			Points: alpha(20), Src: src, Turn: 1,
		}, Out{}},
		{"one point over 60, never attended", In{
			Events: []Event{{KindHis, "Use ALPHA-WORD now", 1}},
			Points: alpha(20), Src: src, Turn: 2,
		}, Out{Items: []Item{{"alpha", 63, 2}}}},
		{"weight capped at 100", In{
			Events: []Event{{KindHis, "alpha-word one", 1}, {KindHis, "alpha-word two", 2}, {KindHis, "alpha-word three", 3}},
			Points: alpha(60), Src: src, Turn: 3,
		}, Out{Items: []Item{{"alpha", 100, 3}}}},
		{"15 hits add 30 not 45", In{
			Events: times(15, KindError, "fail alpha-word", 1),
			Points: alpha(0), Src: src, Turn: 1,
		}, Out{Items: []Item{{"alpha", 45, 1}}}},
		{"max source over mixed kinds", In{
			Events: []Event{{KindError, "alpha-word failed", 1}, {KindDeny, "alpha-word refused", 1}},
			Points: alpha(10), Src: src, Turn: 1,
		}, Out{Items: []Item{{"alpha", 41, 1}}}},
		{"attended at turn 3 of 5 leaves 2", In{
			Events: []Event{{KindHis, "alpha-word", 1}, {KindSaid, "alpha seen", 2}, {KindSaid, "still alpha", 3}, {KindSaid, "other text", 4}},
			Points: alpha(20), Src: src, Turn: 5,
		}, Out{Items: []Item{{"alpha", 63, 2}}}},
		{"never attended is the turn", In{
			Events: []Event{{KindHis, "alpha-word", 1}, {KindSaid, "Alpha is not the name", 2}},
			Points: alpha(20), Src: src, Turn: 4,
		}, Out{Items: []Item{{"alpha", 63, 4}}}},
		{"a said event is not a hit", In{
			Events: []Event{{KindSaid, "alpha-word here", 1}, {KindError, "alpha-word fail", 1}},
			Points: alpha(20), Src: src, Turn: 2,
		}, Out{Items: []Item{{"alpha", 38, 1}}}},
		{"only a said event matches", In{
			Events: []Event{{KindSaid, "alpha-word here", 1}},
			Points: alpha(20), Src: src, Turn: 1,
		}, Out{}},
		{"repeated prompt sentences after the points, by text", In{
			Events: []Event{
				{KindHis, "Keep the docs short. Ok! twelve bytes. thirteen byte. Said only once here. another long sentence", 1},
				{KindHis, "another long sentence?\nkeep the docs SHORT\ntwelve bytes\n  thirteen byte  ", 2},
			},
			Points: []Point{{Name: "beta", Cons: 0, RX: rx("docs")}}, Src: src, Turn: 2,
		}, Out{Items: []Item{
			{"beta", 46, 2},
			{"his: another long sentence", 76, 2},
			{"his: keep the docs short", 76, 2},
			{"his: thirteen byte", 76, 2},
		}}},
		{"60-byte cut keeps a multibyte rune whole", In{
			Events: []Event{{KindHis, long + "žzz", 1}, {KindHis, long + "žzz", 2}},
			Src:    src, Turn: 2,
		}, Out{Items: []Item{{"his: " + long, 76, 2}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Score(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Score() = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestLines(t *testing.T) {
	for _, c := range []struct {
		name string
		in   Out
		want LinesOut
	}{
		{"none", Out{}, LinesOut{Attention: "attention: none from hook", Neglected: "neglected: none"}},
		{"below 60 and a product of 0", Out{Items: []Item{{"a", 59, 0}}},
			LinesOut{Attention: "attention: none from hook", Neglected: "neglected: 59 a (0)"}},
		{"59 out, 60 in", Out{Items: []Item{{"a59", 59, 1}, {"b60", 60, 1}, {"c70", 70, 1}}}, LinesOut{
			Attention: "attention: 70 c70 | 60 b60",
			Neglected: "neglected: 70 c70 (1) | 60 b60 (1) | 59 a59 (1)",
			Top:       []Item{{"c70", 70, 1}, {"b60", 60, 1}},
		}},
		{"top and neglected cap at 5", Out{Items: []Item{
			{"n6", 70, 0}, {"n1", 95, 0}, {"n2", 90, 0}, {"n3", 85, 0}, {"n4", 80, 0}, {"n5", 75, 0},
		}}, LinesOut{
			Attention: "attention: 95 n1 | 90 n2 | 85 n3 | 80 n4 | 75 n5",
			Neglected: "neglected: 95 n1 (0) | 90 n2 (0) | 85 n3 (0) | 80 n4 (0) | 75 n5 (0)",
			Top:       []Item{{"n1", 95, 0}, {"n2", 90, 0}, {"n3", 85, 0}, {"n4", 80, 0}, {"n5", 75, 0}},
		}},
		{"ties by weight then name", Out{Items: []Item{{"gamma", 40, 4}, {"beta", 80, 2}, {"alpha", 80, 2}}}, LinesOut{
			Attention: "attention: 80 alpha | 80 beta",
			Neglected: "neglected: 80 alpha (2) | 80 beta (2) | 40 gamma (4)",
			Top:       []Item{{"alpha", 80, 2}, {"beta", 80, 2}},
		}},
		{"neglected by weight times turns", Out{Items: []Item{{"a", 60, 1}, {"b", 30, 5}, {"c", 90, 0}}}, LinesOut{
			Attention: "attention: 90 c | 60 a",
			Neglected: "neglected: 30 b (5) | 60 a (1) | 90 c (0)",
			Top:       []Item{{"c", 90, 0}, {"a", 60, 1}},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Lines(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Lines() = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	lines := LinesOut{Top: []Item{{"alpha", 80, 1}, {"beta", 70, 1}}}
	for _, c := range []struct {
		name string
		in   CheckIn
		want CheckOut
	}{
		{"all present", CheckIn{"attention: 80 alpha | 70 beta\nneglected: none", lines}, CheckOut{}},
		{"attention line missing", CheckIn{"alpha and beta", lines}, CheckOut{Missing: []string{"attention:"}}},
		{"one top name missing", CheckIn{"attention: 80 alpha", lines}, CheckOut{Missing: []string{"beta"}}},
		{"nothing at all", CheckIn{"", lines}, CheckOut{Missing: []string{"attention:", "alpha", "beta"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Check(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Check() = %+v, want %+v", got, c.want)
			}
		})
	}
}

// Through FromRows, Score and Lines: hand-back frames repeated by the harness are no 'his:' sentence; a made-up sentence
// the person repeats still is (40 + 3*2 + 30 = 76 for two prompts).
func TestScoreSkipsHarnessFramesAtTheRows(t *testing.T) {
	skip := rx(`^<task-notification>|^\[subagent hand-back\]|^another claude session|^<agent-message|^$`).MatchString
	frame := "[subagent hand-back] The text below is the final report of a made-up helper. The report follows: done"
	p := func(text string) Row { return Row{Event: "UserPromptSubmit", Input: text} }
	src := map[string]int{KindHis: 40}
	for _, c := range []struct {
		name string
		in   RowsIn
		want Out
	}{
		{"two frames and a real prompt", RowsIn{Rows: []Row{p(frame), p(frame), p("a real prompt")}, Skip: skip}, Out{}},
		{"a repeated owner sentence stays", RowsIn{Rows: []Row{p(frame), p("please keep the widget list short"), p(frame), p("Please keep the widget list short.")}, Skip: skip},
			Out{Items: []Item{{"his: please keep the widget list short", 76, 4}}}},
		{"a nil Skip counts the frames as his", RowsIn{Rows: []Row{p(frame), p(frame)}},
			Out{Items: []Item{{"his: [subagent hand-back] the text below is the final report of a", 76, 2}, {"his: the report follows: done", 76, 2}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ev := FromRows(c.in)
			if got := Score(In{Events: ev.Events, Src: src, Turn: ev.Turn}); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Score() = %+v, want %+v", got, c.want)
			}
		})
	}
}
