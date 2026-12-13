// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package mcpserver

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

func TestDumpLines(t *testing.T) {
	exp := time.Date(2030, 1, 2, 3, 4, 5, 6, time.UTC)
	gone := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	bOnly := store.KV{Key: "test/b", Value: "head b", Project: "[abc1234]"}
	bLine := `{"tool":"kv_write","args":{"project":"[abc1234]","set":{"test/b":"head b"}}}`
	for _, tc := range []struct {
		name    string
		in      DumpIn
		want    []string
		wantErr string
	}{
		{name: "body", in: DumpIn{Notes: []store.KV{{Key: "test/a", Value: "head a -> chat:1", Body: "long a", HasBody: true, Project: "[abc1234]"}}},
			want: []string{`{"tool":"kv_write","args":{"body":{"test/a":"long a"},"project":"[abc1234]","set":{"test/a":"head a -> chat:1"}}}`}},
		{name: "expires", in: DumpIn{Notes: []store.KV{{Key: "test/b", Value: "head b", Project: "[abc1234]", ExpiresAt: &exp}}},
			want: []string{`{"tool":"kv_write","args":{"expires":{"test/b":"2030-01-02T03:04:05.000000006Z"},"project":"[abc1234]","set":{"test/b":"head b"}}}`}},
		{name: "global", in: DumpIn{Notes: []store.KV{{Key: "x/y", Value: "head xy", Project: "global"}}},
			want: []string{`{"tool":"kv_write","args":{"project":"global","set":{"global/x/y":"head xy"}}}`}},
		{name: "two out edges, links after every note", in: DumpIn{Notes: []store.KV{{Key: "test/a", Value: "head a", Project: "[abc1234]", Out: []store.Edge{
			{P: "see_also", O: "test/b"}, {P: "applies_to", O: "tool/z", By: "m", OProject: "billing"}}}, bOnly}},
			want: []string{`{"tool":"kv_write","args":{"project":"[abc1234]","set":{"test/a":"head a"}}}`, bLine,
				`{"tool":"kv_link","args":{"add":[{"s":"test/a","p":"see_also","o":"test/b"},{"s":"test/a","p":"applies_to","o":"tool/z","by":"m","o_project":"billing"}],"project":"[abc1234]"}}`}},
		{name: "deleted skipped", in: DumpIn{Notes: []store.KV{{Key: "test/c", Value: "head c", Project: "[abc1234]", DeletedAt: &gone}, bOnly}},
			want: []string{bLine}},
		{name: "keys_only refused", in: DumpIn{Notes: []store.KV{{Key: "test/k", Project: "[abc1234]"}}}, wantErr: "test/k"},
		{name: "has_body without body refused", in: DumpIn{Notes: []store.KV{{Key: "test/h", Value: "head h", HasBody: true, Project: "[abc1234]"}}}, wantErr: "test/h"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := DumpLines(tc.in)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want one naming %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(out.Lines, tc.want) {
				t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(out.Lines, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

// TestDumpRoundTrip reads every line as `chatlog call` does (callArgs) and decodes its arguments with the MCP server's
// own decode (kvWriteRequest, links): it must give back the notes and edges that went in, scope, head, body, expiry
// and every edge.
func TestDumpRoundTrip(t *testing.T) {
	exp := time.Date(2030, 1, 2, 3, 4, 5, 6, time.UTC)
	notes := []store.KV{
		{Key: "test/a", Value: "head a", Body: "long a\nsecond line", HasBody: true, Project: "[abc1234]", ExpiresAt: &exp,
			Out: []store.Edge{{P: "see_also", O: "test/b"}, {P: "applies_to", O: "tool/z", By: "m", OProject: "billing"}}},
		{Key: "test/b", Value: "head b", Project: "[abc1234]"},
		{Key: "x/y", Value: "head xy", Body: "global body", HasBody: true, Project: "global", Out: []store.Edge{{P: "decided_by", O: "chat:7", By: "src"}}},
	}
	out, err := DumpLines(DumpIn{Notes: notes})
	if err != nil {
		t.Fatal(err)
	}
	type wrote struct {
		project, value, body string
		expires              *time.Time
	}
	gotNotes := map[string]wrote{} // by the key as written
	var gotLinks []store.Link
	linkProject := map[string]string{} // subject -> the project its kv_link line named
	for _, line := range out.Lines {
		tool, args, err := callArgs("", []byte(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		switch tool {
		case "kv_write":
			if len(gotLinks) > 0 {
				t.Fatalf("a kv_write line after a kv_link line: %s", line)
			}
			req, err := kvWriteRequest(mcp.CallToolRequest{Params: mcp.CallToolParams{Arguments: args}}, "here")
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			if len(req.Set) != 1 {
				t.Fatalf("%s: set %v, want one key", line, req.Set)
			}
			for k, v := range req.Set {
				w := wrote{project: req.Project, value: v, body: req.Body[k]}
				if e, ok := req.Expires[k]; ok {
					tm, err := store.ParseWhen(e, time.Time{}, true)
					if err != nil {
						t.Fatalf("%s: %v", line, err)
					}
					w.expires = &tm
				}
				gotNotes[k] = w
			}
		case "kv_link":
			add, err := links(args["add"])
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			for _, a := range add {
				linkProject[a.S], _ = args["project"].(string)
			}
			gotLinks = append(gotLinks, add...)
		default:
			t.Fatalf("tool %q", tool)
		}
	}
	wantNotes := map[string]wrote{}
	var wantLinks []store.Link
	for _, n := range notes {
		k := map[string]string{"test/a": "test/a", "test/b": "test/b", "x/y": "global/x/y"}[n.Key] // the key as written back
		wantNotes[k] = wrote{project: n.Project, value: n.Value, body: n.Body, expires: n.ExpiresAt}
		for _, e := range n.Out {
			wantLinks = append(wantLinks, store.Link{S: k, P: e.P, O: e.O, By: e.By, OProject: e.OProject})
			if linkProject[k] != n.Project {
				t.Errorf("link of %s in project %q, want %q", k, linkProject[k], n.Project)
			}
		}
	}
	if !maps.EqualFunc(gotNotes, wantNotes, func(a, b wrote) bool {
		return a.project == b.project && a.value == b.value && a.body == b.body &&
			(a.expires == nil) == (b.expires == nil) && (a.expires == nil || a.expires.Equal(*b.expires))
	}) {
		t.Errorf("decoded notes %+v, want %+v", gotNotes, wantNotes)
	}
	if !slices.Equal(gotLinks, wantLinks) {
		t.Errorf("decoded links %+v, want %+v", gotLinks, wantLinks)
	}
}

// TestDumpWholeKey: with the read's whole key known, a note labelled with that project (its short sha, alone or with an
// alias) is written back under the whole key; a global note stays global, and a note of another project (a "*" read)
// keeps its label.
func TestDumpWholeKey(t *testing.T) {
	whole := "abc1234" + strings.Repeat("0", 33)
	notes := []store.KV{
		{Key: "test/a", Value: "head a", Project: "[abc1234]"},
		{Key: "test/b", Value: "head b", Project: "[abc1234] billing"},
		{Key: "x/y", Value: "head xy", Project: "global"},
		{Key: "test/c", Value: "head c", Project: "[def5678]"},
	}
	out, err := DumpLines(DumpIn{Notes: notes, Key: whole})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{whole, whole, "global", "[def5678]"}
	if len(out.Lines) != len(want) {
		t.Fatalf("%d lines, want %d: %q", len(out.Lines), len(want), out.Lines)
	}
	for i, line := range out.Lines {
		_, args, err := callArgs("", []byte(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if got, _ := args["project"].(string); got != want[i] {
			t.Errorf("line %d project %q, want %q: %s", i, got, want[i], line)
		}
	}
}
