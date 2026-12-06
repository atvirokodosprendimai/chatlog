// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/kvq"
)

// queueCmd is `chatlog q <op>`: one subcommand per row of kvq.Ops, so the help and the MCP tool text come from one table.
// It asks the server (the one kv writer) over its socket.
func queueCmd() *cli.Command {
	cmds := make([]*cli.Command, 0, len(kvq.Ops))
	for _, o := range kvq.Ops {
		cmds = append(cmds, &cli.Command{
			Name: o.Name, ArgsUsage: o.Args, Usage: o.Does,
			Flags: []cli.Flag{&cli.StringFlag{Name: "project", Usage: "default: the project of the current directory"}},
			Action: func(ctx context.Context, cmd *cli.Command) error {
				req, err := queueRequest(o, cmd.Args().Slice())
				if err != nil {
					return err
				}
				if req.Project = cmd.String("project"); req.Project == "" {
					if req.Cwd, err = os.Getwd(); err != nil {
						return err
					}
				}
				ans, err := api.NewClient(socketPath(cmd)).KVQueue(ctx, req)
				if err != nil {
					return err
				}
				out, err := json.MarshalIndent(ans, "", "  ")
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.Writer, string(out))
				return err
			},
		})
	}
	return &cli.Command{
		Name:  "q",
		Usage: "a kv prefix as a queue, task list and pub/sub log: " + kvq.Signatures(),
		Description: "Items are plain notes <prefix>/<seq> (seq never reused), heads `[ ] item`, `[~] item | claimed by=.. at=..`,\n" +
			"`[x] item | done by=.. at=.. note=..`; kv_read reads them too. claim is atomic: two claimers never get the same item.\n" +
			"done never deletes; archive soft-deletes a finished list (kv_read with_deleted 1 still reads it). Each subscriber of\n" +
			"read/ack has its own cursor <prefix>/cursor-<name>. Every push writes one event line to <data-dir>/" + kvq.EventsFile + ".\n" +
			"The same ops are the MCP tool kv_queue. Design: docs/kv-queue.md.",
		Commands: cmds,
	}
}

// queueRequest fills a request from an op's positional arguments, in the order its Args names them.
func queueRequest(o kvq.Op, args []string) (kvq.Request, error) {
	req := kvq.Request{Op: o.Name}
	names, required := o.ArgNames()
	if len(args) < required || len(args) > len(names) {
		return req, fmt.Errorf("chatlog q %s %s: %d argument(s) given", o.Name, o.Args, len(args))
	}
	for i, v := range args {
		if err := req.SetArg(names[i], v); err != nil {
			return req, err
		}
	}
	return req, nil
}
