// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"reflect"
	"testing"
)

// A write says which set keys it changed: a new key, another value, a key written again after a delete; never a key
// rewritten with the value it holds. The scope is reported: a global/ key, or any key of the global project, is global.
func TestKVWriteOutReportsTheKeysItChanged(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	step := func(name, project string, set map[string]string, del []string, want []KVChanged) {
		t.Helper()
		got, err := st.KVWriteOut(ctx, KVPlan{Project: project, Set: set, Del: del})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(got.Changed, want) {
			t.Errorf("%s: changed %+v, want %+v", name, got.Changed, want)
		}
	}
	step("new keys", "p", map[string]string{"rule/a": "A", "global/rule/g": "G"}, nil,
		[]KVChanged{{Key: "global/rule/g", Stored: "rule/g", Global: true}, {Key: "rule/a", Stored: "rule/a"}})
	step("the same values again", "p", map[string]string{"rule/a": "A", "global/rule/g": "G"}, nil, nil)
	step("another value", "p", map[string]string{"rule/a": "A2"}, nil, []KVChanged{{Key: "rule/a", Stored: "rule/a"}})
	step("a project key beside a global one of its name: its own scope", "p", map[string]string{"rule/g": "G"}, nil,
		[]KVChanged{{Key: "rule/g", Stored: "rule/g"}})
	step("the global project's key is global", "global", map[string]string{"rule/g": "G"}, nil, nil)
	step("deleted", "p", nil, []string{"rule/a"}, nil)
	step("written again with its old value after a delete", "p", map[string]string{"rule/a": "A2"}, nil,
		[]KVChanged{{Key: "rule/a", Stored: "rule/a"}})
}

// A link call says which added links are new: never one that is live, again one added after its delete.
func TestKVLinkOutReportsTheNewLinks(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	if _, err := st.KVWrite(ctx, "p", map[string]string{"known/a": "A", "global/known/g": "G"}, nil); err != nil {
		t.Fatal(err)
	}
	l := Link{S: "known/a", P: "solved_by", O: "tool/x"}
	g := Link{S: "global/known/g", P: "solved_by", O: "tool/y"}
	step := func(name string, add, del []Link, want []KVNewLink) {
		t.Helper()
		got, err := st.KVLinkOut(ctx, "p", add, del)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(got.New, want) {
			t.Errorf("%s: new %+v, want %+v", name, got.New, want)
		}
	}
	step("two new, one twice in the call", []Link{l, g, l}, nil,
		[]KVNewLink{{Link: l, Stored: "known/a"}, {Link: g, Stored: "known/g", Global: true}})
	step("again: nothing new", []Link{l, g}, nil, nil)
	step("deleted", nil, []Link{l}, nil)
	step("added after its delete: new", []Link{l}, nil, []KVNewLink{{Link: l, Stored: "known/a"}})
}
