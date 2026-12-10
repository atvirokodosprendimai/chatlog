// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeRoots is the root cache as a test states it (projectpath_words.md): no repository, no git.
type fakeRoots []ProjectRoot

func (f fakeRoots) KnownRoots(context.Context) ([]ProjectRoot, error) { return f, nil }

var (
	pathKeyC = "c0c0c0c" + strings.Repeat("1", 33) // chatlog, the reader, at /ws/chatlog
	pathKeyD = "d0d0d0d" + strings.Repeat("2", 33) // deployments at /ws/deployments, alias dep
	pathKeyT = "e0e0e0e" + strings.Repeat("3", 33) // billing at /ws/billing, no alias
)

// pathFixture: three projects side by side under the workspace /ws, each with a note; the reader chatlog's root is
// /ws/chatlog, so the workspace is /ws.
func pathFixture(t *testing.T) (context.Context, *Store) {
	t.Helper()
	ctx, s := context.Background(), open(t)
	for alias, key := range map[string]string{"chatlog": pathKeyC, "dep": pathKeyD} {
		if err := s.AddAlias(ctx, key, alias); err != nil {
			t.Fatal(err)
		}
	}
	for key, set := range map[string]map[string]string{
		pathKeyC: {"island/x": "ISLAND X"},
		pathKeyD: {"rule/d": "quokka RULE D"},
		pathKeyT: {"rule/t": "quokka RULE T"},
	} {
		if _, err := s.KVWrite(ctx, key, set, nil); err != nil {
			t.Fatal(err)
		}
	}
	s.roots = fakeRoots{{Root: "/ws/chatlog", Key: pathKeyC, Alias: "chatlog"}, {Root: "/ws/deployments", Key: pathKeyD, Alias: "dep"},
		{Root: "/ws/billing", Key: pathKeyT}}
	return ctx, s
}

// A uses note names its projects by path (and by ../path): they resolve, the answer names them by path, and their rows
// are marked so.
func TestUsesNamesProjectsByPath(t *testing.T) {
	ctx, s := pathFixture(t)
	usesWrite(t, s, pathKeyC, map[string]string{UsesKey: "deployments, ../billing"})
	if u, err := s.Uses(ctx, UsesIn{Project: pathKeyC}); err != nil || !slices.Equal(u.Labels, []string{"deployments", "billing"}) {
		t.Fatalf("uses by path: %+v %v", u, err)
	}
	if got := usesRead(t, WithUses(ctx), s, pathKeyC, "rule/"); got != "rule/d@deployments rule/t@billing" {
		t.Fatalf("the rows of the used projects carry their paths: %s", got)
	}
	found, err := s.KVFind(WithUses(ctx), KVFindIn{Project: pathKeyC, Query: "quokka"})
	if err != nil {
		t.Fatal(err)
	}
	var fk []string
	for _, f := range found {
		fk = append(fk, f.Key+"@"+f.Project)
	}
	slices.Sort(fk)
	if strings.Join(fk, " ") != "rule/d@deployments rule/t@billing" {
		t.Fatalf("found by words (the rag): %v", fk)
	}
}

// o_project "deployments/etar_lt" stores the project's key with the subfolder, and every read prints the path back:
// the out-edge, the walk's reached key (read in deployments), linked_to_project; "../deployments" is the same project.
func TestKVLinkOProjectByPathWithSubfolder(t *testing.T) {
	ctx, s := pathFixture(t)
	if err := s.KVLink(ctx, pathKeyC, []Link{{S: "island/x", P: "applies_to", O: "rule/d", OProject: "deployments/etar_lt"},
		{S: "island/x", P: "see_also", O: "rule/d", OProject: "../deployments"}}, nil); err != nil {
		t.Fatal(err)
	}
	var stored []string
	rows, err := s.r.QueryContext(ctx, `SELECT o_project FROM kv_link ORDER BY rid`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		stored = append(stored, v)
	}
	rows.Close()
	if !slices.Equal(stored, []string{pathKeyD + "/etar_lt", pathKeyD}) {
		t.Fatalf("stored o_project: %v", stored)
	}
	if got := outOf(t, s, pathKeyC, "island/x"); !slices.Equal(got, []Edge{{P: "applies_to", O: "rule/d", OProject: "deployments/etar_lt"},
		{P: "see_also", O: "rule/d", OProject: "deployments"}}) {
		t.Fatalf("out-edges: %+v", got)
	}
	got := walkFrom(t, s, pathKeyC, "island/x")
	if len(got) != 2 || got[0].Project != "deployments/etar_lt" || got[0].Head != "quokka RULE D" || got[1].Project != "deployments" {
		t.Fatalf("reached: %+v", got)
	}
	if subj, err := s.KVLinked(ctx, KVLinkedIn{Project: pathKeyC, O: "rule/d", OProject: "deployments/etar_lt"}); err != nil || !slices.Equal(subj, []string{"island/x"}) {
		t.Fatalf("linked_to_project by path: %v %v", subj, err)
	}
}

// A path that names no known project is refused, listing the known paths; an alias and a short sha still work and print
// as the path; a row written before (o_project a key) reads as the same edge, printed by path.
func TestKVLinkOProjectUnknownPathRefusedOldNamesWork(t *testing.T) {
	ctx, s := pathFixture(t)
	err := s.KVLink(ctx, pathKeyC, []Link{{S: "island/x", P: "see_also", O: "rule/d", OProject: "deploymnts/etar_lt"}}, nil)
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "billing, chatlog, deployments") {
		t.Fatalf("an unknown path: %v", err)
	}
	if err := s.KVLink(ctx, pathKeyC, []Link{{S: "island/x", P: "see_also", O: "rule/d", OProject: "dep"},
		{S: "island/x", P: "applies_to", O: "rule/t", OProject: "[e0e0e0e]"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.w.ExecContext(ctx, `INSERT INTO kv_link(s, p, o, time, deleted, project, stated_by, o_project) VALUES('island/x', 'part_of', 'rule/d', '2026-12-01T00:00:00.000000000Z', 0, ?, '', ?)`, pathKeyC, pathKeyD); err != nil {
		t.Fatal(err)
	}
	if got := outOf(t, s, pathKeyC, "island/x"); !slices.Equal(got, []Edge{{P: "applies_to", O: "rule/t", OProject: "billing"},
		{P: "part_of", O: "rule/d", OProject: "deployments"}, {P: "see_also", O: "rule/d", OProject: "deployments"}}) {
		t.Fatalf("old names and an old row: %+v", got)
	}
	// a reader whose root the cache does not hold has no workspace: a path is refused, saying why
	if _, err := s.KVWrite(ctx, "other", map[string]string{"island/o": "O"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.KVLink(ctx, "other", []Link{{S: "island/o", P: "see_also", O: "rule/d", OProject: "deployments/etar_lt"}}, nil); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "workspace") {
		t.Fatalf("no workspace: %v", err)
	}
}

// countRoots is fakeRoots that counts its reads.
type countRoots struct {
	fakeRoots
	n *int
}

func (c countRoots) KnownRoots(ctx context.Context) ([]ProjectRoot, error) {
	*c.n++
	return c.fakeRoots.KnownRoots(ctx)
}

// Old names first: a word that is an alias of one project and the folder of another is refused, naming both; ../word
// is the folder; <alias>/<sub> works through the old resolver; a delete is never refused by its name; one kv_link reads
// the root cache once.
func TestKVLinkOProjectOldNamesAndPathsBothTried(t *testing.T) {
	ctx, s := pathFixture(t)
	if err := s.AddAlias(ctx, pathKeyD, "billing"); err != nil { // the alias billing names D; the folder billing is T
		t.Fatal(err)
	}
	reads := 0
	s.roots = countRoots{s.roots.(fakeRoots), &reads}
	err := s.KVLink(ctx, pathKeyC, []Link{{S: "island/x", P: "see_also", O: "rule/d", OProject: "billing"}}, nil)
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "[d0d0d0d]") || !strings.Contains(err.Error(), "../billing") {
		t.Fatalf("an alias of one and a folder of another: %v", err)
	}
	reads = 0
	if err := s.KVLink(ctx, pathKeyC, []Link{{S: "island/x", P: "applies_to", O: "rule/t", OProject: "../billing"},
		{S: "island/x", P: "see_also", O: "rule/d", OProject: "dep/etar_lt"}}, nil); err != nil {
		t.Fatal(err)
	}
	if reads != 1 {
		t.Fatalf("one kv_link read the root cache %d times", reads)
	}
	if got := outOf(t, s, pathKeyC, "island/x"); !slices.Equal(got, []Edge{{P: "applies_to", O: "rule/t", OProject: "billing"},
		{P: "see_also", O: "rule/d", OProject: "deployments/etar_lt"}}) {
		t.Fatalf("../billing and dep/etar_lt: %+v", got)
	}
	// a delete whose name names no project now finds the live edge by its label, or is refused naming the live ones
	for _, name := range []string{"gone/etar_lt", "billing"} {
		err := s.KVLink(ctx, pathKeyC, nil, []Link{{S: "island/x", P: "see_also", O: "rule/d", OProject: name}})
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "deployments/etar_lt") {
			t.Fatalf("a delete naming %s: %v", name, err)
		}
	}
}

// The request's own root ranks the reader's roots: two roots of chatlog in two folders, the workspace is the folder of
// the root the request came from; without it, the cache's best root.
func TestWorkspaceIsTheFolderOfTheRequestsRoot(t *testing.T) {
	ctx, s := pathFixture(t)
	s.roots = fakeRoots{{Root: "/a/chatlog", Key: pathKeyC, Alias: "chatlog"}, {Root: "/b/chatlog", Key: pathKeyC, Alias: "chatlog"},
		{Root: "/b/deployments", Key: pathKeyD, Alias: "dep"}}
	l := Link{S: "island/x", P: "see_also", O: "rule/d", OProject: "deployments/etar_lt"}
	if err := s.KVLink(ctx, pathKeyC, []Link{l}, nil); !errors.Is(err, ErrRefused) {
		t.Fatalf("from /a (the best root by name): %v", err)
	}
	bctx := WithRoot(ctx, "/b/chatlog")
	if err := s.KVLink(bctx, pathKeyC, []Link{l}, nil); err != nil {
		t.Fatalf("from /b: %v", err)
	}
	out, _, err := s.KVEdges(bctx, pathKeyC, []string{"island/x"}, time.Time{})
	if err != nil || len(out["island/x"]) != 1 || out["island/x"][0].OProject != "deployments/etar_lt" {
		t.Fatalf("read from /b: %+v %v", out, err)
	}
}
