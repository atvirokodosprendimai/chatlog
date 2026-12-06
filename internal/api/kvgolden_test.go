// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

// the ranked path is not touched by the change: its answer, reduced to what does not depend on the wall clock (key,
// depth, edge, score to 3 places, ranked_by, the ways passed over), is the one recorded on the base (chatlog af8e145),
// and it carries no total (the base had none; total belongs to a limit without a context).
func TestKVReadRankedAnswerIsPinned(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	vec, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(Handler(&search.Service{Store: st, KVVec: vec, Models: &countModels{}}, nil))
	t.Cleanup(srv.Close)
	walkFixture(t, st)
	var got []string
	for _, req := range []string{`"follow":5,"context":"what we look for","rerank":true,"limit":2`, `"follow":5,"context":"what we look for"`,
		`"follow":3,"context":"what we look for","limit":1,"keys_only":true`} {
		code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],`+req+`}`)
		var w KVReadWalk
		if err := json.Unmarshal([]byte(body), &w); code != 200 || err != nil || strings.Contains(body, `"total"`) {
			t.Fatalf("%s: %d %v %s", req, code, err, body)
		}
		line := fmt.Sprintf("%s | ranked_by=%s truncated=%v cap=%d keys=", req, w.RankedBy, w.Truncated, w.Cap)
		for _, k := range w.Keys {
			line += k.Key + ","
		}
		line += " reached="
		for _, r := range w.Reached {
			s := "-"
			if r.Score != nil {
				s = fmt.Sprintf("%.3f", math.Round(*r.Score*1000)/1000)
			}
			via, _ := json.Marshal(r.Via)
			line += fmt.Sprintf("%s/%d/%s/%s/%q;", r.Key, r.Depth, via, s, r.Head)
		}
		line += " why="
		for _, y := range w.RankWhy {
			line += strings.SplitN(y, ":", 2)[0] + ","
		}
		got = append(got, line)
	}
	if g := strings.Join(got, "\n"); g != kvContextGolden {
		t.Fatalf("the ranked answer changed:\n got: %s\nwant: %s", g, kvContextGolden)
	}
}

const kvContextGolden = `"follow":5,"context":"what we look for","rerank":true,"limit":2 | ranked_by=rerank truncated=false cap=0 keys=fact/a, reached=fact/c/2/{"s":"fact/c","p":"see_also","o":"fact/a"}/1.000/"C";fact/b/2/{"s":"fact/a","p":"see_also","o":"fact/b","inverse":"see_also"}/0.000/"B"; why=embed,fresh,
"follow":5,"context":"what we look for" | ranked_by=fts truncated=false cap=0 keys=fact/a, reached=fact/b/2/{"s":"fact/a","p":"see_also","o":"fact/b","inverse":"see_also"}/0.000/"B";fact/c/2/{"s":"fact/c","p":"see_also","o":"fact/a"}/0.000/"C";fact/d/3/{"s":"fact/c","p":"affects","o":"fact/d","inverse":"affected_by"}/0.000/"D";fact/e/4/{"s":"fact/e","p":"applies_to","o":"fact/d"}/0.000/"E"; why=embed,fresh,
"follow":3,"context":"what we look for","limit":1,"keys_only":true | ranked_by=fts truncated=false cap=0 keys=fact/a, reached=fact/b/2/{"s":"fact/a","p":"see_also","o":"fact/b","inverse":"see_also"}/0.000/""; why=embed,fresh,`
