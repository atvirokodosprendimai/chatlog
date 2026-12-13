// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// nearServer writes notes into project p and gives every note its vector (countModels: one direction for all, so every
// note is nearest at cosine 1); a note written later has none until the server's next interval, as in a real server.
// The roles watch rule/ and known/ (system/knowledge); the switch is hook/rel under the default hooks prefix.
func nearServer(t *testing.T, notes map[string]string) (*httptest.Server, *search.Service) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.KVWrite(ctx, store.GlobalProject, map[string]string{"system/knowledge": "rule/ known/"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(ctx, "p", notes, nil); err != nil {
		t.Fatal(err)
	}
	vec, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.KVPending(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pending {
		if err := vec.Add(ctx, p.ID, []float32{1, 0}); err != nil {
			t.Fatal(err)
		}
	}
	svc := &search.Service{Store: st, KVVec: vec, Models: &countModels{}}
	srv := httptest.NewServer(Serve(ServeIn{Svc: svc}))
	t.Cleanup(srv.Close)
	return srv, svc
}

func nearNotes(on string) map[string]string {
	n := map[string]string{"rule/a": "deploy by hand", "now/x": "deploy now"}
	if on != "" {
		n["hook/rel"] = on
	}
	return n
}

func writeNear(t *testing.T, srv *httptest.Server, body string, written int) (KVWriteResponse, string) {
	t.Helper()
	code, raw := post(t, srv, "/kv/write", body)
	var resp KVWriteResponse
	if err := json.Unmarshal([]byte(raw), &resp); code != 200 || err != nil || resp.Written != written {
		t.Fatalf("the write is committed as before: %d %v %s", code, err, raw)
	}
	return resp, raw
}

const writeB = `{"project":"p","set":{"rule/b":"deploy by ci"}}`

// a watched key written next to an existing one: the answer names its nearest notes on the shelves, never a now/ note.
func TestKVWriteNearNamesTheNearestNotes(t *testing.T) {
	srv, _ := nearServer(t, nearNotes("on"))
	resp, raw := writeNear(t, srv, writeB, 1)
	if want := []string{"rule/b near: rule/a - link what applies"}; !slices.Equal(resp.Near, want) {
		t.Fatalf("near %q, want %q (%s)", resp.Near, want, raw)
	}
}

// hook/rel absent or off, a key off the shelves: nothing is looked up and the answer is as before; a word that is
// neither on nor off: one line naming the note and its forms.
func TestKVWriteNearOff(t *testing.T) {
	for _, c := range []struct{ name, on, body, line string }{
		{"absent", "", writeB, ""},
		{"off", "off", writeB, ""},
		{"now key", "on", `{"project":"p","set":{"now/y":"busy"}}`, ""},
		{"maybe", "maybe", writeB, "hook/rel (on or off)"},
	} {
		srv, svc := nearServer(t, nearNotes(c.on))
		models := svc.Models.(*countModels)
		resp, raw := writeNear(t, srv, c.body, 1)
		if models.embeds != 0 {
			t.Fatalf("%s: the embedder was asked %d times", c.name, models.embeds)
		}
		if c.line == "" && strings.Contains(raw, `"near"`) {
			t.Fatalf("%s: no near field expected: %s", c.name, raw)
		}
		if c.line != "" && (len(resp.Near) != 1 || !strings.Contains(resp.Near[0], c.line)) {
			t.Fatalf("%s: one line naming %s: %s", c.name, c.line, raw)
		}
	}
}

// more watched keys than a write looks up: the first three by key, the rest named in one line; a key with no note near
// it says so; notes written in the same write have no vector yet, so they are found by words or not at all.
func TestKVWriteNearCapAndNone(t *testing.T) {
	srv, _ := nearServer(t, nearNotes("on"))
	resp, raw := writeNear(t, srv, `{"project":"p","set":{"rule/b":"x","rule/c":"x","rule/d":"x","rule/e":"x","rule/f":"x"}}`, 5)
	if last := resp.Near[len(resp.Near)-1]; last != "near: not looked up (at most 3 keys a write): rule/e rule/f" {
		t.Fatalf("last line %q (%s)", last, raw)
	}
	if !strings.HasPrefix(resp.Near[0], "rule/b near: rule/a") || slices.ContainsFunc(resp.Near, func(l string) bool { return strings.HasPrefix(l, "rule/e") }) {
		t.Fatalf("lines %q", resp.Near)
	}

	alone, _ := nearServer(t, map[string]string{"hook/rel": "on", "now/x": "deploy now"})
	resp, raw = writeNear(t, alone, `{"project":"p","set":{"known/q":"zebra quartz"}}`, 1)
	if want := "known/q near: none under rule/ known/"; len(resp.Near) == 0 || resp.Near[0] != want {
		t.Fatalf("no near note: %q, want %q first (%s)", resp.Near, want, raw)
	}
}

type downModels struct{}

func (downModels) Embed(context.Context, []string) ([][]float32, error) {
	return nil, errors.New("embedder down")
}
func (downModels) Rerank(context.Context, string, []string) ([]float32, error) {
	return nil, errors.New("reranker down")
}

// the embedder down: the nearest are found by words and a line says so, with the cause.
func TestKVWriteNearByWordsWhenTheEmbedderIsDown(t *testing.T) {
	srv, svc := nearServer(t, nearNotes("on"))
	svc.Models = downModels{}
	resp, raw := writeNear(t, srv, writeB, 1)
	want := []string{"rule/b near: rule/a - link what applies", "near: by words, embed: embedder down"}
	if !slices.Equal(resp.Near, want) {
		t.Fatalf("near %q, want %q (%s)", resp.Near, want, raw)
	}
}

// The switch note lives under the hooks role: with a made-up hooks prefix its rel note turns the lookup on and the
// default key does nothing; with no role note the default key turns it on.
func TestKVWriteNearSwitchFollowsTheHooksRole(t *testing.T) {
	near := []string{"rule/b near: rule/a - link what applies"}
	for _, c := range []struct {
		name  string
		notes map[string]string
		want  []string
	}{
		{"default hooks prefix", map[string]string{"rule/a": "deploy by hand", "hook/rel": "on"}, near},
		{"moved: its rel note on", map[string]string{"rule/a": "deploy by hand", "global/system/hooks": "zone/", "zone/rel": "on"}, near},
		{"moved: the default key is not read", map[string]string{"rule/a": "deploy by hand", "global/system/hooks": "zone/", "hook/rel": "on"}, nil},
		{"moved: a bad word names the moved note", map[string]string{"rule/a": "deploy by hand", "global/system/hooks": "zone/", "zone/rel": "maybe"}, []string{"near: off, zone/rel (on or off) does not read"}},
	} {
		srv, _ := nearServer(t, c.notes)
		resp, raw := writeNear(t, srv, writeB, 1)
		if !slices.Equal(resp.Near, c.want) {
			t.Errorf("%s: near %q, want %q (%s)", c.name, resp.Near, c.want, raw)
		}
	}
}
