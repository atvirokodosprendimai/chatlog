// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func call(name, text string) Part { return Part{Kind: ToolCall, Name: name, Text: text} }

func out(n int) Part { return Part{Kind: ToolOutput, Text: strings.Repeat("o", n)} }

func ex(parts ...Part) Exchange {
	return Exchange{Words: "user words here", Answer: "the answer", Parts: parts}
}

func manySteps() []Part {
	var parts []Part
	for i := 0; i < 2000; i++ {
		parts = append(parts, call("Bash", "cmd"), out(100))
	}
	return parts
}

// expect is what a row asks of BuildOut: texts it holds or lacks, a token ceiling, a cut floor, the over-limit flag.
type expect struct {
	EmbedHas   []string
	EmbedLacks []string
	FullHas    []string
	MaxTokens  int // 0: not checked
	CutMin     int
	CutZero    bool
	Over       bool
}

func TestBuild(t *testing.T) {
	words, answer, text := strings.Repeat("w", 3000), strings.Repeat("a", 3000), strings.Repeat("t", 3000)
	start := time.Date(2026, 11, 8, 9, 0, 1, 0, time.UTC)
	rows := []struct {
		name string
		in   BuildIn
		want expect
	}{
		{
			name: "under the limit is whole",
			in:   BuildIn{Exchange: ex(call("Bash", "ls"), out(50)), Limit: 4000},
			want: expect{EmbedHas: []string{"ls"}, EmbedLacks: []string{"cut"}, FullHas: []string{"user words here", "the answer"}, CutZero: true},
		},
		{
			name: "output is cut in the middle, longest first",
			in: BuildIn{Exchange: ex(
				Part{Kind: ToolOutput, Text: "HEAD" + strings.Repeat("x", 40000) + "TAIL"},
				Part{Kind: ToolOutput, Text: "shortoutput"}), Limit: 4000},
			want: expect{EmbedHas: []string{"HEAD", "TAIL", "shortoutput", "cut "}, FullHas: []string{strings.Repeat("x", 40000)}, MaxTokens: 4000, CutMin: 25000},
		},
		{
			name: "words, assistant text and answer are never cut",
			in: BuildIn{Exchange: Exchange{Words: words, Answer: answer, Parts: []Part{
				out(90000), {Kind: Text, Text: text}, call("Write", strings.Repeat("c", 90000)),
			}}, Limit: 4000},
			want: expect{EmbedHas: []string{words, answer, text}, MaxTokens: 4000},
		},
		{
			name: "a thousand small steps collapse",
			in:   BuildIn{Exchange: ex(manySteps()...), Limit: 4000},
			want: expect{EmbedHas: []string{"tool steps cut"}, MaxTokens: 4000},
		},
		{
			name: "protected text over the limit is flagged",
			in:   BuildIn{Exchange: Exchange{Words: strings.Repeat("w", 20000), Answer: "a"}, Limit: 4000},
			want: expect{EmbedHas: []string{strings.Repeat("w", 20000)}, Over: true},
		},
		{
			name: "a cut keeps valid UTF-8",
			in:   BuildIn{Exchange: ex(Part{Kind: ToolOutput, Text: strings.Repeat("éàè", 20000)}), Limit: 4000},
			want: expect{EmbedHas: []string{"cut "}, MaxTokens: 4000, CutMin: 1},
		},
		{
			name: "full text labels every kind, with time, duration and error of a call",
			in: BuildIn{Exchange: Exchange{Words: "w", Agent: "sub", Answer: "done", Parts: []Part{
				{Kind: Text, Text: "thinking"},
				{Kind: ToolCall, Name: "Bash", Text: "make", Time: start, Took: 2500 * time.Millisecond, Error: true},
				{Kind: ToolOutput, Text: "exit 2", Error: true},
				{Kind: ToolCall, Name: "Read", Text: "/x", Time: start.Add(3 * time.Second), Took: 200 * time.Millisecond},
				{Kind: ToolOutput, Text: "ok"},
				{Kind: Machine, Text: "note"},
			}}, Limit: 4000},
			want: expect{FullHas: []string{"User (to agent sub): w\n\n[assistant]\nthinking\n\n[tool Bash 09:00:01Z 2.5s error]\nmake\n\n" +
				"[output error]\nexit 2\n\n[tool Read 09:00:04Z 200ms]\n/x\n\n[output]\nok\n\n[machine]\nnote\n\nA: done\n"}, CutZero: true},
		},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got := Build(r.in)
			if !utf8.ValidString(got.Embed) || !utf8.ValidString(got.Full) {
				t.Fatal("broken rune")
			}
			if got.OverLimit != r.want.Over {
				t.Fatalf("OverLimit %v, want %v", got.OverLimit, r.want.Over)
			}
			if r.want.MaxTokens > 0 && Tokens(got.Embed) > r.want.MaxTokens {
				t.Fatalf("tokens %d over %d", Tokens(got.Embed), r.want.MaxTokens)
			}
			if r.want.CutZero && got.CutBytes != 0 {
				t.Fatalf("cut %d, want none", got.CutBytes)
			}
			if got.CutBytes < r.want.CutMin {
				t.Fatalf("cut %d, want at least %d", got.CutBytes, r.want.CutMin)
			}
			for _, w := range r.want.EmbedHas {
				if !strings.Contains(got.Embed, w) {
					t.Fatalf("embed lacks %.40q", w)
				}
			}
			for _, w := range r.want.EmbedLacks {
				if strings.Contains(got.Embed, w) {
					t.Fatalf("embed holds %.40q", w)
				}
			}
			for _, w := range r.want.FullHas {
				if !strings.Contains(got.Full, w) {
					t.Fatalf("full lacks %.40q", w)
				}
			}
		})
	}
}

func TestCallInfo(t *testing.T) {
	start := time.Date(2026, 11, 8, 9, 0, 1, 0, time.UTC)
	rows := []struct {
		name string
		in   Part
		want string
	}{
		{"name only", Part{Name: "Bash"}, "Bash"},
		{"with start", Part{Name: "Bash", Time: start}, "Bash 09:00:01Z"},
		{"start, duration and error", Part{Name: "Bash", Time: start, Took: 2500 * time.Millisecond, Error: true}, "Bash 09:00:01Z 2.5s error"},
		{"duration rounds to 100ms", Part{Name: "Read", Time: start, Took: 249 * time.Millisecond}, "Read 09:00:01Z 200ms"},
		{"error only", Part{Name: "Bash", Error: true}, "Bash error"},
		{"start in another zone is shown in UTC", Part{Name: "X", Time: start.In(time.FixedZone("p2", 7200))}, "X 09:00:01Z"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := CallInfo(r.in); got != r.want {
				t.Fatalf("%q, want %q", got, r.want)
			}
		})
	}
}

func TestTokens(t *testing.T) {
	rows := []struct {
		name string
		in   string
		want int
	}{
		{"empty", "", 0},
		{"under three bytes", "ab", 0},
		{"three bytes", "abc", 1},
		{"bytes not runes", "éé", 1},
		{"six bytes", "abcdef", 2},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := Tokens(r.in); got != r.want {
				t.Fatalf("%d, want %d", got, r.want)
			}
		})
	}
}

func TestCutMiddle(t *testing.T) {
	type in struct {
		s string
		n int
	}
	rows := []struct {
		name string
		in   in
		want string
	}{
		{"fits", in{"abc", 3}, "abc"},
		{"head and tail around the marker", in{strings.Repeat("a", 100), 30}, "aaa[... cut 100 bytes ...]aaaa"},
		{"below the marker only the marker is left", in{strings.Repeat("a", 100), 10}, "[... cut 100 bytes ...]"},
		{"never inside a rune", in{strings.Repeat("é", 50), 40}, "éééé[... cut 100 bytes ...]éééé"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := cutMiddle(r.in.s, r.in.n); got != r.want {
				t.Fatalf("%q, want %q", got, r.want)
			}
		})
	}
}
