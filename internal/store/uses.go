// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package store

import "context"

// UsesIn names the project whose uses note is read.
type UsesIn struct{ Project string }

// UsesOut is the projects the note names, as people read them.
type UsesOut struct{ Labels []string }

// WithUses marks a read as one that also reads the projects the reading project uses (uses_words.md).
func WithUses(ctx context.Context) context.Context { return ctx }

// Uses reads a project's own uses note.
func (s *Store) Uses(ctx context.Context, in UsesIn) (UsesOut, error) { return UsesOut{}, nil }
