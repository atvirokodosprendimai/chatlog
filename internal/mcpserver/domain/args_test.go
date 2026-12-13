// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

type args = map[string]any

func TestWriteArgs(t *testing.T) {
	none := map[string]string{}
	for _, c := range []struct {
		name    string
		in      args
		want    WriteArgsOut
		wantErr string
	}{
		{"no arguments", args{}, WriteArgsOut{Set: none, Expires: none, Body: none, IfValue: none}, ""},
		{"set, a condition and a list", args{"set": args{"a": "v"}, "if_absent": []any{"a"}, "if_value": args{"b": "w"}},
			WriteArgsOut{Set: map[string]string{"a": "v"}, Expires: none, Body: none, IfValue: map[string]string{"b": "w"}, IfAbsent: []string{"a"}}, ""},
		{"expires, body and del", args{"set": args{"a": "v"}, "expires": args{"a": "7d"}, "body": args{"a": "long"}, "del": []any{"x", "y"}},
			WriteArgsOut{Set: map[string]string{"a": "v"}, Expires: map[string]string{"a": "7d"}, Body: map[string]string{"a": "long"}, IfValue: none, Del: []string{"x", "y"}}, ""},
		{"project is the caller's, not read here", args{"project": "p"}, WriteArgsOut{Set: none, Expires: none, Body: none, IfValue: none}, ""},
		{"a null is an absent argument", args{"set": nil, "del": nil, "inc": nil},
			WriteArgsOut{Set: none, Expires: none, Body: none, IfValue: none}, ""},
		{"inc takes a float, an int and a string", args{"inc": args{"n": 2.0, "i": 4, "s": "3", "big": 1e9}},
			WriteArgsOut{Set: none, Expires: none, Body: none, IfValue: none, Inc: map[string]json.Number{"n": "2", "i": "4", "s": "3", "big": "1000000000"}}, ""},
		{"dec takes a number", args{"dec": args{"n": 1.5}},
			WriteArgsOut{Set: none, Expires: none, Body: none, IfValue: none, Dec: map[string]json.Number{"n": "1.5"}}, ""},
		{"an unknown argument", args{"sett": args{}}, WriteArgsOut{},
			`kv_write: unknown argument sett: write set: {"<key>": "<value>"} (and del: [keys], expires, if_absent, if_value)`},
		{"the first unknown argument by name is told", args{"zz": 1, "aa": 2}, WriteArgsOut{},
			`kv_write: unknown argument aa: write set: {"<key>": "<value>"} (and del: [keys], expires, if_absent, if_value)`},
		{"set that is not an object", args{"set": "x"}, WriteArgsOut{}, "set: an object of key: string"},
		{"a set value that is not a string", args{"set": args{"a": 1.0}}, WriteArgsOut{}, "set.a: a string"},
		{"expires that is not an object", args{"expires": []any{}}, WriteArgsOut{}, "expires: an object of key: string"},
		{"if_value that is not an object", args{"if_value": 1.0}, WriteArgsOut{}, "if_value: an object of key: string"},
		{"del that is not an array", args{"del": "x"}, WriteArgsOut{}, "del: an array of strings"},
		{"an element of del that is not a string", args{"del": []any{"a", 2.0}}, WriteArgsOut{}, "del: an array of strings"},
		{"if_absent that is not an array", args{"if_absent": args{}}, WriteArgsOut{}, "if_absent: an array of strings"},
		{"inc that is not an object", args{"inc": []any{1.0}}, WriteArgsOut{}, "inc: an object of key: N"},
		{"an inc value that is not a number or a string", args{"inc": args{"k": true}}, WriteArgsOut{}, "inc.k: N, a number or a numeric string"},
		{"a dec value that is not a number or a string", args{"dec": args{"k": []any{}}}, WriteArgsOut{}, "dec.k: N, a number or a numeric string"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := WriteArgs(WriteArgsIn{Args: c.in})
			if (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if err == nil && !reflect.DeepEqual(got, c.want) {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestQueueArgs(t *testing.T) {
	const wholes = "seq and limit are whole numbers, force true or false, the rest strings"
	for _, c := range []struct {
		name    string
		in      QueueArgsIn
		want    QueueArgsOut
		wantErr string
	}{
		{"no arguments: the default project", QueueArgsIn{Args: args{}, Project: "p"}, QueueArgsOut{Project: "p"}, ""},
		{"every argument", QueueArgsIn{Project: "p", Args: args{"op": "push", "project": "q", "prefix": "jobs", "item": "i", "body": "b",
			"order": "fifo", "who": "w", "seq": 3.0, "note": "n", "cursor": "c", "limit": 5, "force": true}},
			QueueArgsOut{Op: "push", Project: "q", Prefix: "jobs", Item: "i", Body: "b", Order: "fifo", Who: "w", Note: "n", Cursor: "c", Seq: 3, Limit: 5, Force: true}, ""},
		{"a null is an absent argument", QueueArgsIn{Project: "p", Args: args{"force": nil, "project": nil}}, QueueArgsOut{Project: "p"}, ""},
		{"force false", QueueArgsIn{Project: "p", Args: args{"force": false}}, QueueArgsOut{Project: "p"}, ""},
		{"an unknown argument", QueueArgsIn{Project: "p", Args: args{"frce": true}}, QueueArgsOut{},
			"kv_queue: unknown argument frce: one of op, project, prefix, item, body, order, who, seq, note, cursor, limit, force"},
		{"seq that is not whole", QueueArgsIn{Project: "p", Args: args{"seq": 2.5}}, QueueArgsOut{}, "kv_queue: seq 2.5: " + wholes},
		{"limit that is a string", QueueArgsIn{Project: "p", Args: args{"limit": "5"}}, QueueArgsOut{}, "kv_queue: limit 5: " + wholes},
		{"force that is a string", QueueArgsIn{Project: "p", Args: args{"force": "yes"}}, QueueArgsOut{}, "kv_queue: force yes: " + wholes},
		{"a string argument that is a number", QueueArgsIn{Project: "p", Args: args{"prefix": 7.0}}, QueueArgsOut{}, "kv_queue: prefix 7: " + wholes},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := QueueArgs(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if err == nil && got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
		})
	}
}

func TestReadArgs(t *testing.T) {
	const say = "context is a string, rerank true or false, limit a whole number"
	for _, c := range []struct {
		name    string
		in      ReadArgsIn
		wantErr string
	}{
		{"no arguments", ReadArgsIn{Args: args{}}, ""},
		{"context, rerank and limit", ReadArgsIn{Args: args{"context": "what", "rerank": true, "limit": 7.0}}, ""},
		{"rerank as a number one", ReadArgsIn{Args: args{"rerank": 1.0}}, ""},
		{"rerank as a number zero", ReadArgsIn{Args: args{"rerank": 0}}, ""},
		{"other arguments are not judged here", ReadArgsIn{Args: args{"follow": "x", "keys": 1.0}}, ""},
		{"context that is a number", ReadArgsIn{Args: args{"context": 1.0}}, "kv_read: context 1: " + say},
		{"rerank that is two", ReadArgsIn{Args: args{"rerank": 2.0}}, "kv_read: rerank 2: " + say},
		{"rerank that is a string", ReadArgsIn{Args: args{"rerank": "yes"}}, "kv_read: rerank yes: " + say},
		{"limit that is not whole", ReadArgsIn{Args: args{"limit": 2.5}}, "kv_read: limit 2.5: " + say},
		{"limit that is a string", ReadArgsIn{Args: args{"limit": "7"}}, "kv_read: limit 7: " + say},
		{"context is judged before limit", ReadArgsIn{Args: args{"limit": "7", "context": false}}, "kv_read: context false: " + say},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := ReadArgs(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestStringList(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      StringListIn
		want    []string
		wantErr string
	}{
		{"absent is nil", StringListIn{Args: args{}, Name: "queries"}, nil, ""},
		{"null is nil", StringListIn{Args: args{"queries": nil}, Name: "queries"}, nil, ""},
		{"strings", StringListIn{Args: args{"queries": []any{"a", "b"}}, Name: "queries"}, []string{"a", "b"}, ""},
		{"an empty array is empty", StringListIn{Args: args{"queries": []any{}}, Name: "queries"}, []string{}, ""},
		{"a string is not an array", StringListIn{Args: args{"queries": "a"}, Name: "queries"}, nil, "queries: an array of strings"},
		{"an element that is not a string", StringListIn{Args: args{"queries": []any{"a", 1.0}}, Name: "queries"}, nil, "queries: an array of strings"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := StringList(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if err == nil && !reflect.DeepEqual(got.List, c.want) {
				t.Errorf("%#v, want %#v", got.List, c.want)
			}
		})
	}
}

func TestLinks(t *testing.T) {
	for _, c := range []struct {
		name    string
		in      LinksIn
		want    []Link
		wantErr string // a part of the error text
	}{
		{"absent is nil", LinksIn{}, nil, ""},
		{"one edge", LinksIn{V: []any{args{"s": "a", "p": "see_also", "o": "b"}}}, []Link{{S: "a", P: "see_also", O: "b"}}, ""},
		{"by and o_project", LinksIn{V: []any{args{"s": "a", "p": "applies_to", "o": "z", "by": "m", "o_project": "billing"}}},
			[]Link{{S: "a", P: "applies_to", O: "z", By: "m", OProject: "billing"}}, ""},
		{"two edges in order", LinksIn{V: []any{args{"s": "a", "p": "p1", "o": "b"}, args{"s": "c", "p": "p2", "o": "d"}}},
			[]Link{{S: "a", P: "p1", O: "b"}, {S: "c", P: "p2", O: "d"}}, ""},
		{"an empty array is empty", LinksIn{V: []any{}}, []Link{}, ""},
		{"a string is not an array", LinksIn{V: "x"}, nil, "cannot unmarshal"},
		{"an element that is not an object", LinksIn{V: []any{1.0}}, nil, "cannot unmarshal"},
		{"a value that does not marshal", LinksIn{V: func() {}}, nil, "unsupported type"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := Links(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error %v, want one with %q", err, c.wantErr)
			}
			if err == nil && !reflect.DeepEqual(got.Links, c.want) {
				t.Errorf("%#v, want %#v", got.Links, c.want)
			}
		})
	}
}
