// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"bufio"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestParseLine(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      ParseLineIn
		want    ParseLineOut
		wantErr string
	}{
		{"one tool, its arguments", ParseLineIn{Tool: "echo", Line: []byte(`{"n": 1}`)},
			ParseLineOut{Name: "echo", Args: map[string]any{"n": float64(1)}}, ""},
		{"tool and args in the line", ParseLineIn{Line: []byte(`{"tool": "echo", "args": {"k": "v"}}`)},
			ParseLineOut{Name: "echo", Args: map[string]any{"k": "v"}}, ""},
		{"args absent is empty", ParseLineIn{Line: []byte(`{"tool": "echo"}`)},
			ParseLineOut{Name: "echo", Args: map[string]any{}}, ""},
		{"args null is empty", ParseLineIn{Line: []byte(`{"tool": "echo", "args": null}`)},
			ParseLineOut{Name: "echo", Args: map[string]any{}}, ""},
		{"bad JSON", ParseLineIn{Tool: "echo", Line: []byte(`{"n": `)}, ParseLineOut{}, "line is not JSON: unexpected end of JSON input"},
		{"not an object", ParseLineIn{Tool: "echo", Line: []byte(`[1]`)}, ParseLineOut{}, "line is not a JSON object"},
		{"line form without a tool", ParseLineIn{Line: []byte(`{"args": {}}`)}, ParseLineOut{},
			`line names no tool: {"tool": "NAME", "args": {...}}`},
		{"line form with an empty tool", ParseLineIn{Line: []byte(`{"tool": ""}`)}, ParseLineOut{},
			`line names no tool: {"tool": "NAME", "args": {...}}`},
		{"line form with args not an object", ParseLineIn{Line: []byte(`{"tool": "echo", "args": [1]}`)}, ParseLineOut{},
			"args is not a JSON object"},
		{"line form with another key", ParseLineIn{Line: []byte(`{"tool": "echo", "x": 1}`)}, ParseLineOut{},
			`line has "x": with no tool argument a line is {"tool": "NAME", "args": {...}}`},
		{"the first other key by name is told", ParseLineIn{Line: []byte(`{"tool": "echo", "z": 1, "b": 2}`)}, ParseLineOut{},
			`line has "b": with no tool argument a line is {"tool": "NAME", "args": {...}}`},
		{"line form sent to one tool", ParseLineIn{Tool: "echo", Line: []byte(`{"tool": "echo", "args": {"k": "v"}}`)}, ParseLineOut{},
			`line has "tool": with TOOL given a line is that tool's arguments; drop TOOL to run {"tool": "NAME", "args": {...}} lines`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseLine(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestAnswer(t *testing.T) {
	for _, c := range []struct {
		name string
		in   AnswerIn
		want AnswerOut
	}{
		{"an object is compacted", AnswerIn{Name: "echo", Text: "{\n  \"n\": 1\n}"}, AnswerOut{Line: `{"n":1}`}},
		{"an array is compacted", AnswerIn{Name: "echo", Text: "[1, 2]"}, AnswerOut{Line: `[1,2]`}},
		{"text that is not JSON", AnswerIn{Name: "plain", Text: "uses: [a]\n[1]"}, AnswerOut{Line: `{"text":"uses: [a]\n[1]"}`}},
		{"a bare scalar is text", AnswerIn{Name: "scalar", Text: "42"}, AnswerOut{Line: `{"text":"42"}`}},
		{"a brace that is no JSON is text", AnswerIn{Name: "t", Text: "{oops"}, AnswerOut{Line: `{"text":"{oops"}`}},
		{"no text is empty text", AnswerIn{Name: "t"}, AnswerOut{Line: `{"text":""}`}},
		{"a tool error", AnswerIn{Name: "fail", Text: "refused: no reason", IsError: true}, AnswerOut{Line: `{"error":"refused: no reason"}`, Failed: true}},
		{"a tool error with no text", AnswerIn{Name: "t", IsError: true}, AnswerOut{Line: `{"error":"t: an error with no text"}`, Failed: true}},
		{"an error text that is JSON stays a string", AnswerIn{Name: "t", Text: `{"a":1}`, IsError: true}, AnswerOut{Line: `{"error":"{\"a\":1}"}`, Failed: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Answer(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestFail(t *testing.T) {
	for _, c := range []struct {
		name string
		in   FailIn
		want AnswerOut
	}{
		{"a message", FailIn{Msg: "line 2 is longer than 40 bytes: not run"}, AnswerOut{Line: `{"error":"line 2 is longer than 40 bytes: not run"}`, Failed: true}},
		{"quotes are escaped", FailIn{Msg: `a "b"`}, AnswerOut{Line: `{"error":"a \"b\""}`, Failed: true}},
		{"no message", FailIn{}, AnswerOut{Line: `{"error":""}`, Failed: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Fail(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestUnknown(t *testing.T) {
	for _, c := range []struct {
		name string
		in   UnknownIn
		want AnswerOut
	}{
		{"a name", UnknownIn{Name: "nope"}, AnswerOut{Line: `{"error":"unknown tool \"nope\": chatlog call --list names the tools"}`, Failed: true, Unknown: true}},
		{"no name", UnknownIn{}, AnswerOut{Line: `{"error":"unknown tool \"\": chatlog call --list names the tools"}`, Failed: true, Unknown: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Unknown(c.in); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestReadLine(t *testing.T) {
	// out is what a read gives, with the line as a string and the end of input as a flag.
	type out struct {
		Line string
		Over bool
		EOF  bool
	}
	for _, c := range []struct {
		name string
		text string
		max  int
		want out
	}{
		{"a line with its newline", "abc\ndef\n", 10, out{Line: "abc\n"}},
		{"a last line without a newline", "abc", 10, out{Line: "abc", EOF: true}},
		{"empty input", "", 10, out{EOF: true}},
		{"a line exactly Max long is kept", "abc\n", 4, out{Line: "abc\n"}},
		{"a line over Max is dropped, read to its newline", "abcdef\nxyz\n", 3, out{Over: true}},
		{"a last line over Max", "abcdef", 3, out{Over: true, EOF: true}},
		{"a line longer than the reader's buffer", strings.Repeat("x", 5000) + "\n", 10000, out{Line: strings.Repeat("x", 5000) + "\n"}},
		{"a line longer than the buffer and Max", strings.Repeat("x", 5000) + "\nrest\n", 100, out{Over: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ReadLine(ReadLineIn{R: bufio.NewReader(strings.NewReader(c.text)), Max: c.max})
			if err := got.Err; err != nil && err != io.EOF {
				t.Fatalf("error %v", err)
			}
			if o := (out{Line: string(got.Line), Over: got.Over, EOF: got.Err == io.EOF}); o != c.want {
				t.Errorf("line %d bytes over %v eof %v, want %d bytes over %v eof %v", len(o.Line), o.Over, o.EOF, len(c.want.Line), c.want.Over, c.want.EOF)
			}
		})
	}
}

func TestList(t *testing.T) {
	for _, c := range []struct {
		name string
		in   ListIn
		want []string
	}{
		{"no tools", ListIn{}, []string{}},
		{"sorted by name", ListIn{Tools: []Tool{{"plain", "answers text"}, {"boom", "panics"}, {"echo", "answers its arguments"}}},
			[]string{"boom\tpanics", "echo\tanswers its arguments", "plain\tanswers text"}},
		{"a newline in a description is a space", ListIn{Tools: []Tool{{"plain", "answers two\nlines of text"}}},
			[]string{"plain\tanswers two lines of text"}},
		{"no description", ListIn{Tools: []Tool{{"quiet", ""}}}, []string{"quiet\t"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := List(c.in).Lines; !reflect.DeepEqual(got, c.want) {
				t.Errorf("%q, want %q", got, c.want)
			}
		})
	}
}
