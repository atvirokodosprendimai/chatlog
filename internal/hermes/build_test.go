// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hermes

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hermes/hermestest"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

func at(s int) time.Time { return time.Unix(int64(1_800_000_000+s), 0).UTC() }

func TestBuildCutsAtEachUserMessageAndLeavesTheLastOpen(t *testing.T) {
	out := Build(BuildIn{Source: "src", Session: Session{ID: "s1", Cwd: "/w"}, Messages: []Message{
		{ID: 3, Role: "assistant", Content: "a greeting before any user message", Time: at(0)},
		{ID: 4, Role: "user", Content: "list the files", UID: "u4", Time: at(1)},
		{ID: 5, Role: "assistant", ToolCalls: `[{"id":"c1","type":"function","function":{"name":"terminal","arguments":"{\"command\":\"ls -la\"}"}}]`, Time: at(2)},
		{ID: 6, Role: "tool", ToolCallID: "c1", Content: "a.txt", Time: at(5)},
		{ID: 7, Role: "assistant", Content: "one file: a.txt", Time: at(6)},
		{ID: 8, Role: "user", Content: "thanks", Time: at(7)},
	}})
	if len(out.Closed) != 1 || out.Open == nil {
		t.Fatalf("closed %d open %v", len(out.Closed), out.Open)
	}
	e := out.Closed[0]
	if e.UUID != "hermes:u4" || e.Words != "list the files" || e.Answer != "one file: a.txt" || !e.Closed || e.Offset != 4 || e.Cwd != "/w" {
		t.Fatalf("%+v", e)
	}
	if len(e.Parts) != 2 || e.Parts[0].Kind != transcript.ToolCall || e.Parts[0].Text != "ls -la" || e.Parts[0].Name != "terminal" ||
		e.Parts[0].Took != 3*time.Second || e.Parts[1].Kind != transcript.ToolOutput || e.Parts[1].Text != "a.txt" {
		t.Fatalf("parts %+v", e.Parts)
	}
	if !e.End.Equal(at(6)) {
		t.Fatalf("end %v", e.End)
	}
	if out.Open.UUID != "hermes:s1:8" || out.Open.Closed || out.Next != 8 {
		t.Fatalf("open %+v next %d", out.Open, out.Next)
	}
}

func TestBuildClosesTheLastExchangeOfAnEndedSession(t *testing.T) {
	out := Build(BuildIn{Session: Session{ID: "s", Ended: true}, From: 10, Messages: []Message{
		{ID: 10, Role: "user", Content: "q", Time: at(1)}, {ID: 11, Role: "assistant", Content: "a", Time: at(2)},
	}})
	if out.Open != nil || len(out.Closed) != 1 || !out.Closed[0].Closed || out.Next != 12 {
		t.Fatalf("%+v", out)
	}
	if none := Build(BuildIn{From: 42}); none.Next != 42 || none.Open != nil {
		t.Fatalf("no messages: %+v", none)
	}
}

func TestBuildRedactsAndKeepsOnlyTheNameOfADotenvFile(t *testing.T) {
	out := Build(BuildIn{Session: Session{ID: "s"}, Messages: []Message{
		{ID: 1, Role: "user", Content: "use password=hunter2secret please", Time: at(1)},
		{ID: 2, Role: "assistant", ToolCalls: `[{"id":"c","name":"read_file","arguments":{"path":"app/.env"}}]`, Time: at(2)},
		{ID: 3, Role: "tool", ToolCallID: "c", Content: "DB_URL=postgres://x", Time: at(3)},
		{ID: 4, Role: "user", Content: "[summary of earlier turns]", Summary: true, Time: at(4)},
	}})
	e := out.Open
	if strings.Contains(e.Words, "hunter2secret") {
		t.Fatalf("not redacted: %q", e.Words)
	}
	if len(e.Parts) != 3 || !strings.Contains(e.Parts[0].Text, ".env: content not recorded") || strings.Contains(e.Parts[1].Text, "postgres") ||
		e.Parts[2].Kind != transcript.Machine {
		t.Fatalf("parts %+v", e.Parts)
	}
}

func TestBuildReadsContentGivenAsAListOfParts(t *testing.T) {
	out := Build(BuildIn{Session: Session{ID: "s"}, Messages: []Message{
		{ID: 1, Role: "user", Content: `[{"type":"text","text":"what is "},{"type":"image_url"},{"type":"text","text":"this"}]`, Time: at(1)},
	}})
	if out.Open.Words != "what is [image]this" {
		t.Fatalf("%q", out.Open.Words)
	}
}

func TestFindListsTheHomeAndEachProfile(t *testing.T) {
	fsys := fstest.MapFS{
		"state.db":                   {},
		"profiles/work/state.db":     {},
		"profiles/work/chatlog.json": {Data: []byte(`{"project":"ops"}`)},
		"profiles/empty/config.yaml": {},
	}
	got := Find(FindIn{Home: "/h/.hermes", FS: fsys})
	if len(got) != 2 || got[0].Path != "/h/.hermes/state.db" || got[0].Project != "hermes-fleet" ||
		got[1].Path != "/h/.hermes/profiles/work/state.db" || got[1].Project != "ops" {
		t.Fatalf("%+v", got)
	}
	if got := Find(FindIn{Home: "/h/agent", FS: fstest.MapFS{"state.db": {}}}); len(got) != 1 || got[0].Project != "agent-fleet" {
		t.Fatalf("%+v", got)
	}
	if got := Find(FindIn{Home: "/h/none", FS: fstest.MapFS{}}); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestReaderReadsInBatchesSkipsRewoundRowsAndNeverWrites(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.db")
	h := hermestest.New(t, p, "WAL")
	h.Session("s1", "", 1)
	h.Add(hermestest.Msg{Session: "s1", Role: "user", Content: "one", Time: 1.25})
	h.Add(hermestest.Msg{Session: "s1", Role: "assistant", Content: "gone", Time: 2, Inactive: true})
	h.Add(hermestest.Msg{Session: "s2", Role: "user", Content: "two", Time: 3})
	r, err := Open(OpenIn{Path: p})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ch, err := r.Changes(t.Context(), ChangesIn{After: 0, Max: 2})
	if err != nil || ch.Hi != 2 || ch.Count != 2 || len(ch.Sessions) != 1 || ch.Sessions[0] != "s1" {
		t.Fatalf("%+v %v", ch, err)
	}
	msgs, err := r.Messages(t.Context(), MessagesIn{Session: "s1", From: 0, To: 3})
	if err != nil || len(msgs) != 1 || msgs[0].Content != "one" || msgs[0].UID == "" || !msgs[0].Time.Equal(time.Unix(1, 250_000_000).UTC()) {
		t.Fatalf("%+v %v", msgs, err)
	}
	if s, err := r.Session(t.Context(), "s2"); err != nil || s.ID != "s2" || s.Ended { // no sessions row: not ended
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := r.db.Exec(`DELETE FROM messages`); err == nil {
		t.Fatal("the reader wrote Hermes's file")
	}
}
