// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package know

import (
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/playbook"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

func kvs(pairs ...string) []store.KV {
	var out []store.KV
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, store.KV{Key: pairs[i], Value: pairs[i+1]})
	}
	return out
}

func hit(key string, score float32, stale bool) search.KVHit {
	return search.KVHit{KV: store.KV{Key: key, Value: "v", Stale: stale, Age: "13h"}, Score: score}
}

// The example notes are the documented examples: they must read, and do what their text says, laid out under the
// default roles.
func TestStarterNotesWork(t *testing.T) {
	var all []store.KV
	roles := system.Roles{}
	for _, n := range playbook.Examples(roles) {
		all = append(all, store.KV{Key: n.Key, Value: n.Value})
	}
	s := starterShelves(t, all)
	sigs, bad := s.ParseSigs(all)
	words, badW := s.ParseWords(all)
	rules, badR := s.ParseRules(all)
	if len(bad)+len(badW)+len(badR) != 0 || len(sigs) != 1 || len(words) != 1 || len(rules.User) != 1 {
		t.Fatalf("bad %v %v %v; %d %d %d", bad, badW, badR, len(sigs), len(words), len(rules.User))
	}
	if !strings.HasPrefix(s.Notes(all), s.Prompt()+"01: EXAMPLE") {
		t.Errorf("the always-on example: %q", s.Notes(all))
	}
	for _, cmd := range []string{"git push --force origin main", "git push -f", "rm -rf /tmp/x", "psql -c 'DROP TABLE users'"} {
		if got := MatchSigs(sigs, "Bash", cmd); !slices.Equal(got, []string{"ask-first"}) {
			t.Errorf("%q: %v", cmd, got)
		}
	}
	for _, cmd := range []string{"git push origin main", "ls -rf", "git status"} {
		if got := MatchSigs(sigs, "Bash", cmd); got != nil {
			t.Errorf("%q: %v", cmd, got)
		}
	}
	if got := MatchWords(words, "can I force-push this branch?"); !slices.Equal(got, []string{"ask-first"}) {
		t.Errorf("%v", got)
	}
	turn := Turn{Prompt: "please read the whole file and tell me what it does", Uses: []Use{bash("cat internal/a.go | head")}}
	if got := s.Audit(turn, rules); len(got) != 1 || !strings.Contains(got[0], "read through the shell") {
		t.Errorf("%v", got)
	}
	if got := s.Audit(Turn{Prompt: turn.Prompt, Uses: []Use{bash("filetool read internal/a.go")}}, rules); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

// starterShelves reads the shelves the starter notes are laid out under (a situation's sig/ key, the prompt/ key), so
// the test holds whatever prefixes the seed uses.
func starterShelves(t *testing.T, all []store.KV) Shelves {
	t.Helper()
	var sit, hooks string
	for _, e := range all {
		if before, _, ok := strings.Cut(e.Key, "/sig/"); ok {
			sit = before[:strings.LastIndex(before, "/")+1]
		}
		if before, _, ok := strings.Cut(e.Key, "prompt/"); ok {
			hooks = before
		}
	}
	return Shelves{roles(t, "situations", sit, "hooks", hooks)}
}
