// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// writeArgNames are the arguments kv_write knows; any other is named in the refusal.
var writeArgNames = []string{"project", "set", "del", "expires", "if_absent", "if_value", "body", "inc", "dec"}

// QueueArgNames are the arguments kv_queue knows; any other is refused, so a misspelt force or order never runs as its
// default.
var QueueArgNames = []string{"op", "project", "prefix", "item", "body", "order", "who", "seq", "note", "cursor", "limit", "force"}

// WriteArgsIn is the arguments object of a kv_write call.
type WriteArgsIn struct{ Args map[string]any }

// WriteArgsOut is what kv_write's arguments say, but for the project (the caller's default is the shell's).
type WriteArgsOut struct {
	Set, Expires, Body, IfValue map[string]string
	Del, IfAbsent               []string
	Inc, Dec                    map[string]json.Number
}

// WriteArgs reads kv_write's arguments strictly: an unknown argument or one of the wrong type is a refusal, never
// dropped. A condition that is not understood would otherwise turn a claim into an unconditional write.
func WriteArgs(in WriteArgsIn) (WriteArgsOut, error) {
	var out WriteArgsOut
	for _, k := range slices.Sorted(maps.Keys(in.Args)) {
		if !slices.Contains(writeArgNames, k) {
			return out, errors.New("kv_write: unknown argument " + k + `: write set: {"<key>": "<value>"} (and del: [keys], expires, if_absent, if_value)`)
		}
	}
	var err error
	if out.Set, err = stringMap(in.Args, "set"); err != nil {
		return out, err
	}
	if out.Expires, err = stringMap(in.Args, "expires"); err != nil {
		return out, err
	}
	if out.Body, err = stringMap(in.Args, "body"); err != nil {
		return out, err
	}
	if out.IfValue, err = stringMap(in.Args, "if_value"); err != nil {
		return out, err
	}
	if out.Del, err = stringList(in.Args, "del"); err != nil {
		return out, err
	}
	if out.IfAbsent, err = stringList(in.Args, "if_absent"); err != nil {
		return out, err
	}
	if out.Inc, err = deltaMap(in.Args, "inc"); err != nil {
		return out, err
	}
	if out.Dec, err = deltaMap(in.Args, "dec"); err != nil {
		return out, err
	}
	return out, nil
}

// QueueArgsIn is the arguments object of a kv_queue call and the project the call defaults to.
type QueueArgsIn struct {
	Args    map[string]any
	Project string
}

// QueueArgsOut is what kv_queue's arguments say; Project is the default when the call names none.
type QueueArgsOut struct {
	Op, Project, Prefix, Item, Body, Order, Who, Note, Cursor string
	Seq, Limit                                                int
	Force                                                     bool
}

// QueueArgs reads kv_queue's arguments strictly: a wrong type or an unknown argument is a refusal. A null is an absent
// argument.
func QueueArgs(in QueueArgsIn) (QueueArgsOut, error) {
	out := QueueArgsOut{Project: in.Project}
	for _, k := range slices.Sorted(maps.Keys(in.Args)) {
		if !slices.Contains(QueueArgNames, k) {
			return out, errors.New("kv_queue: unknown argument " + k + ": one of " + strings.Join(QueueArgNames, ", "))
		}
		v := in.Args[k]
		if v == nil {
			continue
		}
		var ok bool
		switch k {
		case "seq", "limit":
			var n int
			n, ok = whole(v)
			if k == "seq" {
				out.Seq = n
			} else {
				out.Limit = n
			}
		case "force":
			out.Force, ok = v.(bool)
		default:
			var s string
			s, ok = v.(string)
			switch k {
			case "op":
				out.Op = s
			case "project":
				out.Project = s
			case "prefix":
				out.Prefix = s
			case "item":
				out.Item = s
			case "body":
				out.Body = s
			case "order":
				out.Order = s
			case "who":
				out.Who = s
			case "note":
				out.Note = s
			case "cursor":
				out.Cursor = s
			}
		}
		if !ok {
			return out, fmt.Errorf("kv_queue: %s %v: seq and limit are whole numbers, force true or false, the rest strings", k, v)
		}
	}
	return out, nil
}

// ReadArgsIn is the arguments object of a kv_read call.
type ReadArgsIn struct{ Args map[string]any }

// ReadArgs checks the rank's arguments of kv_read: they are new, so a wrong type is refused, never read as "no
// context" (a plain walk) or the default limit. The first wrong one in the order context, rerank, limit is named.
func ReadArgs(in ReadArgsIn) error {
	for _, c := range []struct {
		name string
		ok   func(any) bool
	}{
		{"context", func(v any) bool { _, s := v.(string); return s }},
		{"rerank", func(v any) bool { _, b := v.(bool); n, w := whole(v); return b || (w && (n == 0 || n == 1)) }},
		{"limit", func(v any) bool { _, w := whole(v); return w }},
	} {
		if v, has := in.Args[c.name]; has && !c.ok(v) {
			return fmt.Errorf("kv_read: %s %v: context is a string, rerank true or false, limit a whole number", c.name, v)
		}
	}
	return nil
}

// StringListIn is the arguments object and the name of an array argument.
type StringListIn struct {
	Args map[string]any
	Name string
}

// StringListOut is the strings of the array; nil when the argument is absent.
type StringListOut struct{ List []string }

// StringList reads an array argument of strings; absent (or null) is nil, any other type an error.
func StringList(in StringListIn) (StringListOut, error) {
	l, err := stringList(in.Args, in.Name)
	return StringListOut{List: l}, err
}

// LinksIn is the decoded JSON of an array of {s, p, o, by, o_project} objects, as the client sent them.
type LinksIn struct{ V any }

// LinksOut is the edges; nil when the argument is absent.
type LinksOut struct{ Links []Link }

// Links reads an array of {s, p, o, by, o_project} objects; by and o_project may be left out (an older client).
func Links(in LinksIn) (LinksOut, error) {
	if in.V == nil {
		return LinksOut{}, nil
	}
	b, err := json.Marshal(in.V)
	if err != nil {
		return LinksOut{}, err
	}
	var out []Link
	if err := json.Unmarshal(b, &out); err != nil {
		return LinksOut{Links: out}, err
	}
	return LinksOut{Links: out}, nil
}

// whole reads a JSON number (a float64 from a client, an int from a Go caller) that holds a whole value.
func whole(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), n == float64(int(n))
	}
	return 0, false
}

// deltaMap reads an inc or dec argument: an object of key: N, N a JSON number (a float64 from a client, an int from a
// Go caller) or a string; absent is nil, any other type an error. The numbers are judged by the caller.
func deltaMap(args map[string]any, name string) (map[string]json.Number, error) {
	v, present := args[name]
	if !present || v == nil {
		return nil, nil
	}
	raw, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New(name + ": an object of key: N")
	}
	out := make(map[string]json.Number, len(raw))
	for _, k := range slices.Sorted(maps.Keys(raw)) {
		switch n := raw[k].(type) {
		case float64:
			out[k] = json.Number(strconv.FormatFloat(n, 'f', -1, 64))
		case int:
			out[k] = json.Number(strconv.Itoa(n))
		case string:
			out[k] = json.Number(n)
		default:
			return nil, errors.New(name + "." + k + ": N, a number or a numeric string")
		}
	}
	return out, nil
}

// stringMap reads an object argument whose values are all strings; absent is empty, any other type an error.
func stringMap(args map[string]any, name string) (map[string]string, error) {
	out := map[string]string{}
	v, present := args[name]
	if !present || v == nil { // a null is an absent argument
		return out, nil
	}
	raw, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New(name + ": an object of key: string")
	}
	for _, k := range slices.Sorted(maps.Keys(raw)) {
		s, ok := raw[k].(string)
		if !ok {
			return nil, errors.New(name + "." + k + ": a string")
		}
		out[k] = s
	}
	return out, nil
}

// stringList reads an array argument of strings; absent is nil, any other type an error.
func stringList(args map[string]any, name string) ([]string, error) {
	v, present := args[name]
	if !present || v == nil { // a null is an absent argument
		return nil, nil
	}
	raw, ok := v.([]any)
	if !ok {
		return nil, errors.New(name + ": an array of strings")
	}
	out := make([]string, len(raw))
	for i, e := range raw {
		if out[i], ok = e.(string); !ok {
			return nil, errors.New(name + ": an array of strings")
		}
	}
	return out, nil
}
