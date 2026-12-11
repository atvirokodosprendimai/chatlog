// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/sqldb"
)

func keys(f []KVFound) []string {
	out := make([]string, len(f))
	for i, e := range f {
		out[i] = e.Key
	}
	return out
}

func TestKVFindFindsANoteByARareWordAtItsLastValueInScope(t *testing.T) {
	ctx, s := context.Background(), open(t)
	if _, err := s.KVWrite(ctx, "p", map[string]string{"fact/deploy": "deploys go through the quokka gate", "fact/old": "the quokka was here",
		"now/x": "unrelated", "fact/gone": "quokka soon deleted"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "p", map[string]string{"fact/old": "replaced, no animal now"}, []string{"fact/gone"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "q", map[string]string{"fact/other": "another project's quokka"}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "Quokka?"})
	if err != nil || len(got) != 1 || got[0].Key != "fact/deploy" || got[0].Value != "deploys go through the quokka gate" || got[0].Score <= 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "quokka", WithDeleted: true}); err != nil || len(got) != 2 {
		t.Fatalf("with deleted: %v %v", keys(got), err)
	}
	if got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "quokka", Prefix: "now/"}); err != nil || len(got) != 0 {
		t.Fatalf("prefix: %v %v", keys(got), err)
	}
	if got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "deploy"}); err != nil || len(got) != 1 || got[0].Key != "fact/deploy" { // the key's words count
		t.Fatalf("by key: %v %v", keys(got), err)
	}
	if got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "!!"}); err != nil || len(got) != 0 {
		t.Fatalf("no words: %v %v", got, err)
	}
}

func TestKVFindCountsAKeyOnceAndStopsAtTheLimit(t *testing.T) {
	ctx, s := context.Background(), open(t)
	for i := range 100 { // one key, a hundred values, each with the word: only its last value is a hit
		if _, err := s.KVWrite(ctx, "p", map[string]string{"fact/many": fmt.Sprintf("quokka version %d", i)}, nil); err != nil {
			t.Fatal(err)
		}
	}
	set := map[string]string{}
	for i := range 12 {
		set[fmt.Sprintf("fact/k%02d", i)] = "a quokka note"
	}
	if _, err := s.KVWrite(ctx, "p", set, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "quokka", Limit: 20})
	many := 0
	for _, e := range got {
		if e.Key == "fact/many" {
			many++
			if e.Value != "quokka version 99" {
				t.Fatalf("not the last value: %q", e.Value)
			}
		}
	}
	if err != nil || len(got) != 13 || many != 1 {
		t.Fatalf("%v %v", keys(got), err)
	}
	if got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "quokka", Limit: 5}); err != nil || len(got) != 5 {
		t.Fatalf("limit: %v %v", keys(got), err)
	}
	if got, err := s.KVFind(ctx, KVFindIn{Project: "fresh", Query: "quokka"}); err != nil || len(got) != 0 { // another project's notes
		t.Fatalf("scope: %v %v", keys(got), err)
	}
}

func TestKVFindIndexesTheNotesOfAFileFromBeforeTheIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	ctx := context.Background()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.KVWrite(ctx, "p", map[string]string{"fact/a": "the wombat rule"}, nil); err != nil {
		t.Fatal(err)
	}
	s.Close()
	db, err := sqldb.Open(sqldb.OpenIn{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TRIGGER kv_fts_ai; DROP TRIGGER kv_fts_ad; DROP TABLE kv_fts`); err != nil { // the file as an older chatlog left it
		t.Fatal(err)
	}
	db.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "wombat"}); err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}
