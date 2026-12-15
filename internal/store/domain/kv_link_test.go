// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package domain

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestKvRelation(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvRelationIn
		want KvRelationOut
	}{
		{"fixed_by is solved_by", KvRelationIn{P: "fixed_by"}, KvRelationOut{Relation: "solved_by"}},
		{"solved_by is itself", KvRelationIn{P: "solved_by"}, KvRelationOut{Relation: "solved_by"}},
		{"any other predicate is itself", KvRelationIn{P: "see_also"}, KvRelationOut{Relation: "see_also"}},
	} {
		if got := KvRelation(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestKvPredRank(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvPredRankIn
		want KvPredRankOut
	}{
		{"solved_by first", KvPredRankIn{P: "solved_by"}, KvPredRankOut{Rank: 0}},
		{"fixed_by first too", KvPredRankIn{P: "fixed_by"}, KvPredRankOut{Rank: 0}},
		{"the rest after", KvPredRankIn{P: "see_also"}, KvPredRankOut{Rank: 1}},
	} {
		if got := KvPredRank(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestKvLinkShape(t *testing.T) {
	preds, bys := []string{"affects", "supersedes", "see_also"}, []string{"owner", "me", "src"}
	l := func(f func(*KvLink)) KvLinkShapeIn {
		k := KvLink{S: "a/x", P: "see_also", O: "b/y"}
		f(&k)
		return KvLinkShapeIn{Link: k, Predicates: preds, Bys: bys}
	}
	long := strings.Repeat("o", 257)
	for _, c := range []struct {
		name string
		in   KvLinkShapeIn
		want KvLinkShapeOut
	}{
		{"a right link", l(func(*KvLink) {}), KvLinkShapeOut{}},
		{"a pointer object with a known by", l(func(k *KvLink) { k.O, k.By = "chat:12", "me" }), KvLinkShapeOut{}},
		{"a predicate off the list", l(func(k *KvLink) { k.P = "nope" }), KvLinkShapeOut{Reason: "link a/x nope b/y: predicate not one of affects, supersedes, see_also"}},
		{"an empty object", l(func(k *KvLink) { k.O = "" }), KvLinkShapeOut{Reason: `link a/x see_also "": an object of 1 to 256 bytes`}},
		{"an object over the bound", l(func(k *KvLink) { k.O = long }), KvLinkShapeOut{Reason: fmt.Sprintf("link a/x see_also %q: an object of 1 to 256 bytes", long)}},
		{"a space in the object", l(func(k *KvLink) { k.O = "b y" }), KvLinkShapeOut{Reason: `link a/x see_also "b y": no spaces in the object`}},
		{"a by off the list", l(func(k *KvLink) { k.By = "boss" }), KvLinkShapeOut{
			Reason: `link a/x see_also b/y: by "boss" is not one of owner, me, src (or left out); the owner's value is the role system/owner_by (docs/system.md)`}},
		{"a subject that is no key", l(func(k *KvLink) { k.S = "a x" }), KvLinkShapeOut{Reason: `key "a x": no spaces`}},
		{"the predicate is judged before the subject", l(func(k *KvLink) { k.S, k.P = "a x", "nope" }), KvLinkShapeOut{Reason: "link a x nope b/y: predicate not one of affects, supersedes, see_also"}},
	} {
		if got := KvLinkShape(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvObjectShape(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvObjectShapeIn
		want KvObjectShapeOut
	}{
		{"a key object", KvObjectShapeIn{O: "rule/x", OProject: "app"}, KvObjectShapeOut{}},
		{"an o_project over the bound", KvObjectShapeIn{O: "rule/x", OProject: strings.Repeat("p", 257)},
			KvObjectShapeOut{Reason: "object rule/x: o_project of 257 bytes: at most 256"}},
		{"a control character", KvObjectShapeIn{O: "rule/x", OProject: "a\x01"},
			KvObjectShapeOut{Reason: `object rule/x: o_project "a\x01" holds a control character`}},
		{"an object under global/", KvObjectShapeIn{O: "global/rule/x", OProject: "app"},
			KvObjectShapeOut{Reason: `object global/rule/x: o_project "app": an object under global/ is in the global notes already; leave o_project out`}},
		{"a pointer", KvObjectShapeIn{O: "chat:123", OProject: "app"},
			KvObjectShapeOut{Reason: `object chat:123: o_project "app": the object is no key (prefix/name), and a pointer lives in no project; leave o_project out`}},
	} {
		if got := KvObjectShape(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvObjectKey(t *testing.T) {
	base := KvObjectKeyIn{O: "rule/x", OProject: "app", Col: "k0", Key: "k1", Found: true}
	with := func(f func(*KvObjectKeyIn)) KvObjectKeyIn {
		in := base
		f(&in)
		return in
	}
	for _, c := range []struct {
		name string
		in   KvObjectKeyIn
		want KvObjectKeyOut
	}{
		{"another known project", base, KvObjectKeyOut{}},
		{"every project", with(func(in *KvObjectKeyIn) { in.Key = "*" }), KvObjectKeyOut{Reason: `object rule/x: o_project "*": a link names one project`}},
		{"global", with(func(in *KvObjectKeyIn) { in.Key = "global" }), KvObjectKeyOut{Reason: "object rule/x: o_project global: write the object as global/rule/x instead"}},
		{"the subject's own project is the same edge", with(func(in *KvObjectKeyIn) { in.Key = "k0" }), KvObjectKeyOut{Same: true}},
		{"a subfolder of a project that is no repository", with(func(in *KvObjectKeyIn) { in.OProject, in.Sub = "k1/sub", "sub" }),
			KvObjectKeyOut{Reason: `object rule/x: o_project "k1/sub": a subfolder is kept only in a repository's project (its key a root commit)`}},
		{"a subfolder of a repository", with(func(in *KvObjectKeyIn) { in.Sub, in.KeyIsSha = "sub", true }), KvObjectKeyOut{}},
		{"a name no project has", with(func(in *KvObjectKeyIn) { in.OProject, in.Found = "nope", false }),
			KvObjectKeyOut{Reason: "object rule/x: o_project \"nope\" names no project this store knows; list them with `chatlog project ls`"}},
		{"a name no project has, with the workspace paths", with(func(in *KvObjectKeyIn) {
			in.OProject, in.Found, in.Workspace, in.KnownPaths = "nope", false, "/w", "app, web"
		}), KvObjectKeyOut{Reason: "object rule/x: o_project \"nope\" names no project this store knows; list them with `chatlog project ls`; the paths under the workspace /w: app, web"}},
	} {
		if got := KvObjectKey(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvLiveByLabel(t *testing.T) {
	link := KvLink{S: "rule/a", P: "see_also", O: "rule/b", OProject: " app "}
	for _, c := range []struct {
		name string
		in   KvLiveByLabelIn
		want KvLiveByLabelOut
	}{
		{"no live edge names a project: the name as written, trimmed", KvLiveByLabelIn{Link: link}, KvLiveByLabelOut{Pick: "app"}},
		{"one reads by its label", KvLiveByLabelIn{Link: link, Live: []KvStoredLabel{{Stored: "k1", Label: "app"}, {Stored: "k2", Label: "web"}}}, KvLiveByLabelOut{Pick: "k1"}},
		{"one reads by its stored value", KvLiveByLabelIn{Link: link, Live: []KvStoredLabel{{Stored: "app", Label: "x"}}}, KvLiveByLabelOut{Pick: "app"}},
		{"none reads so", KvLiveByLabelIn{Link: link, Live: []KvStoredLabel{{Stored: "k1", Label: "web"}, {Stored: "k2", Label: "api"}}},
			KvLiveByLabelOut{Reason: `link rule/a see_also rule/b: o_project "app" names no project now, and its live edges read as web, api: name one of them`}},
		{"two read so", KvLiveByLabelIn{Link: link, Live: []KvStoredLabel{{Stored: "k1", Label: "app"}, {Stored: "app", Label: "y"}}},
			KvLiveByLabelOut{Reason: `link rule/a see_also rule/b: o_project "app" names no project now, and its live edges read as app, y: name one of them`}},
	} {
		if got := KvLiveByLabel(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvClash(t *testing.T) {
	a := KvLink{S: "a/x", P: "see_also", O: "b/y"}
	inApp := KvLink{S: "a/x", P: "see_also", O: "b/y", OProject: "k1"}
	for _, c := range []struct {
		name string
		in   KvClashIn
		want KvClashOut
	}{
		{"no deletes", KvClashIn{Add: []KvLink{a}}, KvClashOut{}},
		{"another edge", KvClashIn{Add: []KvLink{a}, Del: []KvLink{{S: "a/x", P: "see_also", O: "b/z"}}, Written: []KvLink{{}}}, KvClashOut{}},
		{"the same triple in another project is another edge", KvClashIn{Add: []KvLink{a}, Del: []KvLink{inApp}, Written: []KvLink{{OProject: "app"}}}, KvClashOut{}},
		{"added and deleted", KvClashIn{Add: []KvLink{a}, Del: []KvLink{a}, Written: []KvLink{a}}, KvClashOut{Reason: "link a/x see_also b/y: both added and deleted"}},
		{"added and deleted in a project", KvClashIn{Add: []KvLink{inApp}, Del: []KvLink{inApp}, Written: []KvLink{{OProject: "app"}}},
			KvClashOut{Reason: "link a/x see_also b/y (o_project app): both added and deleted"}},
	} {
		if got := KvClash(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestKvQualify(t *testing.T) {
	for _, c := range []struct {
		name string
		in   KvQualifyIn
		want KvQualifyOut
	}{
		{"a project link is left as it is", KvQualifyIn{Link: KvLink{S: "a/x", O: "b/y"}}, KvQualifyOut{Link: KvLink{S: "a/x", O: "b/y"}}},
		{"a global link gets the prefix on both keys", KvQualifyIn{Global: true, Link: KvLink{S: "a/x", O: "b/y", P: "uses"}}, KvQualifyOut{Link: KvLink{S: "global/a/x", O: "global/b/y", P: "uses"}}},
		{"once", KvQualifyIn{Global: true, Link: KvLink{S: "global/a/x", O: "b/y"}}, KvQualifyOut{Link: KvLink{S: "global/a/x", O: "global/b/y"}}},
	} {
		if got := KvQualify(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// KvLoops: the links of one call and the live supersedes edges in, the loops out. Keys are as the store qualifies them (a
// global key carries global/), so the table needs no store.
func TestKvLoops(t *testing.T) {
	l := func(s, p, o string) KvLink { return KvLink{S: s, P: p, O: o} }
	sup := KvSupersedes
	loopAt := func(i int, k KvLink, path ...string) KvLoopsOut {
		return KvLoopsOut{Refused: []KvLoop{{Link: k, Index: i, Path: path}}}
	}
	loop := func(k KvLink, path ...string) KvLoopsOut { return loopAt(0, k, path...) }
	// chain(n): live rule/n1 > rule/n2 > ... > rule/n<n> > rule/n0, so the add rule/n0 > rule/n1 closes a cycle whose way
	// back from the object is n edges; path is that cycle as a refusal names it.
	chain := func(n int) (live []KvLink, path []string) {
		path = []string{"rule/n0"}
		for i := 1; i <= n; i++ {
			next := fmt.Sprintf("rule/n%d", (i+1)%(n+1))
			live, path = append(live, l(fmt.Sprintf("rule/n%d", i), sup, next)), append(path, fmt.Sprintf("rule/n%d", i))
		}
		return live, append(path, "rule/n0")
	}
	close0 := l("rule/n0", sup, "rule/n1")
	atBound, atBoundPath := chain(KvLoopDepth)
	pastBound, _ := chain(KvLoopDepth + 1)
	for _, c := range []struct {
		name string
		in   KvLoopsIn
		want KvLoopsOut
	}{
		{"self edge", KvLoopsIn{Add: []KvLink{l("rule/a", sup, "rule/a")}},
			loop(l("rule/a", sup, "rule/a"), "rule/a", "rule/a")},
		{"global self edge", KvLoopsIn{Add: []KvLink{l("global/rule/g", sup, "global/rule/g")}},
			loop(l("global/rule/g", sup, "global/rule/g"), "global/rule/g", "global/rule/g")},
		{"self edge of any predicate", KvLoopsIn{Add: []KvLink{l("rule/a", "see_also", "rule/a")}},
			loop(l("rule/a", "see_also", "rule/a"), "rule/a", "rule/a")},
		{"the same name in another project passes", KvLoopsIn{Add: []KvLink{{S: "rule/a", P: sup, O: "rule/a", OProject: "B"}}},
			KvLoopsOut{}},
		{"a global key and a project key of one name pass", KvLoopsIn{Add: []KvLink{l("rule/a", sup, "global/rule/a")}},
			KvLoopsOut{}},
		{"2-cycle with a live edge", KvLoopsIn{Add: []KvLink{l("rule/a", sup, "rule/b")}, Live: []KvLink{l("rule/b", sup, "rule/a")}},
			loop(l("rule/a", sup, "rule/b"), "rule/a", "rule/b", "rule/a")},
		{"3-cycle", KvLoopsIn{Add: []KvLink{l("rule/z", sup, "rule/x")}, Live: []KvLink{l("rule/x", sup, "rule/y"), l("rule/y", sup, "rule/z")}},
			loop(l("rule/z", sup, "rule/x"), "rule/z", "rule/x", "rule/y", "rule/z")},
		{"a cycle made inside one call", KvLoopsIn{Add: []KvLink{l("rule/m", sup, "rule/n"), l("rule/n", sup, "rule/m")}},
			loopAt(1, l("rule/n", sup, "rule/m"), "rule/n", "rule/m", "rule/n")},
		{"an acyclic chain passes", KvLoopsIn{Add: []KvLink{l("rule/d", sup, "rule/a")}, Live: []KvLink{l("rule/a", sup, "rule/b"), l("rule/b", sup, "rule/c")}},
			KvLoopsOut{}},
		{"see_also both ways passes", KvLoopsIn{Add: []KvLink{l("rule/b", "see_also", "rule/a")}, Live: []KvLink{l("rule/a", "see_also", "rule/b")}},
			KvLoopsOut{}},
		{"a live edge into another project is not followed", KvLoopsIn{Add: []KvLink{l("rule/a", sup, "rule/b")}, Live: []KvLink{{S: "rule/b", P: sup, O: "rule/a", OProject: "B"}}},
			KvLoopsOut{}},
		{"a cycle past the depth bound is not seen", KvLoopsIn{Depth: 2, Add: []KvLink{l("rule/a", sup, "rule/b")},
			Live: []KvLink{l("rule/b", sup, "rule/c"), l("rule/c", sup, "rule/d"), l("rule/d", sup, "rule/a")}},
			KvLoopsOut{}},
		{"the same cycle within the bound", KvLoopsIn{Depth: 3, Add: []KvLink{l("rule/a", sup, "rule/b")},
			Live: []KvLink{l("rule/b", sup, "rule/c"), l("rule/c", sup, "rule/d"), l("rule/d", sup, "rule/a")}},
			loop(l("rule/a", sup, "rule/b"), "rule/a", "rule/b", "rule/c", "rule/d", "rule/a")},
		{"a live see_also edge is no supersedes step", KvLoopsIn{Add: []KvLink{l("rule/a", sup, "rule/b")}, Live: []KvLink{l("rule/b", "see_also", "rule/a")}},
			KvLoopsOut{}},
		{"a see_also add over a live supersedes edge passes", KvLoopsIn{Add: []KvLink{l("rule/a", "see_also", "rule/b")}, Live: []KvLink{l("rule/b", sup, "rule/a")}},
			KvLoopsOut{}},
		{"the default bound sees a way back of KvLoopDepth edges", KvLoopsIn{Add: []KvLink{close0}, Live: atBound},
			loop(close0, atBoundPath...)},
		{"the default bound misses a way back of KvLoopDepth+1 edges", KvLoopsIn{Add: []KvLink{close0}, Live: pastBound},
			KvLoopsOut{}},
	} {
		if got := KvLoops(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestKvLoopReason(t *testing.T) {
	w := KvLink{S: "rule/a", P: "supersedes", O: "rule/b"}
	for _, c := range []struct {
		name string
		in   KvLoopReasonIn
		want KvLoopReasonOut
	}{
		{"a self edge", KvLoopReasonIn{Written: KvLink{S: "rule/a", P: "see_also", O: "rule/a"}, Loop: KvLoop{Link: KvLink{S: "rule/a", O: "rule/a"}, Path: []string{"rule/a", "rule/a"}}},
			KvLoopReasonOut{Reason: "link rule/a see_also rule/a: a key never links to itself (its history keeps the old value)"}},
		{"a cycle", KvLoopReasonIn{Written: w, Loop: KvLoop{Link: KvLink{S: "rule/a", O: "rule/b"}, Path: []string{"rule/a", "rule/b", "rule/a"}}},
			KvLoopReasonOut{Reason: "link rule/a supersedes rule/b: closes the cycle rule/a > rule/b > rule/a; a key never replaces itself (supersedes chains are checked 64 edges deep); delete the edge that leads back first"}},
	} {
		if got := KvLoopReason(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// KvLinkDel: live in the scope ends the edge; live nowhere, or only in the global notes while called in a project, ends
// nothing and says so; a repeat of an edge in one call counts once.
func TestKvLinkDel(t *testing.T) {
	a := KvLink{S: "rule/a", P: "see_also", O: "rule/b"}
	b := KvLink{S: "rule/a", P: "see_also", O: "rule/c"}
	aBy := a
	aBy.By = "me"
	for _, c := range []struct {
		name string
		in   []KvLinkDelProbe
		want KvLinkDelOut
	}{
		{"live in scope", []KvLinkDelProbe{{Link: a, Here: true}}, KvLinkDelOut{Ended: []int{0}}},
		{"live nowhere", []KvLinkDelProbe{{Link: a}}, KvLinkDelOut{NotFound: []KvLinkMiss{{Link: a}}}},
		{"live only in global", []KvLinkDelProbe{{Link: a, Global: true}}, KvLinkDelOut{NotFound: []KvLinkMiss{{Link: a, HeldIn: "global"}}}},
		{"mixed", []KvLinkDelProbe{{Link: a, Here: true}, {Link: b}}, KvLinkDelOut{Ended: []int{0}, NotFound: []KvLinkMiss{{Link: b}}}},
		{"repeat counts once", []KvLinkDelProbe{{Link: a, Here: true}, {Link: a, Here: true}}, KvLinkDelOut{Ended: []int{0}}},
		{"the by is no part of the edge's identity", []KvLinkDelProbe{{Link: a, Here: true}, {Link: aBy, Here: true}}, KvLinkDelOut{Ended: []int{0}}},
	} {
		if got := KvLinkDel(KvLinkDelIn{Probes: c.in}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
