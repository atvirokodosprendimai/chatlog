// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package ingest

import (
	"context"
	"os"
	"testing"

	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/testenv"
)

// TestMain runs the tests with HOME, CLAUDE_CONFIG_DIR, XDG_* and CHATLOG_* pointing at a throwaway dir.
func TestMain(m *testing.M) { os.Exit(testenv.Main(m)) }

// own is a context whose caller's own default project is project: a test that writes notes under a made-up project
// writes them as that project's own caller would, since the store refuses a word it does not know otherwise.
func own(project string) context.Context { return store.WithOwn(context.Background(), project) }
