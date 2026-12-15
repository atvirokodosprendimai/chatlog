// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The logic of the transcript is tested in internal/transcript/domain; this is the shell on real files: the lines it
// cuts, the offsets it hands on, the path it translates (a subagent's file) and the redaction it hands in.

const (
	humanTyped = `{"type":"user","uuid":"u1","sessionId":"s1","cwd":"/repo","timestamp":"2026-10-10T10:00:00Z","origin":{"kind":"human"},"message":{"role":"user","content":"where is it?"}}`
	call       = `{"type":"assistant","uuid":"a1","sessionId":"s1","timestamp":"2026-10-10T10:00:01Z","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash","input":{"command":"ls -l"}}]}}`
	result     = `{"type":"user","uuid":"r1","sessionId":"s1","timestamp":"2026-10-10T10:00:02Z","message":{"role":"user","content":[{"type":"tool_result","content":"file.txt"}]}}`
	mid        = `{"type":"assistant","uuid":"a2","sessionId":"s1","timestamp":"2026-10-10T10:00:03Z","message":{"role":"assistant","content":[{"type":"text","text":"looking"}]}}`
	answer     = `{"type":"assistant","uuid":"a3","sessionId":"s1","timestamp":"2026-10-10T10:00:04Z","message":{"role":"assistant","content":[{"type":"text","text":"it is there"}]}}`
	human2     = `{"type":"user","uuid":"u2","sessionId":"s1","cwd":"/repo","timestamp":"2026-10-10T11:00:00Z","origin":{"kind":"human"},"message":{"role":"user","content":"status"}}`
)

// readIn is a file made of lines (then half a line, with no newline), what is appended after the first read, and the
// machine prefixes of another harness.
type readIn struct {
	path    string
	lines   []string
	half    string
	more    []string
	machine []string
	missing bool
}

// readOut is what the reads saw: the closed exchanges' words, answers and agents, the open exchange, whether the read
// stopped at the end of the last complete line, the secrets left in any text, and what a second read from the cursor saw.
type readOut struct {
	Words, Answers, Agents []string
	OpenUUID               string
	ReadToFull             bool
	Leaked                 []string
	Failed                 bool
	AfterClosed            int
	AfterOpenUUID          string
	AfterAnswer            string
}

func readFile(t *testing.T, in readIn) readOut {
	t.Helper()
	p := filepath.Join(t.TempDir(), in.path)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	full := []byte(strings.Join(in.lines, "\n") + "\n")
	if err := os.WriteFile(p, append(append([]byte{}, full...), in.half...), 0o600); err != nil {
		t.Fatal(err)
	}
	if in.missing {
		p += ".gone"
	}
	var out readOut
	var texts []string
	var got []Exchange
	tail, err := ReadWith(ReadIn{Path: p, Machine: in.machine}, func(e Exchange, _ int64) error { got = append(got, e); return nil })
	if err != nil {
		out.Failed = true
		return out
	}
	if tail.Open != nil {
		out.OpenUUID = tail.Open.UUID
		got = append(got, *tail.Open)
	}
	for _, e := range got {
		if e.Closed {
			out.Words, out.Answers, out.Agents = append(out.Words, e.Words), append(out.Answers, e.Answer), append(out.Agents, e.Agent)
		}
		texts = append(texts, e.Words)
		for _, part := range e.Parts {
			texts = append(texts, part.Text)
		}
	}
	for _, s := range []string{"INVENTED", "inventedtoken", "inventedpass"} {
		if strings.Contains(strings.Join(texts, "\n"), s) {
			out.Leaked = append(out.Leaked, s)
		}
	}
	out.ReadToFull = tail.ReadTo == int64(len(full))
	if len(in.more) > 0 {
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(strings.Join(in.more, "\n") + "\n"); err != nil {
			t.Fatal(err)
		}
		f.Close()
		t2, err := Read(p, tail.Cursor, func(Exchange, int64) error { out.AfterClosed++; return nil })
		if err != nil {
			t.Fatal(err)
		}
		if t2.Open != nil {
			out.AfterOpenUUID, out.AfterAnswer = t2.Open.UUID, t2.Open.Answer
		}
	}
	return out
}

func TestReadFile(t *testing.T) {
	queuedSub := `{"type":"attachment","uuid":"q1","isSidechain":true,"agentId":"ag1","sessionId":"s1","timestamp":"2026-10-10T10:00:02Z","attachment":{"type":"queued_command","prompt":"checking?","origin":{"kind":"human"},"isMeta":true}}`
	queuedSub2 := strings.NewReplacer(`"uuid":"q1"`, `"uuid":"q2"`, "checking?", "again?").Replace(queuedSub)
	secretWords := `{"type":"user","uuid":"u","origin":{"kind":"human"},"message":{"content":"sk-ant-oat01-INVENTEDxxxxxxxxxxxxxxxxx"}}`
	secretCall := `{"type":"assistant","uuid":"a","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"curl -H 'Authorization: Bearer inventedtoken123'"}}]}}`
	secretOut := `{"type":"user","uuid":"r","message":{"content":[{"type":"tool_result","content":"PASSWORD=inventedpass"}]}}`
	otherHarness := `{"type":"user","uuid":"m","origin":{"kind":"human"},"message":{"content":"Made-up harness says hi"}}`
	for _, c := range []struct {
		name string
		in   readIn
		want readOut
	}{
		{"a file read whole: the first exchange closed, the last open", readIn{path: "a.jsonl", lines: []string{humanTyped, call, result, mid, answer, human2}},
			readOut{Words: []string{"where is it?"}, Answers: []string{"it is there"}, Agents: []string{""}, OpenUUID: "u2", ReadToFull: true}},
		{"a half written last line waits for the next read", readIn{path: "a.jsonl", lines: []string{humanTyped, answer}, half: `{"type":"assistant","uuid":"a9","message":{"content":[{"type":"text","te`},
			readOut{OpenUUID: "u1", ReadToFull: true}},
		{"a corrupt complete line is passed over", readIn{path: "a.jsonl", lines: []string{humanTyped, "{not json", answer, human2}},
			readOut{Words: []string{"where is it?"}, Answers: []string{"it is there"}, Agents: []string{""}, OpenUUID: "u2", ReadToFull: true}},
		{"a file in a subagents directory marks the user's words with the agent", readIn{path: "s1/subagents/agent-ag1.jsonl", lines: []string{queuedSub, queuedSub2}},
			readOut{Words: []string{"checking?"}, Answers: []string{""}, Agents: []string{"ag1"}, OpenUUID: "q2", ReadToFull: true}},
		{"a file elsewhere has no agent: the sidechain row is not the session's", readIn{path: "s1/other/agent-ag1.jsonl", lines: []string{queuedSub, queuedSub2}},
			readOut{ReadToFull: true}},
		{"the cursor stands at the open exchange, so a later read rebuilds it whole", readIn{path: "a.jsonl", lines: []string{humanTyped, answer, human2},
			more: []string{`{"type":"assistant","uuid":"a7","message":{"content":[{"type":"text","text":"works"}]}}`}},
			readOut{Words: []string{"where is it?"}, Answers: []string{"it is there"}, Agents: []string{""}, OpenUUID: "u2", ReadToFull: true, AfterOpenUUID: "u2", AfterAnswer: "works"}},
		{"secrets are redacted before leaving the parser", readIn{path: "a.jsonl", lines: []string{secretWords, secretCall, secretOut}},
			readOut{OpenUUID: "u", ReadToFull: true}},
		{"the reader's machine prefixes are not the user", readIn{path: "a.jsonl", lines: []string{humanTyped, otherHarness, answer, human2}, machine: []string{"Made-up harness says"}},
			readOut{Words: []string{"where is it?"}, Answers: []string{"it is there"}, Agents: []string{""}, OpenUUID: "u2", ReadToFull: true}},
		{"without them the same text is the user's", readIn{path: "a.jsonl", lines: []string{humanTyped, otherHarness, answer, human2}},
			readOut{Words: []string{"where is it?", "Made-up harness says hi"}, Answers: []string{"", "it is there"}, Agents: []string{"", ""}, OpenUUID: "u2", ReadToFull: true}},
		{"a file that is not there is an error", readIn{path: "a.jsonl", lines: []string{humanTyped}, missing: true}, readOut{Failed: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := readFile(t, c.in); fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

// The wrappers keep the API: each calls the domain with the one In its old signature built.
func TestAPI(t *testing.T) {
	times := string(rune(0xd7))
	for _, c := range []struct {
		name string
		got  func() string
		want string
	}{
		{"Injected", func() string {
			return fmt.Sprint(Injected(InjectedIn{Text: "Stop hook feedback: x"}), Injected(InjectedIn{Text: "hi"}))
		}, "true false"},
		{"MachinePrefixes", func() string { return fmt.Sprintf("%q", MachinePrefixes("A\n\n B \n")) }, `["A" "B"]`},
		{"Finish", func() string {
			e := Finish(Exchange{Parts: []Part{{Kind: Text, Text: "a"}, {Kind: ToolCall, Name: "x"}}})
			return fmt.Sprintf("%s %d", e.Answer, len(e.Parts))
		}, "a 1"},
		{"Seen", func() string { return Seen(SeenLineIn{Line: "m: x", Marker: "m:"}) }, "m: x (" + times + "1 this session)"},
		{"SeenSuffix", func() string { return SeenSuffix(3) }, " (" + times + "3 this session)"},
		{"SeenHead", func() string { return SeenHead("head: tail") }, "head:"},
		{"CountSeen", func() string {
			return fmt.Sprint(CountSeen(SeenIn{Transcript: []byte(`{"type":"user","message":{"content":"m: x"}}` + "\n"), Marker: "m:"}).N, SeenHeadMax)
		}, "1 120"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := c.got(); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
