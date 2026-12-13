// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/atvirokodosprendimai/chatlog/internal/project"
)

// A project is also named by a readable path under the workspace root (app, app/web, ../lib):
// projectpath_words.md has the words, the promise and what is deferred.

// ProjectRoot is one repository root the store knows (its root cache), the project key there and the key's first alias.
type ProjectRoot struct{ Root, Key, Alias string }

// ProjectRoots is the port a path is resolved through: the Store reads its root cache; a test states a fake.
type ProjectRoots interface {
	KnownRoots(ctx context.Context) ([]ProjectRoot, error)
}

// KnownRoots reads the root cache: every repository root a hook or the CLI has named, its key and the key's first alias.
func (s *Store) KnownRoots(ctx context.Context) ([]ProjectRoot, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT r.root, r.key, coalesce((SELECT a.alias FROM project_alias a WHERE a.key = r.key ORDER BY a.rowid LIMIT 1), '')
		FROM project_root r ORDER BY r.root`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProjectRoot
	for rows.Next() {
		var p ProjectRoot
		if err := rows.Scan(&p.Root, &p.Key, &p.Alias); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// rootsPort is the port the store reads roots through: a test's fake, else the store itself.
func (s *Store) rootsPort() ProjectRoots {
	if s.roots != nil {
		return s.roots
	}
	return s
}

// rootCtx marks a context as one request's: the root of the project it came from, and the root cache read once for it.
type rootCtx struct{}

// requestRoots is one request's state: its root, and the root cache as it read it (read at the first need, then kept).
type requestRoots struct {
	root  string
	mu    sync.Mutex
	read  bool
	roots []ProjectRoot
}

// WithRoot marks ctx as one request's that comes from the folder root (the root of the request's cwd; "" when it
// says none): of the reading project's roots in the cache, that one gives the workspace, and every read of the request
// reads the root cache once (projectpath_words.md).
func WithRoot(ctx context.Context, root string) context.Context {
	return context.WithValue(ctx, rootCtx{}, &requestRoots{root: root})
}

// rootOf is the root WithRoot put in ctx, "" when none.
func rootOf(ctx context.Context) string {
	if r, ok := ctx.Value(rootCtx{}).(*requestRoots); ok {
		return r.root
	}
	return ""
}

// knownRoots reads the root cache: once per request marked with WithRoot, else at every call.
func (s *Store) knownRoots(ctx context.Context) ([]ProjectRoot, error) {
	r, ok := ctx.Value(rootCtx{}).(*requestRoots)
	if !ok {
		return s.rootsPort().KnownRoots(ctx)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.read {
		roots, err := s.rootsPort().KnownRoots(ctx)
		if err != nil {
			return nil, err
		}
		r.roots, r.read = roots, true
	}
	return r.roots, nil
}

// projectPaths is the root cache as one reader sees it: its workspace (the parent of the reader's root; "" when the cache
// does not hold that root) and every known root.
type projectPaths struct {
	ws    string
	roots []ProjectRoot
}

// pathsFor is the root cache as a reader (a resolved key) sees it.
func (s *Store) pathsFor(ctx context.Context, reader string) (projectPaths, error) {
	roots, err := s.knownRoots(ctx)
	if err != nil {
		return projectPaths{}, err
	}
	p := projectPaths{roots: roots}
	// the root the request came from gives the workspace when the cache says it is the reader's; else the cache's best
	if r := rootOf(ctx); r != "" && slices.ContainsFunc(roots, func(x ProjectRoot) bool { return x.Root == r && x.Key == reader }) {
		p.ws = filepath.Dir(r)
	} else if r, ok := bestRoot(roots, reader, ""); ok {
		p.ws = filepath.Dir(r.Root)
	}
	return p, nil
}

// inside says whether path p lies under dir (dir itself is not inside it).
func inside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// bestRoot is the root that names key among its roots inside dir ("": all of them): the one whose folder is the key's
// first alias, else the shortest path, else the first by name (clones and worktrees share a key).
func bestRoot(roots []ProjectRoot, key, dir string) (ProjectRoot, bool) {
	rank := func(r ProjectRoot) int {
		if r.Alias != "" && filepath.Base(r.Root) == r.Alias {
			return 0
		}
		return 1
	}
	var best ProjectRoot
	found := false
	for _, r := range roots {
		if r.Key != key || dir != "" && !inside(dir, r.Root) {
			continue
		}
		if !found || cmp.Or(cmp.Compare(rank(r), rank(best)), cmp.Compare(len(r.Root), len(best.Root)), cmp.Compare(r.Root, best.Root)) < 0 {
			best, found = r, true
		}
	}
	return best, found
}

// resolve turns a path into a project key and the subfolder in it. An absolute name is taken as it is (cleaned) and any
// known root may hold it, with or without a workspace; a relative one is joined to the workspace (one leading ../
// dropped: it is relative to the reader's root, whose parent the workspace is) and only the roots inside the workspace
// may hold it. The longest such root equal to the path or holding it gives the key, the rest is the subfolder. ok is
// false when nothing does.
func (p projectPaths) resolve(name string) (key, sub string, ok bool) {
	if name == "" {
		return "", "", false
	}
	abs, within := filepath.Clean(name), ""
	if !filepath.IsAbs(name) {
		if p.ws == "" {
			return "", "", false
		}
		abs, within = filepath.Join(p.ws, strings.TrimPrefix(name, "../")), p.ws
		if !inside(p.ws, abs) {
			return "", "", false
		}
	}
	var best ProjectRoot
	for _, r := range p.roots {
		if (within == "" || inside(within, r.Root)) && (abs == r.Root || inside(r.Root, abs)) && len(r.Root) > len(best.Root) {
			best = r
		}
	}
	if best.Root == "" {
		return "", "", false
	}
	if abs != best.Root {
		rel, _ := filepath.Rel(best.Root, abs) // inside: Rel cannot fail
		sub = filepath.ToSlash(rel)
	}
	return best.Key, sub, true
}

// knownPathsMax is how many known paths (or aliases) a refusal lists.
const knownPathsMax = 20

// known is the paths of the roots inside the workspace, sorted, each once, at most knownPathsMax and a count of the rest.
func (p projectPaths) known() string {
	var out []string
	for _, r := range p.roots {
		if rel, err := filepath.Rel(p.ws, r.Root); err == nil && inside(p.ws, r.Root) {
			out = append(out, filepath.ToSlash(rel))
		}
	}
	slices.Sort(out)
	return listCapped(slices.Compact(out))
}

// allRoots is every known root as it is stored, sorted, each once, at most knownPathsMax and a count of the rest.
func (p projectPaths) allRoots() string {
	var out []string
	for _, r := range p.roots {
		out = append(out, r.Root)
	}
	slices.Sort(out)
	if out = slices.Compact(out); len(out) == 0 {
		return "none"
	}
	return listCapped(out)
}

// projectNamed resolves a project as a caller named it (projectpath_words.md): `../P` and an absolute path as a path
// only; any other name both as a path and as an old name (the part before its first '/' an alias, a short sha or a key
// the store knows, the rest the subfolder). One hit wins; two on one project agree; two on two projects are refused,
// naming both. No hit: a name holding '/' is refused, listing the known paths; a bare word comes back as typed (its
// Word), with found false (an add refuses it, a uses note skips it). found says the key is one the store knows.
func (s *Store) projectNamed(ctx context.Context, p projectPaths, name string) (key, sub string, found bool, err error) {
	name = strings.TrimSpace(name)
	if name == AllProjects || name == GlobalProject {
		return name, "", false, nil
	}
	pkey, psub, byPath := p.resolve(name)
	if strings.HasPrefix(name, "../") || filepath.IsAbs(name) {
		if byPath {
			return pkey, psub, true, nil
		}
		return "", "", false, p.unknown(name)
	}
	head, rest, _ := strings.Cut(name, "/")
	if strings.HasPrefix(name, "path:") {
		head, rest = name, "" // a key that is a path holds '/' of its own
	}
	okey, err := s.ResolveProject(ctx, head)
	unknownHead := errors.Is(err, ErrUnknownProject)
	switch {
	case err != nil && byPath && errors.Is(err, ErrRefused):
		return pkey, psub, true, nil // an unknown head, or an ambiguous short sha, names no one project: the folder is the one
	case unknownHead:
		okey, err = classifyProject(head).Word, nil // no project by that name: no hit by name
	case err != nil:
		return "", "", false, err // an ambiguous short sha, refused as before
	}
	byName := false
	if !unknownHead && okey != AllProjects && okey != GlobalProject {
		if byName, err = s.knownProject(ctx, okey); err != nil {
			return "", "", false, err
		}
	}
	switch {
	case byPath && byName && pkey != okey:
		return "", "", false, refuse("%q names two projects: %s by its name, %s by the folder under the workspace %s; say ../%s for the folder, or the other's sha",
			name, shortKey(okey), shortKey(pkey), p.ws, name)
	case byPath:
		return pkey, psub, true, nil
	case byName:
		return okey, rest, true, nil
	case rest != "":
		return "", "", false, p.unknown(name)
	}
	return okey, "", false, nil
}

// unknown is the refusal of a path that names no known project (ErrUnknownProject): every known root for an absolute
// path; else the known paths under the workspace, or why there are none.
func (p projectPaths) unknown(name string) error {
	switch {
	case filepath.IsAbs(name):
		return unknownProject("%q is a path no known repository root is or holds; the known roots: %s", name, p.allRoots())
	case p.ws == "":
		return unknownProject("%q is a path, and no workspace is known: the reading project's root is not in the root cache (a hook, a chatlog command or its MCP server run in it records it); name the project by alias or sha", name)
	}
	return unknownProject("%q names no project under the workspace %s; known: %s", name, p.ws, p.known())
}

// joinOProject is the o_project column for a key and a subfolder in it: <key>/<sub>, or the key alone.
func joinOProject(key, sub string) string {
	if sub == "" {
		return key
	}
	return key + "/" + sub
}

// splitOProject reads the o_project column back: a whole sha, a / and the subfolder; any other value (every row written
// before subfolders, a "path:" key) is a key alone.
func splitOProject(v string) (key, sub string) {
	if k, rest, ok := strings.Cut(v, "/"); ok && project.IsSha(k) {
		return k, rest
	}
	return v, ""
}

// projectLabel is how a reader is told another project (a stored o_project or a uses key): its root's path inside the
// reader's workspace, else its first alias, else its short key, then /<subfolder> when there is one.
func (s *Store) projectLabel(ctx context.Context, p projectPaths, stored string) (string, error) {
	key, sub := splitOProject(stored)
	var l string
	if r, ok := bestRoot(p.roots, key, p.ws); ok && p.ws != "" {
		rel, _ := filepath.Rel(p.ws, r.Root) // inside: Rel cannot fail
		l = filepath.ToSlash(rel)
	} else {
		names, err := s.Aliases(ctx, key)
		if err != nil {
			return "", err
		}
		l = shortKey(key)
		if len(names) > 0 {
			l = names[0]
		}
	}
	if sub != "" {
		l += "/" + sub
	}
	return l, nil
}

// ProjectForIn names a project as a request does (Name), read by the project Reader (a resolved key; "" none).
type ProjectForIn struct{ Reader, Name string }

// ProjectForOut is the key the name gives.
type ProjectForOut struct{ Key string }

// ProjectFor is the project a request names, as the project Reader reads it (projectpath_words.md): a known path or
// old name (projectNamed: old names and paths both tried; the subfolder dropped, a request reads a whole project) gives
// its key; any other name, or one projectNamed refuses, is returned as given, for the read's own resolver
// (ResolveProject: "*", global, the caller's own project, or its own refusal of an unknown name or an ambiguous short
// sha). So the label a used project's row shows reads back as that project.
func (s *Store) ProjectFor(ctx context.Context, in ProjectForIn) (ProjectForOut, error) {
	paths, err := s.pathsFor(ctx, in.Reader)
	if err != nil {
		return ProjectForOut{}, err
	}
	key, _, found, err := s.projectNamed(ctx, paths, in.Name)
	switch {
	case errors.Is(err, ErrRefused), err == nil && !found:
		return ProjectForOut{Key: in.Name}, nil
	case err != nil:
		return ProjectForOut{}, err
	}
	return ProjectForOut{Key: key}, nil
}
