package store

import (
	"slices"
	"testing"
	"time"
)

func TestShadowWarnings(t *testing.T) {
	const want = "tool/x: shadows global/tool/x (live global value); write global/tool/x to change the shared note, or keep this as a project override"
	cases := []struct {
		name string
		key  shadowKey
		want []string
	}{
		{"a new project key over a live global one", shadowKey{Key: "tool/x", Stored: "tool/x", Project: true, GlobalLive: true}, []string{want}},
		{"a global/ write", shadowKey{Key: "global/tool/x", Stored: "tool/x", GlobalLive: true}, nil},
		{"a project key with no global one", shadowKey{Key: "tool/x", Stored: "tool/x", Project: true}, nil},
		{"the project already had its own live value", shadowKey{Key: "tool/x", Stored: "tool/x", Project: true, OwnLive: true, GlobalLive: true}, nil},
		{"the global value was deleted", shadowKey{Key: "tool/x", Stored: "tool/x", Project: true, GlobalLive: false}, nil},
	}
	for _, c := range cases {
		if got := shadowWarnings(shadowIn{Keys: []shadowKey{c.key}}).Warnings; !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestKVWriteShadowWarnsOnceWhenAProjectKeyHidesALiveGlobalOne(t *testing.T) {
	ctx, s := testCtx, open(t)
	write := func(p KVPlan) []string {
		t.Helper()
		out, err := s.KVWriteOut(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return out.Warnings
	}
	write(KVPlan{Project: "p", Set: map[string]string{"global/tool/x": "shared", "global/tool/gone": "old", "seed": "x"}}) // seed: "p" exists before the write under test
	write(KVPlan{Project: "p", Del: []string{"global/tool/gone"}})
	const want = "tool/x: shadows global/tool/x (live global value); write global/tool/x to change the shared note, or keep this as a project override"
	if got := write(KVPlan{Project: "p", Set: map[string]string{"tool/x": "mine", "tool/gone": "mine", "tool/new": "mine"}}); !slices.Equal(got, []string{want}) {
		t.Fatalf("a new override of a live global note: got %q, want %q", got, []string{want})
	}
	if got := write(KVPlan{Project: "p", Set: map[string]string{"tool/x": "mine again"}}); len(got) != 0 {
		t.Fatalf("an override the project already holds is not warned again: %q", got)
	}
	if got := write(KVPlan{Project: "p", Set: map[string]string{"global/tool/x": "shared 2"}}); len(got) != 0 {
		t.Fatalf("a global/ write shadows nothing: %q", got)
	}
	if got := write(KVPlan{Project: "p", Set: map[string]string{"global/tool/y": "shared"}}); len(got) != 0 {
		t.Fatalf("a new global note: %q", got)
	}
	if got := write(KVPlan{Project: GlobalProject, Set: map[string]string{"tool/y": "shared 2"}}); len(got) != 0 {
		t.Fatalf("a write in project global is global itself: %q", got)
	}
	got, err := s.KVRead(ctx, "p", []string{"tool/x"}, nil, time.Time{})
	if err != nil || len(got) != 1 || got[0].Value != "mine again" {
		t.Fatalf("the write still happens and the project's own wins: %+v %v", got, err)
	}
}
