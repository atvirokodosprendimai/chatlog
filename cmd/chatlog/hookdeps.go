// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"path/filepath"
	"time"

	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/hook"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// hookDepsIn is what one hook event is handled with, wherever it runs: `chatlog hook` on its own store, or the
// server's POST /hook on the server's store. Both build hook.Deps here, so the two paths cannot drift apart.
type hookDepsIn struct {
	Dir    string // the data dir of Store: the spool, the events file and the cursors of the pushed notes live there
	Store  *store.Store
	Config config.File
	// Recall searches notes by meaning: the local path asks the socket, the server searches itself.
	Recall func(ctx context.Context, project, query string, limit int) ([]search.KVHit, error)
	// Project is the project the client resolved ("" resolves the event's cwd where this runs).
	Project string
	// KnowHook, Entrypoint and Agent are the session's CHATLOG_KNOW_HOOK, CLAUDE_CODE_ENTRYPOINT and CHATLOG_AGENT.
	KnowHook, Entrypoint, Agent string
}

// hookDeps is the one place hook.Deps is made.
func hookDeps(in hookDepsIn) hook.Deps {
	return hook.Deps{Store: in.Store, Config: in.Config, Now: time.Now, Spool: filepath.Join(in.Dir, "spool.jsonl"),
		Recall: in.Recall, EventsPath: filepath.Join(in.Dir, kvq.EventsFile), CursorDir: hook.KnowCursorDir(in.Dir),
		KnowHook: in.KnowHook, Entrypoint: in.Entrypoint, Agent: in.Agent, Project: in.Project}
}
