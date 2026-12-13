// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func TestNearCut(t *testing.T) {
	note := func(key string, score float64) NearHit { return NearHit{Key: key, Score: score} }
	for _, c := range []struct {
		name string
		in   NearCutIn
		want NearCutOut
	}{
		{"the written note itself is dropped", NearCutIn{Written: "note/a", Cands: []NearHit{note("note/a", 0.9), note("note/b", 0.5)}, Prefixes: []string{"note/"}, Limit: 3, GlobalPrefix: "global/"},
			NearCutOut{Hits: []NearHit{note("note/b", 0.5)}}},
		{"keys outside the prefixes are dropped", NearCutIn{Written: "note/a", Cands: []NearHit{note("state/x", 0.9), note("note/b", 0.5)}, Prefixes: []string{"note/"}, Limit: 3, GlobalPrefix: "global/"},
			NearCutOut{Hits: []NearHit{note("note/b", 0.5)}}},
		{"a global key counts under its bare prefix", NearCutIn{Written: "note/a", Cands: []NearHit{note("global/note/c", 0.7)}, Prefixes: []string{"note/"}, Limit: 3, GlobalPrefix: "global/"},
			NearCutOut{Hits: []NearHit{note("global/note/c", 0.7)}}},
		{"written into the global project: global/<key> is itself, the project's key is another note",
			NearCutIn{Written: "note/a", Global: true, Cands: []NearHit{note("global/note/a", 0.9), note("note/a", 0.8)}, Prefixes: []string{"note/"}, Limit: 3, GlobalPrefix: "global/"},
			NearCutOut{Hits: []NearHit{note("note/a", 0.8)}}},
		{"written under global/ in a project: global/<key> is itself",
			NearCutIn{Written: "global/note/a", Cands: []NearHit{note("global/note/a", 0.9), note("note/a", 0.8)}, Prefixes: []string{"note/"}, Limit: 3, GlobalPrefix: "global/"},
			NearCutOut{Hits: []NearHit{note("note/a", 0.8)}}},
		{"the same bare key in the other scope is another note",
			NearCutIn{Written: "note/a", Cands: []NearHit{note("global/note/a", 0.9)}, Prefixes: []string{"note/"}, Limit: 3, GlobalPrefix: "global/"},
			NearCutOut{Hits: []NearHit{note("global/note/a", 0.9)}}},
		{"best first, a tie by key", NearCutIn{Written: "x/w", Cands: []NearHit{note("note/b", 0.5), note("note/a", 0.5), note("note/c", 0.9)}, Prefixes: []string{"note/"}, Limit: 5, GlobalPrefix: "global/"},
			NearCutOut{Hits: []NearHit{note("note/c", 0.9), note("note/a", 0.5), note("note/b", 0.5)}}},
		{"cut to the limit", NearCutIn{Written: "x/w", Cands: []NearHit{note("note/b", 0.5), note("note/a", 0.5), note("note/c", 0.9)}, Prefixes: []string{"note/"}, Limit: 2, GlobalPrefix: "global/"},
			NearCutOut{Hits: []NearHit{note("note/c", 0.9), note("note/a", 0.5)}}},
		{"no candidates keeps none", NearCutIn{Written: "note/a", Prefixes: []string{"note/"}, Limit: 3, GlobalPrefix: "global/"}, NearCutOut{}},
		{"no prefixes keeps none", NearCutIn{Written: "note/a", Cands: []NearHit{note("note/b", 0.5)}, Limit: 3, GlobalPrefix: "global/"}, NearCutOut{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := NearCut(c.in); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}

func TestWhy(t *testing.T) {
	for _, c := range []struct {
		name string
		in   WhyIn
		want WhyOut
	}{
		{"time ran out", WhyIn{Err: context.DeadlineExceeded}, WhyOut{Text: "by meaning: no answer within its share of the bound"}},
		{"time ran out, wrapped", WhyIn{Err: fmt.Errorf("embed call: %w", context.DeadlineExceeded)}, WhyOut{Text: "by meaning: no answer within its share of the bound"}},
		{"another failure is said by its error", WhyIn{Err: errors.New("boom")}, WhyOut{Text: "embed: boom"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Why(c.in); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}
