// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// inc and dec (docs/kv-counter.md, part 1): a counter is a note whose value is an integer; an inc writes the new value as a
// new row, counting from 0 when the key is absent or deleted, in the scope the key is written to.
func TestKVIncCountsFromZeroInTheKeysScopeAndKeepsTheHistory(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, "global", map[string]string{"c/only-global": "40"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name    string
		project string
		set     map[string]string
		del     []string
		inc     map[string]int64
		want    map[string]int64
	}{
		{name: "an absent key counts from 0", project: "p", inc: map[string]int64{"c/fail": 1}, want: map[string]int64{"c/fail": 1}},
		{name: "again, by 5", project: "p", inc: map[string]int64{"c/fail": 5}, want: map[string]int64{"c/fail": 6}},
		{name: "dec goes below 0", project: "p", inc: map[string]int64{"c/fail": -10}, want: map[string]int64{"c/fail": -4}},
		{name: "a set value with spaces round an integer is a counter", project: "p", set: map[string]string{"c/sp": " 7 "}},
		{name: "it counts on", project: "p", inc: map[string]int64{"c/sp": 1}, want: map[string]int64{"c/sp": 8}},
		{name: "a deleted key counts from 0", project: "p", del: []string{"c/sp"}},
		{name: "after the delete", project: "p", inc: map[string]int64{"c/sp": 2}, want: map[string]int64{"c/sp": 2}},
		{name: "a project's inc of a key only global holds starts its own from 0", project: "p", inc: map[string]int64{"c/only-global": 1}, want: map[string]int64{"c/only-global": 1}},
		{name: "a global/ key counts the global note", project: "p", inc: map[string]int64{"global/c/only-global": 2}, want: map[string]int64{"global/c/only-global": 42}},
		{name: "inc beside set and del in one write", project: "p", set: map[string]string{"x": "y"}, del: []string{"c/fail"}, inc: map[string]int64{"c/other": 3}, want: map[string]int64{"c/other": 3}},
	} {
		got, err := s.KVWriteOut(ctx, KVPlan{Project: step.project, Set: step.set, Del: step.del, Inc: step.inc})
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if !reflect.DeepEqual(got.Counters, step.want) {
			t.Fatalf("%s: counters %v, want %v", step.name, got.Counters, step.want)
		}
		for k := range step.inc {
			if !slicesHasKey(got.Changed, k) {
				t.Errorf("%s: an inc changes its key, %q not in changed %+v", step.name, k, got.Changed)
			}
		}
	}
	got, _ := s.KVRead(ctx, "p", []string{"c/only-global", "global/c/only-global"}, nil, time.Time{})
	byProject := map[string]string{}
	for _, e := range got {
		byProject[e.Project] = e.Value
	}
	if len(got) != 2 || byProject[GlobalProject] != "42" || byProject[label("p")] != "1" {
		t.Fatalf("the project's own counter and the global one: %+v", got)
	}
	if got, _ := s.KVRead(ctx, "p", []string{"c/fail"}, nil, time.Time{}); len(got) != 0 {
		t.Fatalf("deleted: %v", got)
	}
	var rows int
	if err := s.r.QueryRowContext(ctx, `SELECT count(*) FROM kv WHERE key = 'c/fail'`).Scan(&rows); err != nil || rows != 4 {
		t.Fatalf("each inc is a row of the history (3 incs and a delete): %d %v", rows, err)
	}
}

func slicesHasKey(ch []KVChanged, k string) bool {
	for _, c := range ch {
		if c.Key == k {
			return true
		}
	}
	return false
}

// A refusal writes nothing and names why: a value that is not a number with its time and project, a result past 64 bits,
// a delta of 0, a key both counted and set or deleted, a body or an expiry on a counted key.
func TestKVIncRefusesWholeAndNamesWhy(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"c/word": "abc", "c/max": "9223372036854775807", "c/min": "-9223372036854775808", "c/ok": "1"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		p    KVPlan
		want []string
	}{
		{"not a number", KVPlan{Inc: map[string]int64{"c/word": 1, "c/ok": 1}}, []string{`inc "c/word": value "abc" is not a number, written `, " in project p; nothing written"}},
		{"dec of not a number", KVPlan{Inc: map[string]int64{"c/word": -1}}, []string{`dec "c/word": value "abc" is not a number`}},
		{"past 64 bits up", KVPlan{Inc: map[string]int64{"c/max": 1}}, []string{`inc "c/max"`, "64 bits", "nothing written"}},
		{"past 64 bits down", KVPlan{Inc: map[string]int64{"c/min": -1}}, []string{`dec "c/min"`, "64 bits"}},
		{"a delta of 0", KVPlan{Inc: map[string]int64{"c/ok": 0}}, []string{`"c/ok"`, "0"}},
		{"counted and set", KVPlan{Set: map[string]string{"c/ok": "5"}, Inc: map[string]int64{"c/ok": 1}}, []string{`"c/ok"`}},
		{"counted and deleted", KVPlan{Del: []string{"c/ok"}, Inc: map[string]int64{"c/ok": 1}}, []string{`"c/ok"`}},
		{"a body on a counted key", KVPlan{Inc: map[string]int64{"c/ok": 1}, Body: map[string]string{"c/ok": "text"}}, []string{"body.c/ok"}},
		{"an expiry on a counted key", KVPlan{Inc: map[string]int64{"c/ok": 1}, Expires: map[string]string{"c/ok": "1h"}}, []string{"expires.c/ok"}},
		{"a bad key", KVPlan{Inc: map[string]int64{"a//b": 1}}, []string{`"a//b"`}},
		{"a failed condition first", KVPlan{Inc: map[string]int64{"c/ok": 1}, IfAbsent: []string{"c/ok"}}, []string{"condition not met"}},
	} {
		c.p.Project = "p"
		_, err := s.KVWriteOut(ctx, c.p)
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
	got, _ := s.KVRead(ctx, "p", nil, []string{"c/"}, time.Time{})
	if v := values(got); v["c/ok"] != "1" || v["c/max"] != "9223372036854775807" || v["c/word"] != "abc" {
		t.Fatalf("a refusal writes nothing: %v", v)
	}
}

// Of two Store handles on one file (two connections, as two processes hold), each adding 1 fifty times at once, the key
// ends exactly 100 higher: the read and the insert are one BEGIN IMMEDIATE transaction. Two processes are not run here.
func TestKVIncFromTwoStoresOnOneFileLosesNoStep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "two.db")
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := a
			if i%2 == 1 {
				s = b
			}
			if _, err := s.KVWriteOut(context.Background(), KVPlan{Project: "p", Inc: map[string]int64{"c/n": 1}}); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	got, _ := a.KVRead(context.Background(), "p", []string{"c/n"}, nil, time.Time{})
	if len(got) != 1 || got[0].Value != "100" {
		t.Fatalf("100 incs from two handles: %v", values(got))
	}
}
