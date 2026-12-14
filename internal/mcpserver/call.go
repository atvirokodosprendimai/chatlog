// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/mcpserver/domain"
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
type CallOut = domain.AnswerOut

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
		return domain.Unknown(domain.UnknownIn{Name: name})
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
	return domain.Answer(domain.AnswerIn{Name: name, Text: resultText(res), IsError: res.IsError})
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
		rl := domain.ReadLine(domain.ReadLineIn{R: br, Max: max})
		if line := bytes.TrimSpace(rl.Line); len(line) > 0 || rl.Over {
			out.Lines++
			ans := failed(fmt.Sprintf("line %d is longer than %d bytes: not run", out.Lines, max))
			if !rl.Over {
				ans = Call(CallIn{Ctx: in.Ctx, Tools: in.Tools, Tool: in.Tool, Line: line})
			}
			if ans.Failed {
				out.Failed++
			}
			if _, err := fmt.Fprintln(in.Out, ans.Line); err != nil {
				return out, err
			}
		}
		if errors.Is(rl.Err, io.EOF) {
			return out, nil
		}
		if rl.Err != nil {
			return out, fmt.Errorf("stdin after %d lines: %w", out.Lines, rl.Err)
		}
	}
}

// callArgs reads the tool name and its arguments from a line (domain.ParseLine).
func callArgs(tool string, line []byte) (string, map[string]any, error) {
	p, err := domain.ParseLine(domain.ParseLineIn{Tool: tool, Line: line})
	return p.Name, p.Args, err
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

func failed(msg string) CallOut { return domain.Fail(domain.FailIn{Msg: msg}) }

// List is one line per tool, "name<TAB>description" (a newline in a description becomes a space), sorted by name.
func List(tools map[string]*server.ServerTool) []string {
	return domain.List(listIn(tools)).Lines
}
