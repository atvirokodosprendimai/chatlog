// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import "context"

// A project is also named by a readable path under the workspace root (deployments, deployments/etar_lt, ../teisoraos):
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
