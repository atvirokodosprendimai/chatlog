// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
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
	if got, _ := s.KVFind(ctx, KVFindIn{Project: "p", Query: "quokka", WithDeleted: true}); len(got) != 2 {
		t.Fatalf("with deleted: %v", keys(got))
	}
	if got, _ := s.KVFind(ctx, KVFindIn{Project: "p", Query: "quokka", Prefix: "now/"}); len(got) != 0 {
		t.Fatalf("prefix: %v", keys(got))
	}
	if got, _ := s.KVFind(ctx, KVFindIn{Project: "p", Query: "deploy"}); len(got) != 1 || got[0].Key != "fact/deploy" { // the key's words count
		t.Fatalf("by key: %v", keys(got))
	}
	if got, err := s.KVFind(ctx, KVFindIn{Project: "p", Query: "!!"}); err != nil || len(got) != 0 {
		t.Fatalf("no words: %v %v", got, err)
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
	db, err := sql.Open("sqlite", "file:"+path)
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
