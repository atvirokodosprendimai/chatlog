// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A rag that finds a problem whose solution memory already names says that solution first (ragsolved_words.md): one
// SOLVED line per solution, solved_by and its older name fixed_by alike (one solution linked both ways said once), at
// most 3 per problem, a solution named under global/ with the global head though the project holds one of the bare name,
// a pointer with no note without a head; the keys with none after, marked open.
func TestRagSaysTheSolvedProblemsFirst(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.kv("hook/on/posttool/pendrag", "on", "hook/on/posttool/pendrag/tool", "Bash", "hook/on/posttool/pendrag/err", "yes",
		"hook/on/posttool/pendrag/key", "similar", "hook/on/posttool/pendrag/action", "rag known/ lesson/",
		"hook/on/posttool/pendrag/miss", "NEW: no memory holds this error",
		"known/rv-open", "run.sh: rv: unbound variable, cause not found",
		"known/rv-unbound", "run.sh: rv: unbound variable under set -u",
		"lesson/rv-fixed", "run.sh: rv: unbound variable broke the sync",
		"rule/set-u-default", "give every variable a default: ${rv:-}",
		"rule/z", "the third solution", "rule/zz", "a fourth solution, past the cap",
		"rule/g", "the project's own rule/g, not the one named", "global/rule/g", "the global rule/g")
	if err := r.d.Store.KVLink(own("unknown"), "unknown", []store.Link{
		{S: "known/rv-unbound", P: "fixed_by", O: "rule/set-u-default"},
		{S: "known/rv-unbound", P: "solved_by", O: "rule/set-u-default"}, // the same solution again: said once
		{S: "known/rv-unbound", P: "solved_by", O: "global/rule/g"},      // named under global/: the global head
		{S: "known/rv-unbound", P: "solved_by", O: "rule/z"},
		{S: "known/rv-unbound", P: "solved_by", O: "rule/zz"}, // the fourth: past MaxSolved
		{S: "known/rv-unbound", P: "see_also", O: "known/rv-open"},
		{S: "lesson/rv-fixed", P: "fixed_by", O: "chat:42"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	got, err := r.run("PostToolUseFailure", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"./run.sh"},"error":"run.sh: rv: unbound variable"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := "SOLVED: known/rv-unbound -> rule/set-u-default: give every variable a default: ${rv:-}" + x1() + "\n" +
		"SOLVED: known/rv-unbound -> global/rule/g: the global rule/g" + x1() + "\n" +
		"SOLVED: known/rv-unbound -> rule/z: the third solution" + x1() + "\n" +
		"SOLVED: lesson/rv-fixed -> chat:42" + x1() + "\n" +
		"memory open: known/rv-open" + x1()
	if _, block, _ := strings.Cut(got, "\n"); !strings.HasPrefix(got, "now ") || block != want {
		t.Fatalf("context:\n%s\nwant the time line, then exactly:\n%s", got, want)
	}
}
