// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// errText is an error's text, "" for none; every refusal of the domain is a *Refusal.
func errText(t *testing.T, err error, refusal bool) string {
	t.Helper()
	if err == nil {
		return ""
	}
	var r *Refusal
	if errors.As(err, &r) != refusal {
		t.Errorf("error %v: a refusal is %v, want %v", err, !refusal, refusal)
	}
	return err.Error()
}

func TestParseArg(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      ParseArgIn
		want    ParseArgOut
		wantErr string
		refusal bool
	}{
		{name: "a text field holds neither", in: ParseArgIn{"prefix", "jobs"}},
		{name: "who is text", in: ParseArgIn{"who", "w1"}},
		{name: "seq is a number", in: ParseArgIn{"seq", "7"}, want: ParseArgOut{Int: 7}},
		{name: "limit is a number", in: ParseArgIn{"limit", "0"}},
		{name: "seq that is no number", in: ParseArgIn{"seq", "x"}, wantErr: `seq "x": a whole number`, refusal: true},
		{name: "force as the word", in: ParseArgIn{"force", "force"}, want: ParseArgOut{Bool: true}},
		{name: "force as true", in: ParseArgIn{"force", "true"}, want: ParseArgOut{Bool: true}},
		{name: "force as false", in: ParseArgIn{"force", "false"}},
		{name: "force that is neither", in: ParseArgIn{"force", "maybe"}, wantErr: `force "maybe": force, true or false`, refusal: true},
		{name: "a name that is no field is not a refusal", in: ParseArgIn{"colour", "red"}, wantErr: `argument "colour" names no Request field`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseArg(c.in)
			if e := errText(t, err, c.refusal); e != c.wantErr {
				t.Fatalf("error %q, want %q", e, c.wantErr)
			}
			if got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func chk(in CheckIn) CheckIn {
	in.GlobalPrefix, in.GlobalProject, in.Depth = "global/", "global", 5
	return in
}

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      CheckIn
		want    CheckOut
		wantErr string
	}{
		{name: "push", in: chk(CheckIn{Op: "push", Prefix: "jobs/", Item: "a"}), want: CheckOut{Prefix: "jobs"}},
		{name: "a global prefix keeps its word", in: chk(CheckIn{Op: "ls", Prefix: "global/jobs"}), want: CheckOut{Prefix: "global/jobs"}},
		{name: "claim defaults to fifo", in: chk(CheckIn{Op: "claim", Prefix: "q", Who: "w"}), want: CheckOut{Prefix: "q"}},
		{name: "claim fifo", in: chk(CheckIn{Op: "claim", Prefix: "q", Who: "w", Order: "fifo"}), want: CheckOut{Prefix: "q"}},
		{name: "claim lifo", in: chk(CheckIn{Op: "claim", Prefix: "q", Who: "w", Order: "lifo"}), want: CheckOut{Prefix: "q", Lifo: true}},
		{name: "claim in an unknown order", in: chk(CheckIn{Op: "claim", Prefix: "q", Who: "w", Order: "random"}), wantErr: `order "random": fifo or lifo`},
		{name: "an unknown op", in: chk(CheckIn{Op: "pop", Prefix: "q"}), wantErr: `op "pop": one of push, claim, done, release, ls, read, ack, archive`},
		{name: "no prefix", in: chk(CheckIn{Op: "ls"}), wantErr: "prefix: name one, e.g. agent/chatq"},
		{name: "the bare global word is no prefix", in: chk(CheckIn{Op: "ls", Prefix: "global"}), wantErr: "prefix: name one, e.g. agent/chatq"},
		{name: "too many segments", in: chk(CheckIn{Op: "ls", Prefix: "a/b/c/d/e"}), wantErr: `prefix "a/b/c/d/e": at most 4 segments, so <prefix>/<seq> fits the 5-segment key`},
		{name: "a space in the prefix", in: chk(CheckIn{Op: "ls", Prefix: "a b"}), wantErr: `prefix "a b": no spaces`},
		{name: "an empty segment", in: chk(CheckIn{Op: "ls", Prefix: "a//b"}), wantErr: `prefix "a//b": an empty segment`},
		{name: "the prefix is checked before the op", in: chk(CheckIn{Op: "pop"}), wantErr: "prefix: name one, e.g. agent/chatq"},
		{name: "push without an item", in: chk(CheckIn{Op: "push", Prefix: "q"}), wantErr: "item: required"},
		{name: "push an item over the limit", in: chk(CheckIn{Op: "push", Prefix: "q", Item: strings.Repeat("x", ItemMax+1)}),
			wantErr: "item: 301 bytes, over 300: keep a pointer, the long text goes in body"},
		{name: "push an item of two lines", in: chk(CheckIn{Op: "push", Prefix: "q", Item: "a\nb"}), wantErr: "item: one line"},
		{name: "push an item with the separator", in: chk(CheckIn{Op: "push", Prefix: "q", Item: "bad | item"}),
			wantErr: `item: no " | " (it separates the item from its state)`},
		{name: "claim without who", in: chk(CheckIn{Op: "claim", Prefix: "q"}), wantErr: "who: required"},
		{name: "claim as two words", in: chk(CheckIn{Op: "claim", Prefix: "q", Who: "two words"}), wantErr: `who "two words": one word, no spaces or |`},
		{name: "done", in: chk(CheckIn{Op: "done", Prefix: "q", Seq: 1, Note: "ok"}), want: CheckOut{Prefix: "q"}},
		{name: "done with a note over the limit", in: chk(CheckIn{Op: "done", Prefix: "q", Seq: 1, Note: strings.Repeat("n", NoteMax+1)}),
			wantErr: "note: 101 bytes, over 100: keep a pointer, the long text goes in body"},
		{name: "done without a seq", in: chk(CheckIn{Op: "done", Prefix: "q"}), wantErr: "seq: the item's number, 1 or more"},
		{name: "release without a seq", in: chk(CheckIn{Op: "release", Prefix: "q", Seq: -1}), wantErr: "seq: the item's number, 1 or more"},
		{name: "read takes the default limit", in: chk(CheckIn{Op: "read", Prefix: "q", Cursor: "one"}), want: CheckOut{Prefix: "q", Limit: 50}},
		{name: "read takes its limit", in: chk(CheckIn{Op: "read", Prefix: "q", Cursor: "one", Limit: 7}), want: CheckOut{Prefix: "q", Limit: 7}},
		{name: "read is capped", in: chk(CheckIn{Op: "read", Prefix: "q", Cursor: "one", Limit: 9999}), want: CheckOut{Prefix: "q", Limit: 500}},
		{name: "read with a negative limit", in: chk(CheckIn{Op: "read", Prefix: "q", Cursor: "one", Limit: -1}), wantErr: "limit: 0 (default 50) or more"},
		{name: "read with no cursor", in: chk(CheckIn{Op: "read", Prefix: "q"}), wantErr: "cursor: a name of 1 to 40 characters"},
		{name: "read with a cursor that is a path", in: chk(CheckIn{Op: "read", Prefix: "q", Cursor: "a/b"}), wantErr: `cursor "a/b": letters, digits, . _ -`},
		{name: "ack", in: chk(CheckIn{Op: "ack", Prefix: "q", Cursor: "c.1_x-y", Seq: 2}), want: CheckOut{Prefix: "q"}},
		{name: "ack without a seq", in: chk(CheckIn{Op: "ack", Prefix: "q", Cursor: "one"}), wantErr: "seq: the item read last, 1 or more"},
		{name: "archive", in: chk(CheckIn{Op: "archive", Prefix: "q"}), want: CheckOut{Prefix: "q"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Check(c.in)
			if e := errText(t, err, true); e != c.wantErr {
				t.Fatalf("error %q, want %q", e, c.wantErr)
			}
			if got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestHead(t *testing.T) {
	for _, c := range []struct {
		name string
		in   HeadIn
		want HeadOut
	}{
		{"open", HeadIn{Item{State: StateOpen, Item: "a | b c"}}, HeadOut{"[ ] a | b c"}},
		{"claimed", HeadIn{Item{State: StateClaimed, Item: "x", Who: "w", At: "T"}}, HeadOut{"[~] x | claimed by=w at=T"}},
		{"done with a note", HeadIn{Item{State: StateDone, Item: "x", Who: "w", At: "T", Note: "n with spaces"}}, HeadOut{"[x] x | done by=w at=T note=n with spaces"}},
		{"done without who", HeadIn{Item{State: StateDone, Item: "x", At: "T"}}, HeadOut{"[x] x | done at=T"}},
		{"a state with no form is written open", HeadIn{Item{State: StateOther, Item: "x"}}, HeadOut{"[ ] x"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Head(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestParseHead(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ParseHeadIn
		want ParseHeadOut
	}{
		{"open keeps a separator inside the item", ParseHeadIn{"[ ] a | b c"}, ParseHeadOut{Item{State: StateOpen, Item: "a | b c", Head: "[ ] a | b c"}}},
		{"claimed", ParseHeadIn{"[~] x | claimed by=w at=T"}, ParseHeadOut{Item{State: StateClaimed, Item: "x", Who: "w", At: "T", Head: "[~] x | claimed by=w at=T"}}},
		{"done with a note of spaces", ParseHeadIn{"[x] x | done by=w at=T note=n with spaces"},
			ParseHeadOut{Item{State: StateDone, Item: "x", Who: "w", At: "T", Note: "n with spaces", Head: "[x] x | done by=w at=T note=n with spaces"}}},
		{"done without who", ParseHeadIn{"[x] x | done at=T"}, ParseHeadOut{Item{State: StateDone, Item: "x", At: "T", Head: "[x] x | done at=T"}}},
		{"done with only a note", ParseHeadIn{"[x] x | done note=only"}, ParseHeadOut{Item{State: StateDone, Item: "x", Note: "only", Head: "[x] x | done note=only"}}},
		{"an older done note has no state part", ParseHeadIn{"[x] step 1"}, ParseHeadOut{Item{State: StateDone, Item: "step 1", Head: "[x] step 1"}}},
		{"a claimed head whose state word is another one stays whole", ParseHeadIn{"[~] x | done by=w at=T"},
			ParseHeadOut{Item{State: StateClaimed, Item: "x | done by=w at=T", Head: "[~] x | done by=w at=T"}}},
		{"no marker is other", ParseHeadIn{"agent x next=step 2"}, ParseHeadOut{Item{State: StateOther, Item: "agent x next=step 2", Head: "agent x next=step 2"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ParseHead(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
	// A head written is the head read back.
	for _, it := range []Item{
		{State: StateOpen, Item: "a | b c"},
		{State: StateClaimed, Item: "x", Who: "w", At: "T"},
		{State: StateDone, Item: "x", Who: "w", At: "T", Note: "n with spaces"},
		{State: StateDone, Item: "x", At: "T"},
	} {
		h := Head(HeadIn{it}).Head
		got := ParseHead(ParseHeadIn{h}).Item
		got.Head = ""
		if got != it {
			t.Errorf("%q parses to %+v, want %+v", h, got, it)
		}
	}
}

func TestIndex(t *testing.T) {
	in := func(prefix, project string, rows ...Row) IndexIn {
		return IndexIn{Prefix: prefix, Project: project, GlobalPrefix: "global/", GlobalProject: "global", Rows: rows}
	}
	for _, c := range []struct {
		name string
		in   IndexIn
		want IndexOut
	}{
		{"items in seq order, a cursor apart, what is no item left out",
			in("jobs", "p",
				Row{Key: "jobs/000002", Value: "[x] b | done at=T", Project: "p"},
				Row{Key: "jobs/000001", Value: "[ ] a", Body: "long", Project: "p"},
				Row{Key: "jobs/cursor-one", Value: "seq=1 at=T", Project: "p"},
				Row{Key: "jobs/000003/deep", Value: "[ ] deeper", Project: "p"},
				Row{Key: "jobs/00", Value: "agent note", Project: "p"},
				Row{Key: "jobs/abc", Value: "[ ] named", Project: "p"},
				Row{Key: "jobs/1234567890", Value: "[ ] ten digits", Project: "p"},
				Row{Key: "jobs/", Value: "bare", Project: "p"},
				Row{Key: "jobs/000001", Value: "[ ] a again", Project: "p"},
				Row{Key: "other/000001", Value: "[ ] elsewhere", Project: "p"}),
			IndexOut{
				Items: []Item{
					{Seq: 1, Key: "jobs/000001", State: StateOpen, Item: "a", Body: "long", Head: "[ ] a"},
					{Seq: 2, Key: "jobs/000002", State: StateDone, Item: "b", At: "T", Head: "[x] b | done at=T"},
				},
				Cursors: map[string]Row{"one": {Key: "jobs/cursor-one", Value: "seq=1 at=T", Project: "p"}},
			}},
		{"a project list leaves the global rows of the same name",
			in("jobs", "p", Row{Key: "jobs/000001", Value: "[ ] mine", Project: "p"}, Row{Key: "jobs/000002", Value: "[ ] theirs", Project: "global"}),
			IndexOut{Items: []Item{{Seq: 1, Key: "jobs/000001", State: StateOpen, Item: "mine", Head: "[ ] mine"}}, Cursors: map[string]Row{}}},
		{"a global list keeps its prefix in the key and only the global rows",
			in("global/jobs", "p", Row{Key: "jobs/000001", Value: "[ ] theirs", Project: "global"}, Row{Key: "jobs/000002", Value: "[ ] mine", Project: "p"}),
			IndexOut{Items: []Item{{Seq: 1, Key: "global/jobs/000001", State: StateOpen, Item: "theirs", Head: "[ ] theirs"}}, Cursors: map[string]Row{}}},
		{"a deleted row is an item marked deleted",
			in("jobs", "p", Row{Key: "jobs/000001", Value: "[ ] a", Project: "p", Deleted: true}),
			IndexOut{Items: []Item{{Seq: 1, Key: "jobs/000001", State: StateOpen, Item: "a", Head: "[ ] a", Deleted: true}}, Cursors: map[string]Row{}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Index(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestPushPlan(t *testing.T) {
	for _, c := range []struct {
		name string
		in   PushIn
		want PushOut
	}{
		{"the first item is 1", PushIn{Prefix: "jobs", Item: "a"}, PushOut{1, "jobs/000001", "[ ] a"}},
		{"one after the last", PushIn{Prefix: "jobs", Item: "c", All: []Item{{Seq: 1}, {Seq: 2}}}, PushOut{3, "jobs/000003", "[ ] c"}},
		{"a gap is not filled", PushIn{Prefix: "jobs", Item: "d", All: []Item{{Seq: 1}, {Seq: 5}}}, PushOut{6, "jobs/000006", "[ ] d"}},
		{"an archived item still counts", PushIn{Prefix: "jobs", Item: "d", All: []Item{{Seq: 1, Deleted: true}, {Seq: 3, Deleted: true}}}, PushOut{4, "jobs/000004", "[ ] d"}},
		{"a global prefix", PushIn{Prefix: "global/agent/x", Item: "s"}, PushOut{1, "global/agent/x/000001", "[ ] s"}},
		{"a seq wider than the padding", PushIn{Prefix: "jobs", Item: "z", All: []Item{{Seq: 999999}}}, PushOut{1000000, "jobs/1000000", "[ ] z"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := PushPlan(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPickClaim(t *testing.T) {
	items := []Item{
		{Seq: 1, Key: "j/000001", State: StateClaimed, Item: "a", Who: "x", At: "T0", Head: "[~] a | claimed by=x at=T0"},
		{Seq: 2, Key: "j/000002", State: StateOpen, Item: "b", Head: "[ ] b", Body: "long"},
		{Seq: 3, Key: "j/000003", State: StateOpen, Item: "c", Head: "[ ] c"},
		{Seq: 4, Key: "j/000004", State: StateDone, Item: "d", At: "T0", Head: "[x] d | done at=T0"},
	}
	b := Item{Seq: 2, Key: "j/000002", State: StateOpen, Item: "b", Head: "[ ] b", Body: "long"}
	c := Item{Seq: 3, Key: "j/000003", State: StateOpen, Item: "c", Head: "[ ] c"}
	for _, tc := range []struct {
		name string
		in   ClaimIn
		want ClaimOut
	}{
		{"fifo takes the oldest open one", ClaimIn{Items: items, Who: "w", Now: "T1"},
			ClaimOut{Pick: b, Next: Item{Seq: 2, Key: "j/000002", State: StateClaimed, Item: "b", Who: "w", At: "T1", Body: "long", Head: "[~] b | claimed by=w at=T1"}}},
		{"lifo takes the newest open one", ClaimIn{Items: items, Lifo: true, Who: "w", Now: "T1"},
			ClaimOut{Pick: c, Next: Item{Seq: 3, Key: "j/000003", State: StateClaimed, Item: "c", Who: "w", At: "T1", Head: "[~] c | claimed by=w at=T1"}}},
		{"none open is empty", ClaimIn{Items: []Item{items[0], items[3]}, Who: "w", Now: "T1"}, ClaimOut{Empty: true}},
		{"no items is empty", ClaimIn{Who: "w", Now: "T1"}, ClaimOut{Empty: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := PickClaim(tc.in); got != tc.want {
				t.Errorf("%+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestChange(t *testing.T) {
	open := Item{Seq: 1, Key: "jobs/000001", State: StateOpen, Item: "a", Head: "[ ] a", Body: "long"}
	claimed := Item{Seq: 1, Key: "jobs/000001", State: StateClaimed, Item: "a", Who: "w", At: "T0", Head: "[~] a | claimed by=w at=T0", Body: "long"}
	done := Item{Seq: 1, Key: "jobs/000001", State: StateDone, Item: "a", Who: "w", At: "T0", Head: "[x] a | done by=w at=T0"}
	for _, c := range []struct {
		name    string
		in      ChangeIn
		want    ChangeOut
		wantErr string
		refusal bool
	}{
		{name: "done of an open item", in: ChangeIn{Op: "done", Prefix: "jobs", Seq: 1, Now: "T1", Items: []Item{open}},
			want: ChangeOut{open, Item{Seq: 1, Key: "jobs/000001", State: StateDone, Item: "a", At: "T1", Body: "long", Head: "[x] a | done at=T1"}}},
		{name: "done of a claimed item keeps the claimer and takes the note", in: ChangeIn{Op: "done", Prefix: "jobs", Seq: 1, Now: "T1", Note: "ok sha 123", Items: []Item{claimed}},
			want: ChangeOut{claimed, Item{Seq: 1, Key: "jobs/000001", State: StateDone, Item: "a", Who: "w", At: "T1", Note: "ok sha 123", Body: "long", Head: "[x] a | done by=w at=T1 note=ok sha 123"}}},
		{name: "done names who", in: ChangeIn{Op: "done", Prefix: "jobs", Seq: 1, Who: "v", Now: "T1", Items: []Item{claimed}},
			want: ChangeOut{claimed, Item{Seq: 1, Key: "jobs/000001", State: StateDone, Item: "a", Who: "v", At: "T1", Body: "long", Head: "[x] a | done by=v at=T1"}}},
		{name: "release puts a claim back to open and drops who and when", in: ChangeIn{Op: "release", Prefix: "jobs", Seq: 1, Now: "T1", Items: []Item{claimed}},
			want: ChangeOut{claimed, Item{Seq: 1, Key: "jobs/000001", State: StateOpen, Item: "a", Body: "long", Head: "[ ] a"}}},
		{name: "done of a done item", in: ChangeIn{Op: "done", Prefix: "jobs", Seq: 1, Items: []Item{done}},
			wantErr: "jobs seq 1 is done: done takes an item that is open or claimed", refusal: true},
		{name: "release of an open item", in: ChangeIn{Op: "release", Prefix: "jobs", Seq: 1, Items: []Item{open}},
			wantErr: "jobs seq 1 is open: release takes an item that is claimed", refusal: true},
		{name: "a seq that is no item", in: ChangeIn{Op: "done", Prefix: "jobs", Seq: 9, Items: []Item{open}}, wantErr: "jobs: no live item seq 9", refusal: true},
		{name: "an op that moves nothing", in: ChangeIn{Op: "claim", Prefix: "jobs", Seq: 1, Items: []Item{open}}, wantErr: `change: op "claim" is neither done nor release`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Change(c.in)
			if e := errText(t, err, c.refusal); e != c.wantErr {
				t.Fatalf("error %q, want %q", e, c.wantErr)
			}
			if got != c.want {
				t.Errorf("%+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestLs(t *testing.T) {
	open := Item{Seq: 1, State: StateOpen}
	claimed := Item{Seq: 2, State: StateClaimed}
	done := Item{Seq: 3, State: StateDone}
	other := Item{Seq: 4, State: StateOther}
	gone := []Item{{Seq: 1, State: StateDone, Deleted: true}, {Seq: 2, State: StateDone, Deleted: true}}
	for _, c := range []struct {
		name string
		in   LsIn
		want LsOut
	}{
		{"each state counted, progress done over total", LsIn{[]Item{open, claimed, done, other}},
			LsOut{Items: []Item{open, claimed, done, other}, Counts: Counts{Open: 1, Claimed: 1, Done: 1, Other: 1, Total: 4, Progress: "1/4"}}},
		{"nothing", LsIn{}, LsOut{Counts: Counts{Progress: "0/0"}}},
		{"a deleted item is left out while a live one remains", LsIn{[]Item{open, {Seq: 2, State: StateDone, Deleted: true}}},
			LsOut{Items: []Item{open}, Counts: Counts{Open: 1, Total: 1, Progress: "0/1"}}},
		{"only deleted items: archived, shown as they stood", LsIn{gone},
			LsOut{Items: gone, Counts: Counts{Done: 2, Total: 2, Progress: "2/2"}, Archived: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Ls(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestReadWindow(t *testing.T) {
	three := []Item{{Seq: 1}, {Seq: 2}, {Seq: 3}}
	for _, c := range []struct {
		name    string
		in      ReadIn
		want    ReadOut
		wantErr string
	}{
		{name: "no cursor sees every item", in: ReadIn{Items: three, Limit: 50}, want: ReadOut{Items: three}},
		{name: "a cursor at 2 sees the third", in: ReadIn{Items: three, CursorHead: "seq=2 at=T", HasCursor: true, Limit: 50}, want: ReadOut{Items: []Item{{Seq: 3}}, CursorSeq: 2}},
		{name: "the limit cuts the window", in: ReadIn{Items: three, Limit: 2}, want: ReadOut{Items: []Item{{Seq: 1}, {Seq: 2}}}},
		{name: "a cursor at the end sees none", in: ReadIn{Items: three, CursorHead: "seq=3 at=T", HasCursor: true, Limit: 50}, want: ReadOut{Items: []Item{}, CursorSeq: 3}},
		{name: "a head that is no cursor", in: ReadIn{Items: three, CursorHead: "oops", HasCursor: true, Limit: 50}, wantErr: `cursor head "oops" is not seq=<n>`},
		{name: "a head whose seq is no number", in: ReadIn{Items: three, CursorHead: "seq=x at=T", HasCursor: true, Limit: 50}, wantErr: `strconv.Atoi: parsing "x": invalid syntax`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ReadWindow(c.in)
			if e := errText(t, err, false); e != c.wantErr {
				t.Fatalf("error %q, want %q", e, c.wantErr)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestAckPlan(t *testing.T) {
	three := []Item{{Seq: 1}, {Seq: 2}, {Seq: 3}}
	for _, c := range []struct {
		name    string
		in      AckIn
		want    AckOut
		wantErr string
		refusal bool
	}{
		{name: "a new cursor", in: AckIn{Prefix: "ev", Cursor: "one", Now: "T", Seq: 2, Items: three},
			want: AckOut{Key: "ev/cursor-one", Value: "seq=2 at=T"}},
		{name: "forward from 2", in: AckIn{Prefix: "ev", Cursor: "one", Now: "T", Seq: 3, Items: three, CursorHead: "seq=2 at=T0", HasCursor: true},
			want: AckOut{Key: "ev/cursor-one", Value: "seq=3 at=T", At: 2}},
		{name: "the same seq writes nothing", in: AckIn{Prefix: "ev", Cursor: "one", Now: "T", Seq: 2, Items: three, CursorHead: "seq=2 at=T0", HasCursor: true},
			want: AckOut{Key: "ev/cursor-one", At: 2, Noop: true}},
		{name: "back is refused", in: AckIn{Prefix: "ev", Cursor: "one", Now: "T", Seq: 1, Items: three, CursorHead: "seq=2 at=T0", HasCursor: true},
			wantErr: "cursor one is at 2: ack 1 would move it back", refusal: true},
		{name: "a seq that is no live item", in: AckIn{Prefix: "ev", Cursor: "one", Now: "T", Seq: 9, Items: three}, wantErr: "ev: no live item seq 9 to ack", refusal: true},
		{name: "a head that is no cursor", in: AckIn{Prefix: "ev", Cursor: "one", Now: "T", Seq: 2, Items: three, CursorHead: "zzz", HasCursor: true},
			wantErr: `cursor head "zzz" is not seq=<n>`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := AckPlan(c.in)
			if e := errText(t, err, c.refusal); e != c.wantErr {
				t.Fatalf("error %q, want %q", e, c.wantErr)
			}
			if got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestArchivePlan(t *testing.T) {
	d1 := Item{Seq: 1, Key: "ev/000001", State: StateDone, Head: "[x] a | done at=T"}
	d2 := Item{Seq: 2, Key: "ev/000002", State: StateDone, Head: "[x] b | done at=T"}
	op := Item{Seq: 3, Key: "ev/000003", State: StateOpen, Head: "[ ] c"}
	cl := Item{Seq: 1, Key: "ev/000001", State: StateClaimed, Head: "[~] a | claimed by=w at=T"}
	for _, c := range []struct {
		name    string
		in      ArchiveIn
		want    ArchiveOut
		wantErr string
	}{
		{name: "all done and every cursor at the end: items, then cursors by name", in: ArchiveIn{Prefix: "ev", Items: []Item{d1, d2},
			Cursors: map[string]string{"zed": "seq=2 at=T", "cockpit": "seq=2 at=T"}},
			want: ArchiveOut{Del: []string{"ev/000001", "ev/000002", "ev/cursor-cockpit", "ev/cursor-zed"},
				IfValue: map[string]string{"ev/000001": d1.Head, "ev/000002": d2.Head, "ev/cursor-cockpit": "seq=2 at=T", "ev/cursor-zed": "seq=2 at=T"},
				Counts:  Counts{Done: 2, Total: 2, Progress: "2/2"}}},
		{name: "nothing live", in: ArchiveIn{Prefix: "ev"}, wantErr: "ev: nothing live to archive"},
		{name: "an open item refuses", in: ArchiveIn{Prefix: "ev", Items: []Item{d1, d2, op}},
			wantErr: "ev: 1 item(s) or cursor(s) not done (3 open): finish them, or archive with force"},
		{name: "a claimed and an open item are named in order", in: ArchiveIn{Prefix: "ev", Items: []Item{cl, op}},
			wantErr: "ev: 2 item(s) or cursor(s) not done (1 claimed, 3 open): finish them, or archive with force"},
		{name: "a cursor behind refuses", in: ArchiveIn{Prefix: "ev", Items: []Item{d1, d2}, Cursors: map[string]string{"cockpit": "seq=1 at=T"}},
			wantErr: "ev: 1 item(s) or cursor(s) not done (cursor cockpit behind): finish them, or archive with force"},
		{name: "a cursor whose head cannot be read counts as behind", in: ArchiveIn{Prefix: "ev", Items: []Item{d1}, Cursors: map[string]string{"bad": "zzz"}},
			wantErr: "ev: 1 item(s) or cursor(s) not done (cursor bad behind): finish them, or archive with force"},
		{name: "force archives an unfinished list", in: ArchiveIn{Prefix: "ev", Items: []Item{cl, op}, Force: true},
			want: ArchiveOut{Del: []string{"ev/000001", "ev/000003"}, IfValue: map[string]string{"ev/000001": cl.Head, "ev/000003": op.Head},
				Counts: Counts{Open: 1, Claimed: 1, Total: 2, Progress: "0/2"}}},
		{name: "cursors alone are archived", in: ArchiveIn{Prefix: "ev", Cursors: map[string]string{"one": "seq=0 at=T"}},
			want: ArchiveOut{Del: []string{"ev/cursor-one"}, IfValue: map[string]string{"ev/cursor-one": "seq=0 at=T"}, Counts: Counts{Progress: "0/0"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ArchivePlan(c.in)
			if e := errText(t, err, true); e != c.wantErr {
				t.Fatalf("error %q, want %q", e, c.wantErr)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestArgNames(t *testing.T) {
	type out struct {
		names    []string
		required int
	}
	for _, c := range []struct {
		name string
		in   Op
		want out
	}{
		{"one required", Op{Name: "ls", Args: "prefix"}, out{[]string{"prefix"}, 1}},
		{"an optional last", Op{Name: "claim", Args: "prefix who [order]"}, out{[]string{"prefix", "who", "order"}, 2}},
		{"two optional", Op{Name: "done", Args: "prefix seq [note] [who]"}, out{[]string{"prefix", "seq", "note", "who"}, 2}},
		{"the table's push", Ops[0], out{[]string{"prefix", "item", "body"}, 2}},
		{"the table's archive", Ops[7], out{[]string{"prefix", "force"}, 1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			names, required := c.in.ArgNames()
			if got := (out{names, required}); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}
