// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
)

// A project declares in its own note UsesKey which other projects it reads: a read that asks (WithUses) then also returns
// their notes, read-only, each row marked with its project (uses_words.md: the words, the promise, what is deferred).

// UsesKey is the key of a project's own note that names the projects it reads, by alias, short sha or key, separated by
// commas or spaces.
const UsesKey = "uses"

// UsesIn names the project whose uses note is read.
type UsesIn struct{ Project string }

// UsesOut is the projects the note names that resolve to a known project other than itself, in the note's order, each
// once, as people read them: the first alias, else the short key.
type UsesOut struct{ Labels []string }

// usesCtx marks a context whose reads also read the projects the reading project uses.
type usesCtx struct{}

// WithUses marks the reads made with the context as ones that also read the projects the reading project uses. Only
// the reads people make (kv_read, kv_search, the hook rag) ask: a read that then writes or acts on what it read (a
// sweep, the hook gates) must never act on another project's notes.
func WithUses(ctx context.Context) context.Context { return context.WithValue(ctx, usesCtx{}, true) }

// usesWanted says whether the reads of ctx ask for the uses projects.
func usesWanted(ctx context.Context) bool {
	v, _ := ctx.Value(usesCtx{}).(bool)
	return v
}

// usesProject is a project a uses note names: its project column and its label.
type usesProject struct{ col, label string }

// Uses reads a project's own uses note.
func (s *Store) Uses(ctx context.Context, in UsesIn) (UsesOut, error) {
	project, err := s.ResolveProject(ctx, in.Project)
	if err != nil {
		return UsesOut{}, err
	}
	ps, err := s.usesOf(ctx, project)
	if err != nil {
		return UsesOut{}, err
	}
	out := UsesOut{Labels: []string{}}
	for _, p := range ps {
		out.Labels = append(out.Labels, p.label)
	}
	return out, nil
}

// usesCols is the project columns a read of ctx adds for a resolved project: none unless the read asks.
func (s *Store) usesCols(ctx context.Context, project string) ([]string, error) {
	if !usesWanted(ctx) {
		return nil, nil
	}
	ps, err := s.usesOf(ctx, project)
	var cols []string
	for _, p := range ps {
		cols = append(cols, p.col)
	}
	return cols, err
}

// usesOf reads the live uses note of a resolved project, its own row only (never global/uses), and resolves its names.
func (s *Store) usesOf(ctx context.Context, project string) ([]usesProject, error) {
	if project == AllProjects || project == GlobalProject {
		return nil, nil
	}
	var value string
	var deleted int
	switch err := s.r.QueryRowContext(ctx, `SELECT value, deleted FROM kv WHERE key = ? AND project = ? ORDER BY rid DESC LIMIT 1`,
		UsesKey, colOf(project)).Scan(&value, &deleted); {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	case deleted == 1:
		return nil, nil
	}
	var out []usesProject
	seen := map[string]bool{project: true}
	for _, name := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		key, err := s.ResolveProject(ctx, name)
		switch {
		case errors.Is(err, ErrRefused):
			continue // an ambiguous short sha names no one project
		case err != nil:
			return nil, err
		case key == AllProjects || key == GlobalProject || seen[key]:
			continue
		}
		aliases, err := s.Aliases(ctx, key)
		if err != nil {
			return nil, err
		}
		label := shortKey(key)
		if len(aliases) > 0 {
			label = aliases[0]
		} else {
			var notes int
			if err := s.r.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM kv WHERE project = ?)`, key).Scan(&notes); err != nil {
				return nil, err
			}
			if notes == 0 {
				continue // a word no project is known by: ResolveProject returned it as it was
			}
		}
		seen[key] = true
		out = append(out, usesProject{col: key, label: label})
	}
	return out, nil
}

// usesScope widens kvScope's condition on a row k by the uses projects' own rows, beside it: which of the project's and
// the global rows wins stays kvScope's. A read under global/ reads the global notes only, so it adds none.
func usesScope(scope string, args []any, prefix string, cols []string) (string, []any) {
	if len(cols) == 0 || strings.HasPrefix(prefix, GlobalPrefix) {
		return scope, args
	}
	scope = `(` + scope + ` OR k.project IN (` + strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",") + `))`
	for _, c := range cols {
		args = append(args, c)
	}
	return scope, args
}
