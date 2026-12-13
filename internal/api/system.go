// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package api

import (
	"context"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// SystemNotes reads the notes under system/ of the global scope, bodies included: the input of system.Resolve
// (docs/system.md; store.SystemNotes). A project's own system/ notes are not read.
func SystemNotes(ctx context.Context, st *store.Store) ([]system.Note, error) {
	return st.SystemNotes(ctx)
}

// System is the resolved roles and texts as the server's own parts (the hook) read them: the notes, then Resolve. It
// reads on every call, so a read after a write sees it.
func System(ctx context.Context, st *store.Store) (system.ResolveOut, error) {
	notes, err := SystemNotes(ctx, st)
	if err != nil {
		return system.ResolveOut{}, err
	}
	return system.Resolve(system.ResolveIn{Notes: notes}), nil
}

// SystemRoles is the same answer for a client of the socket (the MCP server, the CLI): the existing kv read of the
// global system/ notes with their bodies, then Resolve. project is any project the caller reads for: the notes are
// global, so a project's own system/ rows are left out.
func (c *Client) SystemRoles(ctx context.Context, project string) (system.ResolveOut, error) {
	kv, err := c.KVRead(ctx, KVReadRequest{Project: project, Prefixes: []string{store.GlobalPrefix + system.Root}, Full: true})
	if err != nil {
		return system.ResolveOut{}, err
	}
	var global []store.KV
	for _, k := range kv {
		if k.Project == store.GlobalProject {
			global = append(global, k)
		}
	}
	return system.Resolve(system.ResolveIn{Notes: notesOf(global)}), nil
}

// notesOf turns read rows into Resolve's notes; a row's key is as stored (system/<role>).
func notesOf(kv []store.KV) []system.Note {
	notes := make([]system.Note, 0, len(kv))
	for _, k := range kv {
		notes = append(notes, system.Note{Key: k.Key, Value: k.Value, Body: k.Body})
	}
	return notes
}
