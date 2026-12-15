// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"reflect"
	"testing"
)

func notes(pairs ...string) []Note {
	var out []Note
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, Note{Key: pairs[i], Value: pairs[i+1]})
	}
	return out
}

func groupsOfSigs(s []Sig) []string {
	var g []string
	for _, x := range s {
		g = append(g, x.Group)
	}
	return g
}

func groupsOfWords(s []Word) []string {
	var g []string
	for _, x := range s {
		g = append(g, x.Group)
	}
	return g
}

// parsed is what a Parse* out is compared by: the groups read and the keys that did not read.
type parsed struct{ Groups, Bad []string }

func TestParseSigs(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ParseIn
		want parsed
	}{
		{"signatures of every group, in key order, other keys ignored", ParseIn{Sit: "situation/", Notes: notes(
			"situation/push/sig/1", `Bash :: git +push`, "situation/push/sig/2", `Bash :: push.*origin`,
			"situation/tests/sig/1", `Bash :: ^go test`, "situation/other/words/1", `unrelated`)},
			parsed{Groups: []string{"push", "push", "tests"}}},
		{"a value with no separator or with a lookahead is named, not dropped", ParseIn{Sit: "situation/", Notes: notes(
			"situation/a/sig/1", "no separator", "situation/b/sig/1", `Bash :: (?!x)lookahead`, "situation/c/sig/1", `Bash :: ok`)},
			parsed{Groups: []string{"c"}, Bad: []string{"situation/a/sig/1", "situation/b/sig/1"}}},
		{"another situations prefix reads only its own", ParseIn{Sit: "case/", Notes: notes("case/a/sig/1", "Bash :: x", "situation/c/sig/1", "Bash :: y")},
			parsed{Groups: []string{"a"}}},
		{"a dot in the prefix is a dot", ParseIn{Sit: "c.se/", Notes: notes("cxse/e/sig/1", "Bash :: z", "c.se/f/sig/1", "Bash :: z")},
			parsed{Groups: []string{"f"}}},
		{"no notes", ParseIn{Sit: "situation/"}, parsed{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := ParseSigs(c.in)
			if got := (parsed{groupsOfSigs(out.Sigs), out.Bad}); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestMatchSigs(t *testing.T) {
	sigs := ParseSigs(ParseIn{Sit: "situation/", Notes: notes(
		"situation/push/sig/1", `Bash :: git +push`,
		"situation/push/sig/2", `Bash :: push.*origin`,
		"situation/tests/sig/1", `Bash :: ^go test`, // a line start, in a command of several lines
		"situation/edit/sig/1", `Edit|Write :: \.env`,
		"situation/mcp/sig/1", `mcp__.*__kv_write :: "waits/`,
	)}).Sigs
	for _, c := range []struct {
		name string
		in   MatchSigsIn
		want MatchOut
	}{
		{"input is case-insensitive", MatchSigsIn{sigs, "Bash", "GIT PUSH origin main"}, MatchOut{[]string{"push"}}},
		{"two signatures of one group count once", MatchSigsIn{sigs, "Bash", "git push origin main"}, MatchOut{[]string{"push"}}},
		{"the tool is a full match, not a prefix", MatchSigsIn{sigs, "BashOutput", "git push"}, MatchOut{}},
		{"a prefix of the tool name is not the tool", MatchSigsIn{sigs, "xBash", "git push"}, MatchOut{}},
		{"a line start inside a command", MatchSigsIn{sigs, "Bash", "cd x\ngo test ./..."}, MatchOut{[]string{"tests"}}},
		{"not at a line start", MatchSigsIn{sigs, "Bash", "echo go test"}, MatchOut{}},
		{"alternation of tools", MatchSigsIn{sigs, "Write", `{"file_path":"/a/.env"}`}, MatchOut{[]string{"edit"}}},
		{"another tool of the alternation", MatchSigsIn{sigs, "Read", `{"file_path":"/a/.env"}`}, MatchOut{}},
		{"a tool by pattern", MatchSigsIn{sigs, "mcp__chatlog__kv_write", `{"set":{"waits/x":"y"}}`}, MatchOut{[]string{"mcp"}}},
		{"no match", MatchSigsIn{sigs, "Bash", "ls"}, MatchOut{}},
		{"no signatures", MatchSigsIn{nil, "Bash", "git push"}, MatchOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MatchSigs(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestParseWords(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ParseIn
		want parsed
	}{
		{"patterns of two groups, a bad one named, sigs ignored", ParseIn{Sit: "situation/", Notes: notes(
			"situation/rel/words/1", `release|ship it`, "situation/rel/words/2", `deploy`, "situation/x/words/1", `(`, "situation/x/sig/1", "Bash :: a")},
			parsed{Groups: []string{"rel", "rel"}, Bad: []string{"situation/x/words/1"}}},
		{"a blank pattern would match everything: bad", ParseIn{Sit: "situation/", Notes: notes("situation/a/words/1", "  ")},
			parsed{Bad: []string{"situation/a/words/1"}}},
		{"another situations prefix", ParseIn{Sit: "case/", Notes: notes("case/a/words/1", "hello", "situation/c/words/1", "bye")},
			parsed{Groups: []string{"a"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := ParseWords(c.in)
			if got := (parsed{groupsOfWords(out.Words), out.Bad}); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestMatchWords(t *testing.T) {
	words := ParseWords(ParseIn{Sit: "situation/", Notes: notes("situation/rel/words/1", `release|ship it`, "situation/rel/words/2", `deploy`, "situation/t/words/1", `test`)}).Words
	for _, c := range []struct {
		name string
		in   MatchWordsIn
		want MatchOut
	}{
		{"the pattern is case-insensitive", MatchWordsIn{words, "Please SHIP IT"}, MatchOut{[]string{"rel"}}},
		{"one group once", MatchWordsIn{words, "Please SHIP IT and deploy"}, MatchOut{[]string{"rel"}}},
		{"two groups, in key order", MatchWordsIn{words, "run the test then deploy"}, MatchOut{[]string{"rel", "t"}}},
		{"nothing", MatchWordsIn{words, "nothing"}, MatchOut{}},
		{"no words", MatchWordsIn{nil, "deploy"}, MatchOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MatchWords(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPatterns(t *testing.T) {
	for _, c := range []struct {
		name     string
		tool     bool
		src      string
		match    string
		want     bool
		wantFail bool
	}{
		{"a tool pattern is a whole match", true, "Bash|Edit", "Edit", true, false},
		{"a tool pattern is not a prefix", true, "Bash", "BashOutput", false, false},
		{"a tool pattern that does not compile", true, "(", "", false, true},
		{"an input pattern is case-insensitive", false, "git push", "GIT PUSH", true, false},
		{"an input pattern anchors at each line", false, "^go test", "cd x\ngo test", true, false},
		{"an input pattern with a lookahead does not compile", false, "(?=x)", "", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := InputRX
			if c.tool {
				f = ToolRX
			}
			out, err := f(PatternIn{Src: c.src})
			if (err != nil) != c.wantFail {
				t.Fatalf("error %v, want failure %v", err, c.wantFail)
			}
			if err == nil && out.RX.MatchString(c.match) != c.want {
				t.Errorf("match %v, want %v", !c.want, c.want)
			}
		})
	}
}

func TestToolText(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ToolTextIn
		want ToolTextOut
	}{
		{"bash is the command", ToolTextIn{"Bash", json.RawMessage(`{"command":"a\nb"}`)}, ToolTextOut{"a\nb"}},
		{"bash without a command is the json", ToolTextIn{"Bash", json.RawMessage(`{"x":1}`)}, ToolTextOut{`{"x":1}`}},
		{"another tool is the compact json", ToolTextIn{"Edit", json.RawMessage("{ \"file_path\" : \"a\" }")}, ToolTextOut{`{"file_path":"a"}`}},
		{"not json stays as it is", ToolTextIn{"Edit", json.RawMessage(`nope`)}, ToolTextOut{`nope`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ToolText(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestBashCommand(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ToolTextIn
		want BashCommandOut
	}{
		{"a bash call", ToolTextIn{"Bash", json.RawMessage(`{"command":"ls"}`)}, BashCommandOut{"ls"}},
		{"another tool", ToolTextIn{"Edit", json.RawMessage(`{"command":"ls"}`)}, BashCommandOut{}},
		{"no input", ToolTextIn{"Bash", nil}, BashCommandOut{}},
		{"an input that does not parse", ToolTextIn{"Bash", json.RawMessage(`{`)}, BashCommandOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := BashCommand(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestLinkedText(t *testing.T) {
	head := "What kv knows about o (linked to it; read before the first act, a note is a pointer, check it):"
	for _, c := range []struct {
		name string
		in   LinkedTextIn
		want LinkedTextOut
	}{
		{"no rows is the head", LinkedTextIn{Obj: "o"}, LinkedTextOut{head}},
		{"a row, a stale row marked", LinkedTextIn{Obj: "o", Rows: []Note{{Key: "k1", Value: "v1"}, {Key: "k2", Value: "v2", Stale: true, Age: "3d"}}},
			LinkedTextOut{head + "\nk1: v1\nk2 (STALE 3d): v2"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LinkedText(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestSituation(t *testing.T) {
	for _, c := range []struct {
		name string
		in   SituationIn
		want SituationOut
	}{
		{"what and rules", SituationIn{"situation/", "g", "what | move", []string{"rule-q/a", "legend-q/x"}}, SituationOut{"situation/g what | move | rules: rule-q/a legend-q/x"}},
		{"nothing but the group", SituationIn{Sit: "situation/", Group: "g"}, SituationOut{"situation/g"}},
		{"rules only", SituationIn{"case/", "g", "", []string{"r"}}, SituationOut{"case/g | rules: r"}},
		{"what only", SituationIn{Sit: "case/", Group: "g", What: "w"}, SituationOut{"case/g w"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Situation(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestLibs(t *testing.T) {
	for _, c := range []struct {
		name string
		in   LibsIn
		want LibsOut
	}{
		{"no library shelf: no library", LibsIn{Linked: []string{"legend-z/x", "shelf-y/w", "lib/q"}, Legend: "legend-z/"}, LibsOut{}},
		{"a legend names the library once", LibsIn{[]string{"legend-z/x", "legend-z/y/z", "legend-z/", "shelf-y/w", "rule/a", "legend-z/x"}, []string{"shelf-y/"}, "legend-z/"},
			LibsOut{[]Lib{{"x", "shelf-y/x/"}}}},
		{"a legend over two libraries", LibsIn{[]string{"legend-z/x"}, []string{"shelf-y/", "shelf-v/"}, "legend-z/"},
			LibsOut{[]Lib{{"x", "shelf-y/x/"}, {"x", "shelf-v/x/"}}}},
		{"no legend: a library key names it", LibsIn{[]string{"shelf-y/w", "shelf-v/u", "shelf-y/w/q", "legend-z/x", "shelf-y/w"}, []string{"shelf-y/", "shelf-v/"}, ""},
			LibsOut{[]Lib{{"w", "shelf-y/w/"}, {"u", "shelf-v/u/"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Libs(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestLibText(t *testing.T) {
	for _, c := range []struct {
		name string
		in   LibTextIn
		want LibTextOut
	}{
		{"two notes on one line", LibTextIn{Lib{"x", "shelf-y/x/"}, notes("shelf-y/x/1", "one", "shelf-y/x/2", "two")},
			LibTextOut{"shelf-y/x (loaded once this session): shelf-y/x/1: one ;; shelf-y/x/2: two"}},
		{"no notes", LibTextIn{Lib: Lib{"x", "shelf-y/x/"}}, LibTextOut{"shelf-y/x (loaded once this session): "}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := LibText(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestNotes(t *testing.T) {
	for _, c := range []struct {
		name string
		in   NotesIn
		want NotesOut
	}{
		{"the values under the prefix, in key order", NotesIn{"hook/prompt/", notes("hook/check/bare", "ok", "hook/prompt/01", "first", "hook/prompt/02", "second", "rule/x", "no")},
			NotesOut{"hook/prompt/01: first\nhook/prompt/02: second"}},
		{"another prefix", NotesIn{"hk/prompt/", notes("hk/prompt/1", "made one", "hook/prompt/1", "default one")}, NotesOut{"hk/prompt/1: made one"}},
		{"no notes, no text", NotesIn{Prompt: "hook/prompt/"}, NotesOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Notes(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}

func TestWantRecall(t *testing.T) {
	for _, c := range []struct {
		name string
		in   WantRecallIn
		want WantRecallOut
	}{
		{"empty", WantRecallIn{""}, WantRecallOut{false}},
		{"one word", WantRecallIn{"ok"}, WantRecallOut{false}},
		{"two words", WantRecallIn{"ok then"}, WantRecallOut{false}},
		{"three words", WantRecallIn{"what is item7"}, WantRecallOut{true}},
		{"three words split by any space", WantRecallIn{"  a\tb\nc "}, WantRecallOut{true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := WantRecall(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPickRecall(t *testing.T) {
	hit := func(key string, score float32) Hit { return Hit{Key: key, Value: "v", Score: score} }
	hits := []Hit{hit("skip-w/a", 0.9), hit("hook/prompt/01", 0.9), hit("a", 0.8), hit("low", 0.41), hit("b", 0.42), hit("c", 0.5), hit("d", 0.6)}
	for _, c := range []struct {
		name string
		in   PickRecallIn
		want PickRecallOut
	}{
		{"the first three at or over 0.42, no skipped shelf, no always-on note", PickRecallIn{hits, []string{"skip-w/"}, "hook/prompt/"}, PickRecallOut{[]int{2, 4, 5}}},
		{"without a skip shelf the skipped one is picked", PickRecallIn{hits, nil, "hook/prompt/"}, PickRecallOut{[]int{0, 2, 4}}},
		{"fewer than three", PickRecallIn{hits[3:5], nil, "hook/prompt/"}, PickRecallOut{[]int{1}}},
		{"no hits", PickRecallIn{Prompt: "hook/prompt/"}, PickRecallOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := PickRecall(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestRecall(t *testing.T) {
	head := "kv for your words (a hit is a pointer, not the state: check it before saying it):"
	for _, c := range []struct {
		name string
		in   RecallIn
		want RecallOut
	}{
		{"no hit, no text", RecallIn{}, RecallOut{}},
		{"a fresh hit has no stale line", RecallIn{[]Hit{{Key: "rule/y", Value: "v", Score: 0.45}}}, RecallOut{head + "\n0.45 rule/y: v"}},
		{"a stale hit is marked and named", RecallIn{[]Hit{{Key: "now/x", Value: "v", Score: 0.5, Stale: true, Age: "13h"}, {Key: "rule/y", Value: "v", Score: 0.45}}},
			RecallOut{head + "\n0.50 now/x (STALE 13h): v\n0.45 rule/y: v\nSTALE NOTES TOUCH THIS PROMPT: check now/x against the source (git, host, code) before acting or saying it; then rewrite or delete the note in the same kv_write."}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Recall(c.in); got != c.want {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}
