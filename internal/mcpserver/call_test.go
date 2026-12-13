// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// fakeTools is a tool table with no store behind it: echo answers its arguments as JSON text, fail answers a tool
// error, plain answers text that is not JSON, scalar answers a bare JSON number, boom panics.
func fakeTools() map[string]*server.ServerTool {
	return map[string]*server.ServerTool{
		"echo": {Tool: mcp.NewTool("echo", mcp.WithDescription("answers its arguments")), Handler: func(_ context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			b, err := json.MarshalIndent(r.GetArguments(), "", "  ") // indented, so the answer shows it is compacted
			if err != nil {
				return nil, err
			}
			return mcp.NewToolResultText(string(b)), nil
		}},
		"fail": {Tool: mcp.NewTool("fail", mcp.WithDescription("always refuses")), Handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return mcp.NewToolResultError("refused: no reason"), nil
		}},
		"plain": {Tool: mcp.NewTool("plain", mcp.WithDescription("answers two\nlines of text")), Handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return mcp.NewToolResultText("uses: [a]\n[1]"), nil
		}},
		"scalar": {Tool: mcp.NewTool("scalar", mcp.WithDescription("answers 42")), Handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return mcp.NewToolResultText("42"), nil
		}},
		"boom": {Tool: mcp.NewTool("boom", mcp.WithDescription("panics")), Handler: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			panic("made-up failure")
		}},
	}
}

func TestCall(t *testing.T) {
	type in struct {
		Tool  string
		Lines []string
	}
	unknown := `{"error":"unknown tool \"nope\": chatlog call --list names the tools"}`
	cases := []struct {
		Name string
		In   in
		Want []CallOut
	}{
		{"one tool, two lines", in{"echo", []string{`{"n": 1}`, `{"s": "x", "l": [1, 2]}`}},
			[]CallOut{{Line: `{"n":1}`}, {Line: `{"l":[1,2],"s":"x"}`}}},
		{"tool and args in the line", in{"", []string{`{"tool": "echo", "args": {"k": "v"}}`, `{"tool": "echo"}`}},
			[]CallOut{{Line: `{"k":"v"}`}, {Line: `{}`}}},
		{"unknown tool", in{"nope", []string{`{}`}},
			[]CallOut{{Line: unknown, Failed: true, Unknown: true}}},
		{"unknown tool in the line", in{"", []string{`{"tool": "nope"}`}},
			[]CallOut{{Line: unknown, Failed: true, Unknown: true}}},
		{"bad JSON, the next line still runs", in{"echo", []string{`{"n": `, `[1]`, `{"n": 2}`}},
			[]CallOut{{Line: `{"error":"line is not JSON: unexpected end of JSON input"}`, Failed: true},
				{Line: `{"error":"line is not a JSON object"}`, Failed: true}, {Line: `{"n":2}`}}},
		{"line form without a tool", in{"", []string{`{"args": {}}`}},
			[]CallOut{{Line: `{"error":"line names no tool: {\"tool\": \"NAME\", \"args\": {...}}"}`, Failed: true}}},
		{"line form with args not an object", in{"", []string{`{"tool": "echo", "args": [1]}`}},
			[]CallOut{{Line: `{"error":"args is not a JSON object"}`, Failed: true}}},
		{"line form with another key", in{"", []string{`{"tool": "echo", "x": 1}`}},
			[]CallOut{{Line: `{"error":"line has \"x\": with no tool argument a line is {\"tool\": \"NAME\", \"args\": {...}}"}`, Failed: true}}},
		{"line form sent to one tool", in{"echo", []string{`{"tool": "echo", "args": {"k": "v"}}`}},
			[]CallOut{{Line: `{"error":"line has \"tool\": with TOOL given a line is that tool's arguments; drop TOOL to run {\"tool\": \"NAME\", \"args\": {...}} lines"}`, Failed: true}}},
		{"tool error", in{"fail", []string{`{}`}},
			[]CallOut{{Line: `{"error":"refused: no reason"}`, Failed: true}}},
		{"text that is not JSON", in{"plain", []string{`{}`}},
			[]CallOut{{Line: `{"text":"uses: [a]\n[1]"}`}}},
		{"a bare JSON scalar is text", in{"scalar", []string{`{}`}},
			[]CallOut{{Line: `{"text":"42"}`}}},
		{"a panic answers its line, the next runs", in{"", []string{`{"tool": "boom"}`, `{"tool": "echo", "args": {"n": 3}}`}},
			[]CallOut{{Line: `{"error":"boom: panic: made-up failure"}`, Failed: true}, {Line: `{"n":3}`}}},
	}
	tools := fakeTools()
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			var got []CallOut
			for _, l := range c.In.Lines {
				got = append(got, Call(CallIn{Ctx: context.Background(), Tools: tools, Tool: c.In.Tool, Line: []byte(l)}))
			}
			if len(got) != len(c.Want) {
				t.Fatalf("got %d answers, want %d: %+v", len(got), len(c.Want), got)
			}
			for i := range got {
				if got[i] != c.Want[i] {
					t.Errorf("line %d:\n got  %+v\n want %+v", i, got[i], c.Want[i])
				}
			}
		})
	}
	list := List(tools)
	want := "boom\tpanics\necho\tanswers its arguments\nfail\talways refuses\nplain\tanswers two lines of text\nscalar\tanswers 42"
	if got := strings.Join(list, "\n"); got != want || !slices.IsSorted(list) {
		t.Errorf("List:\n%s\nwant\n%s", got, want)
	}
}

func TestCallLines(t *testing.T) {
	cases := []struct {
		Name    string
		In      string
		Max     int
		Want    string
		WantOut CallLinesOut
	}{
		{"blank lines skipped, a last line without newline runs", "{\"n\": 1}\n\n  \n{\"n\": 2}", 0,
			"{\"n\":1}\n{\"n\":2}\n", CallLinesOut{Lines: 2}},
		{"a line over Max answers its own error, the next runs", "{\"n\": 1}\n{\"s\": \"" + strings.Repeat("x", 100) + "\"}\n{\"n\": 3}\n", 40,
			"{\"n\":1}\n{\"error\":\"line 2 is longer than 40 bytes: not run\"}\n{\"n\":3}\n", CallLinesOut{Lines: 3, Failed: 1}},
		{"failed lines are counted", "x\n{\"n\": 1}\n", 0,
			"{\"error\":\"line is not JSON: invalid character 'x' looking for beginning of value\"}\n{\"n\":1}\n", CallLinesOut{Lines: 2, Failed: 1}},
		{"empty input", "", 0, "", CallLinesOut{}},
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			var w bytes.Buffer
			got, err := CallLines(CallLinesIn{Ctx: context.Background(), Tools: fakeTools(), Tool: "echo", In: strings.NewReader(c.In), Out: &w, Max: c.Max})
			if err != nil {
				t.Fatal(err)
			}
			if got != c.WantOut || w.String() != c.Want {
				t.Errorf("got %+v\n%s\nwant %+v\n%s", got, w.String(), c.WantOut, c.Want)
			}
		})
	}
}

// TestEveryToolHasCallFace is the guard: every tool the MCP server lists to a client is a tool `chatlog call` runs, so
// a tool added to the server has its CLI face with no CLI code, and one dropped from Tools turns this red. No store and
// no socket: a handler with no client answers its line with an error (or a recovered panic), which is still an answer
// from that tool; only an unknown tool is a missing face.
func TestEveryToolHasCallFace(t *testing.T) {
	// the names come from the server through the protocol, as a client sees them, never from the Tools map
	msg := []byte(`{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}`)
	b, err := json.Marshal(newServer(nil, "test").HandleMessage(context.Background(), msg))
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	if len(resp.Result.Tools) == 0 { // no count pinned: a tool added later must pass without a test edit
		t.Fatalf("tools/list names no tool: %s", b)
	}
	tools := Tools(ToolsIn{Version: "test"})
	for _, tl := range resp.Result.Tools {
		if out := Call(CallIn{Ctx: context.Background(), Tools: tools, Tool: tl.Name, Line: []byte("{}")}); out.Unknown {
			t.Errorf("%s has no call face: %s", tl.Name, out.Line)
		}
	}
}
