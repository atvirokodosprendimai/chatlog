// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package hook

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/hookon"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// The example of hookrag_words.md end to end: a failure counted by its similar text; at the 4th the rag reads what
// memory holds by words (the store) and by meaning (a fake of the server's search), and says the keys, or the miss.
func TestRagNoteSaysTheKeysMemoryHolds(t *testing.T) {
	// the error holds a mktemp dir that Similar takes out; the hashes below are literal, of its similar text
	const errText = "/tmp/tmp.Q1w2E3r4T5/run.sh: rv: unbound variable"
	const query = "run.sh: rv: unbound variable"
	hit := func(k string, s float32) search.KVHit { return search.KVHit{KV: store.KV{Key: k}, Score: s} }
	for _, c := range []struct {
		name, err, hash string
		recall          func(ctx context.Context, project, query string, limit int) ([]search.KVHit, error)
		want            string
		found           int
		logged          string
	}{
		{name: "by meaning and by words, the larger score each, under the prefixes", err: errText, hash: "0e9991742f90cb98",
			recall: func(ctx context.Context, _, q string, _ int) ([]search.KVHit, error) {
				if _, ok := ctx.Deadline(); !ok || q != query {
					return nil, fmt.Errorf("no budget or another query: %q", q)
				}
				return []search.KVHit{hit("sit/x", 0.95), hit("known/meaning", 0.8), hit("known/far", 0.6), hit("lesson/human-sync-rv-unbound", 0.5)}, nil
			},
			want: "memory x4 open: known/meaning lesson/human-sync-rv-unbound", found: 2},
		{name: "the meaning search fails: logged, the words still answer", err: errText, hash: "0e9991742f90cb98",
			recall: func(context.Context, string, string, int) ([]search.KVHit, error) {
				return nil, errors.New("embedder down")
			},
			want: "memory x4 open: lesson/human-sync-rv-unbound", found: 1, logged: "embedder down"},
		{name: "nothing found: the miss", err: "zzz: qqq broke at 0x7f3a", hash: "2ae7a8efb6baa052",
			want: "you keep failing here (4 times): no memory holds this error yet", found: 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.off("ingest")
			r.d.Recall = c.recall
			r.kv("hook/on/posttool/failsim", "on", "hook/on/posttool/failsim/tool", "Bash", "hook/on/posttool/failsim/err", "yes",
				"hook/on/posttool/failsim/key", "similar", "hook/on/posttool/failsim/action", "inc",
				"hook/on/posttool/failrag", "on", "hook/on/posttool/failrag/tool", "Bash", "hook/on/posttool/failrag/err", "yes",
				"hook/on/posttool/failrag/key", "similar", "hook/on/posttool/failrag/counter", "failsim", "hook/on/posttool/failrag/count", "4",
				"hook/on/posttool/failrag/action", "rag known/ lesson/",
				"hook/on/posttool/failrag/miss", "you keep failing here ({count} times): no memory holds this error yet",
				"lesson/human-sync-rv-unbound", "set -u: 'rv: unbound variable' in human-sync.sh",
				"known/vars", "a variable")
			h := c.hash
			r.kv("counter/hook/failsim/s1/"+h, "3")
			got, err := r.run("PostToolUseFailure", fmt.Sprintf(`{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"./x.sh"},"error":%q}`, c.err))
			lines := strings.Split(got, "\n")
			rag := 0
			for _, l := range lines {
				if strings.HasPrefix(l, "memory x") || strings.HasPrefix(l, "you keep failing") {
					rag++
				}
			}
			if lines[len(lines)-1] != c.want || rag != 1 {
				t.Fatalf("context %q, want its last line exactly %q, one rag line", got, c.want)
			}
			if c.logged == "" && err != nil || c.logged != "" && (err == nil || !strings.Contains(err.Error(), c.logged)) {
				t.Fatalf("logged %v, want %q", err, c.logged)
			}
			action := "rag"
			if c.found == 0 {
				action = "miss"
			}
			want := []string{"posttool/failrag | " + action + " key=" + h + " count=4 found=" + fmt.Sprint(c.found), "posttool/failsim | inc key=" + h + " count=4"}
			if rows := r.hookOnRows(); !slices.Equal(rows, want) {
				t.Fatalf("rows %v, want %v", rows, want)
			}
		})
	}
}

// A rag whose count does not hold searches nothing: the meaning search is never asked.
func TestRagBelowItsCountAsksNoSearch(t *testing.T) {
	r := newRig(t)
	r.off("ingest")
	r.d.Recall = func(context.Context, string, string, int) ([]search.KVHit, error) {
		t.Fatal("searched below the count")
		return nil, nil
	}
	r.kv("hook/on/posttool/failrag", "on", "hook/on/posttool/failrag/err", "yes", "hook/on/posttool/failrag/count", "4", "hook/on/posttool/failrag/action", "rag")
	if got, err := r.run("PostToolUseFailure", `{"session_id":"s1","tool_name":"Bash","tool_use_id":"u1","tool_input":{"command":"x"},"error":"boom"}`); err != nil || strings.Contains(got, "memory") || len(r.hookOnRows()) != 0 {
		t.Fatalf("%q %v %v", got, err, r.hookOnRows())
	}
}

// A search none of whose parts answered (the store and the meaning search both failed) finds nothing for the rag, not
// an empty list: the rag then says neither keys nor its miss ("no memory holds this error" would be a guess). One part
// that answers is judged on.
func TestRagFindWithNoPartAnsweredLeavesTheRagOut(t *testing.T) {
	r := newRig(t)
	n := hookon.Parse(hookon.ParseIn{KVs: []store.KV{{Key: "hook/on/prompt/r", Value: "on"}, {Key: "hook/on/prompt/r/action", Value: "rag known/"}}}).Notes
	hits := hookon.Match(hookon.MatchIn{Event: "prompt", Prompt: "rv unbound variable", Session: "s1", Notes: n}).Hits
	project := r.d.project(Input{})
	r.d.Store.Close()
	r.d.Recall = func(context.Context, string, string, int) ([]search.KVHit, error) {
		return nil, errors.New("embedder down")
	}
	found, _, errs := r.d.ragFind(context.Background(), project, hits, nil, nil, nil)
	if _, ok := found["r"]; ok || len(errs) != 2 {
		t.Fatalf("nothing answered: found %v errs %v", found, errs)
	}
	r.d.Recall = func(context.Context, string, string, int) ([]search.KVHit, error) {
		return []search.KVHit{{KV: store.KV{Key: "known/x"}, Score: 0.9}}, nil
	}
	// the store is closed: the links are not read either, so the rag is left out of the solved map (it says no "open")
	if found, solved, errs := r.d.ragFind(context.Background(), project, hits, nil, nil, nil); len(found["r"]) != 1 || len(errs) != 2 || solved != nil {
		t.Fatalf("the meaning search answered: found %v solved %v errs %v", found, solved, errs)
	}
}

// A query with no term is not searched by words (KVFind answers [] without a search): with no meaning search either,
// the rag is left out, never told "nothing found" (adversary review).
func TestRagFindDoesNotCountAQueryWithNoTermsAsSearched(t *testing.T) {
	r := newRig(t)
	n := hookon.Parse(hookon.ParseIn{KVs: []store.KV{{Key: "hook/on/prompt/r", Value: "on"}, {Key: "hook/on/prompt/r/action", Value: "rag known/"}}}).Notes
	hits := hookon.Match(hookon.MatchIn{Event: "prompt", Prompt: "!! ?", Session: "s1", Notes: n}).Hits
	if found, _, errs := r.d.ragFind(context.Background(), r.d.project(Input{}), hits, nil, nil, nil); found != nil || errs != nil {
		t.Fatalf("no term searched: found %v errs %v", found, errs)
	}
}

// The meaning search knows no prefix: a rag that names prefixes asks it for more, so that keys of other shelves with a
// higher cosine do not hide every hit under its prefixes (Sonnet review).
func TestRagAsksTheMeaningSearchForMoreUnderPrefixes(t *testing.T) {
	r := newRig(t)
	var asked []int
	r.d.Recall = func(_ context.Context, _, _ string, limit int) ([]search.KVHit, error) {
		asked = append(asked, limit)
		return nil, nil
	}
	for _, action := range []string{"rag known/", "rag"} {
		n := hookon.Parse(hookon.ParseIn{KVs: []store.KV{{Key: "hook/on/prompt/r", Value: "on"}, {Key: "hook/on/prompt/r/action", Value: action}}}).Notes
		hits := hookon.Match(hookon.MatchIn{Event: "prompt", Prompt: "rv unbound variable", Session: "s1", Notes: n}).Hits
		r.d.ragFind(context.Background(), r.d.project(Input{}), hits, nil, nil, nil)
	}
	if !slices.Equal(asked, []int{100, 30}) {
		t.Fatalf("limits %v, want [100 30]", asked)
	}
}
