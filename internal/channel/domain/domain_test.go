// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// jsonText is s as it stands inside a JSON string, without the quotes (control characters escaped by the encoder).
func jsonText(s string) string {
	b, _ := json.Marshal(s) // a string always marshals
	return string(b[1 : len(b)-1])
}

// tin is a line against a filter, with the constants the shell takes from the store and knowpush (made up here) and the
// scopes the session's wake follows.
func tin(line string, f Filter, followed ...string) TranslateIn {
	return TranslateIn{Line: []byte(line), Filter: f, KnowledgePrefix: "knowledge", GlobalPrefix: "global/", GlobalProject: "global",
		Followed:      func(s string) bool { return slices.Contains(followed, s) },
		KnowledgeLine: func(k string) string { return "told " + k }}
}

func skip(reason string) TranslateOut { return TranslateOut{Skip: reason} }

func sent(content string, meta map[string]string) TranslateOut {
	return TranslateOut{Send: true, Note: Notification{Content: content, Meta: meta}}
}

// Every row is one event line against one filter: what is sent, or why it is skipped. The filter is this session's: its
// project by key and alias, and the default prefixes.
func TestTranslate(t *testing.T) {
	f := Filter{Projects: []string{"0a1b2c3d", "bakery"}, Prefixes: []string{"team/", "global/desk/"}}
	line := func(project, prefix, item string) string {
		s := `{"project":"` + project + `","prefix":"` + prefix + `","seq":7,"key":"` + prefix + `/000007","at":"2026-12-06T21:00:00Z"`
		if item != "" {
			s += `,"item":"` + item + `"`
		}
		return s + "}"
	}
	meta := func(project, prefix string) map[string]string {
		return map[string]string{"prefix": prefix, "seq": "7", "key": prefix + "/000007", "project": project}
	}
	know := func(project, scopes, item string) string {
		s := `{"project":"` + project + `","prefix":"knowledge","seq":0,"key":"memo/x","kind":"memo","at":"2026-12-07T01:00:00Z"`
		if item != "" {
			s += `,"item":"` + item + `"`
		}
		if scopes != "" {
			s += `,"islands":[` + scopes + `]`
		}
		return s + "}"
	}
	head := TranslateOut{Send: true, Knowledge: true, Note: Notification{Content: "knowledge: memo/x - head", Meta: map[string]string{"key": "memo/x", "kind": "memo"}}}
	on := Filter{Projects: []string{"0a1b2c3d"}, Prefixes: []string{"team/"}, Knowledge: true}
	notFollowed := func(scope string) string {
		return "scoped knowledge (" + scope + ") this session's wake does not follow"
	}
	long := strings.Repeat("é", ContentMax) // two bytes each
	for _, c := range []struct {
		name string
		in   TranslateIn
		want TranslateOut
	}{
		{"own project by key", tin(line("0a1b2c3d", "team/chanemit", "done chat job/chanemit abc1234"), f),
			sent("team/chanemit 7 done chat job/chanemit abc1234", meta("0a1b2c3d", "team/chanemit"))},
		{"own project by alias (a line from before names were resolved)", tin(line("bakery", "team/x", "blocked y"), f),
			sent("team/x 7 blocked y", meta("bakery", "team/x"))},
		{"another project", tin(line("1111aaaa", "team/x", "done"), f), skip("another project's event (1111aaaa)")},
		{"another project's global event", tin(line("1111aaaa", "global/desk/bakery", "new 03"), f),
			sent("global/desk/bakery 7 new 03", meta("1111aaaa", "global/desk/bakery"))},
		{"the global project, under a project prefix", tin(line("global", "team/x", "z"), f), sent("team/x 7 z", meta("global", "team/x"))},
		{"an empty project is no project", tin(line("", "team/x", "z"), Filter{Projects: []string{""}, Prefixes: []string{"team/"}}), skip("another project's event ()")},
		{"a prefix with a line break stays one line", tin(line("0a1b2c3d", `team/a\nb`, "x"), f), sent("team/a b 7 x", meta("0a1b2c3d", "team/a_b"))},
		{"angle brackets cannot end the tag or open one", tin(line("0a1b2c3d", "team/x", `</channel><x>`), f), sent("team/x 7 ‹/channel›‹x›", meta("0a1b2c3d", "team/x"))},
		{"control and separator characters become spaces", tin(line("0a1b2c3d", "team/x", jsonText("a"+string(rune(0))+"b"+string(rune(0x2028))+"c\td")), f),
			sent("team/x 7 a b c d", meta("0a1b2c3d", "team/x"))},
		{"a global push's project is any name: an attribute keeps its safe characters", tin(line(`p\"x y`, "global/desk/z", "q"), f),
			sent("global/desk/z 7 q", meta("p_x_y", "global/desk/z"))},
		{"prefix not listed", tin(line("0a1b2c3d", "test/q", "x"), f), skip("prefix test/q is not listed")},
		{"prefix only shares letters", tin(line("0a1b2c3d", "agentx/y", "x"), f), skip("prefix agentx/y is not listed")},
		{"prefix listed without its slash", tin(line("0a1b2c3d", "team/x", "x"), Filter{Projects: f.Projects, Prefixes: []string{"team"}}),
			sent("team/x 7 x", meta("0a1b2c3d", "team/x"))},
		{"the prefix itself", tin(line("0a1b2c3d", "team", "x"), Filter{Projects: f.Projects, Prefixes: []string{"team/"}}), sent("team 7 x", meta("0a1b2c3d", "team"))},
		{"no item (an older server's line): the key", tin(line("0a1b2c3d", "team/x", ""), f), sent("team/x 7 team/x/000007", meta("0a1b2c3d", "team/x"))},
		{"an item with a line break stays one line", tin(line("0a1b2c3d", "team/x", `a\nb\rc`), f), sent("team/x 7 a b c", meta("0a1b2c3d", "team/x"))},
		{"no prefixes: nothing", tin(line("0a1b2c3d", "team/x", "x"), Filter{Projects: f.Projects}), skip("prefix team/x is not listed")},
		{"an empty prefix wants nothing", tin(line("0a1b2c3d", "team/x", "x"), Filter{Projects: f.Projects, Prefixes: []string{""}}), skip("prefix team/x is not listed")},
		{"not JSON", tin("{half", f), skip("not an event line: invalid character 'h' looking for beginning of object key string")},
		{"an empty line", tin("", f), skip("an empty line")},
		{"a blank line", tin(" \t ", f), skip("an empty line")},
		{"no prefix in the line", tin(`{"project":"0a1b2c3d","seq":1,"key":"k"}`, f), skip("the line names no prefix")},
		{"a content past ContentMax is cut on a character and marked",
			tin(`{"project":"global","prefix":"team/x","seq":1,"key":"team/x/000001","item":"`+long+`"}`, Filter{Prefixes: []string{"team/"}}),
			sent("team/x 1 "+strings.Repeat("é", 507)+"…", map[string]string{"prefix": "team/x", "seq": "1", "key": "team/x/000001", "project": "global"})},
		{"a meta value past its bound is cut", tin(`{"project":"`+strings.Repeat("p", 500)+`","prefix":"global/desk/x","seq":1,"key":"k"}`, Filter{Prefixes: []string{"global/desk/"}}),
			sent("global/desk/x 1 k", map[string]string{"prefix": "global/desk/x", "seq": "1", "key": "k", "project": strings.Repeat("p", attrMax)})},
		{"global knowledge: to every session", tin(know("global", "", "knowledge: memo/x - head"), on), head},
		{"knowledge off", tin(know("global", "", "knowledge: memo/x - head"), Filter{Projects: on.Projects, Prefixes: on.Prefixes}), skip("knowledge is off")},
		{"a project's knowledge line: not pushed", tin(know("0a1b2c3d", "", "knowledge: memo/x - head"), on),
			skip("a knowledge line of a project (0a1b2c3d): only global notes are pushed")},
		{"a scope's: to a follower", tin(know("global", `"north"`, "knowledge: memo/x - head"), on, "north"), head},
		{"a scope's: not to a session that does not follow it", tin(know("global", `"north"`, "knowledge: memo/x - head"), on), skip(notFollowed("north"))},
		{"another scope's: not to this follower", tin(know("global", `"south"`, "knowledge: memo/x - head"), on, "north"), skip(notFollowed("south"))},
		{"one of its scopes is followed", tin(know("global", `"south","north"`, "knowledge: memo/x - head"), on, "north"), head},
		{"the prefix list does not need it", tin(know("global", "", "knowledge: memo/x - head"), Filter{Knowledge: true}), head},
		{"a knowledge line with no key", tin(`{"project":"global","prefix":"knowledge","kind":"memo","item":"knowledge: x"}`, on), skip("a knowledge line names no key")},
		{"a knowledge line with no item is told as the sibling says", tin(know("global", "", ""), on),
			TranslateOut{Send: true, Knowledge: true, Note: Notification{Content: "told memo/x", Meta: map[string]string{"key": "memo/x", "kind": "memo"}}}},
		{"a queue named knowledge has no kind: it stays a queue push, sent when its prefix is listed",
			tin(`{"project":"0a1b2c3d","prefix":"knowledge","seq":3,"key":"knowledge/000003","item":"x"}`, Filter{Projects: on.Projects, Prefixes: []string{"knowledge"}, Knowledge: true}),
			sent("knowledge 3 x", map[string]string{"prefix": "knowledge", "seq": "3", "key": "knowledge/000003", "project": "0a1b2c3d"})},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Translate(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func warn(note, v string) string {
	return "channel: the knowledge window " + note + " = " + strconv.Quote(v) + " is not a Go duration of at least 1s (45s, 2m): 30s is used"
}

// The window note: empty is the default; a Go duration (its first word) is the window; a bad one is the default and a
// warning naming the note and the value, never a stop.
func TestParseWindow(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ParseWindowIn
		want ParseWindowOut
	}{
		{"empty is the default", ParseWindowIn{Note: "n", Value: ""}, ParseWindowOut{Window: 30 * time.Second}},
		{"blank is the default", ParseWindowIn{Note: "n", Value: "  "}, ParseWindowOut{Window: 30 * time.Second}},
		{"a duration", ParseWindowIn{Note: "n", Value: "45s"}, ParseWindowOut{Window: 45 * time.Second}},
		{"the first word only", ParseWindowIn{Note: "n", Value: " 2m note 01-01"}, ParseWindowOut{Window: 2 * time.Minute}},
		{"the minimum", ParseWindowIn{Note: "n", Value: "1s"}, ParseWindowOut{Window: time.Second}},
		{"not a duration", ParseWindowIn{Note: "the-note", Value: "abc"}, ParseWindowOut{Window: 30 * time.Second, Warn: warn("the-note", "abc")}},
		{"zero", ParseWindowIn{Note: "the-note", Value: "0"}, ParseWindowOut{Window: 30 * time.Second, Warn: warn("the-note", "0")}},
		{"negative", ParseWindowIn{Note: "the-note", Value: "-5s"}, ParseWindowOut{Window: 30 * time.Second, Warn: warn("the-note", "-5s")}},
		{"under the minimum", ParseWindowIn{Note: "the-note", Value: "500ms"}, ParseWindowOut{Window: 30 * time.Second, Warn: warn("the-note", "500ms")}},
		{"the warning names the note it read", ParseWindowIn{Note: "global/ctl/channel/knowledge/window", Value: "bogus"},
			ParseWindowOut{Window: 30 * time.Second, Warn: warn("global/ctl/channel/knowledge/window", "bogus")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ParseWindow(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// The window note sits under the hooks prefix, global.
func TestWindowNote(t *testing.T) {
	for _, c := range []struct {
		name string
		in   WindowNoteIn
		want WindowNoteOut
	}{
		{"a made-up hooks prefix", WindowNoteIn{GlobalPrefix: "global/", HooksPrefix: "ctl/"}, WindowNoteOut{Note: "global/ctl/channel/knowledge/window"}},
		{"the default hooks prefix", WindowNoteIn{GlobalPrefix: "global/", HooksPrefix: "hook/"}, WindowNoteOut{Note: "global/hook/channel/knowledge/window"}},
		{"no hooks prefix", WindowNoteIn{GlobalPrefix: "global/"}, WindowNoteOut{Note: "global/channel/knowledge/window"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := WindowNote(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func note(key string) Notification {
	return Notification{Content: "knowledge: " + key, Meta: map[string]string{"key": key}}
}

func piece(key string) Piece { return Piece{Key: key, Note: note(key)} }

// A key counts once per window: the opener's key again is dropped; a held key again keeps its place and takes the newest
// note; a closed window opens at once and the timer is armed for its number.
func TestTake(t *testing.T) {
	newer := Notification{Content: "newer"}
	for _, c := range []struct {
		name string
		in   TakeIn
		want TakeOut
	}{
		{"a closed window opens and goes at once", TakeIn{State: State{Gen: 2}, Key: "a", Note: note("a")}, TakeOut{State: State{Open: true, Gen: 3, Opener: "a"}, Now: true, Arm: true}},
		{"the first window of a session", TakeIn{Key: "a", Note: note("a")}, TakeOut{State: State{Open: true, Gen: 1, Opener: "a"}, Now: true, Arm: true}},
		{"a new key in an open window is held", TakeIn{State: State{Open: true, Gen: 1, Opener: "a"}, Key: "b", Note: note("b")},
			TakeOut{State: State{Open: true, Gen: 1, Opener: "a", Held: []Piece{piece("b")}}}},
		{"held keys stay in the order they came", TakeIn{State: State{Open: true, Gen: 1, Opener: "a", Held: []Piece{piece("b")}}, Key: "c", Note: note("c")},
			TakeOut{State: State{Open: true, Gen: 1, Opener: "a", Held: []Piece{piece("b"), piece("c")}}}},
		{"the opener's key again is dropped", TakeIn{State: State{Open: true, Gen: 1, Opener: "a", Held: []Piece{piece("b")}}, Key: "a", Note: newer},
			TakeOut{State: State{Open: true, Gen: 1, Opener: "a", Held: []Piece{piece("b")}}}},
		{"a held key again keeps its place and takes the newest note", TakeIn{State: State{Open: true, Gen: 1, Opener: "a", Held: []Piece{piece("b"), piece("c")}}, Key: "b", Note: newer},
			TakeOut{State: State{Open: true, Gen: 1, Opener: "a", Held: []Piece{{Key: "b", Note: newer}, piece("c")}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Take(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// A timer ends only its own window: what is held goes as one batch and the window closes; any other number does nothing.
func TestFire(t *testing.T) {
	open := State{Open: true, Gen: 4, Opener: "a", Held: []Piece{piece("b"), piece("c")}}
	for _, c := range []struct {
		name string
		in   FireIn
		want FireOut
	}{
		{"the current window with two held pieces", FireIn{State: open, Gen: 4},
			FireOut{State: State{Gen: 4}, Taken: true, Has: true, Batch: Notification{Content: "knowledge: 2 new/changed notes: b c", Meta: map[string]string{"kind": "batch", "count": "2"}}}},
		{"the current window with one held piece sends it as it is", FireIn{State: State{Open: true, Gen: 1, Opener: "a", Held: []Piece{piece("b")}}, Gen: 1},
			FireOut{State: State{Gen: 1}, Taken: true, Has: true, Batch: note("b")}},
		{"the current window with nothing held closes quietly", FireIn{State: State{Open: true, Gen: 1, Opener: "a"}, Gen: 1}, FireOut{State: State{Gen: 1}, Taken: true}},
		{"an older window's timer does nothing", FireIn{State: open, Gen: 3}, FireOut{State: open}},
		{"a window already ended does nothing", FireIn{State: State{Gen: 5}, Gen: 4}, FireOut{State: State{Gen: 5}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Fire(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// The session's end gives what is held and moves the number on, so the old window's timer finds its window gone.
func TestEnd(t *testing.T) {
	for _, c := range []struct {
		name string
		in   EndIn
		want EndOut
	}{
		{"two held pieces", EndIn{State: State{Open: true, Gen: 2, Opener: "a", Held: []Piece{piece("b"), piece("c")}}},
			EndOut{State: State{Gen: 3}, Has: true, Batch: Notification{Content: "knowledge: 2 new/changed notes: b c", Meta: map[string]string{"kind": "batch", "count": "2"}}}},
		{"one held piece", EndIn{State: State{Open: true, Gen: 2, Opener: "a", Held: []Piece{piece("b")}}}, EndOut{State: State{Gen: 3}, Has: true, Batch: note("b")}},
		{"nothing held", EndIn{State: State{Open: true, Gen: 2, Opener: "a"}}, EndOut{State: State{Gen: 3}}},
		{"no window ever opened", EndIn{}, EndOut{State: State{Gen: 1}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := End(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// The batch names the first ten keys in the order they came and how many more; one piece is its own event.
func TestBatch(t *testing.T) {
	pieces := func(n int) []Piece {
		var out []Piece
		for i := range n {
			out = append(out, piece("memo/k"+strconv.Itoa(i)))
		}
		return out
	}
	keys := func(from, to int) string {
		var ks []string
		for i := from; i < to; i++ {
			ks = append(ks, "memo/k"+strconv.Itoa(i))
		}
		return strings.Join(ks, " ")
	}
	for _, c := range []struct {
		name string
		in   BatchIn
		want BatchOut
	}{
		{"nothing held", BatchIn{}, BatchOut{}},
		{"one piece is its own", BatchIn{Held: pieces(1)}, BatchOut{Note: note("memo/k0"), Ok: true}},
		{"two pieces", BatchIn{Held: pieces(2)},
			BatchOut{Ok: true, Note: Notification{Content: "knowledge: 2 new/changed notes: " + keys(0, 2), Meta: map[string]string{"kind": "batch", "count": "2"}}}},
		{"ten pieces name all ten", BatchIn{Held: pieces(10)},
			BatchOut{Ok: true, Note: Notification{Content: "knowledge: 10 new/changed notes: " + keys(0, 10), Meta: map[string]string{"kind": "batch", "count": "10"}}}},
		{"eleven pieces name ten and one more", BatchIn{Held: pieces(11)},
			BatchOut{Ok: true, Note: Notification{Content: "knowledge: 11 new/changed notes: " + keys(0, 10) + " (+1 more)", Meta: map[string]string{"kind": "batch", "count": "11"}}}},
		{"forty-nine pieces name ten and thirty-nine more", BatchIn{Held: pieces(49)},
			BatchOut{Ok: true, Note: Notification{Content: "knowledge: 49 new/changed notes: " + keys(0, 10) + " (+39 more)", Meta: map[string]string{"kind": "batch", "count": "49"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Batch(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// The follower reads only when the file has bytes past its offset; a shorter file was replaced and is read from its start.
func TestPlan(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PlanIn
		want PlanOut
	}{
		{"nothing new", PlanIn{Off: 4, Size: 4}, PlanOut{Off: 4}},
		{"bytes past the offset", PlanIn{Off: 4, Size: 9}, PlanOut{Off: 4, Read: true}},
		{"a new file", PlanIn{Off: 0, Size: 3}, PlanOut{Read: true}},
		{"an empty file", PlanIn{}, PlanOut{}},
		{"a shorter file is read from its start", PlanIn{Off: 10, Size: 4}, PlanOut{Reset: true, Read: true}},
		{"a file made empty again", PlanIn{Off: 10, Size: 0}, PlanOut{Reset: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Plan(c.in); got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

// splitView is a SplitOut with its bytes as strings, so an empty line and a missing one are told apart by the lines, not
// by nil against empty.
type splitView struct {
	Off     int64
	Partial string
	Lines   []string
	More    bool
	Dropped int
}

func view(o SplitOut) splitView {
	v := splitView{Off: o.Off, Partial: string(o.Partial), More: o.Lines.More, Dropped: o.Lines.Dropped}
	for _, l := range o.Lines.Lines {
		v.Lines = append(v.Lines, string(l))
	}
	return v
}

// Only finished lines are returned; an unfinished one waits for its newline; an empty line is a line; More says the read
// stopped before the end; a line past ReadMax without a newline is dropped and counted.
func TestSplit(t *testing.T) {
	big := strings.Repeat("x", ReadMax)
	for _, c := range []struct {
		name string
		in   SplitIn
		want splitView
	}{
		{"finished line, unfinished rest kept", SplitIn{Off: 4, Data: []byte("a\nb"), Size: 7}, splitView{Off: 7, Partial: "b", Lines: []string{"a"}}},
		{"the kept part joins its rest; an empty line is a line", SplitIn{Off: 7, Partial: []byte("b"), Data: []byte("c\n\nd\n"), Size: 12},
			splitView{Off: 12, Lines: []string{"bc", "", "d"}}},
		{"no newline: nothing finished", SplitIn{Data: []byte("abc"), Size: 3}, splitView{Off: 3, Partial: "abc"}},
		{"only a newline: one empty line", SplitIn{Data: []byte("\n"), Size: 1}, splitView{Off: 1, Lines: []string{""}}},
		{"the read stopped before the end of the file", SplitIn{Data: []byte("a\nb\n"), Size: 10}, splitView{Off: 4, Lines: []string{"a", "b"}, More: true}},
		{"ReadMax bytes without a newline are kept", SplitIn{Data: []byte(big), Size: ReadMax}, splitView{Off: ReadMax, Partial: big}},
		{"one byte past ReadMax is dropped and counted", SplitIn{Off: ReadMax, Partial: []byte(big), Data: []byte("y"), Size: ReadMax + 1}, splitView{Off: ReadMax + 1, Dropped: ReadMax + 1}},
		{"the dropped line's tail, then the next line", SplitIn{Off: ReadMax + 1, Data: []byte("rest\nnext\n"), Size: ReadMax + 11}, splitView{Off: ReadMax + 11, Lines: []string{"rest", "next"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := view(Split(c.in)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
