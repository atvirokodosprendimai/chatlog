// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/knowpush"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// knowledgeServer is a server on a socket whose events go to a Recorder, and its client.
func knowledgeServer(t *testing.T) (*Client, *kvq.Recorder) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rec := &kvq.Recorder{}
	sock := filepath.Join(testenv.SockDir(t), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: Serve(ServeIn{Svc: &search.Service{Store: st}, Notify: rec})}
	go hs.Serve(ln) // ends with Close below; its ErrServerClosed is the expected end
	t.Cleanup(func() { hs.Close() })
	return NewClient(sock), rec
}

// keysOf is each recorded knowledge event as "key kind islands".
func keysOf(evs []kvq.Event) []string {
	var out []string
	for _, e := range evs {
		if e.Prefix != knowpush.Prefix || e.Project != store.GlobalProject {
			continue
		}
		s := e.Key + " " + e.Kind
		for _, i := range e.Islands {
			s += " " + i
		}
		out = append(out, s)
	}
	return out
}

// Each step is one call; the events it adds are the knowledge lines the sessions would get.
func TestKVWriteAndLinkPushNewGlobalKnowledgeOnce(t *testing.T) {
	ctx := context.Background()
	c, rec := knowledgeServer(t)
	seen := 0
	step := func(name string, call func() error, want ...string) {
		t.Helper()
		if err := call(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		all := rec.Events()
		got := keysOf(all[seen:])
		seen = len(all)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: events %q, want %q", name, got, want)
		}
	}
	write := func(set map[string]string) func() error {
		return func() error { _, err := c.KVWrite(ctx, KVWriteRequest{Project: "p", Set: set}); return err }
	}
	link := func(ls ...store.Link) func() error {
		return func() error { _, err := c.KVLink(ctx, KVLinkRequest{Project: "p", Add: ls}); return err }
	}
	step("a global rule: sent", write(map[string]string{"global/rule/r1": "R1 head"}), "rule/r1 rule")
	if evs := rec.Events(); len(evs) == 0 || evs[0].Item != "knowledge: rule/r1 - R1 head" {
		t.Fatalf("the line: %+v", evs)
	}
	step("the same value rewritten: not sent twice", write(map[string]string{"global/rule/r1": "R1 head"}))
	step("a new value: sent again", write(map[string]string{"global/rule/r1": "R1 changed"}), "rule/r1 rule")
	step("a project note: not sent", write(map[string]string{"rule/p1": "project rule", "lesson/p2": "x"}))
	step("a global note that is no knowledge: not sent", write(map[string]string{"global/now/x": "state", "global/lib/fix": "the fix"}))
	// a tool note reaches a session when it calls the tool (pretool rag), never on the channel; the rule in the same
	// write proves the write still sends what is knowledge
	step("a global tool note: not sent, a rule in the same write is", write(map[string]string{
		"global/tool/mrw": "mrw v2: read before write", "global/rule/r2": "R2 head"}), "rule/r2 rule")
	step("a global tool note changed: not sent", write(map[string]string{"global/tool/mrw": "mrw v3"}))
	step("a project's tool note: not sent", write(map[string]string{"tool/mrw": "project mrw"}))
	step("a known solved_by a tool note: only the problem is sent", func() error {
		if err := write(map[string]string{"global/known/k3": "gap K3"})(); err != nil {
			return err
		}
		return link(store.Link{S: "global/known/k3", P: "solved_by", O: "tool/mrw"})()
	}, "known/k3 known")
	step("a global known without a solution: not sent", write(map[string]string{"global/known/k1": "gap K1"}))
	step("its solved_by: the problem and its solution are sent", link(store.Link{S: "global/known/k1", P: "solved_by", O: "lib/fix"}),
		"known/k1 known", "lib/fix solution")
	step("the same link again: not sent", link(store.Link{S: "global/known/k1", P: "solved_by", O: "lib/fix"}))
	step("the link deleted and added again: sent again", func() error {
		if _, err := c.KVLink(ctx, KVLinkRequest{Project: "p", Del: []store.Link{{S: "global/known/k1", P: "solved_by", O: "lib/fix"}}}); err != nil {
			return err
		}
		return link(store.Link{S: "global/known/k1", P: "solved_by", O: "lib/fix"})()
	}, "known/k1 known", "lib/fix solution")
	step("a rule given a solution: only the solution, the rule was sent when written",
		link(store.Link{S: "global/rule/r1", P: "solved_by", O: "global/lib/fix2"}))
	step("its solution written after: sent as a solution", write(map[string]string{"global/lib/fix2": "fix two"}), "lib/fix2 solution")
	step("a project's solved_by: not sent, though a global note of that name exists", func() error {
		if err := write(map[string]string{"known/pk": "project gap", "global/known/pk": "global gap", "global/lib/pfix": "p fix"})(); err != nil {
			return err
		}
		return link(store.Link{S: "known/pk", P: "solved_by", O: "lib/pfix"})()
	})
	step("an island's rule names its island", func() error {
		if err := write(map[string]string{"global/rule/i1": "island rule"})(); err != nil {
			return err
		}
		seen = len(rec.Events()) // the first write is sent before the island is known: to every session
		if err := link(store.Link{S: "global/rule/i1", P: "applies_to", O: "island/island_a"})(); err != nil {
			return err
		}
		return write(map[string]string{"global/rule/i1": "island rule, sharper"})()
	}, "rule/i1 rule island_a")
}
