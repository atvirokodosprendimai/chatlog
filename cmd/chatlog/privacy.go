// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/search"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/vector"
)

func forgetCmd() *cli.Command {
	return &cli.Command{
		Name:  "forget",
		Usage: "delete one session, or everything before a date, from the history: exchanges, hook records and vectors (stop the server first)",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "session", Usage: "the session id (chat_search and chatlog events show it)"},
			&cli.StringFlag{Name: "before", Usage: "YYYY-MM-DD or RFC3339: everything older"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			session, before := cmd.String("session"), cmd.String("before")
			if (session == "") == (before == "") {
				return errors.New("give --session or --before, one of the two")
			}
			t, err := search.ParseSince(before)
			if err != nil {
				return err
			}
			// the server holds the vectors in memory: the forgotten ones would still be served until it restarts; and it is
			// the store's one writer: its lock is taken here too, so a server starting meanwhile cannot embed what goes
			if c, err := net.DialTimeout("unix", socketPath(cmd), time.Second); err == nil {
				_ = c.Close() // a probe: nothing was sent on it
				return errServerRunning
			}
			if err := os.MkdirAll(dataDir(cmd), 0o700); err != nil {
				return err
			}
			unlock, err := lockServer(dataDir(cmd))
			if err != nil {
				return fmt.Errorf("%w (%v)", errServerRunning, err)
			}
			defer unlock()
			// the store deletes their vectors from chunks with them; an older chromem directory, read until doctor --fix
			// recorded it copied, loses them too, but only when it holds vectors (vector.Open would create a collection), and
			// it is opened before anything is deleted: a directory that cannot be read stops forget with nothing gone
			legacy := legacyDir(dataDir(cmd), store.ChunkExchange)
			n, err := vector.LegacyCount(legacy)
			if err != nil {
				return err
			}
			var old *vector.Index
			if n > 0 {
				if old, err = vector.Open(legacy); err != nil {
					return err
				}
			}
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			ids, evs, err := st.Forget(ctx, session, t)
			if err != nil {
				return err
			}
			if old != nil {
				if err := old.Delete(ctx, ids...); err != nil {
					return fmt.Errorf("forgot %d exchanges in the database, but their vectors in %s are still there: %w", len(ids), legacy, err)
				}
			}
			fmt.Printf("forgot %d exchanges and %d hook records; the transcripts in Claude Code's own directory are untouched: delete those there if they must go too\n", len(ids), evs)
			return nil
		},
	}
}

func exportCmd() *cli.Command {
	return &cli.Command{
		Name:  "export",
		Usage: "every exchange with its whole text as JSON lines on stdout, oldest first; no socket needed",
		Flags: []cli.Flag{&cli.StringFlag{Name: "session", Usage: "only this session's"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			st, err := openStore(cmd, 10*time.Second)
			if err != nil {
				return err
			}
			defer st.Close()
			enc := json.NewEncoder(os.Stdout)
			return st.Export(ctx, cmd.String("session"), func(r store.Row) error {
				return enc.Encode(struct {
					store.Row
					Text string `json:"text"`
				}{r, r.Text})
			})
		},
	}
}
