// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package channel

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/knowpush"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The writer's line and the reader's struct are two types joined by JSON: a knowledge event the server's FileNotifier
// appends is the line Translate sends, with its scopes.
func TestAKnowledgeEventOnTheFileIsTheLineTranslateSends(t *testing.T) {
	path := filepath.Join(t.TempDir(), kvq.EventsFile)
	roles := madeRoles(map[string]string{"knowledge": "memo/", "scope": "zone/", "scope_edge": "within"})
	n := knowpush.Note{Key: "memo/x", Global: true, Head: "head",
		Out: []store.Edge{{P: "within", O: "zone/garden"}}}
	c := knowpush.Classify(roles, n)
	if err := (&kvq.FileNotifier{Path: path}).Notify(knowpush.Event(n, c, time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC))); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	line := bytes.TrimSuffix(b, []byte("\n"))
	got := Translate(TranslateIn{Line: line, Filter: Filter{Knowledge: true, Follows: []string{"zone/garden"}, Roles: roles}})
	if !got.Send || got.Note.Content != "knowledge: memo/x - head" || got.Note.Meta["kind"] != "memo" || got.Note.Meta["key"] != "memo/x" {
		t.Fatalf("a follower: %+v from %s", got, line)
	}
	if got := Translate(TranslateIn{Line: line, Filter: Filter{Knowledge: true, Roles: roles}}); got.Send {
		t.Fatalf("not a follower: sent %+v", got)
	}
}
