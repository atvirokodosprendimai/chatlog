// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hermes

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/hermes/hermestest"
	"github.com/atvirokodosprendimai/chatlog/internal/transcript"
)

func at(s int) time.Time { return time.Unix(int64(1_800_000_000+s), 0).UTC() }

// TestBuild is the shell's one table: the redaction, the dotenv marking and the answer the domain does not know; the
// rows of the domain itself are in domain/domain_test.go.
func TestBuild(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      BuildIn
		secrets []string // texts that must not survive anywhere in the exchange
		parts   []string // "kind:text" of each step left after the answer is taken
		answer  bool
	}{
		{
			name: "words and the answer are redacted",
			in: BuildIn{Session: Session{ID: "s"}, Messages: []Message{
				{ID: 1, Role: "user", Content: "use password=hunter2secret please", Time: at(1)},
				{ID: 2, Role: "assistant", Content: "set api_key=sk-livesecret0 in the vault", Time: at(2)},
			}},
			secrets: []string{"hunter2secret", "sk-livesecret0"},
			answer:  true,
		},
		{
			name: "a dotenv call and its output keep no content, the summary is a machine step",
			in: BuildIn{Session: Session{ID: "s"}, Messages: []Message{
				{ID: 1, Role: "user", Content: "q", Time: at(1)},
				{ID: 2, Role: "assistant", ToolCalls: `[{"id":"c","name":"read_file","arguments":{"path":"app/.env"}}]`, Time: at(2)},
				{ID: 3, Role: "tool", ToolCallID: "c", Content: "DB_URL=postgres://x", Time: at(3)},
				{ID: 4, Role: "user", Content: "[summary of earlier turns]", Summary: true, Time: at(4)},
				{ID: 5, Role: "assistant", Content: "done", Time: at(5)},
			}},
			secrets: []string{"postgres://x"},
			parts: []string{fmt.Sprintf("%d:[touches .env: content not recorded]", transcript.ToolCall),
				fmt.Sprintf("%d:[a dotenv file: content not recorded]", transcript.ToolOutput),
				fmt.Sprintf("%d:[summary of earlier turns]", transcript.Machine)},
			answer: true,
		},
		{
			name: "a dotenv call without an id drops no other output",
			in: BuildIn{Session: Session{ID: "s"}, Messages: []Message{
				{ID: 1, Role: "user", Content: "q", Time: at(1)},
				{ID: 2, Role: "assistant", ToolCalls: `[{"name":"read_file","arguments":{"path":".env"}}]`, Time: at(2)},
				{ID: 3, Role: "tool", Content: "the build log", Time: at(3)},
			}},
			parts: []string{fmt.Sprintf("%d:[touches .env: content not recorded]", transcript.ToolCall), fmt.Sprintf("%d:the build log", transcript.ToolOutput)},
		},
		{
			name: "an OpenAI shaped call is shown as its command and its duration is kept",
			in: BuildIn{Source: "src", Session: Session{ID: "s1", Cwd: "/w"}, Messages: []Message{
				{ID: 4, Role: "user", Content: "list the files", UID: "u4", Time: at(1)},
				{ID: 5, Role: "assistant", ToolCalls: `[{"id":"c1","type":"function","function":{"name":"terminal","arguments":"{\"command\":\"ls -la\"}"}}]`, Time: at(2)},
				{ID: 6, Role: "tool", ToolCallID: "c1", Content: "a.txt", Time: at(5)},
				{ID: 7, Role: "assistant", Content: "one file: a.txt", Time: at(6)},
			}},
			parts:  []string{fmt.Sprintf("%d:ls -la", transcript.ToolCall), fmt.Sprintf("%d:a.txt", transcript.ToolOutput)},
			answer: true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := Build(c.in)
			e := out.Open
			if e == nil {
				t.Fatalf("no open exchange: %+v", out)
			}
			var parts []string
			for _, p := range e.Parts {
				parts = append(parts, fmt.Sprintf("%d:%s", p.Kind, p.Text))
			}
			if !reflect.DeepEqual(parts, c.parts) || (e.Answer != "") != c.answer {
				t.Errorf("parts %q answer %q, want parts %q answer %v", parts, e.Answer, c.parts, c.answer)
			}
			all := e.Words + e.Answer + strings.Join(parts, "")
			for _, s := range c.secrets {
				if strings.Contains(all, s) {
					t.Errorf("%q survived in %q", s, all)
				}
			}
		})
	}
}

func TestBuildMapsTheDomainsExchange(t *testing.T) {
	for _, c := range []struct {
		name string
		in   BuildIn
		want transcript.Exchange
		next int64
	}{
		{
			name: "the ids, the times, the duration and the answer of a closed exchange",
			in: BuildIn{Source: "src", Session: Session{ID: "s1", Cwd: "/w"}, Messages: []Message{
				{ID: 4, Role: "user", Content: "list the files", UID: "u4", Time: at(1)},
				{ID: 5, Role: "assistant", ToolCalls: `[{"id":"c1","type":"function","function":{"name":"terminal","arguments":"{\"command\":\"ls -la\"}"}}]`, Time: at(2)},
				{ID: 6, Role: "tool", ToolCallID: "c1", Content: "a.txt", Time: at(5)},
				{ID: 7, Role: "assistant", Content: "one file: a.txt", Time: at(6)},
				{ID: 8, Role: "user", Content: "thanks", Time: at(7)},
			}},
			want: transcript.Exchange{UUID: "hermes:u4", Session: "s1", Cwd: "/w", Source: "src", Offset: 4, Time: at(1), End: at(6),
				Words: "list the files", Answer: "one file: a.txt", Closed: true, Parts: []transcript.Part{
					{Kind: transcript.ToolCall, Name: "terminal", Text: "ls -la", ID: "c1", Time: at(2), Took: 3 * time.Second},
					{Kind: transcript.ToolOutput, Text: "a.txt", ID: "c1"},
				}},
			next: 8,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := Build(c.in)
			if len(out.Closed) != 1 || out.Open == nil || out.Next != c.next || !reflect.DeepEqual(out.Closed[0], c.want) {
				t.Errorf("got %+v\nwant %+v next %d", out, c.want, c.next)
			}
		})
	}
}

func TestFind(t *testing.T) {
	fsys := fstest.MapFS{ // rooted at /
		"h/.hermes/state.db":                   {},
		"h/.hermes/profiles/work/state.db":     {},
		"h/.hermes/profiles/work/chatlog.json": {Data: []byte(`{"project":"ops"}`)},
		"h/.hermes/profiles/empty/config.yaml": {},
		"h/agent/state.db":                     {},
		"h/agent/chatlog.json":                 {Data: []byte(`{"other":1}`)},
		"srv/x/hermes.sqlite":                  {},
	}
	for _, c := range []struct {
		name string
		in   FindIn
		want []DB
	}{
		{"the home and each profile", FindIn{Home: "/h/.hermes"}, []DB{
			{Path: "/h/.hermes/state.db", Home: "/h/.hermes", Project: "hermes"},
			{Path: "/h/.hermes/profiles/work/state.db", Home: "/h/.hermes/profiles/work", Project: "ops"}}},
		{"a chatlog.json without a project", FindIn{Home: "/h/agent"}, []DB{{Path: "/h/agent/state.db", Home: "/h/agent", Project: "agent"}}},
		{"a file named directly", FindIn{Home: "/srv/x/hermes.sqlite"}, []DB{{Path: "/srv/x/hermes.sqlite", Home: "/srv/x", Project: "x"}}},
		{"a made-up suffix on a profile", FindIn{Home: "/h/agent", Suffix: "-made"}, []DB{{Path: "/h/agent/state.db", Home: "/h/agent", Project: "agent-made"}}},
		{"a made-up suffix on the default home", FindIn{Home: "/h/.hermes", Suffix: "-made"}, []DB{
			{Path: "/h/.hermes/state.db", Home: "/h/.hermes", Project: "hermes-made"},
			{Path: "/h/.hermes/profiles/work/state.db", Home: "/h/.hermes/profiles/work", Project: "ops"}}},
		{"a home that is not there", FindIn{Home: "/h/none"}, nil},
		{"an empty home is never the current directory", FindIn{Home: ""}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.in.FS = fsys
			if got := Find(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v want %+v", got, c.want)
			}
		})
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
	h.End("s1", 9)
	if _, err := h.Exec(`UPDATE sessions SET git_repo_root = '/repo' WHERE id = 's1'`); err != nil {
		t.Fatal(err)
	}
	if s, err := r.Session(t.Context(), "s1"); err != nil || !s.Ended || s.Cwd != "/repo" { // no cwd: the repository root
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := r.db.Exec(`DELETE FROM messages`); err == nil {
		t.Fatal("the reader wrote Hermes's file")
	}
}

func TestReaderCutsALongToolOutputAndSaysSo(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.db")
	h := hermestest.New(t, p, "WAL")
	long := strings.Repeat("x", ToolOutputMax+10)
	h.Add(hermestest.Msg{Session: "s", Role: "tool", Content: long, Time: 1})
	h.Add(hermestest.Msg{Session: "s", Role: "assistant", Content: long, Time: 2}) // only a tool's output is cut
	r, err := Open(OpenIn{Path: p})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	msgs, err := r.Messages(t.Context(), MessagesIn{Session: "s", From: 0, To: 9})
	if err != nil || len(msgs) != 2 || !strings.HasPrefix(msgs[0].Content, long[:ToolOutputMax]) || strings.Contains(msgs[0].Content, long[:ToolOutputMax+1]) ||
		!strings.HasSuffix(msgs[0].Content, "[... cut by chatlog at 32768 characters]") || msgs[1].Content != long {
		t.Fatalf("%d %v", len(msgs), err)
	}
}
