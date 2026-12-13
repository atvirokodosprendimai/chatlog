// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/mcpserver"
)

// kvDumpCmd is `chatlog kv dump`: the notes under the prefixes, with their bodies, expiries and out-edges, as the
// lines `chatlog call` replays (kv_write per note, then kv_link per note with edges). Dump is the encode of kv_write's
// decode: `chatlog kv dump --prefix x/ | chatlog call` writes x/ into the store the second command talks to.
func kvDumpCmd() *cli.Command {
	return &cli.Command{
		Name:  "dump",
		Usage: "print the notes under --prefix (default all) as NDJSON lines {tool, args} that `chatlog call` replays: one kv_write per note (head, body, expiry), then one kv_link per note with out-edges",
		Flags: []cli.Flag{
			&cli.StringSliceFlag{Name: "prefix", Usage: "a key prefix to dump (repeatable); default: every key"},
			&cli.StringFlag{Name: "project", Usage: "default: the project of the current directory (its notes and the global ones); * every project"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			req := api.KVReadRequest{Prefixes: cmd.StringSlice("prefix"), Full: true, Follow: 1}
			if len(req.Prefixes) == 0 {
				req.Prefixes = []string{""}
			}
			if req.Project = cmd.String("project"); req.Project == "" {
				var err error
				if req.Cwd, err = os.Getwd(); err != nil {
					return err
				}
			}
			notes, err := api.NewClient(socketPath(cmd)).KVRead(ctx, req)
			if err != nil {
				return err
			}
			out, err := mcpserver.DumpLines(mcpserver.DumpIn{Notes: notes})
			if err != nil {
				return err
			}
			w := cmd.Root().Writer
			for _, l := range out.Lines {
				if _, err := fmt.Fprintln(w, l); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
