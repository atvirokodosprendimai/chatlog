// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
)

// ToolsIn is what the MCP server's tool table is built from.
type ToolsIn struct {
	Client  *api.Client
	Version string
}

// Tools is the MCP server's own tool table, the handlers `chatlog mcp` serves: the one table `chatlog call` runs, so a
// tool added to the server has its CLI face with no CLI code.
func Tools(in ToolsIn) map[string]*server.ServerTool {
	return newServer(in.Client, in.Version).ListTools()
}

// CallIn is one line of `chatlog call`: with Tool set, Line is that tool's arguments object; with Tool "", Line is
// {"tool": "NAME", "args": {...}} (args absent is {}).
type CallIn struct {
	Ctx   context.Context
	Tools map[string]*server.ServerTool
	Tool  string
	Line  []byte
}

// CallOut is the answer to one line: one NDJSON line with no newline, whether it is an error, and whether the error is
// that the table has no such tool.
type CallOut struct {
	Line    string
	Failed  bool
	Unknown bool
}

// Call runs one line through the tool's MCP handler, as a client's tools/call would. The answer is the result's text
// compacted to one line when it is a JSON object or array, else {"text": "..."}; a tool error, a handler error or
// panic, an unknown tool or a line that is not a JSON object is {"error": "..."} with Failed set.
func Call(in CallIn) (out CallOut) {
	name, args, err := callArgs(in.Tool, in.Line)
	if err != nil {
		return failed(err.Error())
	}
	t, ok := in.Tools[name]
	if !ok {
		out = failed(fmt.Sprintf("unknown tool %q: chatlog call --list names the tools", name))
		out.Unknown = true
		return out
	}
	ctx := in.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	var req mcp.CallToolRequest
	req.Params.Name = name
	req.Params.Arguments = args
	defer func() {
		// a handler that panics answers its own line: the lines after it still run
		if p := recover(); p != nil {
			out = failed(fmt.Sprintf("%s: panic: %v", name, p))
		}
	}()
	res, err := t.Handler(ctx, req)
	if err != nil {
		return failed(name + ": " + err.Error())
	}
	if res == nil {
		return failed(name + ": no result")
	}
	text := resultText(res)
	if res.IsError {
		if text == "" {
			text = name + ": an error with no text"
		}
		return failed(text)
	}
	// only an object or an array is printed as itself: a bare scalar ("42", "null") would not be a JSON object line
	if trimmed := strings.TrimSpace(text); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var buf bytes.Buffer
		if json.Compact(&buf, []byte(text)) == nil {
			return CallOut{Line: buf.String()}
		}
	}
	return CallOut{Line: oneField("text", text)}
}

// CallLineMax is the longest line CallLines holds in memory (64 MiB): the store refuses a far smaller request anyway,
// and a stream with no newline must not grow without bound.
const CallLineMax = 64 << 20

// CallLinesIn is a whole `chatlog call` run: lines read from In, answers written to Out. Max caps a line (0:
// CallLineMax).
type CallLinesIn struct {
	Ctx   context.Context
	Tools map[string]*server.ServerTool
	Tool  string
	In    io.Reader
	Out   io.Writer
	Max   int
}

// CallLinesOut counts the lines run (blank ones are skipped) and the ones that failed.
type CallLinesOut struct {
	Lines, Failed int
}

// CallLines runs every line of In through Call, strictly in order, and writes each answer as a line of Out. A last line
// without a newline runs, a failed line never stops the next, and a line longer than Max answers its own error (read
// to its newline, never held) while the lines after it run. The error is only a read or write error of In or Out.
func CallLines(in CallLinesIn) (CallLinesOut, error) {
	var out CallLinesOut
	max := in.Max
	if max <= 0 {
		max = CallLineMax
	}
	br := bufio.NewReader(in.In)
	for {
		raw, over, rerr := readLine(br, max)
		if line := bytes.TrimSpace(raw); len(line) > 0 || over {
			out.Lines++
			ans := failed(fmt.Sprintf("line %d is longer than %d bytes: not run", out.Lines, max))
			if !over {
				ans = Call(CallIn{Ctx: in.Ctx, Tools: in.Tools, Tool: in.Tool, Line: line})
			}
			if ans.Failed {
				out.Failed++
			}
			if _, err := fmt.Fprintln(in.Out, ans.Line); err != nil {
				return out, err
			}
		}
		if errors.Is(rerr, io.EOF) {
			return out, nil
		}
		if rerr != nil {
			return out, fmt.Errorf("stdin after %d lines: %w", out.Lines, rerr)
		}
	}
}

// readLine reads up to and including the next newline; over is set, and nothing past max bytes kept, when the line is
// longer than max.
func readLine(br *bufio.Reader, max int) (line []byte, over bool, err error) {
	for {
		frag, err := br.ReadSlice('\n')
		if !over && len(line)+len(frag) <= max {
			line = append(line, frag...)
		} else {
			over, line = true, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, over, err
		}
	}
}

// callArgs reads the tool name and its arguments from a line, numbers as float64 as a real client's JSON decodes them.
func callArgs(tool string, line []byte) (string, map[string]any, error) {
	var v any
	if err := json.Unmarshal(line, &v); err != nil {
		return "", nil, fmt.Errorf("line is not JSON: %w", err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return "", nil, fmt.Errorf("line is not a JSON object")
	}
	if tool != "" {
		// no MCP tool takes an argument named tool: such a line is the {"tool", "args"} form sent to one tool, which
		// a tool that ignores unknown arguments would run with its defaults
		if _, has := m["tool"]; has {
			return "", nil, fmt.Errorf("line has \"tool\": with TOOL given a line is that tool's arguments; drop TOOL to run {\"tool\": \"NAME\", \"args\": {...}} lines")
		}
		return tool, m, nil
	}
	for k := range m {
		if k != "tool" && k != "args" {
			return "", nil, fmt.Errorf("line has %q: with no tool argument a line is {\"tool\": \"NAME\", \"args\": {...}}", k)
		}
	}
	name, _ := m["tool"].(string)
	if name == "" {
		return "", nil, fmt.Errorf("line names no tool: {\"tool\": \"NAME\", \"args\": {...}}")
	}
	switch a := m["args"].(type) {
	case nil:
		return name, map[string]any{}, nil
	case map[string]any:
		return name, a, nil
	}
	return "", nil, fmt.Errorf("args is not a JSON object")
}

// resultText is the text content of a result, its text parts joined by newlines.
func resultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if t, ok := mcp.AsTextContent(c); ok {
			parts = append(parts, t.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func failed(msg string) CallOut {
	return CallOut{Line: oneField("error", msg), Failed: true}
}

// oneField is the JSON object {key: value} on one line.
func oneField(key, value string) string {
	b, _ := json.Marshal(map[string]string{key: value}) // a map of strings always marshals
	return string(b)
}

// List is one line per tool, "name<TAB>description" (a newline in a description becomes a space), sorted by name.
func List(tools map[string]*server.ServerTool) []string {
	out := make([]string, 0, len(tools))
	for name, t := range tools {
		out = append(out, name+"\t"+strings.ReplaceAll(t.Tool.Description, "\n", " "))
	}
	slices.Sort(out)
	return out
}
