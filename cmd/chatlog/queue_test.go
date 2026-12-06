package main

import (
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
)

// The CLI takes each op's arguments in the order kvq.Ops names them, and every op of the table is a subcommand.
func TestQueueCLIFollowsTheOpTable(t *testing.T) {
	op := func(name string) kvq.Op {
		for _, o := range kvq.Ops {
			if o.Name == name {
				return o
			}
		}
		t.Fatalf("no op %s", name)
		return kvq.Op{}
	}
	r, err := queueRequest(op("done"), []string{"agent/x", "3", "ok"})
	if err != nil || r.Op != "done" || r.Prefix != "agent/x" || r.Seq != 3 || r.Note != "ok" {
		t.Fatalf("done agent/x 3 ok: %+v %v", r, err)
	}
	if r, err = queueRequest(op("archive"), []string{"agent/x", "force"}); err != nil || !r.Force {
		t.Fatalf("archive agent/x force: %+v %v", r, err)
	}
	if _, err = queueRequest(op("claim"), []string{"agent/x"}); err == nil || !strings.Contains(err.Error(), "prefix who [order]") {
		t.Fatalf("a missing required argument names the usage: %v", err)
	}
	if _, err = queueRequest(op("ack"), []string{"q", "c", "x"}); err == nil {
		t.Fatal("seq must be a number")
	}
	if r, err = queueRequest(op("push"), []string{"q", "an item", "a body"}); err != nil || r.Item != "an item" || r.Body != "a body" {
		t.Fatalf("push q item body: %+v %v", r, err)
	}
	if r, err = queueRequest(op("read"), []string{"q", "c", "7"}); err != nil || r.Cursor != "c" || r.Limit != 7 || r.Seq != 0 {
		t.Fatalf("read q c 7 sets the limit, not the seq: %+v %v", r, err)
	}
	var names []string
	for _, c := range queueCmd().Commands {
		names = append(names, c.Name)
	}
	for _, o := range kvq.Ops {
		if !strings.Contains(" "+strings.Join(names, " ")+" ", " "+o.Name+" ") {
			t.Errorf("op %s has no subcommand: %v", o.Name, names)
		}
	}
}
