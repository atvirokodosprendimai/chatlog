// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestKvInc(t *testing.T) {
	held := func(v string) KvHeld { return KvHeld{Found: true, Live: true, Value: v, At: "T1", Whose: "p1"} }
	for _, c := range []struct {
		name string
		in   KvIncIn
		want KvIncOut
	}{
		{"an absent key counts from 0", KvIncIn{Key: "n", Delta: 5}, KvIncOut{New: 5}},
		{"a live value", KvIncIn{Key: "n", Delta: 5, Held: held("10")}, KvIncOut{New: 15}},
		{"a dec", KvIncIn{Key: "n", Delta: -3, Held: held("10")}, KvIncOut{New: 7}},
		{"spaces round the value are allowed", KvIncIn{Key: "n", Delta: 1, Held: held(" 7 ")}, KvIncOut{New: 8}},
		{"a deleted key counts from 0", KvIncIn{Key: "n", Delta: 1, Held: KvHeld{Found: true, Value: "9"}}, KvIncOut{New: 1}},
		{"a value that is no number, inc", KvIncIn{Key: "n", Delta: 1, Held: held("abc")},
			KvIncOut{Fail: `inc "n": value "abc" is not a number, written T1 in project p1`}},
		{"a value that is no number, dec", KvIncIn{Key: "n", Delta: -1, Held: held("1.5")},
			KvIncOut{Fail: `dec "n": value "1.5" is not a number, written T1 in project p1`}},
		{"past 64 bits up", KvIncIn{Key: "n", Delta: 1, Held: held("9223372036854775807")},
			KvIncOut{Fail: `inc "n": 9223372036854775807 +1 is past 64 bits`}},
		{"past 64 bits down", KvIncIn{Key: "n", Delta: -1, Held: held("-9223372036854775808")},
			KvIncOut{Fail: `dec "n": -9223372036854775808 -1 is past 64 bits`}},
	} {
		if got := KvInc(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// manyFolders is a prefix with 600 folders of one counter each: 601 levels, 101 over KvSumLevels.
func manyFolders() (KvSumPrefixIn, KvSumPrefixOut) {
	in := KvSumPrefixIn{Path: "p/"}
	want := KvSumOf{Total: 600, Counters: 600, LevelsCut: 101, Levels: map[string]int64{"p/": 600}}
	for i := range 600 {
		in.Entries = append(in.Entries, KvSumEntry{Key: fmt.Sprintf("p/d%03d/x", i), Value: "1"})
		if i < 499 {
			want.Levels[fmt.Sprintf("p/d%03d/", i)] = 1
		}
	}
	return in, KvSumPrefixOut{Of: want}
}

func TestKvSumPrefix(t *testing.T) {
	manyIn, manyWant := manyFolders()
	for _, c := range []struct {
		name string
		in   KvSumPrefixIn
		want KvSumPrefixOut
	}{
		{"a prefix: the total and each folder, a value that is no number skipped", KvSumPrefixIn{Path: "counter/fail/", Entries: []KvSumEntry{
			{Key: "counter/fail/s1/a", Value: "2"}, {Key: "counter/fail/s1/b", Value: "3"}, {Key: "counter/fail/s2/a", Value: "10"},
			{Key: "counter/fail/s3/x", Value: "1"}, {Key: "counter/fail/s4", Value: "bad"},
		}}, KvSumPrefixOut{Of: KvSumOf{Total: 16, Counters: 4, Skipped: 1,
			Levels: map[string]int64{"counter/fail/": 16, "counter/fail/s1/": 5, "counter/fail/s2/": 10, "counter/fail/s3/": 1}}}},
		{"the global notes: the read keys carry no global/", KvSumPrefixIn{Path: "global/counter/fail/", Entries: []KvSumEntry{
			{Key: "counter/fail/s1/a", Value: "100"}, {Key: "counter/fail/s3/x", Value: "1"},
		}}, KvSumPrefixOut{Of: KvSumOf{Total: 101, Counters: 2,
			Levels: map[string]int64{"global/counter/fail/": 101, "global/counter/fail/s1/": 100, "global/counter/fail/s3/": 1}}}},
		{"nothing under it", KvSumPrefixIn{Path: "empty/"}, KvSumPrefixOut{Of: KvSumOf{Levels: map[string]int64{"empty/": 0}}}},
		{"the total past 64 bits", KvSumPrefixIn{Path: "p/", Entries: []KvSumEntry{
			{Key: "p/a", Value: "9223372036854775807"}, {Key: "p/b", Value: "1"},
		}}, KvSumPrefixOut{Reason: `sum "p/": past 64 bits`}},
		{"a folder past 64 bits while the total is not", KvSumPrefixIn{Path: "p/", Entries: []KvSumEntry{
			{Key: "p/s1/a", Value: "9223372036854775807"}, {Key: "p/s2/a", Value: "-9223372036854775807"}, {Key: "p/s1/b", Value: "1"},
		}}, KvSumPrefixOut{Reason: `sum "p/": "p/s1/" past 64 bits`}},
		{"over 500 levels the deepest, last by name, are cut", manyIn, manyWant},
	} {
		if got := KvSumPrefix(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvSumKey(t *testing.T) {
	at := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		in   KvSumKeyIn
		want KvSumKeyOut
	}{
		{"absent or deleted is 0", KvSumKeyIn{Path: "c/n"}, KvSumKeyOut{}},
		{"one key", KvSumKeyIn{Path: "c/n", Rows: []KvSumRow{{Value: "10", Time: at, Project: "p1"}}}, KvSumKeyOut{Of: KvSumOf{Total: 10, Counters: 1}}},
		{"every project: the rows are summed", KvSumKeyIn{Path: "c/n", Rows: []KvSumRow{{Value: "3"}, {Value: "4"}}}, KvSumKeyOut{Of: KvSumOf{Total: 7, Counters: 2}}},
		{"a value that is no number is refused, named", KvSumKeyIn{Path: "c/n", Rows: []KvSumRow{{Value: "x", Time: at, Project: "p1"}}},
			KvSumKeyOut{Reason: `get "c/n": value "x" is not a number, written 2026-11-12T10:00:00.000000000Z in project p1`}},
		{"past 64 bits", KvSumKeyIn{Path: "c/n", Rows: []KvSumRow{{Value: "9223372036854775807"}, {Value: "1"}}},
			KvSumKeyOut{Reason: `sum "c/n": past 64 bits`}},
	} {
		if got := KvSumKey(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
