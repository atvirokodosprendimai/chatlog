// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

func server(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := httptest.NewServer(Handler(&search.Service{Store: st}, nil))
	t.Cleanup(srv.Close)
	return srv, st
}

func post(t *testing.T, srv *httptest.Server, path, body string) (int, string) {
	t.Helper()
	return postOwn(t, srv, "", path, body)
}

// ownCtx marks a test's own seeding as the work of a caller whose own default project is p (store.WithOwn): a made-up
// project is born by its first write only as its caller's own. testCtx is that of p, the project most tests work in.
func ownCtx(p string) context.Context { return store.WithOwn(context.Background(), p) }

var testCtx = ownCtx("p")

// postOwn is post from a caller whose own default project is own (OwnProjectHeader; "" sends none).
func postOwn(t *testing.T, srv *httptest.Server, own, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if own != "" {
		req.Header.Set(OwnProjectHeader, own)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b bytes.Buffer
	b.ReadFrom(resp.Body)
	return resp.StatusCode, b.String()
}

// ownClient is a client of sock whose own default project is own.
func ownClient(sock, own string) *Client {
	c := NewClient(sock)
	c.Own = own
	return c
}

func TestKVReadFollowsEdgesBothWaysAndByObject(t *testing.T) {
	srv, st := server(t)
	ctx := testCtx
	st.KVWrite(ctx, "p", map[string]string{"waits/m/image": "WAIT M", "now/legal/api": "STATE live", "fact/x": "x"}, nil)
	if code, body := post(t, srv, "/kv/link", `{"project":"p","add":[{"s":"waits/m/image","p":"blocked_by","o":"now/legal/api"},{"s":"now/legal/api","p":"applies_to","o":"zone/legal"}]}`); code != 200 || !strings.Contains(body, `"added":2`) {
		t.Fatalf("link: %d %s", code, body)
	}
	if code, body := post(t, srv, "/kv/link", `{"project":"p","add":[{"s":"fact/x","p":"causes","o":"y"}]}`); code != 400 {
		t.Fatalf("a predicate not on the list: %d %s", code, body)
	}
	_, body := post(t, srv, "/kv/read", `{"project":"p","keys":["now/legal/api"],"follow":1}`)
	var got []store.KV
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got) != 1 {
		t.Fatalf("%s %v", body, err)
	}
	if len(got[0].Out) != 1 || got[0].Out[0] != (store.Edge{P: "applies_to", O: "zone/legal"}) ||
		len(got[0].In) != 1 || got[0].In[0] != (store.Edge{S: "waits/m/image", P: "blocked_by"}) {
		t.Fatalf("one hop out and in: %s", body)
	}
	_, body = post(t, srv, "/kv/read", `{"project":"p","linked_to":"zone/legal"}`)
	if json.Unmarshal([]byte(body), &got); len(got) != 1 || got[0].Key != "now/legal/api" {
		t.Fatalf("linked_to: %s", body)
	}
	if _, body = post(t, srv, "/kv/read", `{"project":"p","linked_to":"zone/none"}`); strings.TrimSpace(body) != "[]" {
		t.Fatalf("nothing linked is an empty list: %s", body)
	}
	if code, _ := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/x"],"follow":11}`); code != 400 {
		t.Fatalf("follow 11: %d", code)
	}
}

// A walk: a -> b -> c -> a is a cycle, c -> d, e -> d, d -> x (x deleted), a -> chat:1 (a pointer, not a key).
func walkFixture(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := testCtx
	if _, err := st.KVWrite(ctx, "p", map[string]string{"fact/a": "A", "fact/b": "B", "fact/c": "C", "fact/d": "D", "fact/e": "E", "fact/x": "X"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.KVLink(ctx, "p", []store.Link{{S: "fact/a", P: "see_also", O: "fact/b"}, {S: "fact/b", P: "see_also", O: "fact/c"},
		{S: "fact/c", P: "see_also", O: "fact/a"}, {S: "fact/c", P: "affects", O: "fact/d"}, {S: "fact/e", P: "applies_to", O: "fact/d"},
		{S: "fact/d", P: "see_also", O: "fact/x"}, {S: "fact/a", P: "decided_by", O: "chat:1"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.KVWrite(ctx, "p", nil, []string{"fact/x"}); err != nil {
		t.Fatal(err)
	}
}

func TestKVReadFollowWalksTheGraphToItsDepth(t *testing.T) {
	srv, st := server(t)
	walkFixture(t, st)
	code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":5}`)
	if code != 200 {
		t.Fatalf("follow 5: %d %s", code, body)
	}
	var got struct {
		Keys      []store.KV      `json:"keys"`
		Reached   []store.Reached `json:"reached"`
		Truncated bool            `json:"truncated"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("%s %v", body, err)
	}
	if len(got.Keys) != 1 || got.Keys[0].Key != "fact/a" || len(got.Keys[0].Out) != 2 || len(got.Keys[0].In) != 1 {
		t.Fatalf("the named key comes as with follow 1: %s", body)
	}
	want := []store.Reached{
		{Key: "fact/b", Head: "B", Depth: 2, Via: store.Via{S: "fact/a", P: "see_also", O: "fact/b", Inverse: "see_also"}},
		{Key: "fact/c", Head: "C", Depth: 2, Via: store.Via{S: "fact/c", P: "see_also", O: "fact/a"}},
		{Key: "fact/d", Head: "D", Depth: 3, Via: store.Via{S: "fact/c", P: "affects", O: "fact/d", Inverse: "affected_by"}},
		{Key: "fact/e", Head: "E", Depth: 4, Via: store.Via{S: "fact/e", P: "applies_to", O: "fact/d"}},
	}
	if len(got.Reached) != len(want) || got.Truncated {
		t.Fatalf("reached: %s", body)
	}
	for i := range want {
		if !reflect.DeepEqual(got.Reached[i], want[i]) {
			t.Fatalf("reached[%d] = %+v, want %+v\n%s", i, got.Reached[i], want[i], body)
		}
	}
}

// follow 1 is the answer it always was, byte for byte (time and age aside); the same test passes on the code before follow
// took a depth.
func TestKVReadFollow1IsUnchanged(t *testing.T) {
	srv, st := server(t)
	walkFixture(t, st)
	code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a","fact/d"],"follow":1}`)
	norm := regexp.MustCompile(`"(time|age|project)":"[^"]*"`).ReplaceAllString(strings.TrimSpace(body), `"$1":"-"`)
	want := `[{"key":"fact/a","value":"A","project":"-","time":"-","age":"-","out":[{"p":"decided_by","o":"chat:1"},{"p":"see_also","o":"fact/b"}],"in":[{"s":"fact/c","p":"see_also"}]},` +
		`{"key":"fact/d","value":"D","project":"-","time":"-","age":"-","out":[{"p":"see_also","o":"fact/x"}],"in":[{"s":"fact/c","p":"affects"},{"s":"fact/e","p":"applies_to"}]}]`
	if code != 200 || norm != want {
		t.Fatalf("follow 1 changed: %d\n%s\nwant\n%s", code, norm, want)
	}
}

// Every depth 0..10 is taken, 5 recommended; outside it, and in the refusal, the range is named. keys_only leaves the heads out.
func TestKVReadFollowTakesDepths0To10(t *testing.T) {
	srv, st := server(t)
	walkFixture(t, st)
	for follow := range 11 {
		if code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":`+strconv.Itoa(follow)+`}`); code != 200 || (follow >= 2) != strings.HasPrefix(body, `{"keys":`) {
			t.Fatalf("follow %d: %d %s", follow, code, body)
		}
	}
	for _, bad := range []string{"-1", "11", "2.5"} {
		code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":`+bad+`}`)
		if code != 400 || (bad != "2.5" && !strings.Contains(body, "follow is a depth 0..10 (5 recommended)")) {
			t.Fatalf("follow %s: %d %s", bad, code, body)
		}
	}
	_, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":2,"keys_only":true}`)
	if !strings.Contains(body, `"key":"fact/b"`) || strings.Contains(body, `"head"`) || strings.Contains(body, `"value"`) {
		t.Fatalf("keys only: %s", body)
	}
	_, body = post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":2}`)
	if !strings.Contains(body, `{"key":"fact/c","head":"C","depth":2,"via":{"s":"fact/c","p":"see_also","o":"fact/a"}}`) || strings.Contains(body, `"fact/d"`) {
		t.Fatalf("follow 2 reaches the neighbours only: %s", body)
	}
	for follow, has := range map[int]bool{3: false, 4: true} {
		if _, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":`+strconv.Itoa(follow)+`}`); strings.Contains(body, `"key":"fact/e"`) != has {
			t.Fatalf("follow %d: fact/e is 4 levels out (3 hops): %s", follow, body)
		}
	}
}

// An in-edge read from its own key says what the key is to the other end: o superseded_by s, never o supersedes s. Only
// when asked on follow 1 (its bytes stay as they were), always on a walk.
func TestKVReadInverseNamesEveryInEdge(t *testing.T) {
	srv, st := server(t)
	ctx := testCtx
	set := map[string]string{"fact/o": "O"}
	var links []store.Link
	for _, p := range store.KVPredicates {
		set["fact/s-"+p] = "S"
		links = append(links, store.Link{S: "fact/s-" + p, P: p, O: "fact/o"})
	}
	st.KVWrite(ctx, "p", set, nil)
	if err := st.KVLink(ctx, "p", links, nil); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"affects": "affected_by", "blocked_by": "blocks", "fixed_by": "fixes", "decided_by": "decides",
		"applies_to": "applied_by", "supersedes": "superseded_by", "see_also": "see_also", "problem_of": "has_problem", "solved_by": "solves",
		"uses": "used_by", "docs": "docs_of"}
	if len(want) != len(store.KVPredicates) {
		t.Fatalf("a predicate without its inverse: %v", store.KVPredicates)
	}
	for _, req := range []string{`{"project":"p","keys":["fact/o"],"follow":1,"inverse":true}`, `{"project":"p","keys":["fact/o"],"follow":2}`} {
		_, body := post(t, srv, "/kv/read", req)
		var one []store.KV
		var walk KVReadWalk
		if strings.HasPrefix(body, "[") {
			json.Unmarshal([]byte(body), &one)
		} else {
			json.Unmarshal([]byte(body), &walk)
			one = walk.Keys
		}
		if len(one) != 1 || len(one[0].In) != len(want) {
			t.Fatalf("%s: %s", req, body)
		}
		for _, e := range one[0].In {
			if e.Inverse != want[e.P] {
				t.Fatalf("%s: %s inverse %q, want %q", req, e.P, e.Inverse, want[e.P])
			}
		}
		for _, r := range walk.Reached {
			if r.Via.Inverse != "" {
				t.Fatalf("%s: reached from the object, so its own side reads p forward: %+v", req, r)
			}
		}
	}
	if _, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/o"],"follow":1}`); strings.Contains(body, `"inverse"`) {
		t.Fatalf("follow 1 without inverse carries none: %s", body)
	}
}

// An edge written with fixed_by before solved_by existed reads as it did: the same bytes on follow 1 (out from the
// problem, in at the fix with its inverse fixes), never rewritten as solved_by or solves. The want strings are the
// shape the base (chatlog 3954f86) gives: store.Edge and its JSON are not changed here.
func TestKVReadOldFixedByEdgeReadsAsBefore(t *testing.T) {
	srv, st := server(t)
	ctx := testCtx
	st.KVWrite(ctx, "p", map[string]string{"known/k": "K", "rule/r": "R"}, nil)
	if err := st.KVLink(ctx, "p", []store.Link{{S: "known/k", P: "fixed_by", O: "rule/r"}}, nil); err != nil {
		t.Fatal(err)
	}
	for req, want := range map[string]string{
		`{"project":"p","keys":["known/k"],"follow":1}`:               `"out":[{"p":"fixed_by","o":"rule/r"}]`,
		`{"project":"p","keys":["rule/r"],"follow":1,"inverse":true}`: `"in":[{"s":"known/k","p":"fixed_by","inverse":"fixes"}]`,
	} {
		if _, body := post(t, srv, "/kv/read", req); !strings.Contains(body, want) || strings.Contains(body, "solve") {
			t.Fatalf("%s: want %s, nothing solved: %s", req, want, body)
		}
	}
}

// A hub cannot flood a walk: the answer stops at 500 and says so.
func TestKVReadWalkStopsAt500(t *testing.T) {
	srv, st := server(t)
	ctx := testCtx
	set := map[string]string{"hub": "H"}
	var links []store.Link
	for i := range store.KVWalkCap + 1 {
		k := "s/" + strconv.Itoa(1000+i)
		set[k] = "S"
		links = append(links, store.Link{S: k, P: "see_also", O: "hub"})
	}
	st.KVWrite(ctx, "p", set, nil)
	if err := st.KVLink(ctx, "p", links, nil); err != nil {
		t.Fatal(err)
	}
	_, body := post(t, srv, "/kv/read", `{"project":"p","keys":["hub"],"follow":2}`)
	var w KVReadWalk
	if err := json.Unmarshal([]byte(body), &w); err != nil || len(w.Reached) != store.KVWalkCap || !w.Truncated || w.Cap != store.KVWalkCap {
		t.Fatalf("%d reached, truncated %v, cap %d: %v", len(w.Reached), w.Truncated, w.Cap, err)
	}
}

// A Go caller of KVRead with a depth gets a refusal that names KVReadWalk, not a decode error; a server older than the walk
// gets its refusal back with the advice to restart it.
func TestClientSendsAWalkToKVReadWalk(t *testing.T) {
	if _, err := NewClient(filepath.Join(testenv.SockDir(t), "none.sock")).KVRead(context.Background(), KVReadRequest{Project: "p", Keys: []string{"a"}, Follow: 2}); err == nil || !strings.Contains(err.Error(), "KVReadWalk") {
		t.Fatalf("KVRead follow 2: %v", err)
	}
	sock := filepath.Join(testenv.SockDir(t), "old.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	old := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "refused: follow is 0 or 1", http.StatusBadRequest)
	})}
	go old.Serve(ln)
	t.Cleanup(func() { old.Close() })
	if _, err := NewClient(sock).KVReadWalk(context.Background(), KVReadRequest{Project: "p", Keys: []string{"a"}, Follow: 5}); err == nil || !strings.Contains(err.Error(), "restart it with the new binary") {
		t.Fatalf("an older server: %v", err)
	}
	// a server that walks but does not rank ignores the context: the answer has no ranked_by, and the client says so
	sock2 := filepath.Join(testenv.SockDir(t), "walk.sock")
	ln2, err := net.Listen("unix", sock2)
	if err != nil {
		t.Fatal(err)
	}
	walker := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"keys":[],"reached":[]}`))
	})}
	go walker.Serve(ln2)
	t.Cleanup(func() { walker.Close() })
	if _, err := NewClient(sock2).KVReadWalk(context.Background(), KVReadRequest{Project: "p", Keys: []string{"a"}, Follow: 5, Context: "x"}); err == nil || !strings.Contains(err.Error(), "ranks nothing by a context") {
		t.Fatalf("a server older than the rank: %v", err)
	}
	if _, err := NewClient(sock2).KVReadWalk(context.Background(), KVReadRequest{Project: "p", Keys: []string{"a"}, Follow: 5}); err != nil {
		t.Fatalf("no context, no ranked_by expected: %v", err)
	}
}

// countModels is an embedder and reranker that count their calls: a walk without a context must make none.
type countModels struct{ embeds, reranks int }

func (c *countModels) Embed(_ context.Context, texts []string) ([][]float32, error) {
	c.embeds++
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{1, 0}
	}
	return out, nil
}

func (c *countModels) Rerank(_ context.Context, _ string, texts []string) ([]float32, error) {
	c.reranks++
	out := make([]float32, len(texts))
	for i, t := range texts {
		if strings.HasPrefix(t, "fact/c:") {
			out[i] = 1 // the reranker likes c, so its order shows in the answer
		}
	}
	return out, nil
}

// context ranks the walk: each reached key gets a score and the answer says what ranked; without a context no model is
// asked and the answer is the plain walk. rerank needs a context, a context needs a walk (limit alone: kvlimit_test.go).
func TestKVReadContextRanksTheWalkAndNoContextAsksNoModel(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	vec, err := vector.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	models := &countModels{}
	srv := httptest.NewServer(Handler(&search.Service{Store: st, KVVec: vec, Models: models}, nil))
	t.Cleanup(srv.Close)
	walkFixture(t, st)
	_, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":5}`)
	if models.embeds+models.reranks != 0 || strings.Contains(body, `"score"`) || strings.Contains(body, `"ranked_by"`) {
		t.Fatalf("no context, yet %+v: %s", models, body)
	}
	_, body = post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],"follow":5,"context":"what we look for","rerank":true,"limit":2}`)
	var w KVReadWalk
	// the read's moment ages each score (the notes are milliseconds old: a factor a hair under 1), and rank_why says so
	if err := json.Unmarshal([]byte(body), &w); err != nil || w.RankedBy != search.RankedByRerank || len(w.Reached) != 2 || w.Reached[0].Key != "fact/c" ||
		math.Abs(*w.Reached[0].Score-1) > 1e-6 || w.Reached[1].Key != "fact/b" || len(w.Keys) != 1 || len(w.RankWhy) != 2 || !strings.HasPrefix(w.RankWhy[0], "embed: ") ||
		!strings.HasPrefix(w.RankWhy[1], "fresh: ") {
		t.Fatalf("%v %s", err, body)
	}
	if models.embeds != 1 || models.reranks != 1 {
		t.Fatalf("one embed, one rerank: %+v", models)
	}
	for bad, why := range map[string]string{`"follow":5,"rerank":true`: "give context too",
		`"follow":1,"context":"x"`: "give follow 2 or more", `"follow":5,"context":"x","limit":-1`: "limit is 1 or more"} {
		if code, body := post(t, srv, "/kv/read", `{"project":"p","keys":["fact/a"],`+bad+`}`); code != 400 || !strings.Contains(body, why) {
			t.Fatalf("%s: %d %s", bad, code, body)
		}
	}
}

func TestKVReadWithoutFollowCarriesNoEdges(t *testing.T) {
	srv, st := server(t)
	ctx := testCtx
	st.KVWrite(ctx, "p", map[string]string{"fact/a": "v", "fact/b": "w"}, nil)
	st.KVLink(ctx, "p", []store.Link{{S: "fact/a", P: "see_also", O: "fact/b"}}, nil)
	_, body := post(t, srv, "/kv/read", `{"project":"p","prefixes":["fact/"]}`)
	var raw []map[string]any
	if err := json.Unmarshal([]byte(body), &raw); err != nil || len(raw) != 2 {
		t.Fatalf("%s %v", body, err)
	}
	for _, e := range raw {
		for k := range e {
			if k != "key" && k != "value" && k != "project" && k != "time" && k != "age" {
				t.Fatalf("default read carries %q: %s", k, body)
			}
		}
	}
}

// A script or hook from before projects sends no project: it is read as the CLI reads a call, by its cwd when it sends
// one and else as the global notes, never refused.
func TestARequestWithoutAProjectResolvesLikeTheCLI(t *testing.T) {
	srv, st := server(t)
	cwd := t.TempDir()
	if code, msg := post(t, srv, "/kv/write", `{"set":{"a":"global note"}}`); code != 200 {
		t.Fatalf("write without a project: %d %q", code, msg)
	}
	if code, msg := post(t, srv, "/kv/write", `{"cwd":`+strconv.Quote(cwd)+`,"set":{"a":"cwd note"}}`); code != 200 {
		t.Fatalf("write with a cwd: %d %q", code, msg)
	}
	if code, msg := post(t, srv, "/kv/link", `{"add":[{"s":"a","p":"see_also","o":"x"}]}`); code != 200 {
		t.Fatalf("link without a project: %d %q", code, msg)
	}
	if code, msg := post(t, srv, "/kv/read", `{"prefixes":[""]}`); code != 200 || !strings.Contains(msg, "global note") || strings.Contains(msg, "cwd note") {
		t.Errorf("read without a project is the global notes: %d %q", code, msg)
	}
	if code, msg := post(t, srv, "/kv/read", `{"cwd":`+strconv.Quote(cwd)+`,"prefixes":[""]}`); code != 200 || !strings.Contains(msg, "cwd note") || strings.Contains(msg, "global note") {
		t.Errorf("read with a cwd is that directory's project: %d %q", code, msg)
	}
	// the search has no embedder in this server: its project is resolved by the same function
	if _, got := requestProject(context.Background(), project.FromCwd, st, "", ""); got != store.GlobalProject {
		t.Errorf("search without a project: %q", got)
	}
	if code, _ := post(t, srv, "/kv/write", `{"project":"*","set":{"a":"b"}}`); code != 400 {
		t.Errorf("a write for every project: %d", code)
	}
}

func TestOneProjectsNotesAreNotAnothersAcrossTheSocket(t *testing.T) {
	srv, _ := server(t)
	postOwn(t, srv, "alpha", "/kv/write", `{"project":"alpha","set":{"now/x":"alpha's","global/rule/r":"everyone's"}}`)
	read := func(project string) string {
		// each read from a caller in that project's own folder: beta, holding nothing yet, is its caller's own
		_, body := postOwn(t, srv, project, "/kv/read", `{"project":"`+project+`","prefixes":[""]}`)
		return body
	}
	if b := read("alpha"); !strings.Contains(b, "alpha's") || !strings.Contains(b, "everyone's") {
		t.Errorf("alpha: %s", b)
	}
	if b := read("beta"); strings.Contains(b, "alpha's") || !strings.Contains(b, "everyone's") {
		t.Errorf("beta: %s", b)
	}
	if _, b := post(t, srv, "/kv/read", `{"project":"*","prefixes":[""]}`); !strings.Contains(b, "alpha's") {
		t.Errorf("every project: %s", b)
	}
}

func TestArchiveFlipAcrossTheSocket(t *testing.T) {
	srv, st := server(t)
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, r := range []store.Row{
		{UUID: "a", Session: "s", Source: "f", Time: at, End: at, Words: "room a", Answer: "first", Sha: "a", Text: "a", Archived: true, Refs: []string{"ent:x"}},
		{UUID: "b", Session: "s", Source: "f", Time: at, End: at, Words: "room b", Answer: "second", Sha: "b", Text: "b", Archived: true, Refs: []string{"ent:x"}},
	} {
		if err := st.Apply(ctx, "f-"+r.UUID, []store.Row{r}, store.Cursor{}); err != nil {
			t.Fatal(err)
		}
	}
	if code, msg := post(t, srv, "/archive", `{"id":1,"archived":false}`); code != 400 || !strings.Contains(msg, "needs a why") {
		t.Fatalf("no why: %d %s", code, msg)
	}
	code, body := post(t, srv, "/archive", `{"id":1,"archived":false,"why":"checked"}`)
	var got store.Restored
	if code != 200 || json.Unmarshal([]byte(body), &got) != nil || !got.Changed || len(got.Neighbours) != 1 || got.Neighbours[0].ID != 2 || !strings.Contains(got.Neighbours[0].Line, "room b") {
		t.Fatalf("%d %s", code, body)
	}
}

// stale 1 returns only the notes gone old: here under the made-up stale prefixes the roles name, past stale_after.
func TestKVReadStaleOneReturnsOnlyTheStaleKeys(t *testing.T) {
	srv, st := server(t)
	st.KVWrite(testCtx, store.GlobalProject, map[string]string{"system/stale": "state/ wait/", "system/stale_after": "2h"}, nil)
	st.KVWrite(testCtx, "p", map[string]string{"state/a": "x", "wait/b": "y", "fact/c": "z"}, nil)
	later := time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339) // read as they stand then: state/ and wait/ went stale
	read := `{"project":"p","prefixes":["state/","wait/","fact/"],"at":"` + later + `"`
	code, body := post(t, srv, "/kv/read", read+`,"stale":1}`)
	var got []store.KV
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != 200 || len(got) != 2 || got[0].Key != "state/a" || got[1].Key != "wait/b" {
		t.Fatalf("%d %s %v", code, body, err)
	}
	if _, body = post(t, srv, "/kv/read", read+`}`); strings.Count(body, `"key"`) != 3 {
		t.Fatalf("without stale every key: %s", body)
	}
	if code, _ = post(t, srv, "/kv/read", `{"project":"p","prefixes":[""],"stale":2}`); code != 400 {
		t.Fatalf("stale 2: %d", code)

	}
}
func TestKVReadStaleListsOnlyTheNotesPastTheirExpiryAndSoftDeleteIsFound(t *testing.T) {
	srv, _ := server(t)
	if code, body := post(t, srv, "/kv/write", `{"set":{"fact/a":"v","fact/b":"v"},"expires":{"fact/a":"1h"}}`); code != 200 {
		t.Fatalf("write: %d %s", code, body)
	}
	if code, body := post(t, srv, "/kv/write", `{"set":{"fact/c":"v"},"expires":{"fact/zz":"1h"}}`); code != 400 {
		t.Fatalf("an expiry for a key not in set: %d %s", code, body)
	}
	at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	code, body := post(t, srv, "/kv/read", `{"prefixes":[""],"stale":1,"at":"`+at+`"}`)
	if code != 200 || !strings.Contains(body, `"fact/a"`) || strings.Contains(body, `"fact/b"`) || !strings.Contains(body, `"expires_at"`) {
		t.Fatalf("stale read: %d %s: want fact/a only", code, body)
	}
	post(t, srv, "/kv/write", `{"del":["fact/a"]}`)
	if _, body := post(t, srv, "/kv/read", `{"prefixes":["fact/"]}`); strings.Contains(body, `"fact/a"`) {
		t.Fatalf("a deleted note shows in a plain read: %s", body)
	}
	if _, body := post(t, srv, "/kv/read", `{"prefixes":["fact/"],"with_deleted":true}`); !strings.Contains(body, `"fact/a"`) || !strings.Contains(body, `"deleted_at"`) {
		t.Fatalf("with_deleted: %s", body)
	}
}

func TestKVWriteConditionsOverTheSocket(t *testing.T) {
	srv, _ := server(t)
	if code, body := postOwn(t, srv, "alpha", "/kv/write", `{"set":{"task/adr/3":"mine"},"if_absent":["task/adr/3"],"project":"alpha"}`); code != 200 {
		t.Fatalf("first claim: %d %s", code, body)
	}
	code, body := post(t, srv, "/kv/write", `{"set":{"task/adr/3":"yours"},"if_absent":["task/adr/3"],"project":"alpha"}`)
	if code != 400 || !strings.Contains(body, "mine") || !strings.Contains(body, "alpha") {
		t.Fatalf("second claim: %d %s: want a refusal naming the value and the writer", code, body)
	}
	if code, body := post(t, srv, "/kv/write", `{"set":{"task/adr/3":"next"},"if_value":{"task/adr/3":"mine"},"project":"alpha"}`); code != 200 {
		t.Fatalf("swap: %d %s", code, body)
	}
	if code, _ := post(t, srv, "/kv/write", `{"set":{"task/adr/3":"x"},"if_value":{"task/adr/3":"mine"},"project":"alpha"}`); code != 400 {
		t.Fatalf("a stale swap: %d", code)
	}
	if _, body := post(t, srv, "/kv/read", `{"keys":["task/adr/3"],"project":"alpha"}`); !strings.Contains(body, `"next"`) {
		t.Fatalf("%s", body)
	}
}

func TestKVReadKeysOnlyHasNoValueAndChangedSinceFiltersOnTheLastRow(t *testing.T) {
	srv, _ := server(t)
	post(t, srv, "/kv/write", `{"set":{"fact/a":"first value","fact/b":"second","now/c":"third"}}`)
	time.Sleep(20 * time.Millisecond)
	mid := time.Now().UTC().Format(time.RFC3339Nano)
	time.Sleep(20 * time.Millisecond)
	post(t, srv, "/kv/write", `{"set":{"fact/b":"second, again"},"del":["fact/a"]}`)

	_, body := post(t, srv, "/kv/read", `{"prefixes":["fact/"],"keys_only":true}`)
	var got []map[string]any
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got) != 1 {
		t.Fatalf("%s %v", body, err)
	}
	if _, has := got[0]["value"]; has || got[0]["key"] != "fact/b" || got[0]["bytes"] != float64(len("second, again")) || got[0]["age"] == nil {
		t.Fatalf("keys_only: key, age, bytes and no value: %s", body)
	}
	_, body = post(t, srv, "/kv/read", `{"prefixes":[""],"changed_since":"`+mid+`"}`)
	if strings.Contains(body, "now/c") || strings.Contains(body, "fact/a") || !strings.Contains(body, "fact/b") {
		t.Fatalf("only the key written since (a deleted key only with with_deleted): %s", body)
	}
	_, body = post(t, srv, "/kv/read", `{"prefixes":[""],"changed_since":"`+mid+`","with_deleted":true,"keys_only":true}`)
	if !strings.Contains(body, "fact/a") || !strings.Contains(body, "deleted_at") || strings.Contains(body, "now/c") {
		t.Fatalf("a delete since counts: %s", body)
	}
	_, body = post(t, srv, "/kv/read", `{"prefixes":[""],"changed_since":"1h"}`)
	if !strings.Contains(body, "now/c") || !strings.Contains(body, "fact/b") {
		t.Fatalf("a span counts back from now: %s", body)
	}
	if _, body = post(t, srv, "/kv/read", `{"prefixes":[""],"changed_since":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`"}`); strings.TrimSpace(body) != "[]" {
		t.Fatalf("the future is an empty list: %s", body)
	}
	if code, _ := post(t, srv, "/kv/read", `{"prefixes":[""],"changed_since":"yesterday"}`); code != 400 {
		t.Fatalf("not a time and not a span: %d", code)
	}
}

func TestKVReadKeysOnlyCombinesWithStale(t *testing.T) {
	srv, _ := server(t)
	post(t, srv, "/kv/write", `{"set":{"fact/a":"v","fact/b":"v"},"expires":{"fact/a":"1h"}}`)
	at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	_, body := post(t, srv, "/kv/read", `{"prefixes":[""],"stale":1,"keys_only":true,"at":"`+at+`"}`)
	if !strings.Contains(body, "fact/a") || strings.Contains(body, "fact/b") || strings.Contains(body, `"value"`) || !strings.Contains(body, `"stale":true`) {
		t.Fatalf("%s", body)
	}
}

func TestKVWriteRefusesAMisspeltGuardAndWarnsOfOtherUnknownFields(t *testing.T) {
	srv, _ := server(t)
	if code, body := post(t, srv, "/kv/write", `{"set":{"a":"v"},"if_abent":["a"]}`); code != 400 || !strings.Contains(body, "if_abent") {
		t.Fatalf("a misspelt or newer condition must not become an unconditional write: %d %s", code, body)
	}
	if _, body := post(t, srv, "/kv/read", `{"keys":["a"]}`); strings.TrimSpace(body) != "[]" {
		t.Fatalf("nothing written: %s", body)
	}
	// two-release rule: a field that was ignored before is still accepted, with a warning, and refused in a later release
	code, body := post(t, srv, "/kv/write", `{"set":{"a":"v"},"bogus":1}`)
	if code != 200 || !strings.Contains(body, "bogus") || !strings.Contains(body, `"written":1`) {
		t.Fatalf("an unknown field: written, with a warning that names it: %d %s", code, body)
	}
}

func TestKVReadChangedSinceCountsSpansFromAtAndMeansTheLastRow(t *testing.T) {
	srv, _ := server(t)
	if code, body := post(t, srv, "/kv/write", `{"set":{"fact/a":"v"}}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	at := time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)
	if _, body := post(t, srv, "/kv/read", `{"prefixes":[""],"at":"`+at+`","changed_since":"1h"}`); strings.TrimSpace(body) != "[]" {
		t.Fatalf("read as of at (3 h later), 1h back from at does not reach the write: %s", body)
	}
	if _, body := post(t, srv, "/kv/read", `{"prefixes":[""],"at":"`+at+`","changed_since":"4h"}`); !strings.Contains(body, "fact/a") {
		t.Fatalf("4h back from at does: %s", body)
	}
	time.Sleep(20 * time.Millisecond)
	mid := time.Now().UTC().Format(time.RFC3339Nano)
	time.Sleep(20 * time.Millisecond)
	post(t, srv, "/kv/write", `{"del":["fact/a"]}`)
	post(t, srv, "/kv/write", `{"set":{"fact/a":"again"}}`)
	if _, body := post(t, srv, "/kv/read", `{"prefixes":[""],"changed_since":"`+mid+`"}`); !strings.Contains(body, `"again"`) {
		t.Fatalf("deleted and written again since: the last row is a live write: %s", body)
	}
}

func TestKVBodyOverTheSocket(t *testing.T) {
	srv, _ := server(t)
	if code, body := post(t, srv, "/kv/write", `{"set":{"lib/n":"head"},"body":{"lib/n":"first\nsecond"}}`); code != 200 {
		t.Fatalf("write: %d %s", code, body)
	}
	if code, _ := post(t, srv, "/kv/write", `{"set":{"lib/m":"head"},"body":{"lib/zz":"x"}}`); code != 400 {
		t.Fatalf("a body for a key not in set: %d", code)
	}
	_, body := post(t, srv, "/kv/read", `{"keys":["lib/n"]}`)
	if !strings.Contains(body, `"has_body":true`) || strings.Contains(body, "first") {
		t.Fatalf("without full: %s", body)
	}
	_, body = post(t, srv, "/kv/read", `{"keys":["lib/n"],"full":true}`)
	if !strings.Contains(body, `"body":"first\nsecond"`) {
		t.Fatalf("with full: %s", body)
	}
	_, body = post(t, srv, "/kv/read", `{"keys":["lib/n"],"keys_only":true,"full":true}`)
	if strings.Contains(body, "first") || strings.Contains(body, `"value"`) || !strings.Contains(body, `"bytes":16`) { // "head" 4 + "first\nsecond" 12
		t.Fatalf("keys_only counts head + body and shows neither: %s", body)
	}
}

func TestKVWriteTreatsEveryWayOfSpellingAGuardAsAGuard(t *testing.T) {
	srv, _ := server(t)
	post(t, srv, "/kv/write", `{"set":{"k":"first"}}`)
	for _, field := range []string{"if-absent", "ifabsent", "IfAbsent", "if_absent_", "absent", "if_value_x"} {
		if code, body := post(t, srv, "/kv/write", `{"set":{"k":"second"},"`+field+`":["k"]}`); code != 400 {
			t.Errorf("%q: %d %s: a guard in another spelling must refuse, not write without it", field, code, body)
		}
	}
	// the decoder reads names without regard to case, so IF_ABSENT is the guard and is applied
	if code, _ := post(t, srv, "/kv/write", `{"set":{"k":"second"},"IF_ABSENT":["k"]}`); code != 400 {
		t.Errorf("IF_ABSENT applies as if_absent: %d", code)
	}
	if _, body := post(t, srv, "/kv/read", `{"keys":["k"]}`); !strings.Contains(body, `"first"`) {
		t.Fatalf("nothing overwrote it: %s", body)
	}
	if code, body := post(t, srv, "/kv/write", `{"set":{"k":"third"},"IF_ABSENT_NOT":1}`); code != 200 || !strings.Contains(body, "IF_ABSENT_NOT") {
		t.Logf("a field that only looks a bit like a guard is judged by name: %d %s", code, body)
	}
}

func TestKVWriteRefusesABodyOfAbsurdSize(t *testing.T) {
	srv, _ := server(t)
	huge := `{"set":{"k":"v"},"pad":"` + strings.Repeat("x", 5<<20) + `"}`
	if code, _ := post(t, srv, "/kv/write", huge); code != 400 && code != 413 {
		t.Fatalf("5 MiB: %d", code)
	}
}

// A key that a live supersedes link points at is old: a walk marks it superseded_by, on a reached key and on a named one,
// so a reader never quotes it as current. Without a context the order is the walk's; follow 1 carries no mark.
func TestKVReadWalkMarksSupersededKeys(t *testing.T) {
	srv, st := server(t)
	ctx := testCtx
	st.KVWrite(ctx, "p", map[string]string{"rule/a": "A now", "rule/b": "B was", "rule/c": "C was before"}, nil)
	if err := st.KVLink(ctx, "p", []store.Link{{S: "rule/a", P: "supersedes", O: "rule/b"}, {S: "rule/b", P: "supersedes", O: "rule/c"}}, nil); err != nil {
		t.Fatal(err)
	}
	_, body := post(t, srv, "/kv/read", `{"project":"p","keys":["rule/a"],"follow":3}`)
	var w KVReadWalk
	if err := json.Unmarshal([]byte(body), &w); err != nil || len(w.Keys) != 1 || w.Keys[0].SupersededBy != nil || len(w.Reached) != 2 {
		t.Fatalf("%v %s", err, body)
	}
	if r := w.Reached[0]; r.Key != "rule/b" || !slices.Equal(r.SupersededBy, []string{"rule/a"}) {
		t.Fatalf("b: %+v", r)
	}
	if r := w.Reached[1]; r.Key != "rule/c" || !slices.Equal(r.SupersededBy, []string{"rule/b"}) {
		t.Fatalf("c: %+v", r)
	}
	_, body = post(t, srv, "/kv/read", `{"project":"p","keys":["rule/b"],"follow":2}`)
	if err := json.Unmarshal([]byte(body), &w); err != nil || len(w.Keys) != 1 || !slices.Equal(w.Keys[0].SupersededBy, []string{"rule/a"}) {
		t.Fatalf("a named key that is superseded: %s", body)
	}
	if _, body = post(t, srv, "/kv/read", `{"project":"p","keys":["rule/b"],"follow":1}`); strings.Contains(body, "superseded_by") {
		t.Fatalf("follow 1 unchanged: %s", body)
	}
}

// Ranked by a context, the current key of a chain comes first though the old ones fit the words better.
func TestKVReadRankPutsTheCurrentKeyOfAChainFirst(t *testing.T) {
	srv, st := server(t)
	ctx := testCtx
	st.KVWrite(ctx, "p", map[string]string{"rule/a": "A now", "rule/b": "B was", "rule/c": "C was before", "rule/d": "D"}, nil)
	if err := st.KVLink(ctx, "p", []store.Link{{S: "rule/a", P: "supersedes", O: "rule/b"}, {S: "rule/b", P: "supersedes", O: "rule/c"},
		{S: "rule/d", P: "see_also", O: "rule/a"}, {S: "rule/d", P: "see_also", O: "rule/b"}, {S: "rule/d", P: "see_also", O: "rule/c"}}, nil); err != nil {
		t.Fatal(err)
	}
	_, body := post(t, srv, "/kv/read", `{"project":"p","keys":["rule/d"],"follow":2,"context":"was"}`)
	var w KVReadWalk
	if err := json.Unmarshal([]byte(body), &w); err != nil || len(w.Reached) != 3 || w.Reached[0].Key != "rule/a" || w.Reached[0].SupersededBy != nil ||
		len(w.Reached[1].SupersededBy) != 1 || len(w.Reached[2].SupersededBy) != 1 || !slices.Contains(w.RankWhy, "superseded: 2 ranked below the current keys") {
		t.Fatalf("%v %s", err, body)
	}
}

// by over HTTP: /kv/link takes {s,p,o,by}; a body without by (an older client) writes by unknown; /kv/read follow 1 and a
// walk (follow 2) return by where it was given and no by field where not.
func TestKVLinkByOverHTTPReadBackByFollowAndWalk(t *testing.T) {
	srv, st := server(t)
	st.KVWrite(testCtx, "p", map[string]string{"rule/a": "A", "rule/b": "B", "rule/c": "C"}, nil)
	if code, body := post(t, srv, "/kv/link", `{"project":"p","add":[{"s":"rule/a","p":"see_also","o":"rule/b","by":"src"},{"s":"rule/b","p":"affects","o":"rule/c"}]}`); code != 200 {
		t.Fatalf("link: %d %s", code, body)
	}
	if code, body := post(t, srv, "/kv/link", `{"project":"p","add":[{"s":"rule/c","p":"see_also","o":"rule/a","by":"bot"}]}`); code != 400 || !strings.Contains(body, "by") {
		t.Fatalf("a by outside m, me, src: %d %s", code, body)
	}
	_, body := post(t, srv, "/kv/read", `{"project":"p","keys":["rule/b"],"follow":1}`)
	var got []store.KV
	if err := json.Unmarshal([]byte(body), &got); err != nil || len(got) != 1 || len(got[0].In) != 1 || got[0].In[0] != (store.Edge{S: "rule/a", P: "see_also", By: "src"}) ||
		len(got[0].Out) != 1 || got[0].Out[0] != (store.Edge{P: "affects", O: "rule/c"}) || strings.Count(body, `"by"`) != 1 {
		t.Fatalf("follow 1: %v %s", err, body)
	}
	_, body = post(t, srv, "/kv/read", `{"project":"p","keys":["rule/c"],"follow":3}`)
	var w KVReadWalk
	if err := json.Unmarshal([]byte(body), &w); err != nil || len(w.Reached) != 2 || w.Reached[0].Via.By != "" || w.Reached[1].Via != (store.Via{S: "rule/a", P: "see_also", O: "rule/b", Inverse: "", By: "src"}) {
		t.Fatalf("walk: %v %s", err, body)
	}
	if strings.Count(body, `"by"`) != 1 { // the via that reached rule/a; rule/c's own edges and the other via have none
		t.Fatalf("an edge or via with no by carries no by field: %s", body)
	}
}

// The server says how many links carried a by; a server from before by answers without it, and the client then says the
// by was dropped (the edges are written): never a silent unknown where the caller sent a word.
func TestClientKVLinkSaysWhenAnOlderServerDroppedBy(t *testing.T) {
	ctx := testCtx
	_, st := server(t)
	st.KVWrite(ctx, "p", map[string]string{"rule/a": "A", "rule/b": "B"}, nil)
	serve := func(h http.Handler) *Client {
		sock := filepath.Join(testenv.SockDir(t), "s.sock")
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		hs := &http.Server{Handler: h}
		go hs.Serve(ln)
		t.Cleanup(func() { hs.Close() })
		return NewClient(sock)
	}
	c := serve(Handler(&search.Service{Store: st}, nil))
	req := KVLinkRequest{Project: "p", Add: []store.Link{{S: "rule/a", P: "see_also", O: "rule/b", By: "owner"}, {S: "rule/b", P: "see_also", O: "chat:1"}}}
	if out, err := c.KVLink(ctx, req); err != nil || !reflect.DeepEqual(out, KVLinkResponse{Added: 2, Stated: 1}) {
		t.Fatalf("this server: %+v %v", out, err)
	}
	old := serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"added":2,"deleted":0}`)) /* a fake server: its write error is the test client's to see */
	}))
	if _, err := old.KVLink(ctx, req); err == nil || !strings.Contains(err.Error(), "dropped by on 1") {
		t.Fatalf("an older server: %v", err)
	}
	req.Add[0].By = ""
	if _, err := old.KVLink(ctx, req); err != nil {
		t.Fatalf("no by sent, nothing to drop: %v", err)
	}
	// a delete's by is not kept, so it is not counted: a new server answers stated 0 and the client takes it
	if out, err := c.KVLink(ctx, KVLinkRequest{Project: "p", Del: []store.Link{{S: "rule/b", P: "see_also", O: "chat:1", By: "owner"}}}); err != nil || !reflect.DeepEqual(out, KVLinkResponse{Deleted: 1}) {
		t.Fatalf("a delete with by: %+v %v", out, err)
	}
}
