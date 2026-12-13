package store

import (
	"context"
	"slices"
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
