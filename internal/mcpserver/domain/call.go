// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ParseLineIn is one line of `chatlog call`: with Tool set, Line is that tool's arguments object; with Tool "", Line
// is {"tool": "NAME", "args": {...}} (args absent is {}).
type ParseLineIn struct {
	Tool string
	Line []byte
}

// ParseLineOut is the tool's name and its arguments, numbers as float64 as a real client's JSON decodes them.
type ParseLineOut struct {
	Name string
	Args map[string]any
}

// ParseLine reads the tool name and its arguments from a line; a line that is not a JSON object, or not of the shape
// its form asks, is an error naming why.
func ParseLine(in ParseLineIn) (ParseLineOut, error) {
	var v any
	if err := json.Unmarshal(in.Line, &v); err != nil {
		return ParseLineOut{}, fmt.Errorf("line is not JSON: %w", err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return ParseLineOut{}, fmt.Errorf("line is not a JSON object")
	}
	if in.Tool != "" {
		// no MCP tool takes an argument named tool: such a line is the {"tool", "args"} form sent to one tool, which
		// a tool that ignores unknown arguments would run with its defaults
		if _, has := m["tool"]; has {
			return ParseLineOut{}, fmt.Errorf("line has \"tool\": with TOOL given a line is that tool's arguments; drop TOOL to run {\"tool\": \"NAME\", \"args\": {...}} lines")
		}
		return ParseLineOut{Name: in.Tool, Args: m}, nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if k != "tool" && k != "args" {
			return ParseLineOut{}, fmt.Errorf("line has %q: with no tool argument a line is {\"tool\": \"NAME\", \"args\": {...}}", k)
		}
	}
	name, _ := m["tool"].(string)
	if name == "" {
		return ParseLineOut{}, fmt.Errorf("line names no tool: {\"tool\": \"NAME\", \"args\": {...}}")
	}
	switch a := m["args"].(type) {
	case nil:
		return ParseLineOut{Name: name, Args: map[string]any{}}, nil
	case map[string]any:
		return ParseLineOut{Name: name, Args: a}, nil
	}
	return ParseLineOut{}, fmt.Errorf("args is not a JSON object")
}

// AnswerIn is what a tool answered: its name, the text of its result and whether the result is an error.
type AnswerIn struct {
	Name, Text string
	IsError    bool
}

// AnswerOut is the answer to one line: one NDJSON line with no newline, whether it is an error, and whether the error
// is that the table has no such tool.
type AnswerOut struct {
	Line    string
	Failed  bool
	Unknown bool
}

// Answer shapes a tool's result into one line: the text compacted when it is a JSON object or array, else
// {"text": "..."}; an error result is {"error": "..."} with Failed set.
func Answer(in AnswerIn) AnswerOut {
	text := in.Text
	if in.IsError {
		if text == "" {
			text = in.Name + ": an error with no text"
		}
		return Fail(FailIn{Msg: text})
	}
	// only an object or an array is printed as itself: a bare scalar ("42", "null") would not be a JSON object line
	if trimmed := strings.TrimSpace(text); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var buf bytes.Buffer
		if json.Compact(&buf, []byte(text)) == nil {
			return AnswerOut{Line: buf.String()}
		}
	}
	return AnswerOut{Line: oneField("text", text)}
}

// FailIn is the message of a failed line.
type FailIn struct{ Msg string }

// Fail is the answer of a line that failed: {"error": "..."} with Failed set.
func Fail(in FailIn) AnswerOut {
	return AnswerOut{Line: oneField("error", in.Msg), Failed: true}
}

// UnknownIn is the name of a tool the table does not hold.
type UnknownIn struct{ Name string }

// Unknown is the answer of a line naming a tool the table has not: a failed line with Unknown set.
func Unknown(in UnknownIn) AnswerOut {
	out := Fail(FailIn{Msg: fmt.Sprintf("unknown tool %q: chatlog call --list names the tools", in.Name)})
	out.Unknown = true
	return out
}

// oneField is the JSON object {key: value} on one line.
func oneField(key, value string) string {
	b, _ := json.Marshal(map[string]string{key: value}) // a map of strings always marshals
	return string(b)
}

// ReadLineIn is a reader and the longest line to keep.
type ReadLineIn struct {
	R   *bufio.Reader
	Max int
}

// ReadLineOut is the line read up to and including its newline (nil when it was over Max), whether it was longer than
// Max (nothing past Max bytes kept) and the read error: io.EOF after the last line.
type ReadLineOut struct {
	Line []byte
	Over bool
	Err  error
}

// ReadLine reads up to and including the next newline; Over is set, and nothing past Max bytes kept, when the line is
// longer than Max.
func ReadLine(in ReadLineIn) ReadLineOut {
	var line []byte
	over := false
	for {
		frag, err := in.R.ReadSlice('\n')
		if !over && len(line)+len(frag) <= in.Max {
			line = append(line, frag...)
		} else {
			over, line = true, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return ReadLineOut{Line: line, Over: over, Err: err}
		}
	}
}

// Tool is a tool's name and its description.
type Tool struct{ Name, Description string }

// ListIn is the tools of a table, in any order.
type ListIn struct{ Tools []Tool }

// ListOut is one line per tool.
type ListOut struct{ Lines []string }

// List is one line per tool, "name<TAB>description" (a newline in a description becomes a space), sorted.
func List(in ListIn) ListOut {
	lines := make([]string, 0, len(in.Tools))
	for _, t := range in.Tools {
		lines = append(lines, t.Name+"\t"+strings.ReplaceAll(t.Description, "\n", " "))
	}
	slices.Sort(lines)
	return ListOut{Lines: lines}
}
