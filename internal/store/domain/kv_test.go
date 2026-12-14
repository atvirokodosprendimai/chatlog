// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestKvKey(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvKeyIn
		want KvKeyOut
	}{
		{"a plain key", KvKeyIn{Key: "tool/x"}, KvKeyOut{}},
		{"five segments", KvKeyIn{Key: "a/b/c/d/e"}, KvKeyOut{}},
		{"empty", KvKeyIn{Key: ""}, KvKeyOut{Reason: `key "": 1 to 128 bytes`}},
		{"over the byte bound", KvKeyIn{Key: strings.Repeat("a", 129)}, KvKeyOut{Reason: fmt.Sprintf("key %q: 1 to 128 bytes", strings.Repeat("a", 129))}},
		{"a space", KvKeyIn{Key: "a b"}, KvKeyOut{Reason: `key "a b": no spaces`}},
		{"six segments", KvKeyIn{Key: "a/b/c/d/e/f"}, KvKeyOut{Reason: `key "a/b/c/d/e/f": at most 5 segments`}},
		{"an empty segment in the middle", KvKeyIn{Key: "a//b"}, KvKeyOut{Reason: `key "a//b": an empty segment`}},
		{"a leading slash", KvKeyIn{Key: "/a"}, KvKeyOut{Reason: `key "/a": an empty segment`}},
	} {
		if got := KvKey(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvValue(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvValueIn
		want KvValueOut
	}{
		{"a pointer", KvValueIn{Key: "k", Value: "chat:12"}, KvValueOut{}},
		{"exactly the hard bound", KvValueIn{Key: "k", Value: strings.Repeat("x", 500)}, KvValueOut{}},
		{"empty", KvValueIn{Key: "k"}, KvValueOut{Reason: `key "k": an empty value; a key goes with del`}},
		{"over the hard bound", KvValueIn{Key: "k", Value: strings.Repeat("x", 501)},
			KvValueOut{Reason: `key "k": 501 bytes, over 500: keep a pointer (am:, chat:, file:line, sha), not the payload`}},
		{"two lines", KvValueIn{Key: "k", Value: "a\nb"}, KvValueOut{Reason: `key "k": one line`}},
		{"a carriage return", KvValueIn{Key: "k", Value: "a\rb"}, KvValueOut{Reason: `key "k": one line`}},
	} {
		if got := KvValue(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvScope(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvScopeIn
		want KvScopeOut
	}{
		{"a project key", KvScopeIn{Project: "p1", Key: "a/b"}, KvScopeOut{Col: "p1", Stored: "a/b"}},
		{"a global/ key drops the prefix and the column", KvScopeIn{Project: "p1", Key: "global/a/b"}, KvScopeOut{Stored: "a/b"}},
		{"the project global is the global column", KvScopeIn{Project: "global", Key: "a/b"}, KvScopeOut{Stored: "a/b"}},
		{"only the first prefix is dropped", KvScopeIn{Project: "p1", Key: "global/global/a"}, KvScopeOut{Stored: "global/a"}},
	} {
		if got := KvScope(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvCol(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvColIn
		want KvColOut
	}{
		{"a project", KvColIn{Project: "p1"}, KvColOut{Col: "p1"}},
		{"global", KvColIn{Project: "global"}, KvColOut{}},
		{"every project is no column of its own", KvColIn{Project: "*"}, KvColOut{Col: "*"}},
	} {
		if got := KvCol(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvScopeKey(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvScopeIn
		want KvScopeKeyOut
	}{
		{"a project key", KvScopeIn{Project: "p1", Key: "a/b"}, KvScopeKeyOut{Key: "p1\x00a/b"}},
		{"a global/ key", KvScopeIn{Project: "p1", Key: "global/a/b"}, KvScopeKeyOut{Key: "\x00a/b"}},
		{"the same note in project global", KvScopeIn{Project: "global", Key: "a/b"}, KvScopeKeyOut{Key: "\x00a/b"}},
	} {
		if got := KvScopeKey(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvWhen(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	const bad = " is not a span (12h, 7d) or an RFC3339 time"
	for _, c := range []struct {
		name string
		in   KvWhenIn
		want KvWhenOut
	}{
		{"an hour forward", KvWhenIn{V: "1h", Now: now, Forward: true}, KvWhenOut{T: now.Add(time.Hour)}},
		{"an hour back", KvWhenIn{V: "1h", Now: now}, KvWhenOut{T: now.Add(-time.Hour)}},
		{"ninety minutes back", KvWhenIn{V: "90m", Now: now}, KvWhenOut{T: now.Add(-90 * time.Minute)}},
		{"seven days forward", KvWhenIn{V: "7d", Now: now, Forward: true}, KvWhenOut{T: now.Add(7 * 24 * time.Hour)}},
		{"seven days back", KvWhenIn{V: "7d", Now: now}, KvWhenOut{T: now.Add(-7 * 24 * time.Hour)}},
		{"an RFC3339 time with an offset", KvWhenIn{V: "2026-11-12T10:00:00+02:00", Now: now}, KvWhenOut{T: time.Date(2026, 11, 12, 8, 0, 0, 0, time.UTC)}},
		{"the largest span of days", KvWhenIn{V: "36500d", Now: now}, KvWhenOut{T: now.Add(-36500 * 24 * time.Hour)}},
		{"forward, a zero span parses (the caller says it is not in the future)", KvWhenIn{V: "0s", Now: now, Forward: true}, KvWhenOut{T: now}},
		{"empty", KvWhenIn{V: "", Now: now, Forward: true}, KvWhenOut{Err: `""` + bad}},
		{"a word", KvWhenIn{V: "yesterday", Now: now}, KvWhenOut{Err: `"yesterday"` + bad}},
		{"a bare d", KvWhenIn{V: "d", Now: now}, KvWhenOut{Err: `"d"` + bad}},
		{"a fraction of days", KvWhenIn{V: "1.5d", Now: now}, KvWhenOut{Err: `"1.5d"` + bad}},
		{"a negative span back", KvWhenIn{V: "-1h", Now: now}, KvWhenOut{Err: `"-1h": a span back from now is positive`}},
		{"a negative day span back", KvWhenIn{V: "-1d", Now: now}, KvWhenOut{Err: `"-1d": a span back from now is positive`}},
		{"zero back", KvWhenIn{V: "0s", Now: now}, KvWhenOut{Err: `"0s": a span back from now is positive`}},
		{"zero days back", KvWhenIn{V: "0d", Now: now}, KvWhenOut{Err: `"0d": a span back from now is positive`}},
		{"past 100 years back", KvWhenIn{V: "36501d", Now: now}, KvWhenOut{Err: `"36501d" is over 36500 days`}},
		{"past 100 years forward would wrap, not mean it", KvWhenIn{V: "99999999999d", Now: now, Forward: true}, KvWhenOut{Err: `"99999999999d" is over 36500 days`}},
	} {
		got := KvWhen(c.in)
		if got.Err != c.want.Err || !got.T.Equal(c.want.T) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvExpiry(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		in   KvExpiryIn
		want KvExpiryOut
	}{
		{"a span", KvExpiryIn{Key: "k", V: "12h", Now: now}, KvExpiryOut{Stamp: "2026-11-13T00:00:00.000000000Z"}},
		{"a time with an offset is stored in UTC", KvExpiryIn{Key: "k", V: "2026-11-12T16:00:00+02:00", Now: now}, KvExpiryOut{Stamp: "2026-11-12T14:00:00.000000000Z"}},
		{"zero is not in the future", KvExpiryIn{Key: "k", V: "0s", Now: now}, KvExpiryOut{Reason: `expires.k: "0s" is not in the future`}},
		{"a negative span", KvExpiryIn{Key: "k", V: "-1h", Now: now}, KvExpiryOut{Reason: `expires.k: "-1h" is not in the future`}},
		{"not a span", KvExpiryIn{Key: "k", V: "soon", Now: now}, KvExpiryOut{Reason: `expires.k: "soon" is not a span (12h, 7d) or an RFC3339 time`}},
	} {
		if got := KvExpiry(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvAge(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvAgeIn
		want KvAgeOut
	}{
		{"negative reads as zero", KvAgeIn{D: -5 * time.Second}, KvAgeOut{Text: "0s"}},
		{"seconds", KvAgeIn{D: 59 * time.Second}, KvAgeOut{Text: "59s"}},
		{"a minute", KvAgeIn{D: time.Minute}, KvAgeOut{Text: "1m"}},
		{"under an hour", KvAgeIn{D: 59 * time.Minute}, KvAgeOut{Text: "59m"}},
		{"an hour", KvAgeIn{D: time.Hour}, KvAgeOut{Text: "1h"}},
		{"under two days", KvAgeIn{D: 47 * time.Hour}, KvAgeOut{Text: "47h"}},
		{"two days", KvAgeIn{D: 48 * time.Hour}, KvAgeOut{Text: "2d"}},
		{"days cut", KvAgeIn{D: 100 * time.Hour}, KvAgeOut{Text: "4d"}},
	} {
		if got := KvAge(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvMark(t *testing.T) {
	ref := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	written := ref.Add(-2 * time.Hour)
	at := func(h int) *time.Time {
		t := time.Date(2026, 11, 12, h, 0, 0, 0, time.UTC)
		return &t
	}
	for _, c := range []struct {
		name string
		in   KvMarkIn
		want KvMarkOut
	}{
		{"a plain note", KvMarkIn{Ref: ref, Time: written}, KvMarkOut{Age: "2h"}},
		{"a note with a body", KvMarkIn{Ref: ref, Time: written, BodyLen: 5}, KvMarkOut{Age: "2h", HasBody: true}},
		{"the roles call it old", KvMarkIn{Ref: ref, Time: written, RuleStale: true}, KvMarkOut{Age: "2h", Stale: true}},
		{"an expiry that has passed", KvMarkIn{Ref: ref, Time: written, Expires: "2026-11-12T11:00:00.000000000Z"},
			KvMarkOut{Age: "2h", ExpiresAt: at(11), Stale: true}},
		{"an expiry still ahead beats the roles' rule", KvMarkIn{Ref: ref, Time: written, Expires: "2026-11-12T13:00:00.000000000Z", RuleStale: true},
			KvMarkOut{Age: "2h", ExpiresAt: at(13)}},
		{"an expiry that does not read falls to the roles' rule", KvMarkIn{Ref: ref, Time: written, Expires: "junk", RuleStale: true},
			KvMarkOut{Age: "2h", Stale: true}},
		{"a delete is history, never stale", KvMarkIn{Ref: ref, Time: written, Deleted: true, RuleStale: true}, KvMarkOut{Age: "2h"}},
		{"a delete keeps its expiry", KvMarkIn{Ref: ref, Time: written, Deleted: true, Expires: "2026-11-12T11:00:00.000000000Z"},
			KvMarkOut{Age: "2h", ExpiresAt: at(11)}},
	} {
		if got := KvMark(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvSplitGlobal(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvSplitIn
		want KvSplitOut
	}{
		{"nothing", KvSplitIn{}, KvSplitOut{}},
		{"project names only", KvSplitIn{Names: []string{"a/x", "b/"}}, KvSplitOut{Plain: []string{"a/x", "b/"}}},
		{"global names only", KvSplitIn{Names: []string{"global/a/x"}}, KvSplitOut{Global: []string{"global/a/x"}, Stripped: []string{"a/x"}}},
		{"both, order kept", KvSplitIn{Names: []string{"global/b", "a", "global/", "c"}},
			KvSplitOut{Plain: []string{"a", "c"}, Global: []string{"global/b", "global/"}, Stripped: []string{"b", ""}}},
	} {
		if got := KvSplitGlobal(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
