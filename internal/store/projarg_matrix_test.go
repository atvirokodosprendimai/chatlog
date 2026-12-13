// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// ResolveProject is the one resolver of a project argument: an alias, a short sha with one match, a whole key (a new one
// too), a "path:" key, a key the store knows, a path (absolute: the longest known root holding it; relative: the
// workspace of the request's root), "*", global, or the caller's own default (WithOwn) resolve; any other name is
// refused with ErrUnknownProject, which names the aliases. KVWrite goes through it: a refused name writes nothing and
// makes no project. All data is made up: aliases alpha, beta and home, roots under /w, keys of repeated hex digits.

var (
	pmKeyA = "a1a1a1a" + strings.Repeat("1", 33) // alias alpha, root /w/alpha
	pmKeyB = "b2b2b2b" + strings.Repeat("2", 33) // alias beta, root /w/beta/sub
	pmKeyH = "c3c3c3c" + strings.Repeat("3", 33) // alias home, root /w/home: the caller's own project
	pmKeyN = "d4d4d4d" + strings.Repeat("4", 33) // a whole key no row names yet
)

// pmCtx is the context a call is made with: Root the request's root (WithRoot; "" unmarked), Own the caller's own
// default (WithOwn; "" none).
type pmCtx struct{ Root, Own string }

// pmHome is a request from the home project's folder; pmBare one that marks neither.
var (
	pmHome = pmCtx{Root: "/w/home", Own: pmKeyH}
	pmBare = pmCtx{}
)

// pmWant is the key the name resolves to, or Refused (errors.Is ErrRefused; Unknown: ErrUnknownProject too) with a
// text holding every word of Names. Added is how many projects Store.Projects lists more after a KVWrite.
type pmWant struct {
	Key     string
	Refused bool
	Unknown bool
	Names   []string
	Added   int
}

func pmKey(k string) pmWant { return pmWant{Key: k} }
func pmNew(k string) pmWant { return pmWant{Key: k, Added: 1} }
func pmUnknownWord() pmWant {
	return pmWant{Refused: true, Unknown: true, Names: []string{"alpha", "beta", "home"}}
}
func pmUnknownPath() pmWant { return pmWant{Refused: true, Names: []string{"alpha"}} }

const (
	pmResolve = "ResolveProject"
	pmWrite   = "KVWrite"
)

func TestProjargMatrixResolverAndWrite(t *testing.T) {
	cells := []struct {
		door, form string
		ctx        pmCtx
		in         string
		want       pmWant
	}{
		{pmResolve, "alias", pmHome, "alpha", pmKey(pmKeyA)},
		{pmResolve, "short sha", pmHome, "a1a1a1a", pmKey(pmKeyA)},
		{pmResolve, "short sha in brackets", pmHome, "[a1a1a1a]", pmKey(pmKeyA)},
		{pmResolve, "whole key known", pmHome, pmKeyB, pmKey(pmKeyB)},
		{pmResolve, "new whole key", pmHome, pmKeyN, pmKey(pmKeyN)},
		{pmResolve, "path: key no project has", pmHome, "path:/w/plain", pmWant{Refused: true, Unknown: true, Names: []string{`"path:/w/plain"`}}},
		{pmResolve, "a key the store knows by its notes", pmHome, "legacy-lit", pmKey("legacy-lit")},
		{pmResolve, "absolute path of a known root", pmHome, "/w/beta/sub", pmKey(pmKeyB)},
		{pmResolve, "absolute path of a known root, no request root", pmBare, "/w/beta/sub", pmKey(pmKeyB)},
		{pmResolve, "absolute path inside a known root", pmHome, "/w/alpha/docs", pmKey(pmKeyA)},
		{pmResolve, "relative path", pmHome, "../alpha", pmKey(pmKeyA)},
		{pmResolve, "relative path, no request root", pmBare, "../alpha", pmWant{Refused: true}},
		{pmResolve, "unknown word", pmHome, "nosuch", pmUnknownWord()},
		{pmResolve, "unknown short sha", pmHome, "deadbee", pmUnknownWord()},
		{pmResolve, "unknown absolute path", pmHome, "/w/gamma", pmUnknownPath()},
		{pmResolve, `"*"`, pmHome, "*", pmKey(AllProjects)},
		{pmResolve, "global", pmHome, "global", pmKey(GlobalProject)},
		{pmResolve, "own default", pmCtx{Own: "agent-x"}, "agent-x", pmKey("agent-x")},
		{pmResolve, "own default of another caller", pmHome, "agent-x", pmUnknownWord()},

		{pmWrite, "alias", pmHome, "alpha", pmKey(pmKeyA)},
		{pmWrite, "short sha", pmHome, "a1a1a1a", pmKey(pmKeyA)},
		{pmWrite, "short sha in brackets", pmHome, "[a1a1a1a]", pmKey(pmKeyA)},
		{pmWrite, "whole key known", pmHome, pmKeyB, pmKey(pmKeyB)},
		{pmWrite, "new whole key", pmHome, pmKeyN, pmNew(pmKeyN)},
		{pmWrite, "path: key no project has", pmHome, "path:/w/plain", pmWant{Refused: true, Unknown: true, Names: []string{`"path:/w/plain"`}}},
		{pmWrite, "a key the store knows by its notes", pmHome, "legacy-lit", pmKey("legacy-lit")},
		{pmWrite, "absolute path of a known root", pmHome, "/w/beta/sub", pmKey(pmKeyB)},
		{pmWrite, "absolute path of a known root, no request root", pmBare, "/w/beta/sub", pmKey(pmKeyB)},
		{pmWrite, "absolute path inside a known root", pmHome, "/w/alpha/docs", pmKey(pmKeyA)},
		{pmWrite, "relative path", pmHome, "../alpha", pmKey(pmKeyA)},
		{pmWrite, "relative path, no request root", pmBare, "../alpha", pmWant{Refused: true}},
		{pmWrite, "unknown word", pmHome, "nosuch", pmUnknownWord()},
		{pmWrite, "unknown short sha", pmHome, "deadbee", pmUnknownWord()},
		{pmWrite, "unknown absolute path", pmHome, "/w/gamma", pmUnknownPath()},
		{pmWrite, `"*"`, pmHome, "*", pmWant{Refused: true}},
		{pmWrite, "global", pmHome, "global", pmKey(GlobalProject)},
		{pmWrite, "own default", pmCtx{Own: "agent-x"}, "agent-x", pmNew("agent-x")},
		{pmWrite, "own default of another caller", pmHome, "agent-x", pmUnknownWord()},
	}
	for _, c := range cells {
		t.Run(c.door+"/"+c.form, func(t *testing.T) {
			s := pmStore(t)
			ctx := t.Context()
			if c.ctx.Root != "" {
				ctx = WithRoot(ctx, c.ctx.Root)
			}
			ctx = WithOwn(ctx, c.ctx.Own)
			before := pmProjects(t, s)
			var got string
			var err error
			switch c.door {
			case pmResolve:
				got, err = s.ResolveProject(ctx, c.in)
			case pmWrite:
				_, err = s.KVWrite(ctx, c.in, map[string]string{"fact/cell": "written by the cell"}, nil)
			}
			if added := pmProjects(t, s) - before; added != c.want.Added {
				t.Errorf("projects added: %d, want %d (err %v)", added, c.want.Added, err)
			}
			if c.want.Refused {
				switch {
				case !errors.Is(err, ErrRefused):
					t.Fatalf("want a refusal, got %q, %v", got, err)
				case c.want.Unknown && !errors.Is(err, ErrUnknownProject):
					t.Errorf("want ErrUnknownProject: %v", err)
				}
				for _, n := range c.want.Names {
					if !strings.Contains(err.Error(), n) {
						t.Errorf("the refusal names no %q: %v", n, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("want %s, got %v", c.want.Key, err)
			}
			if c.door == pmResolve {
				if got != c.want.Key {
					t.Errorf("resolved to %q, want %q", got, c.want.Key)
				}
				return
			}
			rctx := WithOwn(t.Context(), c.want.Key)
			kv, err := s.KVRead(rctx, c.want.Key, []string{"fact/cell"}, nil, time.Time{})
			if err != nil {
				t.Fatalf("read back in %s: %v", c.want.Key, err)
			}
			if !slices.ContainsFunc(kv, func(e KV) bool {
				return e.Key == "fact/cell" && (e.Project == GlobalProject) == (c.want.Key == GlobalProject)
			}) {
				t.Errorf("fact/cell is not in %s: %+v", c.want.Key, kv)
			}
		})
	}
}

// pmStore holds alpha, beta and home (aliases, roots in the root cache) and a project known only by its notes,
// legacy-lit (written as its own caller's default, as a literal CHATLOG_PROJECT is).
func pmStore(t *testing.T) *Store {
	t.Helper()
	s := open(t)
	ctx := t.Context()
	for key, alias := range map[string]string{pmKeyA: "alpha", pmKeyB: "beta", pmKeyH: "home"} {
		if err := s.AddAlias(ctx, key, alias); err != nil {
			t.Fatal(err)
		}
	}
	s.PutRootKey("/w/alpha", pmKeyA)
	s.PutRootKey("/w/beta/sub", pmKeyB)
	s.PutRootKey("/w/home", pmKeyH)
	if _, err := s.KVWrite(WithOwn(ctx, "legacy-lit"), "legacy-lit", map[string]string{"fact/old": "an old literal project"}, nil); err != nil {
		t.Fatal(err)
	}
	return s
}

// pmProjects is how many projects the store lists.
func pmProjects(t *testing.T, s *Store) int {
	t.Helper()
	ps, err := s.Projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(ps)
}
