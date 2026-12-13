package store

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestNewProjectWarning(t *testing.T) {
	const want = "new project my-fleet: no alias, key or path knew it; created as this caller's own (chatlog project ls)"
	cases := []struct {
		name string
		in   newProjectIn
		want string
	}{
		{"an own word nothing knew, a note lands there", newProjectIn{Name: classifyProject("my-fleet"), Lands: true}, want},
		{"the same word once a note is there", newProjectIn{Name: classifyProject("my-fleet"), KnownBefore: true, Lands: true}, ""},
		{"an alias (its key is known)", newProjectIn{Name: classifyProject("chatlog"), KnownBefore: true, Lands: true}, ""},
		{"a new repository's root-commit key", newProjectIn{Name: classifyProject("0f178bac102e51d99f89cc135d5e2d3c9a58dd7e"), Lands: true}, ""},
		{"a path: key", newProjectIn{Name: classifyProject("path:/home/u/scratch"), Lands: true}, ""},
		{"a short sha spelled own", newProjectIn{Name: classifyProject("526abcd"), Lands: true}, ""},
		{"a path", newProjectIn{Name: classifyProject("work/sub"), Lands: true}, ""},
		{"a write of global/ keys only", newProjectIn{Name: classifyProject("my-fleet")}, ""},
	}
	for _, c := range cases {
		if got := newProjectWarning(c.in).Warning; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestKVWriteWarnsOnceWhenItCreatesTheCallersOwnProject(t *testing.T) {
	s := open(t)
	write := func(ctx context.Context, p KVPlan) []string {
		t.Helper()
		out, err := s.KVWriteOut(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return out.Warnings
	}
	newp := func(name string) []string {
		return []string{newProjectWarning(newProjectIn{Name: classifyProject(name), Lands: true}).Warning}
	}
	ctx := context.Background()
	if got := write(WithOwn(ctx, "q-fleet"), KVPlan{Project: "q-fleet", Set: map[string]string{"global/tool/x": "shared"}}); len(got) != 0 {
		t.Fatalf("a write of global/ keys only creates no project: %q", got)
	}
	if got := write(WithOwn(ctx, "q-fleet"), KVPlan{Project: "q-fleet", Set: map[string]string{"now/a": "1"}}); !slices.Equal(got, newp("q-fleet")) {
		t.Fatalf("the first note of an own word nothing knew: got %q, want %q", got, newp("q-fleet"))
	}
	if got := write(WithOwn(ctx, "q-fleet"), KVPlan{Project: "q-fleet", Set: map[string]string{"now/b": "2"}}); len(got) != 0 {
		t.Fatalf("the project exists now: %q", got)
	}
	if got := write(WithOwn(ctx, "r-fleet"), KVPlan{Project: "r-fleet", Inc: map[string]int64{"counter/n": 1}}); !slices.Equal(got, newp("r-fleet")) {
		t.Fatalf("an inc creates the project too: got %q, want %q", got, newp("r-fleet"))
	}
	const sha = "0f178bac102e51d99f89cc135d5e2d3c9a58dd7e"
	if got := write(WithOwn(ctx, sha), KVPlan{Project: sha, Set: map[string]string{"now/a": "1"}}); len(got) != 0 {
		t.Fatalf("a new repository's first write is no typo: %q", got)
	}
	got, err := s.KVRead(WithOwn(ctx, "q-fleet"), "q-fleet", []string{"now/a"}, nil, time.Time{})
	if err != nil || len(got) != 1 || got[0].Value != "1" {
		t.Fatalf("the write still happens: %+v %v", got, err)
	}
}

// Writers that all make the first note of one new word at once: the check runs after the write's IMMEDIATE transaction
// began, so the writers take turns and exactly one of them is the write that creates the project.
func TestKVWriteNewProjectWarnsOnceUnderConcurrentFirstWrites(t *testing.T) {
	s := open(t)
	ctx := WithOwn(context.Background(), "c-fleet")
	const n = 8
	warns, errs := make([][]string, n), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			out, err := s.KVWriteOut(ctx, KVPlan{Project: "c-fleet", Set: map[string]string{fmt.Sprintf("now/%d", i): "1"}})
			warns[i], errs[i] = out.Warnings, err
		})
	}
	wg.Wait()
	var all []string
	for i := range n {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		all = append(all, warns[i]...)
	}
	if len(all) != 1 {
		t.Fatalf("%d first writes at once: want exactly one new-project warning, got %q", n, all)
	}
}

// A word the store knows only through an alias's key or only through an exchange is a project already: its first note
// is no typo. A first write that only deletes still lands a row there, so it creates the project and warns.
func TestKVWriteNewProjectKnownByAliasOrExchangeAndDelOnly(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if _, err := s.w.ExecContext(ctx, `INSERT INTO project_alias(alias, key) VALUES('al-name', 'a-word')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.w.ExecContext(ctx, `INSERT INTO exchanges(uuid, session, agent, seq, source, time, end_time, cwd, project, pkey, prio, closed, cut_bytes, over_limit, text_len, sha, updated_at, words, answer, embed_text, text)
		VALUES('u1', 's', '', 0, 'f', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z', '/u/e', 'e-word', 'e-word', 0, 1, 0, 0, 5, 'sha', '2026-11-01T10:00:00Z', 'w', 'a', 'e', 'x')`); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"a-word", "e-word"} {
		out, err := s.KVWriteOut(WithOwn(ctx, w), KVPlan{Project: w, Set: map[string]string{"now/a": "1"}})
		if err != nil || len(out.Warnings) != 0 {
			t.Fatalf("%s is known already: %q %v", w, out.Warnings, err)
		}
	}
	want := []string{newProjectWarning(newProjectIn{Name: classifyProject("d-word"), Lands: true}).Warning}
	for i, want := range [][]string{want, nil} {
		out, err := s.KVWriteOut(WithOwn(ctx, "d-word"), KVPlan{Project: "d-word", Del: []string{"now/x"}})
		if err != nil || !slices.Equal(out.Warnings, want) {
			t.Fatalf("del-only write %d into a new word: got %q %v, want %q", i+1, out.Warnings, err, want)
		}
	}
}
