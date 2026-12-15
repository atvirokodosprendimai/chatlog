// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package chunk

import (
	"reflect"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/chunk/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

// The translator carries every kind and every field the domain reads.
func TestToDomain(t *testing.T) {
	start := time.Date(2026, 11, 8, 9, 0, 1, 0, time.UTC)
	rows := []struct {
		name string
		in   transcript.Exchange
		want domain.Exchange
	}{
		{"empty", transcript.Exchange{}, domain.Exchange{}},
		{
			"words, agent and answer",
			transcript.Exchange{Words: "w", Agent: "sub", Answer: "a", UUID: "u", Session: "s"},
			domain.Exchange{Words: "w", Agent: "sub", Answer: "a"},
		},
		{
			"every kind and field of a step, in order",
			transcript.Exchange{Words: "w", Parts: []transcript.Part{
				{Kind: transcript.Text, Text: "thinking", ID: "x"},
				{Kind: transcript.ToolCall, Name: "Bash", Text: "make", Time: start, Took: 2500 * time.Millisecond, Error: true},
				{Kind: transcript.ToolOutput, Text: "exit 2", Error: true},
				{Kind: transcript.Machine, Text: "note"},
			}},
			domain.Exchange{Words: "w", Parts: []domain.Part{
				{Kind: domain.Text, Text: "thinking"},
				{Kind: domain.ToolCall, Name: "Bash", Text: "make", Time: start, Took: 2500 * time.Millisecond, Error: true},
				{Kind: domain.ToolOutput, Text: "exit 2", Error: true},
				{Kind: domain.Machine, Text: "note"},
			}},
		},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := toDomain(r.in); !reflect.DeepEqual(got, r.want) {
				t.Fatalf("%+v, want %+v", got, r.want)
			}
		})
	}
}

// Build hands the translated exchange and the limit to the domain and returns its output as a Chunk.
func TestBuildDelegates(t *testing.T) {
	words := "0123456789012345678901234567890123456789"
	rows := []struct {
		name  string
		in    transcript.Exchange
		limit int
		want  Chunk
	}{
		{
			"words and answer",
			transcript.Exchange{Words: "hi", Answer: "yo"},
			DefaultLimit,
			Chunk{Full: "User: hi\n\nA: yo\n", Embed: "User: hi\n\nA: yo\n\n"},
		},
		{
			"a tool call",
			transcript.Exchange{Words: "hi", Answer: "yo", Parts: []transcript.Part{{Kind: transcript.ToolCall, Name: "Bash", Text: "ls"}}},
			DefaultLimit,
			Chunk{Full: "User: hi\n\n[tool Bash]\nls\n\nA: yo\n", Embed: "User: hi\n\nA: yo\n\n[tool Bash]\nls\n\n"},
		},
		{
			"over the limit",
			transcript.Exchange{Words: words},
			5,
			Chunk{Full: "User: " + words + "\n\n", Embed: "User: " + words + "\n\n", OverLimit: true},
		},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if got := Build(r.in, r.limit); got != r.want {
				t.Fatalf("%+v, want %+v", got, r.want)
			}
		})
	}
}
