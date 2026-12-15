// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestEncodeUndo(t *testing.T) {
	for _, c := range []struct {
		name string
		in   EncodeUndoIn
		want string
	}{
		{"one JSON line per edge", EncodeUndoIn{[]Found{l("rule/a", "supersedes", "fact/b", RuleNamed), l("fact/b", "decided_by", "chat:5", RuleChat)}},
			"{\"s\":\"rule/a\",\"p\":\"supersedes\",\"o\":\"fact/b\",\"rule\":\"named\"}\n{\"s\":\"fact/b\",\"p\":\"decided_by\",\"o\":\"chat:5\",\"rule\":\"chat\"}\n"},
		{"no edges, no file", EncodeUndoIn{}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := EncodeUndo(c.in)
			if err != nil || string(got.Data) != c.want {
				t.Fatalf("%q %v\nwant %q", got.Data, err, c.want)
			}
		})
	}
}

func TestParseUndo(t *testing.T) {
	good := "{\"s\":\"rule/a\",\"p\":\"supersedes\",\"o\":\"fact/b\",\"rule\":\"named\"}"
	type want struct {
		del       []Link
		errPrefix string
	}
	for _, c := range []struct {
		name string
		in   ParseUndoIn
		want want
	}{
		{"an edge per line", ParseUndoIn{strings.NewReader(good + "\n" + good + "\n"), 1 << 16}, want{[]Link{{S: "rule/a", P: "supersedes", O: "fact/b"}, {S: "rule/a", P: "supersedes", O: "fact/b"}}, ""}},
		{"blank lines are skipped", ParseUndoIn{strings.NewReader("\n" + good + "\n\n"), 1 << 16}, want{[]Link{{S: "rule/a", P: "supersedes", O: "fact/b"}}, ""}},
		{"an empty file names nothing", ParseUndoIn{strings.NewReader(""), 1 << 16}, want{}},
		{"no s", ParseUndoIn{strings.NewReader("\n" + `{"p":"see_also","o":"x"}` + "\n"), 1 << 16}, want{nil, "undo line 2 is not an edge {s, p, o}: "}},
		{"no p", ParseUndoIn{strings.NewReader("\n" + `{"s":"rule/a","o":"x"}` + "\n"), 1 << 16}, want{nil, "undo line 2 is not an edge {s, p, o}: "}},
		{"no o", ParseUndoIn{strings.NewReader("\n" + `{"s":"rule/a","p":"see_also"}` + "\n"), 1 << 16}, want{nil, "undo line 2 is not an edge {s, p, o}: "}},
		{"not json", ParseUndoIn{strings.NewReader("\nnot json\n"), 1 << 16}, want{nil, "undo line 2 is not an edge {s, p, o}: "}},
		{"a line over the bound refuses the file", ParseUndoIn{strings.NewReader(strings.Repeat("a", 5000)), 4096}, want{nil, "bufio.Scanner: token too long"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseUndo(c.in)
			if c.want.errPrefix == "" && err != nil || c.want.errPrefix != "" && (err == nil || !strings.HasPrefix(err.Error(), c.want.errPrefix)) {
				t.Fatalf("error %v, want prefix %q", err, c.want.errPrefix)
			}
			if !slices.Equal(got.Del, c.want.del) {
				t.Fatalf("got %v want %v", got.Del, c.want.del)
			}
		})
	}
}
