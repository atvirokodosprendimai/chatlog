// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Sums (docs/kv-counter.md, part 2): a path ending in "/" is a prefix, summed over the keys a read of it returns (the
// project's own over global) with a sum per folder below it; any other path is one key.
func TestKVSumOfAKeyAndOfAPrefixAsATree(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, "global", map[string]string{"counter/fail/s1/a": "100", "counter/fail/s3/x": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "p", map[string]string{"counter/fail/s1/a": "2", "counter/fail/s1/b": " 3 ", "counter/fail/s2/a": "4", "counter/fail/note": "abc", "counter/gone": "9"}, nil); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	if _, err := s.KVWriteOut(ctx, KVPlan{Project: "p", Inc: map[string]int64{"counter/fail/s2/a": 6}, Del: []string{"counter/gone"}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		path string
		at   time.Time
		want KVSumOf
	}{
		{"a prefix: the project's own over global, a word skipped, a level per folder", "counter/fail/", time.Time{},
			KVSumOf{Total: 16, Counters: 4, Skipped: 1, Levels: map[string]int64{"counter/fail/": 16, "counter/fail/s1/": 5, "counter/fail/s2/": 10, "counter/fail/s3/": 1}}},
		{"a folder", "counter/fail/s1/", time.Time{}, KVSumOf{Total: 5, Counters: 2, Levels: map[string]int64{"counter/fail/s1/": 5}}},
		{"the global notes only", "global/counter/fail/", time.Time{},
			KVSumOf{Total: 101, Counters: 2, Levels: map[string]int64{"global/counter/fail/": 101, "global/counter/fail/s1/": 100, "global/counter/fail/s3/": 1}}},
		{"a prefix with nothing under it", "empty/", time.Time{}, KVSumOf{Levels: map[string]int64{"empty/": 0}}},
		{"one key", "counter/fail/s2/a", time.Time{}, KVSumOf{Total: 10, Counters: 1}},
		{"an absent key is 0", "counter/none", time.Time{}, KVSumOf{}},
		{"a deleted key is 0", "counter/gone", time.Time{}, KVSumOf{}},
		{"at: as they stood then", "counter/fail/s2/", before, KVSumOf{Total: 4, Counters: 1, Levels: map[string]int64{"counter/fail/s2/": 4}}},
	} {
		got, err := s.KVSum(ctx, KVSumIn{Project: "p", Paths: []string{c.path}, At: c.at})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !reflect.DeepEqual(got.Sums[c.path], c.want) || len(got.Sums) != 1 {
			t.Errorf("%s: %+v, want %+v", c.name, got.Sums, c.want)
		}
	}
	got, err := s.KVSum(ctx, KVSumIn{Project: "p", Paths: []string{"counter/fail/s1/", "counter/fail/s1/a"}})
	if err != nil || got.Sums["counter/fail/s1/"].Total != 5 || got.Sums["counter/fail/s1/a"].Total != 2 {
		t.Fatalf("several paths in one call: %+v %v", got, err)
	}
}

func TestKVSumRefusesAndNamesWhy(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"c/word": "abc", "big/a": "9223372036854775807", "big/b": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		paths []string
		want  []string
	}{
		{"no path", nil, []string{"path"}},
		{"a key that is not a number", []string{"c/word"}, []string{`"c/word"`, `"abc"`, "not a number"}},
		{"a sum past 64 bits", []string{"big/"}, []string{`"big/"`, "64 bits"}},
	} {
		_, err := s.KVSum(ctx, KVSumIn{Project: "p", Paths: c.paths})
		if !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: the refusal says %q: %v", c.name, w, err)
			}
		}
	}
}

// At most 500 levels per prefix, the deepest cut first; the total still counts every key.
func TestKVSumCutsTheDeepestLevelsPast500(t *testing.T) {
	ctx, s := context.Background(), open(t)
	set := map[string]string{"lv/f000/d/x": "1", "lv/f001/d/x": "1"}
	for i := range 499 {
		set[fmt.Sprintf("lv/f%03d/x", i)] = "1"
	}
	if _, err := s.KVWrite(ctx, "p", set, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.KVSum(ctx, KVSumIn{Project: "p", Paths: []string{"lv/"}})
	if err != nil {
		t.Fatal(err)
	}
	of := got.Sums["lv/"]
	if of.Total != 501 || of.Counters != 501 || len(of.Levels) != 500 || of.LevelsCut != 2 || of.Levels["lv/"] != 501 || of.Levels["lv/f000/"] != 2 {
		t.Fatalf("total %d counters %d levels %d cut %d top %d f000 %d", of.Total, of.Counters, len(of.Levels), of.LevelsCut, of.Levels["lv/"], of.Levels["lv/f000/"])
	}
	if _, ok := of.Levels["lv/f000/d/"]; ok {
		t.Fatal("the deepest level is cut first")
	}
}
