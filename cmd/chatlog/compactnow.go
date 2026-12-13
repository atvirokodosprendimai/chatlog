// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/config"
	"github.com/atvirokodosprendimai/chatlog/internal/session"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// compactNowCmd is `chatlog compact-now [NAME]` (docs/session.md): the last step of a turn that wrote its cursor note
// (the cursor role's prefix + NAME); it leaves the marker the Stop hook turns into /compact.
func compactNowCmd(cfg config.File) *cli.Command {
	return &cli.Command{
		Name: "compact-now", ArgsUsage: "[NAME]",
		Usage: "queue /compact into tmux session NAME (default: the one this runs in) for when this turn ends; refused (exit 1) unless the cursor note <cursor>NAME (system/cursor, default cursor/) was written within session.json cursor_fresh (default 10m), in any project (docs/session.md)",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			// a marker that could not be written comes back as Code 1 with its error in Message
			out, _ := session.CompactNow(session.CompactNowIn{Name: cmd.Args().First(), Env: session.RealEnv, Tmux: session.Real{},
				Dir: session.Dir(dataDir(cmd)), Settings: cfg.Session, Now: time.Now(),
				CursorAt: func(name string) (time.Time, bool, error) { return cursorAt(ctx, cmd, name) }})
			if out.Code != 0 {
				return cli.Exit(out.Message, out.Code)
			}
			_, werr := io.WriteString(cmd.Root().Writer, out.Message+"\n")
			return werr
		},
	}
}

// cursorWait bounds the cursor's read: the server's answer or the local store's.
const cursorWait = 10 * time.Second

// cursorAt is when the cursor note of name (the cursor role's prefix + name) was last written in any project, live:
// asked of the server on the socket when it answers, else read from the data dir's store (none there: not found).
func cursorAt(ctx context.Context, cmd *cli.Command, name string) (time.Time, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, cursorWait)
	defer cancel()
	if c, err := net.DialTimeout("unix", socketPath(cmd), 200*time.Millisecond); err == nil {
		c.Close()
		client := api.NewClient(socketPath(cmd))
		key := clientRoles(ctx, client, cmd.Root().ErrWriter).Prefix("cursor") + name
		kv, err := client.KVRead(ctx, api.KVReadRequest{Project: store.AllProjects, Keys: []string{key}})
		if err != nil {
			return time.Time{}, false, err
		}
		return lastWrite(kv)
	}
	return storeCursorAt(ctx, filepath.Join(dataDir(cmd), "chatlog.db"), name, cmd.Root().ErrWriter)
}

// storeCursorAt reads the last live write in any project of name's cursor note (the store's cursor role + name) from
// the store file at db; a missing file is not found, and is not created.
func storeCursorAt(ctx context.Context, db, name string, errw io.Writer) (time.Time, bool, error) {
	if _, err := os.Stat(db); errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, false, nil
	}
	st, err := store.OpenWith(db, time.Second)
	if err != nil {
		return time.Time{}, false, err
	}
	defer st.Close()
	key := storeRoles(ctx, st, errw).Prefix("cursor") + name
	kv, err := st.KVRead(ctx, store.AllProjects, []string{key}, nil, time.Time{})
	if err != nil {
		return time.Time{}, false, err
	}
	return lastWrite(kv)
}

// lastWrite is the newest write among a live read's rows (one per project); none: not found.
func lastWrite(kv []store.KV) (time.Time, bool, error) {
	var at time.Time
	found := false
	for _, e := range kv {
		if e.DeletedAt != nil {
			continue
		}
		if !found || e.Time.After(at) {
			at, found = e.Time, true
		}
	}
	return at, found, nil
}
