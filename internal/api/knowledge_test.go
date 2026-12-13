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

// keysOf is each recorded knowledge event as "key kind scopes".
func keysOf(evs []kvq.Event) []string {
	var out []string
	for _, e := range evs {
		if e.Prefix != knowpush.Prefix || e.Project != store.GlobalProject {
			continue
		}
		s := e.Key + " " + e.Kind
		for _, i := range e.Scopes {
			s += " " + i
		}
		out = append(out, s)
	}
	return out
}

// Each step is one call; the events it adds are the knowledge lines the sessions would get. The roles are made-up
// notes under global/system/, written by the first steps; before them no note is knowledge.
func TestKVWriteAndLinkPushNewGlobalKnowledgeOnce(t *testing.T) {
	ctx := context.Background()
	c, rec := knowledgeServer(t)
	c.Own = "p" // the made-up project p is the caller's own: its first write is born there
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
	step("no roles: no note is knowledge", write(map[string]string{"global/guide/g0": "G0 head"}))
	step("the roles written: not sent themselves", write(map[string]string{
		"global/system/knowledge": "guide/ gap/", "global/system/knowledge_solved": "gap/",
		"global/system/tools": "kit/", "global/system/scope": "zone/"}))
	step("a global guide: sent", write(map[string]string{"global/guide/r1": "R1 head"}), "guide/r1 guide")
	if evs := rec.Events(); len(evs) == 0 || evs[0].Item != "knowledge: guide/r1 - R1 head" {
		t.Fatalf("the line: %+v", evs)
	}
	step("the same value rewritten: not sent twice", write(map[string]string{"global/guide/r1": "R1 head"}))
	step("a new value: sent again", write(map[string]string{"global/guide/r1": "R1 changed"}), "guide/r1 guide")
	step("a project note: not sent", write(map[string]string{"guide/p1": "project guide", "gap/p2": "x"}))
	step("a global note that is no knowledge: not sent", write(map[string]string{"global/state/x": "state", "global/fixes/fix": "the fix"}))
	// a tool note reaches a session when it calls the tool, never on the channel; the guide in the same write proves
	// the write still sends what is knowledge
	step("a global tool note: not sent, a guide in the same write is", write(map[string]string{
		"global/kit/saw": "saw v2: measure first", "global/guide/r2": "R2 head"}), "guide/r2 guide")
	step("a global tool note changed: not sent", write(map[string]string{"global/kit/saw": "saw v3"}))
	step("a project's tool note: not sent", write(map[string]string{"kit/saw": "project saw"}))
	step("a gap solved_by a tool note: only the problem is sent", func() error {
		if err := write(map[string]string{"global/gap/k3": "gap K3"})(); err != nil {
			return err
		}
		return link(store.Link{S: "global/gap/k3", P: "solved_by", O: "kit/saw"})()
	}, "gap/k3 gap")
	step("a global gap without a solution: not sent", write(map[string]string{"global/gap/k1": "gap K1"}))
	step("its solved_by: the problem and its solution are sent", link(store.Link{S: "global/gap/k1", P: "solved_by", O: "fixes/fix"}),
		"fixes/fix solution", "gap/k1 gap")
	step("the same link again: not sent", link(store.Link{S: "global/gap/k1", P: "solved_by", O: "fixes/fix"}))
	step("the link deleted and added again: sent again", func() error {
		if _, err := c.KVLink(ctx, KVLinkRequest{Project: "p", Del: []store.Link{{S: "global/gap/k1", P: "solved_by", O: "fixes/fix"}}}); err != nil {
			return err
		}
		return link(store.Link{S: "global/gap/k1", P: "solved_by", O: "fixes/fix"})()
	}, "fixes/fix solution", "gap/k1 gap")
	step("a guide given a solution: only the solution, the guide was sent when written",
		link(store.Link{S: "global/guide/r1", P: "solved_by", O: "global/fixes/fix2"}))
	step("its solution written after: sent as a solution", write(map[string]string{"global/fixes/fix2": "fix two"}), "fixes/fix2 solution")
	step("a project's solved_by: not sent, though a global note of that name exists", func() error {
		if err := write(map[string]string{"gap/pk": "project gap", "global/gap/pk": "global gap", "global/fixes/pfix": "p fix"})(); err != nil {
			return err
		}
		return link(store.Link{S: "gap/pk", P: "solved_by", O: "fixes/pfix"})()
	})
	step("a scoped guide names its scope", func() error {
		if err := write(map[string]string{"global/guide/i1": "scoped guide"})(); err != nil {
			return err
		}
		seen = len(rec.Events()) // the first write is sent before the scope is known: to every session
		if err := link(store.Link{S: "global/guide/i1", P: "applies_to", O: "zone/north"})(); err != nil {
			return err
		}
		return write(map[string]string{"global/guide/i1": "scoped guide, sharper"})()
	}, "guide/i1 guide north")
}
