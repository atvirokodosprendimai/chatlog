// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"

	"github.com/atvirokodosprendimai/chatlog/internal/store/domain"
)

// A project is also named by a readable path under the workspace root (app, app/web, ../lib):
// projectpath_words.md has the words, the promise and what is deferred.

// ProjectRoot is one repository root the store knows (its root cache), the project key there and the key's first alias.
type ProjectRoot = domain.ProjectRoot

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
	ws := domain.ProjectWorkspace(domain.ProjectWorkspaceIn{Roots: roots, Reader: reader, ReqRoot: rootOf(ctx)}).Ws
	return projectPaths{roots: roots, ws: ws}, nil
}

// resolve turns a path into a project key and the subfolder in it (domain.ProjectPath); ok is false when nothing holds it.
func (p projectPaths) resolve(name string) (key, sub string, ok bool) {
	o := domain.ProjectPath(domain.ProjectPathIn{Ws: p.ws, Roots: p.roots, Name: name})
	return o.Key, o.Sub, o.Found
}

// known is the paths of the roots inside the workspace, sorted, each once, a count of the rest past the cap.
func (p projectPaths) known() string {
	return domain.ProjectKnown(domain.ProjectPathIn{Ws: p.ws, Roots: p.roots}).List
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
	pick := domain.ProjectPick(domain.ProjectPickIn{Name: name, Ws: p.ws, ByPath: byPath, ByName: byName, PathKey: pkey, OldKey: okey,
		PathShort: shortKey(pkey), OldShort: shortKey(okey), Rest: rest})
	switch pick.Kind {
	case domain.ProjectPickTwo:
		return "", "", false, refuse("%s", pick.Msg)
	case domain.ProjectPickPath:
		return pkey, psub, true, nil
	case domain.ProjectPickName:
		return okey, rest, true, nil
	case domain.ProjectPickUnknown:
		return "", "", false, p.unknown(name)
	}
	return okey, "", false, nil
}

// unknown is the refusal of a path that names no known project (ErrUnknownProject): the words are domain.ProjectNoPath's.
func (p projectPaths) unknown(name string) error {
	return unknownProject("%s", domain.ProjectNoPath(domain.ProjectPathIn{Ws: p.ws, Roots: p.roots, Name: name}).Msg)
}

// joinOProject is the o_project column for a key and a subfolder in it: <key>/<sub>, or the key alone.
func joinOProject(key, sub string) string { return domain.ProjectJoinO(key, sub) }

// splitOProject reads the o_project column back: a whole sha, a / and the subfolder; any other value (every row written
// before subfolders, a "path:" key) is a key alone.
func splitOProject(v string) (key, sub string) { return domain.ProjectSplitO(v) }

// projectLabel is how a reader is told another project (a stored o_project or a uses key): its root's path inside the
// reader's workspace, else its first alias, else its short key, then /<subfolder> when there is one.
func (s *Store) projectLabel(ctx context.Context, p projectPaths, stored string) (string, error) {
	key, sub := splitOProject(stored)
	if l := domain.ProjectRootLabel(domain.ProjectRootLabelIn{Ws: p.ws, Roots: p.roots, Key: key, Sub: sub}); l.Found {
		return l.Label, nil
	}
	names, err := s.Aliases(ctx, key)
	if err != nil {
		return "", err
	}
	return domain.ProjectAliasLabel(domain.ProjectAliasLabelIn{Short: shortKey(key), Aliases: names, Sub: sub}).Label, nil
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
