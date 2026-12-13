// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// A project declares in its own uses note (its key the role uses_key) which other projects it reads: a read that asks
// (WithUses) then also returns their notes, read-only, each row marked with its project (uses_words.md: the words, the
// promise, what is deferred).

// UsesKey is the key of that note at the general default of the role uses_key; a store reads its own role. The note names
// the projects a project reads, by path under the workspace (app, ../lib; projectpath_words.md), alias, short sha or key,
// separated by commas or spaces.
var UsesKey = usesKeyOf(system.Roles{})

// UsesIn names the project whose uses note is read.
type UsesIn struct{ Project string }

// UsesOut is the projects the note names that resolve to a known project other than itself, in the note's order, each
// once, as people read them (projectLabel): the path under the workspace, else the first alias, else the short key.
// Unknown is the names it holds that name no project, in its order (projectpath_words.md).
type UsesOut struct{ Labels, Unknown []string }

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

// usesProject is a project a uses note names: its project column and its label, which marks its rows.
type usesProject struct{ col, label string }

// Uses reads a project's own uses note.
func (s *Store) Uses(ctx context.Context, in UsesIn) (UsesOut, error) {
	project, err := s.ResolveProject(ctx, in.Project)
	if err != nil {
		return UsesOut{}, err
	}
	ps, unknown, err := s.usesOf(ctx, project)
	if err != nil {
		return UsesOut{}, err
	}
	out := UsesOut{Labels: []string{}, Unknown: unknown}
	for _, p := range ps {
		out.Labels = append(out.Labels, p.label)
	}
	return out, nil
}

// usesCols is the projects a read of ctx adds for a resolved project: none unless the read asks.
func (s *Store) usesCols(ctx context.Context, project string) ([]usesProject, error) {
	if !usesWanted(ctx) {
		return nil, nil
	}
	ps, _, err := s.usesOf(ctx, project)
	return ps, err
}

// usesLabel is what a row of the project column col is marked with: the label of the uses project it is a row of, else
// label(col), as every other row.
func usesLabel(uses []usesProject, col string) string {
	for _, u := range uses {
		if u.col == col {
			return u.label
		}
	}
	return label(col)
}

// usesMax is how many names of a uses note are read: one read reads at most so many projects beside its own.
const usesMax = 20

// usesOf reads the live uses note of a resolved project, its own row only (never global/uses), and resolves its first
// usesMax names: each a path under the project's workspace or an old name (projectpath_words.md). unknown is the names
// that name no project, in the note's order, and a last entry counting the names past usesMax when there are any.
func (s *Store) usesOf(ctx context.Context, project string) (ps []usesProject, unknown []string, err error) {
	if project == AllProjects || project == GlobalProject {
		return nil, nil, nil
	}
	roles, err := s.Roles(ctx)
	if err != nil {
		return nil, nil, err
	}
	var value string
	var deleted int
	switch err := s.r.QueryRowContext(ctx, `SELECT value, deleted FROM kv WHERE key = ? AND project = ? ORDER BY rid DESC LIMIT 1`,
		usesKeyOf(roles), colOf(project)).Scan(&value, &deleted); {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil, nil
	case err != nil:
		return nil, nil, err
	case deleted == 1:
		return nil, nil, nil
	}
	paths, err := s.pathsFor(ctx, project)
	if err != nil {
		return nil, nil, err
	}
	names := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	past := max(len(names)-usesMax, 0)
	names = names[:len(names)-past]
	seen := map[string]bool{project: true}
	for _, name := range names {
		key, sub, found, err := s.projectNamed(ctx, paths, name)
		switch {
		case errors.Is(err, ErrRefused):
			unknown = append(unknown, name) // an ambiguous short sha, a path no known root has, or a name of two projects
			continue
		case err != nil:
			return nil, nil, err
		case key == AllProjects || key == GlobalProject || seen[key]:
			continue // the project itself, "*", global, or a project named already (the first spelling stays)
		case !found:
			unknown = append(unknown, name) // a word no project is known by
			continue
		}
		label, err := s.projectLabel(ctx, paths, joinOProject(key, sub))
		if err != nil {
			return nil, nil, err
		}
		seen[key] = true
		ps = append(ps, usesProject{col: key, label: label})
	}
	if past > 0 {
		unknown = append(unknown, fmt.Sprintf("+%d more names not read: a uses note reads its first %d", past, usesMax))
	}
	return ps, unknown, nil
}

// usesScope widens kvScope's condition on a row k by the uses projects' own rows, beside it: which of the project's and
// the global rows wins stays kvScope's. A read under global/ reads the global notes only, so it adds none.
func usesScope(scope string, args []any, prefix string, uses []usesProject) (string, []any) {
	if len(uses) == 0 || strings.HasPrefix(prefix, GlobalPrefix) {
		return scope, args
	}
	scope = `(` + scope + ` OR k.project IN (` + strings.TrimSuffix(strings.Repeat("?,", len(uses)), ",") + `))`
	for _, u := range uses {
		args = append(args, u.col)
	}
	return scope, args
}
