// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// One resolver for every project argument, pinned door by door: each door a client has (the CLI's q push and kv dump,
// the MCP tools kv_read, kv_write and kv_link, a link's o_project, a read's linked_to_project) is sent every form a
// project is named by, shaped as that client sends it, and the answer is the project the call acted in, read back from
// the store, or a refusal. A name the store does not know never makes a project: Store.Projects counts the same after a
// refusal. All data is made up: aliases alpha, beta and home, roots under /w, keys of repeated hex digits.

var (
	paKeyA = "a1a1a1a" + strings.Repeat("1", 33) // alias alpha, root /w/alpha
	paKeyB = "b2b2b2b" + strings.Repeat("2", 33) // alias beta, root /w/beta/sub
	paKeyH = "c3c3c3c" + strings.Repeat("3", 33) // alias home, root /w/home: the MCP server's own project
	paKeyN = "d4d4d4d" + strings.Repeat("4", 33) // a whole key no row names yet
)

// paLit is a caller's own literal default (its CHATLOG_PROJECT), unknown to the store.
const paLit = "agent-x"

// The doors, named as a person calls them.
const (
	paQPush    = "cli q push"
	paDump     = "cli kv dump"
	paRead     = "mcp kv_read"
	paWrite    = "mcp kv_write"
	paLink     = "mcp kv_link"
	paOProject = "mcp kv_link o_project"
	paLinked   = "mcp kv_read linked_to_project"
)

// paIn is one call: Arg is the form under test (the o_project or linked_to_project; for the other doors it is the
// request's project and Project repeats it), Project and Cwd the request's fields, Own the OwnProjectHeader ("" none).
type paIn struct{ Arg, Project, Cwd, Own string }

// paWant is what the call does: Key the project it acted in ("*" a read of every project; for the o_project door the
// o_project as stored, "" the link's own project), or Refused with a 400 whose text holds every word of Names; Added is
// how many projects Store.Projects lists after the call more than before it.
type paWant struct {
	Key     string
	Refused bool
	Names   []string
	Added   int
}

// paCLI is a CLI command run with --project p in /w/home: the request names p and sends its cwd (a path relative to it
// resolves there), and no own header.
func paCLI(p string) paIn { return paIn{Arg: p, Project: p, Cwd: "/w/home"} }

// paCLIOwn is a CLI command run without --project in a folder whose project is the literal paLit: it sends its cwd.
func paCLIOwn() paIn { return paIn{Cwd: "/w/lit"} }

// paCLIOwnNamed is a CLI command run with --project paLit in a folder whose project is paLit: it names its own literal
// default and sends its cwd, but no own header.
func paCLIOwnNamed() paIn { return paIn{Arg: paLit, Project: paLit, Cwd: "/w/lit"} }

// paMCP is an MCP tool call naming p, from the server started in /w/home: its root as the cwd, its key in the header.
func paMCP(p string) paIn { return paIn{Arg: p, Project: p, Cwd: "/w/home", Own: paKeyH} }

// paMCPOwn is an MCP tool call from a server whose default is the literal paLit (no root): it names its own default.
func paMCPOwn() paIn { return paIn{Arg: paLit, Project: paLit, Own: paLit} }

// paObj is a link (o_project) or a linked read (linked_to_project) naming o, from the server started in /w/home.
func paObj(o string) paIn { return paIn{Arg: o, Project: paKeyH, Cwd: "/w/home", Own: paKeyH} }

// paObjOwn names the caller's own literal default both as its project and as the object's.
func paObjOwn() paIn { return paIn{Arg: paLit, Project: paLit, Own: paLit} }

func paKey(k string) paWant            { return paWant{Key: k} }
func paNew(k string) paWant            { return paWant{Key: k, Added: 1} }
func paRefused(names ...string) paWant { return paWant{Refused: true, Names: names} }
func paUnknownWord() paWant            { return paRefused("alpha", "beta") }
func paUnknownPath() paWant            { return paRefused("alpha") }

// paFromCwd is the cwd resolver the server is given: no git, two made-up folders.
func paFromCwd(cwd string, _ project.Cache) project.ID {
	switch cwd {
	case "/w/home":
		return project.ID{Key: paKeyH, Name: "home", Root: "/w/home"}
	case "/w/lit":
		return project.ID{Key: paLit, Name: paLit}
	}
	return project.ID{Key: "unexpected-cwd", Name: "unexpected-cwd"}
}

func TestProjargMatrixEveryDoorEveryForm(t *testing.T) {
	cells := []struct {
		door, form string
		in         paIn
		want       paWant
	}{
		{paQPush, "alias", paCLI("alpha"), paKey(paKeyA)},
		{paQPush, "short sha", paCLI("a1a1a1a"), paKey(paKeyA)},
		{paQPush, "whole key known", paCLI(paKeyB), paKey(paKeyB)},
		{paQPush, "new whole key", paCLI(paKeyN), paNew(paKeyN)},
		{paQPush, "absolute path of a known root", paCLI("/w/beta/sub"), paKey(paKeyB)},
		{paQPush, "absolute path inside a known root", paCLI("/w/alpha/docs"), paKey(paKeyA)},
		{paQPush, "relative path", paCLI("../alpha"), paKey(paKeyA)},
		{paQPush, "unknown word", paCLI("nosuch"), paUnknownWord()},
		{paQPush, "unknown absolute path", paCLI("/w/gamma"), paUnknownPath()},
		{paQPush, `"*"`, paCLI("*"), paRefused()},
		{paQPush, "global", paCLI("global"), paKey("global")},
		{paQPush, "own default", paCLIOwn(), paNew(paLit)},
		{paQPush, "own default named", paCLIOwnNamed(), paNew(paLit)},

		{paDump, "alias", paCLI("alpha"), paKey(paKeyA)},
		{paDump, "short sha", paCLI("a1a1a1a"), paKey(paKeyA)},
		{paDump, "whole key known", paCLI(paKeyB), paKey(paKeyB)},
		{paDump, "new whole key", paCLI(paKeyN), paKey(paKeyN)},
		{paDump, "absolute path of a known root", paCLI("/w/beta/sub"), paKey(paKeyB)},
		{paDump, "absolute path inside a known root", paCLI("/w/alpha/docs"), paKey(paKeyA)},
		{paDump, "relative path", paCLI("../alpha"), paKey(paKeyA)},
		{paDump, "unknown word", paCLI("nosuch"), paUnknownWord()},
		{paDump, "unknown absolute path", paCLI("/w/gamma"), paUnknownPath()},
		{paDump, `"*"`, paCLI("*"), paKey("*")},
		{paDump, "global", paCLI("global"), paKey("global")},
		{paDump, "own default", paCLIOwn(), paKey(paLit)},
		{paDump, "own default named", paCLIOwnNamed(), paKey(paLit)},

		{paRead, "alias", paMCP("alpha"), paKey(paKeyA)},
		{paRead, "short sha", paMCP("a1a1a1a"), paKey(paKeyA)},
		{paRead, "whole key known", paMCP(paKeyB), paKey(paKeyB)},
		{paRead, "new whole key", paMCP(paKeyN), paKey(paKeyN)},
		{paRead, "absolute path of a known root", paMCP("/w/beta/sub"), paKey(paKeyB)},
		{paRead, "absolute path inside a known root", paMCP("/w/alpha/docs"), paKey(paKeyA)},
		{paRead, "relative path", paMCP("../alpha"), paKey(paKeyA)},
		{paRead, "unknown word", paMCP("nosuch"), paUnknownWord()},
		{paRead, "unknown absolute path", paMCP("/w/gamma"), paUnknownPath()},
		{paRead, `"*"`, paMCP("*"), paKey("*")},
		{paRead, "global", paMCP("global"), paKey("global")},
		{paRead, "own default", paMCPOwn(), paKey(paLit)},

		{paWrite, "alias", paMCP("alpha"), paKey(paKeyA)},
		{paWrite, "short sha", paMCP("a1a1a1a"), paKey(paKeyA)},
		{paWrite, "whole key known", paMCP(paKeyB), paKey(paKeyB)},
		{paWrite, "new whole key", paMCP(paKeyN), paNew(paKeyN)},
		{paWrite, "absolute path of a known root", paMCP("/w/beta/sub"), paKey(paKeyB)},
		{paWrite, "absolute path inside a known root", paMCP("/w/alpha/docs"), paKey(paKeyA)},
		{paWrite, "relative path", paMCP("../alpha"), paKey(paKeyA)},
		{paWrite, "unknown word", paMCP("nosuch"), paUnknownWord()},
		{paWrite, "unknown absolute path", paMCP("/w/gamma"), paUnknownPath()},
		{paWrite, `"*"`, paMCP("*"), paRefused()},
		{paWrite, "global", paMCP("global"), paKey("global")},
		{paWrite, "own default", paMCPOwn(), paNew(paLit)},

		// links are no notes: a link alone adds no project to Store.Projects. A link's subject must be a note of its
		// scope or a global one: fact/s is a global note, so a new whole key and the caller's own literal default, both
		// accepted as the request's project, take the link.
		{paLink, "alias", paMCP("alpha"), paKey(paKeyA)},
		{paLink, "short sha", paMCP("a1a1a1a"), paKey(paKeyA)},
		{paLink, "whole key known", paMCP(paKeyB), paKey(paKeyB)},
		{paLink, "new whole key", paMCP(paKeyN), paKey(paKeyN)},
		{paLink, "absolute path of a known root", paMCP("/w/beta/sub"), paKey(paKeyB)},
		{paLink, "absolute path inside a known root", paMCP("/w/alpha/docs"), paKey(paKeyA)},
		{paLink, "relative path", paMCP("../alpha"), paKey(paKeyA)},
		{paLink, "unknown word", paMCP("nosuch"), paUnknownWord()},
		{paLink, "unknown absolute path", paMCP("/w/gamma"), paUnknownPath()},
		{paLink, `"*"`, paMCP("*"), paRefused()},
		{paLink, "global", paMCP("global"), paKey("global")},
		{paLink, "own default", paMCPOwn(), paKey(paLit)},

		// an added link's object must live in a project the store knows: a new whole key is refused there; an o_project
		// naming the link's own project (here the caller's own literal) is the same edge as one without it
		{paOProject, "alias", paObj("alpha"), paKey(paKeyA)},
		{paOProject, "short sha", paObj("a1a1a1a"), paKey(paKeyA)},
		{paOProject, "whole key known", paObj(paKeyB), paKey(paKeyB)},
		{paOProject, "new whole key", paObj(paKeyN), paRefused()},
		{paOProject, "absolute path of a known root", paObj("/w/beta/sub"), paKey(paKeyB)},
		{paOProject, "absolute path inside a known root", paObj("/w/alpha/docs"), paKey(paKeyA + "/docs")},
		{paOProject, "relative path", paObj("../alpha"), paKey(paKeyA)},
		{paOProject, "unknown word", paObj("nosuch"), paUnknownWord()},
		{paOProject, "unknown absolute path", paObj("/w/gamma"), paUnknownPath()},
		{paOProject, `"*"`, paObj("*"), paRefused()},
		{paOProject, "global", paObj("global"), paRefused()},
		{paOProject, "own default", paObjOwn(), paKey("")},

		// a read of the links into another project names one the store knows, as an add does: a new whole key is refused
		{paLinked, "alias", paObj("alpha"), paKey(paKeyA)},
		{paLinked, "short sha", paObj("a1a1a1a"), paKey(paKeyA)},
		{paLinked, "whole key known", paObj(paKeyB), paKey(paKeyB)},
		{paLinked, "new whole key", paObj(paKeyN), paRefused("names no project")},
		{paLinked, "absolute path of a known root", paObj("/w/beta/sub"), paKey(paKeyB)},
		{paLinked, "absolute path inside a known root", paObj("/w/alpha/docs"), paKey(paKeyA + "/docs")},
		{paLinked, "relative path", paObj("../alpha"), paKey(paKeyA)},
		{paLinked, "unknown word", paObj("nosuch"), paUnknownWord()},
		{paLinked, "unknown absolute path", paObj("/w/gamma"), paUnknownPath()},
		{paLinked, `"*"`, paObj("*"), paRefused()},
		{paLinked, "global", paObj("global"), paRefused()},
		{paLinked, "own default", paObjOwn(), paKey("")},
	}
	for _, c := range cells {
		t.Run(c.door+"/"+c.form, func(t *testing.T) {
			st, h, rec := paServer(t)
			before := paProjects(t, st)
			path, body := paRequest(t, c.door, c.in)
			req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
			if c.in.Own != "" {
				req.Header.Set(OwnProjectHeader, c.in.Own)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if added := paProjects(t, st) - before; added != c.want.Added {
				t.Errorf("projects added: %d, want %d (%s)", added, c.want.Added, w.Body)
			}
			if c.want.Refused {
				if w.Code != http.StatusBadRequest {
					t.Fatalf("want the refusal's 400, got %d %s", w.Code, w.Body)
				}
				for _, n := range c.want.Names {
					if !strings.Contains(w.Body.String(), n) {
						t.Errorf("the refusal names no %q: %s", n, w.Body)
					}
				}
				return
			}
			if w.Code != http.StatusOK {
				t.Fatalf("want 200, got %d %s", w.Code, w.Body)
			}
			paActedIn(t, st, rec, c.door, c.in, c.want.Key, w.Body.Bytes())
		})
	}
}

// paServer is a store holding alpha, beta and home (aliases, roots in the root cache, one note fact/who in alpha and
// beta, in home two notes linked to fact/who in alpha and in beta, and a link subject fact/s in each and in the global
// notes), served by the handler with the fake cwd resolver.
func paServer(t *testing.T) (*store.Store, http.Handler, *kvq.Recorder) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "chatlog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := t.Context()
	for key, alias := range map[string]string{paKeyA: "alpha", paKeyB: "beta", paKeyH: "home"} {
		if err := st.AddAlias(ctx, key, alias); err != nil {
			t.Fatal(err)
		}
	}
	st.PutRootKey("/w/alpha", paKeyA)
	st.PutRootKey("/w/beta/sub", paKeyB)
	st.PutRootKey("/w/home", paKeyH)
	for key, set := range map[string]map[string]string{
		paKeyA:              {"fact/who": "alpha", "fact/s": "a link's subject"},
		paKeyB:              {"fact/who": "beta", "fact/s": "a link's subject"},
		paKeyH:              {"fact/sA": "links to alpha's fact/who", "fact/sB": "links to beta's fact/who", "fact/s": "a link's subject"},
		store.GlobalProject: {"fact/s": "a link's subject"},
	} {
		if _, err := st.KVWrite(ctx, key, set, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.KVLink(ctx, paKeyH, []store.Link{
		{S: "fact/sA", P: "applies_to", O: "fact/who", OProject: paKeyA},
		{S: "fact/sB", P: "applies_to", O: "fact/who", OProject: paKeyB},
	}, nil); err != nil {
		t.Fatal(err)
	}
	rec := &kvq.Recorder{}
	return st, Serve(ServeIn{Svc: &search.Service{Store: st}, Notify: rec, FromCwd: paFromCwd}), rec
}

// paRequest is the request a door sends, as its client shapes it.
func paRequest(t *testing.T, door string, in paIn) (string, []byte) {
	t.Helper()
	var path string
	var v any
	switch door {
	case paQPush:
		path, v = "/kv/queue", kvq.Request{Op: "push", Project: in.Project, Cwd: in.Cwd, Prefix: "agent/x", Item: "cell"}
	case paDump:
		path, v = "/kv/read", KVReadRequest{Project: in.Project, Cwd: in.Cwd, Prefixes: []string{"fact/"}, Full: true, Follow: 1}
	case paRead:
		path, v = "/kv/read", KVReadRequest{Project: in.Project, Cwd: in.Cwd, Prefixes: []string{"fact/"}}
	case paWrite:
		path, v = "/kv/write", KVWriteRequest{Project: in.Project, Cwd: in.Cwd, Set: map[string]string{"fact/cell": "written by the cell"}}
	case paLink:
		path, v = "/kv/link", KVLinkRequest{Project: in.Project, Cwd: in.Cwd, Add: []store.Link{{S: "fact/s", P: "applies_to", O: "fact/o"}}}
	case paOProject:
		path, v = "/kv/link", KVLinkRequest{Project: in.Project, Cwd: in.Cwd, Add: []store.Link{{S: "fact/s", P: "applies_to", O: "fact/who", OProject: in.Arg}}}
	case paLinked:
		path, v = "/kv/read", KVReadRequest{Project: in.Project, Cwd: in.Cwd, LinkedTo: "fact/who", LinkedToProject: in.Arg}
	default:
		t.Fatalf("no door %q", door)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return path, b
}

// paActedIn checks that the call acted in key: the note or link it wrote is read back there, or what it read is that
// project's.
func paActedIn(t *testing.T, st *store.Store, rec *kvq.Recorder, door string, in paIn, key string, body []byte) {
	t.Helper()
	switch door {
	case paQPush:
		if ev := rec.Events(); len(ev) != 1 || ev[0].Project != key {
			t.Errorf("one push event naming %s: %+v", key, ev)
		}
		paHas(t, st, key, "agent/x/000001")
	case paWrite:
		paHas(t, st, key, "fact/cell")
	case paLink:
		paLinkedSubjects(t, st, key, "fact/o", "", []string{"fact/s"})
	case paOProject:
		paLinkedSubjects(t, st, in.Project, "fact/who", key, []string{"fact/s"})
	case paDump, paRead:
		// every project a read may act in has its set: the fact/who values and the keys read (a global note marked
		// @global), so a read in the wrong project, or one that read nothing, cannot pass on a missing entry
		want, ok := map[string]struct{ who, keys []string }{
			paKeyA:              {[]string{"alpha"}, []string{"fact/s", "fact/who"}},
			paKeyB:              {[]string{"beta"}, []string{"fact/s", "fact/who"}},
			"*":                 {[]string{"alpha", "beta"}, []string{"fact/s", "fact/s@global", "fact/sA", "fact/sB", "fact/who"}},
			paKeyN:              {nil, []string{"fact/s@global"}},
			store.GlobalProject: {nil, []string{"fact/s@global"}},
			paLit:               {nil, []string{"fact/s@global"}},
		}[key]
		if !ok {
			t.Fatalf("no expected read for %s", key)
		}
		var who, keys []string
		for _, e := range paKVs(t, body) {
			if e.Key == "fact/who" {
				who = append(who, e.Value)
			}
			k := e.Key
			if e.Project == store.GlobalProject {
				k += "@global"
			}
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
		slices.Sort(who)
		slices.Sort(keys)
		if len(keys) == 0 || !slices.Equal(who, want.who) || !slices.Equal(keys, want.keys) {
			t.Errorf("read fact/who %q and keys %q, want %q and %q (the notes of %s): %s", who, keys, want.who, want.keys, key, body)
		}
	case paLinked:
		// "" is the caller's own literal default and alpha/docs a folder scope of alpha: nothing links into either (home's
		// links point at alpha itself), so their empty answer is the truth, named explicitly
		want, ok := map[string][]string{paKeyA: {"fact/sA"}, paKeyB: {"fact/sB"}, paKeyA + "/docs": {}, "": {}}[key]
		if !ok {
			t.Fatalf("no expected linked read for %q", key)
		}
		var keys []string
		for _, e := range paKVs(t, body) {
			keys = append(keys, e.Key)
		}
		if !slices.Equal(keys, want) {
			t.Errorf("linked to fact/who in %s: %q, want %q", key, keys, want)
		}
	}
}

// paKVs is the notes a read answered with.
func paKVs(t *testing.T, body []byte) []store.KV {
	t.Helper()
	var got []store.KV
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return got
}

// paHas checks that key k lives in project p's own notes (or the global ones, when p is global).
func paHas(t *testing.T, st *store.Store, p, k string) {
	t.Helper()
	ctx := store.WithOwn(t.Context(), p)
	kv, err := st.KVRead(ctx, p, []string{k}, nil, time.Time{})
	if err != nil {
		t.Fatalf("read %s in %s: %v", k, p, err)
	}
	if !slices.ContainsFunc(kv, func(e store.KV) bool {
		return e.Key == k && (e.Project == store.GlobalProject) == (p == store.GlobalProject)
	}) {
		t.Errorf("%s is not in %s: %+v", k, p, kv)
	}
}

// paLinkedSubjects checks that the subjects linked to o (living in oproject) in project p include every one of want.
func paLinkedSubjects(t *testing.T, st *store.Store, p, o, oproject string, want []string) {
	t.Helper()
	ctx := store.WithOwn(t.Context(), p)
	got, err := st.KVLinked(ctx, store.KVLinkedIn{Project: p, O: o, OProject: oproject})
	if err != nil {
		t.Fatalf("links into %s@%s in %s: %v", o, oproject, p, err)
	}
	if slices.ContainsFunc(want, func(s string) bool { return !slices.Contains(got, s) }) {
		t.Errorf("links into %s@%s in %s: %q, want %q", o, oproject, p, got, want)
	}
}

// paProjects is how many projects the store lists.
func paProjects(t *testing.T, st *store.Store) int {
	t.Helper()
	ps, err := st.Projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(ps)
}
