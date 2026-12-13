// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/mcpserver"
	"github.com/atvirokodosprendimai/chatlog/internal/project"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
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
			&cli.StringFlag{Name: "project", Usage: projectUsage + "; default: the project of the current directory (its notes and the global ones); * every project"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			req := api.KVReadRequest{Prefixes: cmd.StringSlice("prefix"), Full: true, Follow: 1}
			if len(req.Prefixes) == 0 {
				req.Prefixes = []string{""}
			}
			if err := cliProject(cmd, &req.Project, &req.Cwd); err != nil {
				return err
			}
			c := api.NewClient(socketPath(cmd))
			notes, err := c.KVRead(ctx, req)
			if err != nil {
				return err
			}
			out, err := mcpserver.DumpLines(mcpserver.DumpIn{Notes: notes, Key: dumpKey(ctx, c, req)})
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

// dumpKey is the whole key of the project a dump reads, so its lines name it whole (mcpserver.DumpIn.Key): the
// current directory's (its own default, settled against the server's root cache as the read's cwd is), or the named
// project's as the store resolves it; "" for every project ("*"), the global notes, or a name the server does not answer.
// The current directory's project is the client's own for the lookup of a named one too: a path relative to the
// workspace is read from that project's root, as the read reads it, so the read and the dump name one project.
func dumpKey(ctx context.Context, c *api.Client, req api.KVReadRequest) string {
	switch req.Project {
	case "*", store.GlobalProject:
		return ""
	}
	if req.Cwd != "" {
		id := project.FromCwd(req.Cwd, nil)
		c.Own = id.Key
		c.Own = c.ProjectOf(ctx, id).Key
	}
	if req.Project == "" {
		return c.Own
	}
	out, err := c.Project(ctx, api.ProjectIn{Name: req.Project})
	if err != nil {
		return ""
	}
	return out.Key
}
