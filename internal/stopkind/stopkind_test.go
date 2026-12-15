// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package stopkind

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	rows := []struct {
		name string
		in   SplitIn
		want SplitOut
	}{
		{"empty answer", SplitIn{Answer: ""}, SplitOut{}},
		{"only spaces", SplitIn{Answer: "  \n\t\n "}, SplitOut{}},
		{"lead of attention neglected sit lines is no block",
			SplitIn{Answer: "attention: a\nneglected: b\n\nSit/x y"}, SplitOut{}},
		{"lead lines then a block: lead is no block, block is 1",
			SplitIn{Answer: "attention: a\nproblem: known/made-up-x"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "known/made-up-x", Text: "problem: known/made-up-x"}}}},
		{"other lead is block 1 kind empty",
			SplitIn{Answer: "hello\nneutral: x"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: "", Text: "hello"},
				{N: 2, Kind: Neutral, Text: "neutral: x"},
			}}},
		{"mixed lead (one allowed, one not) is a block with both lines",
			SplitIn{Answer: "attention: a\nhello"},
			SplitOut{Blocks: []Block{{N: 1, Kind: "", Text: "attention: a\nhello"}}}},
		{"plain text only is block 1 kind empty",
			SplitIn{Answer: "just words"},
			SplitOut{Blocks: []Block{{N: 1, Kind: "", Text: "just words"}}}},
		{"kind word inside a line is not a kind line",
			SplitIn{Answer: "see problem: known/a"},
			SplitOut{Blocks: []Block{{N: 1, Kind: "", Text: "see problem: known/a"}}}},
		{"all forms, case-insensitive, one block each",
			SplitIn{Answer: "- problem: known/a\n**problem:** known/b\n**problem**: known/c\nPROBLEM: known/d\n* Solution: rule/e\nNeutral: f"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Problem, Key: "known/a", Text: "- problem: known/a"},
				{N: 2, Kind: Problem, Key: "known/b", Text: "**problem:** known/b"},
				{N: 3, Kind: Problem, Key: "known/c", Text: "**problem**: known/c"},
				{N: 4, Kind: Problem, Key: "known/d", Text: "PROBLEM: known/d"},
				{N: 5, Kind: Solution, Key: "rule/e", Text: "* Solution: rule/e"},
				{N: 6, Kind: Neutral, Text: "Neutral: f"},
			}}},
		{"marks: quote, numbers with . and ), heading, plus",
			SplitIn{Answer: "> problem: known/unread\n1. problem: k/x\n2) problem: k/x\n## problem: k/x\n+ neutral: a"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Problem, Key: "known/unread", Text: "> problem: known/unread"},
				{N: 2, Kind: Problem, Key: "k/x", Text: "1. problem: k/x"},
				{N: 3, Kind: Problem, Key: "k/x", Text: "2) problem: k/x"},
				{N: 4, Kind: Problem, Key: "k/x", Text: "## problem: k/x"},
				{N: 5, Kind: Neutral, Text: "+ neutral: a"},
			}}},
		{"marks: a heading of 6 # and a bold word, a two-digit number",
			SplitIn{Answer: "###### **problem:** k/x\n12. solution: k/y"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Problem, Key: "k/x", Text: "###### **problem:** k/x"},
				{N: 2, Kind: Solution, Key: "k/y", Text: "12. solution: k/y"},
			}}},
		{"marks: # with no space is no kind line",
			SplitIn{Answer: "#problem: k/x"},
			SplitOut{Blocks: []Block{{N: 1, Kind: "", Text: "#problem: k/x"}}}},
		{"marks: seven # is no kind line",
			SplitIn{Answer: "####### problem: k/x"},
			SplitOut{Blocks: []Block{{N: 1, Kind: "", Text: "####### problem: k/x"}}}},
		{"marks: a number with no space after the dot is no kind line",
			SplitIn{Answer: "1.problem: k/x"},
			SplitOut{Blocks: []Block{{N: 1, Kind: "", Text: "1.problem: k/x"}}}},
		{"marks: only one mark is cut",
			SplitIn{Answer: "- > problem: k/x"},
			SplitOut{Blocks: []Block{{N: 1, Kind: "", Text: "- > problem: k/x"}}}},
		{"block holds its lines up to the next kind line",
			SplitIn{Answer: "neutral: a\nmore a\n\nsolution: rule/x\nline"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Neutral, Text: "neutral: a\nmore a\n"},
				{N: 2, Kind: Solution, Key: "rule/x", Text: "solution: rule/x\nline"},
			}}},
		{"kind line inside a fence is not one",
			SplitIn{Answer: "neutral: a\n```\nproblem: known/x\n```\nafter"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Neutral, Text: "neutral: a\n```\nproblem: known/x\n```\nafter"}}}},
		{"kind line after a closed fence is one again",
			SplitIn{Answer: "neutral: a\n  ```go\nx\n```\nproblem: known/y"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Neutral, Text: "neutral: a\n  ```go\nx\n```"},
				{N: 2, Kind: Problem, Key: "known/y", Text: "problem: known/y"},
			}}},
		{"fence in the lead hides its kind line",
			SplitIn{Answer: "```\nproblem: known/x\n```"},
			SplitOut{Blocks: []Block{{N: 1, Kind: "", Text: "```\nproblem: known/x\n```"}}}},
		{"fence: an unclosed fence opens nothing, a later kind line is read",
			SplitIn{Answer: "neutral: a\n```\nproblem: known/x"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Neutral, Text: "neutral: a\n```"},
				{N: 2, Kind: Problem, Key: "known/x", Text: "problem: known/x"},
			}}},
		{"fence: two fences pair and still hide",
			SplitIn{Answer: "```\nproblem: known/x\n```\nneutral: b"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: "", Text: "```\nproblem: known/x\n```"},
				{N: 2, Kind: Neutral, Text: "neutral: b"},
			}}},
		{"fence: three fences, the third has no partner and opens nothing",
			SplitIn{Answer: "neutral: a\n```\nproblem: known/x\n```\n```\nproblem: known/y"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Neutral, Text: "neutral: a\n```\nproblem: known/x\n```\n```"},
				{N: 2, Kind: Problem, Key: "known/y", Text: "problem: known/y"},
			}}},
		{"fence: a line that opens and closes a fence on itself is a plain line",
			SplitIn{Answer: "neutral: a\n```x``` see\nproblem: known/unread\n```y``` end"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Neutral, Text: "neutral: a\n```x``` see"},
				{N: 2, Kind: Problem, Key: "known/unread", Text: "problem: known/unread\n```y``` end"},
			}}},
		{"key cut: backticks and trailing dot",
			SplitIn{Answer: "problem: `known/x`."},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "known/x", Text: "problem: `known/x`."}}}},
		{"key cut: comma then more words",
			SplitIn{Answer: "solution: rule/y, done"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Solution, Key: "rule/y", Text: "solution: rule/y, done"}}}},
		{"key cut: bold stars and colon",
			SplitIn{Answer: "problem: **known/x**:"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "known/x", Text: "problem: **known/x**:"}}}},
		{"key cut: semicolon",
			SplitIn{Answer: "problem: known/x;"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "known/x", Text: "problem: known/x;"}}}},
		{"key cut: parentheses",
			SplitIn{Answer: "problem: (known/x)"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "known/x", Text: "problem: (known/x)"}}}},
		{"key cut: closing bracket",
			SplitIn{Answer: "problem: known/x]"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "known/x", Text: "problem: known/x]"}}}},
		{"key cut: double quotes",
			SplitIn{Answer: "problem: \"known/x\""},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "known/x", Text: "problem: \"known/x\""}}}},
		{"key cut: single quotes and comma",
			SplitIn{Answer: "solution: 'rule/y',"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Solution, Key: "rule/y", Text: "solution: 'rule/y',"}}}},
		{"key cut: square and curly brackets",
			SplitIn{Answer: "problem: [known/x]\nproblem: {known/z}"},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: Problem, Key: "known/x", Text: "problem: [known/x]"},
				{N: 2, Kind: Problem, Key: "known/z", Text: "problem: {known/z}"},
			}}},
		{"key cut: global/ is cut by Norm after the trim",
			SplitIn{Answer: "problem: global/x"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "x", Text: "problem: global/x"}}}},
		{"key is normalised: global/ and @label",
			SplitIn{Answer: "problem: global/known/x@proj"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "known/x", Text: "problem: global/known/x@proj"}}}},
		{"word without a slash is no key",
			SplitIn{Answer: "problem: nokey here"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "", Text: "problem: nokey here"}}}},
		{"placeholder braces are no key",
			SplitIn{Answer: "solution: {key} text"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Solution, Key: "", Text: "solution: {key} text"}}}},
		{"kind with nothing after the colon has no key",
			SplitIn{Answer: "problem:"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Problem, Key: "", Text: "problem:"}}}},
		{"neutral has no key even with a slash word",
			SplitIn{Answer: "neutral: known/x"},
			SplitOut{Blocks: []Block{{N: 1, Kind: Neutral, Key: "", Text: "neutral: known/x"}}}},
		{"custom lead replaces the default",
			SplitIn{Answer: "hi: there\nneutral: x", Lead: []string{"hi:"}},
			SplitOut{Blocks: []Block{{N: 1, Kind: Neutral, Text: "neutral: x"}}}},
		{"custom lead: a default prefix is no longer allowed",
			SplitIn{Answer: "attention: a\nneutral: x", Lead: []string{"hi:"}},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: "", Text: "attention: a"},
				{N: 2, Kind: Neutral, Text: "neutral: x"},
			}}},
		{"empty non-nil lead allows nothing",
			SplitIn{Answer: "attention: a\nneutral: x", Lead: []string{}},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: "", Text: "attention: a"},
				{N: 2, Kind: Neutral, Text: "neutral: x"},
			}}},
		{"an empty prefix in lead is skipped, it never matches every line",
			SplitIn{Answer: "hello\nneutral: x", Lead: []string{"", "hi:"}},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: "", Text: "hello"},
				{N: 2, Kind: Neutral, Text: "neutral: x"},
			}}},
		{"a lead of only an empty prefix allows nothing",
			SplitIn{Answer: "attention: a\nneutral: x", Lead: []string{""}},
			SplitOut{Blocks: []Block{
				{N: 1, Kind: "", Text: "attention: a"},
				{N: 2, Kind: Neutral, Text: "neutral: x"},
			}}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got := Split(r.in)
			if !reflect.DeepEqual(got, r.want) {
				t.Fatalf("Split(%+v)\n got %#v\nwant %#v", r.in, got, r.want)
			}
		})
	}
}

func TestNorm(t *testing.T) {
	rows := []struct{ in, want string }{
		{"known/x", "known/x"},
		{"global/known/x", "known/x"},
		{"known/x@proj", "known/x"},
		{"global/known/x@proj", "known/x"},
		{"global/global/x", "global/x"},
		{"x@y", "x"},
		{"a@b/c", "a@b/c"},
		{"known/a@b@c", "known/a@b"},
		{"", ""},
	}
	for _, r := range rows {
		if got := Norm(r.in); got != r.want {
			t.Errorf("Norm(%q) = %q, want %q", r.in, got, r.want)
		}
	}
}

func TestEvidence(t *testing.T) {
	rows := []struct {
		in   string
		want bool
	}{
		{"fixed in 3f2a9c1", true},
		{"commit d314f9387 ok", true},
		{"abcdef0", true},
		{"fixed in 3F2A9C1", true},
		{"ABCDEF0", true},
		{"DEADBEEF", false},
		{strings.Repeat("a1", 20), true},
		{strings.Repeat("A1", 20), true},
		{"12/15", false},
		{"on 12/15 it", false},
		{"24/7", false},
		{"step 1/2", false},
		{"1/2 of it", false},
		{"12 rowsx", false},
		{"12 row", false},
		{"12  rows", false},
		{"12rows", false},
		{"abcde0", false},
		{"deadbeef", false},
		{"1234567", false},
		{"20261215", false},
		{strings.Repeat("a", 20) + strings.Repeat("1", 21), false},
		{"2026-12-15", false},
		{"on 12-15 it", false},
		{"rc=0", true},
		{"rc 3", true},
		{"rc=", false},
		{"exit 1", true},
		{"exit code 2", true},
		{"exit", false},
		{"37/37", false},
		{"37/37 passed", true},
		{"12 rows", true},
		{"3 killed", true},
		{"3 KILLED", true},
		{"2/3 Failed", true},
		{"5 ok", true},
		{"1 green, 2 red", true},
		{"9 tests", true},
		{"4 cases", true},
		{"run 190", true},
		{"run #190", true},
		{"PR #14", true},
		{"it works now, plain words", false},
		{"", false},
	}
	for _, r := range rows {
		if got := Evidence(r.in); got != r.want {
			t.Errorf("Evidence(%q) = %v, want %v", r.in, got, r.want)
		}
	}
}

func keysOf(sols []Sol) []string {
	var k []string
	for _, s := range sols {
		k = append(k, s.Key)
	}
	return k
}

func TestRank(t *testing.T) {
	const proof = "rc=0"
	rows := []struct {
		name string
		in   []Sol
		want []string
	}{
		{"proven before unproven, even when the unproven is newer and linked",
			[]Sol{{Key: "u", Head: "idea", Time: 900, Links: 9}, {Key: "p", Head: proof, Time: 1, Links: 0}},
			[]string{"p", "u"}},
		{"newest proven first, links do not matter",
			[]Sol{{Key: "old", Head: proof, Time: 10, Links: 9}, {Key: "new", Head: proof, Time: 20, Links: 0}},
			[]string{"new", "old"}},
		{"proven with the same time: more links first",
			[]Sol{{Key: "a", Head: proof, Time: 10, Links: 1}, {Key: "b", Head: proof, Time: 10, Links: 5}},
			[]string{"b", "a"}},
		{"unproven: links before time",
			[]Sol{{Key: "new", Head: "x", Time: 20, Links: 1}, {Key: "old", Head: "x", Time: 10, Links: 4}},
			[]string{"old", "new"}},
		{"unproven with the same links: newer first",
			[]Sol{{Key: "old", Head: "x", Time: 10, Links: 2}, {Key: "new", Head: "x", Time: 20, Links: 2}},
			[]string{"new", "old"}},
		{"everything equal: key ascending",
			[]Sol{{Key: "c", Time: 5, Links: 1}, {Key: "a", Time: 5, Links: 1}, {Key: "b", Time: 5, Links: 1}},
			[]string{"a", "b", "c"}},
		{"empty", nil, nil},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got := keysOf(Rank(r.in))
			if !reflect.DeepEqual(got, r.want) {
				t.Fatalf("Rank order = %v, want %v", got, r.want)
			}
		})
	}
}

func TestRankInputUnchanged(t *testing.T) {
	in := []Sol{{Key: "u", Head: "idea", Time: 1}, {Key: "p", Head: "rc=0", Time: 2}}
	before := append([]Sol(nil), in...)
	got := Rank(in)
	if !reflect.DeepEqual(in, before) {
		t.Fatalf("Rank changed its input: %v", in)
	}
	if got[0].Key != "p" {
		t.Fatalf("Rank did not sort the copy: %v", got)
	}
}

const (
	noKind   = "block 1: no kind (problem:, solution: or neutral:)"
	prob     = "known/made-up-x"
	solu     = "rule/fix-y"
	missRead = "block 1 problem: known/made-up-x was neither kv_read nor kv_written in this turn"
	missLink = "block 1 solution: no kv_link solved_by from rule/fix-y in this turn"
	missProv = "block 1 solution: no proven_by (a sha, rc=, exit, a count with its word, run or #N) in the block"
	hdrSols  = "block 1 problem: known/made-up-x has known solutions, answer with them:"
)

func blocked(findings ...string) Out {
	return Out{Block: true, Reason: "answer blocks: " + strings.Join(findings, "\n"), Count: len(findings)}
}

func reads(keys ...string) []Call  { return []Call{{Tool: "kv_read", Read: keys}} }
func writes(keys ...string) []Call { return []Call{{Tool: "kv_write", Wrote: keys}} }
func links(s, p, o string) []Call {
	return []Call{{Tool: "kv_link", Links: []Link{{S: s, P: p, O: o}}}}
}

func sols5() map[string][]Sol {
	return map[string][]Sol{prob: {
		{Key: "rule/s-d", Head: "", Time: 50, Links: 2},
		{Key: "rule/s-a", Head: "fixed, rc=0", Time: 100, Links: 1},
		{Key: "rule/s-e", Head: "idea", Time: 400, Links: 1},
		{Key: "rule/s-b", Head: "fixed in 3f2a9c1", Time: 200, Links: 0},
		{Key: "rule/s-c", Head: "maybe", Time: 300, Links: 9},
	}}
}

func TestJudge(t *testing.T) {
	one := map[string][]Sol{prob: {{Key: "rule/s-one", Head: "the cure", Time: 1}}}
	oneBare := map[string][]Sol{prob: {{Key: "rule/s-one", Head: "", Time: 1}}}
	long := map[string][]Sol{prob: {{Key: "rule/s-long", Head: strings.Repeat("y", 250) + "\nsecond line", Time: 1}}}
	proven := "solution: rule/fix-y done, rc=0"
	rows := []struct {
		name string
		in   In
		want Out
	}{
		// kind none
		{"none: no calls", In{Answer: "just text"}, blocked(noKind)},
		{"none: calls present do not help", In{Answer: "just text", Calls: reads(prob)}, blocked(noKind)},
		{"none: solutions do not help", In{Answer: "just text", Solutions: sols5()}, blocked(noKind)},
		{"empty answer passes", In{Answer: ""}, Out{}},
		{"lead only passes", In{Answer: "attention: a\nneglected: b"}, Out{}},
		// neutral
		{"neutral: no calls", In{Answer: "neutral: hello"}, Out{}},
		{"neutral: with calls and solutions", In{Answer: "neutral: hello", Calls: reads(prob), Solutions: sols5()}, Out{}},
		// problem, no solutions
		{"problem 0 sols: no calls", In{Answer: "problem: " + prob}, blocked(missRead)},
		{"problem 0 sols: nil calls entry empty", In{Answer: "problem: " + prob, Calls: []Call{{Tool: "Bash"}}}, blocked(missRead)},
		{"problem 0 sols: kv_read of the key", In{Answer: "problem: " + prob, Calls: reads(prob)}, Out{}},
		{"problem 0 sols: kv_write of the key", In{Answer: "problem: " + prob, Calls: writes(prob)}, Out{}},
		{"problem 0 sols: read of another key", In{Answer: "problem: " + prob, Calls: reads("known/made-up-z")}, blocked(missRead)},
		{"problem 0 sols: read with global/ and label spelling", In{Answer: "problem: " + prob, Calls: reads("a/b", "global/known/made-up-x@proj")}, Out{}},
		{"problem 0 sols: answer spelling is normalised too", In{Answer: "problem: global/" + prob + "@p", Calls: reads(prob)}, Out{}},
		{"problem 0 sols: empty solutions slice is none", In{Answer: "problem: " + prob, Solutions: map[string][]Sol{prob: {}}}, blocked(missRead)},
		{"problem 0 sols: solutions of another key", In{Answer: "problem: " + prob, Solutions: map[string][]Sol{"known/made-up-z": {{Key: "rule/q"}}}}, blocked(missRead)},
		{"problem no key", In{Answer: "problem: nokey", Calls: reads(prob)}, blocked("block 1 problem: no key")},
		// problem, solutions
		{"problem 1 sol: no calls", In{Answer: "problem: " + prob, Solutions: one}, blocked(hdrSols + "\n  - rule/s-one: the cure")},
		{"problem 1 sol: calls present change nothing", In{Answer: "problem: " + prob, Calls: reads(prob), Solutions: one}, blocked(hdrSols + "\n  - rule/s-one: the cure")},
		{"problem 1 sol: empty head is the key only", In{Answer: "problem: " + prob, Solutions: oneBare}, blocked(hdrSols + "\n  - rule/s-one")},
		{"problem 1 sol: head cut to SolHead on the first line", In{Answer: "problem: " + prob, Solutions: long}, blocked(hdrSols + "\n  - rule/s-long: " + strings.Repeat("y", SolHead))},
		{"problem 5 sols: only 3 lines, ranked",
			In{Answer: "problem: " + prob, Solutions: sols5()},
			blocked(hdrSols + "\n  - rule/s-b: fixed in 3f2a9c1\n  - rule/s-a: fixed, rc=0\n  - rule/s-c: maybe")},
		{"problem 5 sols: calls present change nothing",
			In{Answer: "problem: " + prob, Calls: writes(prob), Solutions: sols5()},
			blocked(hdrSols + "\n  - rule/s-b: fixed in 3f2a9c1\n  - rule/s-a: fixed, rc=0\n  - rule/s-c: maybe")},
		{"problem: solutions are looked up by Norm, whatever the spelling of their key",
			In{Answer: "problem: " + prob, Solutions: map[string][]Sol{
				"global/" + prob: {{Key: "rule/s-g", Head: "from global", Time: 1}},
				prob + "@p":      {{Key: "rule/s-p", Head: "from p", Time: 2}},
			}},
			blocked(hdrSols + "\n  - rule/s-p: from p\n  - rule/s-g: from global")},
		{"problem: solutions under a spelled key do not count for another problem",
			In{Answer: "problem: known/made-up-z", Solutions: map[string][]Sol{"global/" + prob: {{Key: "rule/s-g"}}}},
			blocked("block 1 problem: known/made-up-z was neither kv_read nor kv_written in this turn")},
		{"head cut: a 2-byte rune straddling byte SolHead is dropped whole",
			In{Answer: "problem: " + prob, Solutions: map[string][]Sol{prob: {{Key: "rule/s-h", Head: strings.Repeat("y", SolHead-1) + "é tail"}}}},
			blocked(hdrSols + "\n  - rule/s-h: " + strings.Repeat("y", SolHead-1))},
		{"head cut: a 3-byte rune straddling byte SolHead is dropped whole",
			In{Answer: "problem: " + prob, Solutions: map[string][]Sol{prob: {{Key: "rule/s-h", Head: strings.Repeat("y", SolHead-2) + "€ tail"}}}},
			blocked(hdrSols + "\n  - rule/s-h: " + strings.Repeat("y", SolHead-2))},
		{"head cut: a rune that ends exactly at SolHead stays",
			In{Answer: "problem: " + prob, Solutions: map[string][]Sol{prob: {{Key: "rule/s-h", Head: strings.Repeat("y", SolHead-2) + "é tail"}}}},
			blocked(hdrSols + "\n  - rule/s-h: " + strings.Repeat("y", SolHead-2) + "é")},
		{"head cut: a rune starting at byte SolHead is dropped",
			In{Answer: "problem: " + prob, Solutions: map[string][]Sol{prob: {{Key: "rule/s-h", Head: strings.Repeat("y", SolHead) + "é"}}}},
			blocked(hdrSols + "\n  - rule/s-h: " + strings.Repeat("y", SolHead))},
		// custom lead, repeated keys
		{"custom Lead: its prefix is a lead, not a block", In{Answer: "hi: there\nneutral: x", Lead: []string{"hi:"}}, Out{}},
		{"custom Lead: a default prefix is a block of kind none", In{Answer: "attention: a\nneutral: x", Lead: []string{"hi:"}}, blocked(noKind)},
		{"the same problem key in two blocks gives two findings",
			In{Answer: "problem: " + prob + "\nproblem: " + prob},
			blocked(missRead, "block 2 problem: known/made-up-x was neither kv_read nor kv_written in this turn")},
		{"the same problem key in two blocks, each carries the solutions",
			In{Answer: "problem: " + prob + "\nproblem: " + prob, Solutions: one},
			blocked(hdrSols+"\n  - rule/s-one: the cure",
				"block 2 problem: known/made-up-x has known solutions, answer with them:\n  - rule/s-one: the cure")},
		{"no findings: the reason is empty and the count 0", In{Answer: "neutral: a\nneutral: b", Calls: reads(prob)}, Out{Block: false, Reason: "", Count: 0}},
		// solution
		{"solution 0 sols: no link, no proof", In{Answer: "solution: " + solu + " done"}, blocked(missLink, missProv)},
		{"solution: link solved_by from the problem and proof", In{Answer: proven, Calls: links(solu, "solved_by", prob)}, Out{}},
		{"solution: link fixed_by from the problem and proof", In{Answer: proven, Calls: links(solu, "fixed_by", prob)}, Out{}},
		{"solution: a link that only has K as its object does not count (solved_by)", In{Answer: proven, Calls: links(prob, "solved_by", solu)}, blocked(missLink)},
		{"solution: a link that only has K as its object does not count (fixed_by)", In{Answer: proven, Calls: links(prob, "fixed_by", solu)}, blocked(missLink)},
		{"solution: link from another key to K does not count",
			In{Answer: "solution: rule/s rc=0", Calls: links("known/zzz", "solved_by", "rule/s")},
			blocked("block 1 solution: no kv_link solved_by from rule/s in this turn")},
		{"solution: link with another predicate is absent", In{Answer: proven, Calls: links(prob, "see_also", solu)}, blocked(missLink)},
		{"solution: link of another key is absent", In{Answer: proven, Calls: links(prob, "solved_by", "rule/other")}, blocked(missLink)},
		{"solution: link with global/ and label spelling", In{Answer: proven, Calls: links("global/"+solu+"@p", "solved_by", "global/"+prob)}, Out{}},
		{"solution: link but no proof", In{Answer: "solution: " + solu + " done", Calls: links(solu, "solved_by", prob)}, blocked(missProv)},
		{"solution: proof but no link", In{Answer: proven}, blocked(missLink)},
		{"solution: sha is a proof", In{Answer: "solution: " + solu + " in 3f2a9c1", Calls: links(solu, "solved_by", prob)}, Out{}},
		{"solution 5 sols: solutions do not stand in for the link", In{Answer: "solution: " + solu + " done", Solutions: sols5()}, blocked(missLink, missProv)},
		{"solution 1 sol: solutions do not stand in for the link", In{Answer: proven, Solutions: one}, blocked(missLink)},
		{"solution no key", In{Answer: "solution: no key rc=0"}, blocked("block 1 solution: no key")},
		// several blocks
		{"two good blocks pass", In{Answer: "problem: " + prob + "\nsolution: " + solu + " rc=0", Calls: append(reads(prob), links(solu, "solved_by", prob)...)}, Out{}},
		{"fence: an unclosed fence before a later solution is judged",
			In{Answer: "neutral: a\n```\nsolution: " + solu + " done"},
			blocked("block 2 solution: no kv_link solved_by from rule/fix-y in this turn",
				"block 2 solution: no proven_by (a sha, rc=, exit, a count with its word, run or #N) in the block")},
		{"fence: a closed pair still hides a solution", In{Answer: "neutral: a\n```\nsolution: " + solu + " done\n```"}, Out{}},
		{"fence: three fences, the solution after the third is judged",
			In{Answer: "neutral: a\n```\nx\n```\n```\nsolution: " + solu + " done"},
			blocked("block 2 solution: no kv_link solved_by from rule/fix-y in this turn",
				"block 2 solution: no proven_by (a sha, rc=, exit, a count with its word, run or #N) in the block")},
		{"fence: one-line fences are plain lines, the problem between them is judged",
			In{Answer: "neutral: a\n```x``` see\nproblem: known/unread\n```y``` end"},
			blocked("block 2 problem: known/unread was neither kv_read nor kv_written in this turn")},
		{"marks: a quoted problem line is judged",
			In{Answer: "> problem: known/unread"},
			blocked("block 1 problem: known/unread was neither kv_read nor kv_written in this turn")},
		{"marks: a numbered and a heading problem line are judged",
			In{Answer: "1. problem: k/x\n## problem: k/y"},
			blocked("block 1 problem: k/x was neither kv_read nor kv_written in this turn",
				"block 2 problem: k/y was neither kv_read nor kv_written in this turn")},
		{"solution: a key that looks like a sha is not its own proof",
			In{Answer: "solution: known/p-a1b2c3d", Calls: links("known/p-a1b2c3d", "solved_by", "rule/s")},
			blocked("block 1 solution: no proven_by (a sha, rc=, exit, a count with its word, run or #N) in the block")},
		{"solution: a sha after the key is a proof",
			In{Answer: "solution: known/p-a1b2c3d fixed in 3f2a9c1", Calls: links("known/p-a1b2c3d", "solved_by", "rule/s")},
			Out{}},
		{"solution: a proof on a later line of the block counts",
			In{Answer: "solution: known/p-a1b2c3d\nrc=0", Calls: links("known/p-a1b2c3d", "solved_by", "rule/s")},
			Out{}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got := Judge(r.in)
			if !reflect.DeepEqual(got, r.want) {
				t.Fatalf("Judge\n got %#v\nwant %#v", got, r.want)
			}
		})
	}
}

func TestJudgeReasonWhole(t *testing.T) {
	in := In{
		Answer: "Some lead text\n" +
			"problem: known/made-up-x\n" +
			"solution: rule/fix-y done\n" +
			"neutral: fine\n" +
			"problem: known/made-up-z\n",
		Solutions: map[string][]Sol{"known/made-up-z": {
			{Key: "rule/s-a", Head: "fixed, rc=0", Time: 100, Links: 1},
			{Key: "rule/s-b", Head: "fixed in 3f2a9c1", Time: 200, Links: 0},
		}},
	}
	want := Out{Block: true, Count: 5, Reason: "answer blocks: block 1: no kind (problem:, solution: or neutral:)\n" +
		"block 2 problem: known/made-up-x was neither kv_read nor kv_written in this turn\n" +
		"block 3 solution: no kv_link solved_by from rule/fix-y in this turn\n" +
		"block 3 solution: no proven_by (a sha, rc=, exit, a count with its word, run or #N) in the block\n" +
		"block 5 problem: known/made-up-z has known solutions, answer with them:\n" +
		"  - rule/s-b: fixed in 3f2a9c1\n" +
		"  - rule/s-a: fixed, rc=0"}
	if got := Judge(in); got != want {
		t.Fatalf("Judge\n got %q\nwant %q", got.Reason, want.Reason)
	}
}

func TestJudgeDoesNotChangeInput(t *testing.T) {
	in := In{Answer: "problem: " + prob, Solutions: sols5()}
	before := append([]Sol(nil), in.Solutions[prob]...)
	Judge(in)
	if !reflect.DeepEqual(in.Solutions[prob], before) {
		t.Fatalf("Judge reordered the caller's solutions: %v", in.Solutions[prob])
	}
}

func TestJudgeKeepsSolutionsMap(t *testing.T) {
	m := map[string][]Sol{
		"global/" + prob: {{Key: "rule/s-g", Time: 1}},
		prob + "@p":      {{Key: "rule/s-p", Time: 2}},
	}
	Judge(In{Answer: "problem: " + prob, Solutions: m})
	if len(m) != 2 || len(m["global/"+prob]) != 1 || len(m[prob+"@p"]) != 1 || m[prob] != nil {
		t.Fatalf("Judge changed the caller's map: %v", m)
	}
}
