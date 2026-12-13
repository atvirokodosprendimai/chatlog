// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/cmd/chatlog/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// projectUsage is what every --project flag's usage says the flag takes, before the flag's own default.
const projectUsage = "alias, short sha, key or path; an unknown word is refused"

// projectFlag is the one reader of a command's --project: the word as the user typed it, a leading ~/ expanded to the
// home directory (a shell leaves it unexpanded after --project=), for the store's one resolver to read (an alias, a
// key, a path, "*", global). "" when the flag is not given: the command's own default then applies.
func projectFlag(cmd *cli.Command) string {
	home, _ := os.UserHomeDir()
	return expandHome(cmd.String("project"), home)
}

// cwdOwn marks ctx as the server marks a request from cwd (internal/api requestProject): the cwd's root (store.WithRoot)
// and the cwd's project as the caller's own default (store.WithOwn). A command that reads the store itself, not through
// the server, resolves its --project under it as a request does: a relative path (app/web, ../lib) under the workspace
// of the cwd's root, and its own key accepted though the store has not seen it yet. It answers that key too: the
// command's default when no --project is given.
func cwdOwn(ctx context.Context, st *store.Store, cwd string) (context.Context, string) {
	id := project.Resolve(cwd, st)
	return store.WithOwn(store.WithRoot(ctx, id.Root), id.Key), id.Key
}

// expandHome is word with a leading ~/ replaced by home; any other word, or an unknown home (""), is returned as given.
func expandHome(word, home string) string {
	return domain.ExpandHome(domain.ExpandHomeIn{Word: word, Home: home}).Word
}
