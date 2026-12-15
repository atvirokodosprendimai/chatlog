// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// The rows are made-up transcript lines in the shapes Claude Code writes.
const (
	humanTyped = `{"type":"user","uuid":"u1","sessionId":"s1","cwd":"/repo","timestamp":"2026-10-10T10:00:00Z","origin":{"kind":"human"},"message":{"role":"user","content":"where is it?"}}`
	call       = `{"type":"assistant","uuid":"a1","sessionId":"s1","timestamp":"2026-10-10T10:00:01Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"tool_use","name":"Bash","input":{"command":"ls -l"}}]}}`
	result     = `{"type":"user","uuid":"r1","sessionId":"s1","timestamp":"2026-10-10T10:00:02Z","message":{"role":"user","content":[{"type":"tool_result","content":"file.txt"}]}}`
	mid        = `{"type":"assistant","uuid":"a2","sessionId":"s1","timestamp":"2026-10-10T10:00:03Z","message":{"role":"assistant","content":[{"type":"text","text":"looking"}]}}`
	answer     = `{"type":"assistant","uuid":"a3","sessionId":"s1","timestamp":"2026-10-10T10:00:04Z","message":{"role":"assistant","content":[{"type":"text","text":"it is there"}]}}`
	human2     = `{"type":"user","uuid":"u2","sessionId":"s1","cwd":"/repo","timestamp":"2026-10-10T11:00:00Z","origin":{"kind":"human"},"message":{"role":"user","content":"status"}}`
	src        = "/p/a.jsonl"
)

// fakeRedact stands for the shell's redaction: SECRET is a secret, a command naming .env is a dotenv call.
var fakeRedact = Redaction{
	String:       func(s string) string { return strings.ReplaceAll(s, "SECRET", "[R]") },
	DotenvNames:  func(s string) []string { return map[bool][]string{true: {".env"}}[strings.Contains(s, ".env")] },
	DotenvCall:   func(names []string) string { return "[touches " + strings.Join(names, " ") + "]" },
	DotenvOutput: "[env out]",
}

var base = Config{Source: src, Base: "a.jsonl", Redact: fakeRedact}

func sub(base string) Config {
	return Config{Source: "/p/s1/subagents/" + base, Base: base, IsSub: true, Redact: fakeRedact}
}

// partOut and exOut are what an Exchange is compared by: the times as clock text, no offsets (a row says where a
// line stands by its index in feedIn.lines).
type partOut struct {
	Kind  PartKind
	Name  string
	Text  string
	ID    string
	Took  time.Duration
	Error bool
}

type exOut struct {
	UUID, Session, Agent, Cwd, Source, Words, Answer string
	Time, End                                        string
	Parts                                            []partOut
	Closed                                           bool
}

type feedIn struct {
	cfg   Config
	lines []string
}

// feedOut is what feeding every line and then ending the read leaves: the exchanges closed on the way with the index of
// the line that opened the next one, the open exchange, and the index of the line the cursor stands at (len(lines):
// the end).
type feedOut struct {
	Closed []exOut
	NextAt []int
	Open   *exOut
	Cursor int
}

func clock(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("15:04:05.9")
}

func flat(e Exchange) exOut {
	o := exOut{UUID: e.UUID, Session: e.Session, Agent: e.Agent, Cwd: e.Cwd, Source: e.Source, Words: e.Words, Answer: e.Answer,
		Time: clock(e.Time), End: clock(e.End), Closed: e.Closed}
	for _, p := range e.Parts {
		o.Parts = append(o.Parts, partOut{Kind: p.Kind, Name: p.Name, Text: p.Text, ID: p.ID, Took: p.Took, Error: p.Error})
	}
	return o
}

func run(in feedIn) feedOut {
	var out feedOut
	var st State
	var starts []int64
	var pos int64
	at := func(off int64) int {
		if i := slices.Index(starts, off); i >= 0 {
			return i
		}
		return len(starts)
	}
	for _, l := range in.lines {
		line := []byte(l + "\n")
		starts = append(starts, pos)
		f := Feed(FeedIn{Config: in.cfg, State: st, Line: line, Offset: pos})
		st = f.State
		if f.Closed != nil {
			out.Closed = append(out.Closed, flat(*f.Closed))
			out.NextAt = append(out.NextAt, at(f.Next))
		}
		pos += int64(len(line))
	}
	e := End(EndIn{State: st, ReadTo: pos})
	if e.Open != nil {
		o := flat(*e.Open)
		out.Open = &o
	}
	out.Cursor = at(e.Cursor)
	return out
}

// typed is the exchange of humanTyped answered by answer: the parts between them are the row's.
func typed(parts ...partOut) exOut {
	return exOut{UUID: "u1", Session: "s1", Cwd: "/repo", Source: src, Words: "where is it?", Answer: "it is there",
		Time: "10:00:00", End: "10:00:04", Parts: parts}
}

func machine(text string) partOut { return partOut{Kind: Machine, Text: text} }

// only is an exchange opened by one row of a made-up file, nothing else in it.
func only(session, words string) *exOut {
	return &exOut{UUID: "u", Session: session, Source: src, Words: words}
}

func TestFeed(t *testing.T) {
	hasMachineRow := map[string][2]string{ // a machine row: the row, the Machine part it leaves ("" none)
		"notification by origin": {`{"type":"user","uuid":"m","origin":{"kind":"task-notification"},"message":{"content":"<task-notification>x</task-notification>"}}`, "<task-notification>x</task-notification>"},
		"notification no origin": {`{"type":"user","uuid":"m","message":{"content":"<task-notification>x</task-notification>"}}`, "<task-notification>x</task-notification>"},
		"agent message":          {`{"type":"user","uuid":"m","message":{"content":"<agent-message from=\"a\">x</agent-message>"}}`, `<agent-message from="a">x</agent-message>`},
		"meta hook":              {`{"type":"user","uuid":"m","isMeta":true,"message":{"content":"Stop hook feedback: x"}}`, ""},
		"cron":                   {`{"type":"user","uuid":"m","scheduledTaskId":"c1","message":{"content":"every five minutes"}}`, "every five minutes"},
		"compact":                {`{"type":"user","uuid":"m","isCompactSummary":true,"message":{"content":"This session is being continued"}}`, ""},
		"sidechain brief":        {`{"type":"user","uuid":"m","isSidechain":true,"message":{"content":"Chunk 7 of 8"}}`, ""},
		"agent queued":           {`{"type":"attachment","uuid":"m","attachment":{"type":"queued_command","prompt":"a note from the user","origin":{"kind":"agent"},"isMeta":true}}`, "a note from the user"},
		"other origin queued":    {`{"type":"attachment","uuid":"m","attachment":{"type":"queued_command","prompt":"hello","origin":{"kind":"channel"},"commandMode":"prompt"}}`, "hello"},
		"hook attachment":        {`{"type":"attachment","uuid":"m","attachment":{"type":"hook_additional_context","content":"x"}}`, ""},
		"interrupted":            {`{"type":"user","uuid":"m","message":{"content":"[Request interrupted by user]"}}`, ""},
	}
	var rows []struct {
		name string
		in   feedIn
		want feedOut
	}
	for name, m := range hasMachineRow {
		var parts []partOut
		if m[1] != "" {
			parts = append(parts, machine(m[1]))
		}
		e := typed(parts...)
		rows = append(rows,
			struct {
				name string
				in   feedIn
				want feedOut
			}{"machine message is not the user, the exchange goes on: " + name, feedIn{base, []string{humanTyped, m[0], answer}}, feedOut{Open: &e, Cursor: 0}},
			struct {
				name string
				in   feedIn
				want feedOut
			}{"machine message alone opens nothing: " + name, feedIn{base, []string{m[0]}}, feedOut{Cursor: 1}})
	}
	closed1 := typed(partOut{Kind: ToolCall, Name: "Bash", Text: "ls -l"}, partOut{Kind: ToolOutput, Text: "file.txt"}, partOut{Kind: Text, Text: "looking"})
	closed1.Closed = true
	qWait := `{"type":"attachment","uuid":"q1","sessionId":"s1","timestamp":"2026-10-10T10:00:02Z","attachment":{"type":"queued_command","prompt":"wait","origin":{"kind":"human"},"commandMode":"prompt"}}`
	callID := `{"type":"assistant","uuid":"a1","sessionId":"s1","timestamp":"2026-10-10T10:00:01Z","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls -l"}}]}}`
	resultErr := `{"type":"user","uuid":"r1","sessionId":"s1","timestamp":"2026-10-10T10:00:03.5Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"boom"}]}}`
	callSecret := `{"type":"assistant","uuid":"a1","sessionId":"s1","timestamp":"2026-10-10T10:00:01Z","message":{"content":[{"type":"tool_use","id":"t3","name":"Bash","input":{"command":"echo SECRET"}}]}}`
	resultSecret := `{"type":"user","uuid":"r1","sessionId":"s1","timestamp":"2026-10-10T10:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"t3","content":"SECRET"}]}}`
	humanSecret := `{"type":"user","uuid":"u1","sessionId":"s1","cwd":"/repo","timestamp":"2026-10-10T10:00:00Z","origin":{"kind":"human"},"message":{"content":"my SECRET"}}`
	callEnv := `{"type":"assistant","uuid":"a1","sessionId":"s1","timestamp":"2026-10-10T10:00:01Z","message":{"content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"cat .env"}}]}}`
	resultEnv := `{"type":"user","uuid":"r1","sessionId":"s1","timestamp":"2026-10-10T10:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":"PASS=1"}]}}`
	queuedSub := `{"type":"attachment","uuid":"q1","isSidechain":true,"agentId":"ag1","sessionId":"s1","timestamp":"2026-10-10T10:00:02Z","attachment":{"type":"queued_command","prompt":"checking?","origin":{"kind":"human"},"isMeta":true}}`
	briefSub := `{"type":"user","uuid":"b","isSidechain":true,"agentId":"ag1","message":{"content":"Do the work"}}`
	workSub := `{"type":"assistant","uuid":"w","isSidechain":true,"agentId":"ag1","message":{"content":[{"type":"text","text":"watching"}]}}`
	workSub2 := strings.Replace(workSub, `"uuid":"w"`, `"uuid":"w2"`, 1)
	queuedNoAgent := `{"type":"attachment","uuid":"q1","isSidechain":true,"attachment":{"type":"queued_command","prompt":"hi","origin":{"kind":"human"},"commandMode":"prompt"}}`
	queuedEcho := `{"type":"attachment","uuid":"q1","timestamp":"2026-10-10T10:00:00Z","attachment":{"type":"queued_command","prompt":"where is it?","origin":{"kind":"human"},"commandMode":"prompt"}}`
	rows = append(rows, []struct {
		name string
		in   feedIn
		want feedOut
	}{
		{"no line: nothing, the cursor at the end", feedIn{base, nil}, feedOut{}},
		{"one exchange closed by the next message, which stays open and holds the cursor",
			feedIn{base, []string{humanTyped, call, result, mid, answer, human2}},
			feedOut{Closed: []exOut{closed1}, NextAt: []int{5},
				Open:   &exOut{UUID: "u2", Session: "s1", Cwd: "/repo", Source: src, Words: "status", Time: "11:00:00", End: "11:00:00"},
				Cursor: 5}},
		{"the last text is the answer, the thinking is left out", feedIn{base, []string{humanTyped, call, answer}},
			feedOut{Open: func() *exOut {
				e := typed(partOut{Kind: ToolCall, Name: "Bash", Text: "ls -l"})
				return &e
			}()}},
		{"a reminder is stripped from the words",
			feedIn{base, []string{`{"type":"user","uuid":"u","origin":{"kind":"human"},"message":{"content":"hello<system-reminder>noise</system-reminder>"}}`}},
			feedOut{Open: only("a", "hello")}},
		{"a slash command keeps its args",
			feedIn{base, []string{`{"type":"user","uuid":"u","origin":{"kind":"human"},"message":{"content":"<command-message>example-skill</command-message> <command-name>/example-skill</command-name> <command-args>contracts</command-args>"}}`}},
			feedOut{Open: only("a", "/example-skill contracts")}},
		{"a slash command with no args is its name",
			feedIn{base, []string{`{"type":"user","uuid":"u","origin":{"kind":"human"},"message":{"content":"<command-name>/clear</command-name><command-args> </command-args>"}}`}},
			feedOut{Open: only("a", "/clear")}},
		{"the user typing while a turn runs closes the exchange and opens its own",
			feedIn{base, []string{humanTyped, call, qWait, answer}},
			feedOut{Closed: []exOut{{UUID: "u1", Session: "s1", Cwd: "/repo", Source: src, Words: "where is it?", Time: "10:00:00", End: "10:00:01",
				Parts: []partOut{{Kind: ToolCall, Name: "Bash", Text: "ls -l"}}, Closed: true}}, NextAt: []int{2},
				Open:   &exOut{UUID: "q1", Session: "s1", Source: src, Words: "wait", Answer: "it is there", Time: "10:00:02", End: "10:00:04"},
				Cursor: 2}},
		{"the queued echo of a message and its own row are one message", feedIn{base, []string{queuedEcho, humanTyped, answer}},
			feedOut{Open: &exOut{UUID: "q1", Session: "a", Source: src, Words: "where is it?", Answer: "it is there", Time: "10:00:00", End: "10:00:04"}}},
		{"the user typing into a subagent's window: their words, marked with the agent",
			feedIn{sub("agent-ag1.jsonl"), []string{briefSub, workSub, queuedSub, workSub2}},
			feedOut{Open: &exOut{UUID: "q1", Session: "s1", Agent: "ag1", Source: "/p/s1/subagents/agent-ag1.jsonl", Words: "checking?", Answer: "watching", Time: "10:00:02", End: "10:00:02"}, Cursor: 2}},
		{"a subagent's file with no agentId names the agent by the file, and the session too", feedIn{sub("agent-zz.jsonl"), []string{queuedNoAgent}},
			feedOut{Open: &exOut{UUID: "q1", Session: "agent-zz", Agent: "zz", Source: "/p/s1/subagents/agent-zz.jsonl", Words: "hi"}}},
		{"sidechain rows inside a main file are the agent's, not the session's",
			feedIn{base, []string{humanTyped, `{"type":"assistant","uuid":"w","isSidechain":true,"message":{"content":[{"type":"text","text":"agent text"}]}}`}},
			feedOut{Open: &exOut{UUID: "u1", Session: "s1", Cwd: "/repo", Source: src, Words: "where is it?", Time: "10:00:00", End: "10:00:00"}}},
		{"a corrupt complete line is passed over", feedIn{base, []string{humanTyped, "{not json", answer}}, feedOut{Open: func() *exOut { e := typed(); return &e }()}},
		{"an assistant row repeated by a resume counts once", feedIn{base, []string{humanTyped, answer, answer}}, feedOut{Open: func() *exOut { e := typed(); return &e }()}},
		{"an api error message is not an answer",
			feedIn{base, []string{humanTyped, `{"type":"assistant","uuid":"e","isApiErrorMessage":true,"message":{"content":[{"type":"text","text":"overloaded"}]}}`, answer}},
			feedOut{Open: func() *exOut { e := typed(); return &e }()}},
		{"a call's result gives its duration and its error, the output keeps the error too",
			feedIn{base, []string{humanTyped, callID, resultErr, answer}},
			feedOut{Open: func() *exOut {
				e := typed(partOut{Kind: ToolCall, Name: "Bash", Text: "ls -l", ID: "t1", Took: 2500 * time.Millisecond, Error: true},
					partOut{Kind: ToolOutput, Text: "boom", ID: "t1", Error: true})
				return &e
			}()}},
		{"secrets are redacted in the words, the call and the output",
			feedIn{base, []string{humanSecret, callSecret, resultSecret, answer}},
			feedOut{Open: func() *exOut {
				e := typed(partOut{Kind: ToolCall, Name: "Bash", Text: "echo [R]", ID: "t3", Took: time.Second}, partOut{Kind: ToolOutput, Text: "[R]", ID: "t3"})
				e.Words = "my [R]"
				return &e
			}()}},
		{"a dotenv call keeps its name only, and so does its output",
			feedIn{base, []string{humanTyped, callEnv, resultEnv, answer}},
			feedOut{Open: func() *exOut {
				e := typed(partOut{Kind: ToolCall, Name: "Bash", Text: "[touches .env]", ID: "t2", Took: time.Second}, partOut{Kind: ToolOutput, Text: "[env out]", ID: "t2"})
				return &e
			}()}},
	}...)
	for _, c := range rows {
		t.Run(c.name, func(t *testing.T) {
			if got := run(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestFinish(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FinishIn
		want FinishOut
	}{
		{"the last text becomes the answer", FinishIn{Exchange{Parts: []Part{{Kind: Text, Text: "a"}, {Kind: ToolCall, Name: "x"}, {Kind: Text, Text: "b"}}}},
			FinishOut{Exchange{Answer: "b", Parts: []Part{{Kind: Text, Text: "a"}, {Kind: ToolCall, Name: "x"}}}}},
		{"a text before a call is the answer when no text follows", FinishIn{Exchange{Parts: []Part{{Kind: Text, Text: "a"}, {Kind: ToolCall, Name: "x"}}}},
			FinishOut{Exchange{Answer: "a", Parts: []Part{{Kind: ToolCall, Name: "x"}}}}},
		{"no text: no answer", FinishIn{Exchange{Parts: []Part{{Kind: ToolCall, Name: "x"}}}}, FinishOut{Exchange{Parts: []Part{{Kind: ToolCall, Name: "x"}}}}},
		{"no part", FinishIn{}, FinishOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Finish(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

// TestInjected: any origin but human is a machine's; with no origin, Claude Code's own texts and the reader's extra
// prefixes (made up here) mark the harness's entry, and nothing else does.
func TestInjected(t *testing.T) {
	more := []string{"Made-up harness says"}
	for _, c := range []struct {
		name string
		in   InjectedIn
		want InjectedOut
	}{
		{"human", InjectedIn{Text: "hello", Origin: "human", HasOrigin: true, Machine: more}, InjectedOut{false}},
		{"human, a machine text", InjectedIn{Text: "Made-up harness says hi", Origin: "human", HasOrigin: true, Machine: more}, InjectedOut{true}},
		{"any other origin", InjectedIn{Text: "hello", Origin: "something-new", HasOrigin: true}, InjectedOut{true}},
		{"scheduled", InjectedIn{Text: "hello", Scheduled: true}, InjectedOut{true}},
		{"claude code's own text", InjectedIn{Text: "Stop hook feedback: x"}, InjectedOut{true}},
		{"a reminder before a machine text is passed over", InjectedIn{Text: "<system-reminder>x</system-reminder>Caveat: y"}, InjectedOut{true}},
		{"an extra prefix", InjectedIn{Text: "Made-up harness says hi", Machine: more}, InjectedOut{true}},
		{"no extra prefix given", InjectedIn{Text: "Made-up harness says hi"}, InjectedOut{false}},
		{"typed", InjectedIn{Text: "what changed?", Machine: more}, InjectedOut{false}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Injected(c.in); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// TestMachinePrefixes: one prefix a line, trimmed, blank lines left out.
func TestMachinePrefixes(t *testing.T) {
	for _, c := range []struct {
		name string
		in   MachinePrefixesIn
		want MachinePrefixesOut
	}{
		{"empty", MachinePrefixesIn{}, MachinePrefixesOut{}},
		{"trimmed, blank lines out", MachinePrefixesIn{Text: "A says\n\n  B notes  \n"}, MachinePrefixesOut{Prefixes: []string{"A says", "B notes"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MachinePrefixes(c.in); !slices.Equal(got.Prefixes, c.want.Prefixes) {
				t.Errorf("got %q, want %q", got.Prefixes, c.want.Prefixes)
			}
		})
	}
}
