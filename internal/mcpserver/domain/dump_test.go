// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDumpLines(t *testing.T) {
	exp := time.Date(2030, 1, 2, 3, 4, 5, 6, time.UTC)
	whole := "abc1234" + strings.Repeat("0", 33)
	scope := DumpIn{GlobalProject: "global", GlobalPrefix: "global/"}
	with := func(notes []Note, key string) DumpIn {
		in := scope
		in.Notes, in.Key = notes, key
		if key != "" {
			in.WholeLabel = "[abc1234]"
		}
		return in
	}
	bOnly := Note{Key: "test/b", Value: "head b", Project: "[abc1234]"}
	bLine := `{"tool":"kv_write","args":{"project":"[abc1234]","set":{"test/b":"head b"}}}`
	for _, c := range []struct {
		name    string
		in      DumpIn
		want    []string
		wantErr string
	}{
		{"no notes", with(nil, ""), nil, ""},
		{"body", with([]Note{{Key: "test/a", Value: "head a -> chat:1", Body: "long a", HasBody: true, Project: "[abc1234]"}}, ""),
			[]string{`{"tool":"kv_write","args":{"body":{"test/a":"long a"},"project":"[abc1234]","set":{"test/a":"head a -> chat:1"}}}`}, ""},
		{"expires", with([]Note{{Key: "test/b", Value: "head b", Project: "[abc1234]", ExpiresAt: &exp}}, ""),
			[]string{`{"tool":"kv_write","args":{"expires":{"test/b":"2030-01-02T03:04:05.000000006Z"},"project":"[abc1234]","set":{"test/b":"head b"}}}`}, ""},
		{"global goes under the global prefix", with([]Note{{Key: "x/y", Value: "head xy", Project: "global"}}, ""),
			[]string{`{"tool":"kv_write","args":{"project":"global","set":{"global/x/y":"head xy"}}}`}, ""},
		{"two out edges, links after every note", with([]Note{{Key: "test/a", Value: "head a", Project: "[abc1234]", Out: []Edge{
			{P: "see_also", O: "test/b"}, {P: "applies_to", O: "tool/z", By: "m", OProject: "billing"}}}, bOnly}, ""),
			[]string{`{"tool":"kv_write","args":{"project":"[abc1234]","set":{"test/a":"head a"}}}`, bLine,
				`{"tool":"kv_link","args":{"add":[{"s":"test/a","p":"see_also","o":"test/b"},{"s":"test/a","p":"applies_to","o":"tool/z","by":"m","o_project":"billing"}],"project":"[abc1234]"}}`}, ""},
		{"a global note's link is under its global key", with([]Note{{Key: "x/y", Value: "head xy", Project: "global", Out: []Edge{{P: "decided_by", O: "chat:7", By: "src"}}}}, ""),
			[]string{`{"tool":"kv_write","args":{"project":"global","set":{"global/x/y":"head xy"}}}`,
				`{"tool":"kv_link","args":{"add":[{"s":"global/x/y","p":"decided_by","o":"chat:7","by":"src"}],"project":"global"}}`}, ""},
		{"deleted skipped", with([]Note{{Key: "test/c", Value: "head c", Project: "[abc1234]", Deleted: true}, bOnly}, ""), []string{bLine}, ""},
		{"a note is not html escaped", with([]Note{{Key: "test/e", Value: "a <b> & c", Project: "[abc1234]"}}, ""),
			[]string{`{"tool":"kv_write","args":{"project":"[abc1234]","set":{"test/e":"a <b> & c"}}}`}, ""},
		{"keys_only refused", with([]Note{{Key: "test/k", Project: "[abc1234]"}}, ""), nil, "kv dump: test/k has no value (a keys_only read?): a dump needs every value"},
		{"has_body without body refused", with([]Note{{Key: "test/h", Value: "head h", HasBody: true, Project: "[abc1234]"}}, ""), nil,
			"kv dump: test/h has a body that was not read (read with full 1): the dump would drop it"},
		{"the whole key replaces its label, alone or with an alias", with([]Note{
			{Key: "test/a", Value: "head a", Project: "[abc1234]"},
			{Key: "test/b", Value: "head b", Project: "[abc1234] billing"},
			{Key: "x/y", Value: "head xy", Project: "global"},
			{Key: "test/c", Value: "head c", Project: "[def5678]"}}, whole),
			[]string{`{"tool":"kv_write","args":{"project":"` + whole + `","set":{"test/a":"head a"}}}`,
				`{"tool":"kv_write","args":{"project":"` + whole + `","set":{"test/b":"head b"}}}`,
				`{"tool":"kv_write","args":{"project":"global","set":{"global/x/y":"head xy"}}}`,
				`{"tool":"kv_write","args":{"project":"[def5678]","set":{"test/c":"head c"}}}`}, ""},
		{"no whole key: the label stays", with([]Note{{Key: "test/a", Value: "head a", Project: "[abc1234]"}}, ""),
			[]string{`{"tool":"kv_write","args":{"project":"[abc1234]","set":{"test/a":"head a"}}}`}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := DumpLines(c.in)
			if (err == nil) != (c.wantErr == "") || err != nil && err.Error() != c.wantErr {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !reflect.DeepEqual(out.Lines, c.want) {
				t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(out.Lines, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}
