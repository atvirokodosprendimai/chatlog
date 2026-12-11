// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// A rag of a project that uses another (store.UsesKey) finds that project's notes too, said as key@<its alias>; the
// project's own key and a global one are said as before.
func TestRagSaysAKeyOfAUsedProjectWithItsProject(t *testing.T) {
	r := newRig(t)
	ctx, st := context.Background(), r.d.Store
	project := r.d.project(Input{})
	deploy := "dddd444" + strings.Repeat("0", 33)
	if err := st.AddAlias(ctx, deploy, "deployments"); err != nil {
		t.Fatal(err)
	}
	for p, set := range map[string]map[string]string{
		"deployments": {"known/x": "rv unbound variable in deploy.sh"},
		project:       {"known/y": "rv unbound variable here", store.UsesKey: "deployments", "global/known/g": "rv unbound variable everywhere"},
	} {
		if _, err := st.KVWrite(ctx, p, set, nil); err != nil {
			t.Fatal(err)
		}
	}
	n := hookon.Parse(hookon.ParseIn{KVs: []store.KV{{Key: "hook/on/prompt/r", Value: "on"}, {Key: "hook/on/prompt/r/action", Value: "rag known/"}}}).Notes
	hits := hookon.Match(hookon.MatchIn{Event: "prompt", Prompt: "rv unbound variable", Session: "s1", Notes: n}).Hits
	found, _, errs := r.d.ragFind(ctx, project, hits, nil, nil, nil)
	if errs != nil {
		t.Fatal(errs)
	}
	var said []string
	for _, f := range found["r"] {
		said = append(said, f.Key)
	}
	slices.Sort(said)
	if strings.Join(said, " ") != "known/g known/x@deployments known/y" {
		t.Fatalf("said %v", said)
	}
}
