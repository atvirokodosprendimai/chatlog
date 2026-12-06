// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
)

// kvLinkCmd is `chatlog kv link S P O`: the MCP tool kv_link for one edge from a shell, by included. It asks the server
// (the one kv writer) over its socket, as `chatlog q` does.
func kvLinkCmd() *cli.Command {
	return &cli.Command{
		Name: "link", ArgsUsage: "S P O",
		Usage: fmt.Sprintf("add (or with --del delete) one edge S -P-> O, as the MCP tool kv_link; P one of %s; --by %s says who stated it",
			strings.Join(store.KVPredicates, ", "), strings.Join(store.KVBy, "|")),
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "by", Usage: "who stated the edge: m (the owner said it), me (the session's claim), src (read from a pointer); left out: unknown"},
			&cli.BoolFlag{Name: "del", Usage: "delete the edge (a tombstone: kv_read at still sees it as it stood)"},
			&cli.StringFlag{Name: "project", Usage: "default: the project of the current directory"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			req, err := kvLinkRequest(cmd.Args().Slice(), cmd.String("by"), cmd.Bool("del"))
			if err != nil {
				return err
			}
			if req.Project = cmd.String("project"); req.Project == "" {
				if req.Cwd, err = os.Getwd(); err != nil {
					return err
				}
			}
			ans, err := api.NewClient(socketPath(cmd)).KVLink(ctx, req)
			if err != nil {
				return err
			}
			out, err := json.Marshal(ans)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.Root().Writer, string(out))
			return err
		},
	}
}

// kvLinkRequest makes the request of one edge from S P O; a by outside store.KVBy is refused here, before any call.
func kvLinkRequest(args []string, by string, del bool) (api.KVLinkRequest, error) {
	var req api.KVLinkRequest
	if len(args) != 3 {
		return req, fmt.Errorf("chatlog kv link S P O: %d argument(s) given", len(args))
	}
	if by != "" && !slices.Contains(store.KVBy, by) {
		return req, fmt.Errorf("--by %q: one of %s, or left out", by, strings.Join(store.KVBy, ", "))
	}
	l := store.Link{S: args[0], P: args[1], O: args[2], By: by}
	if del {
		req.Del = []store.Link{l}
	} else {
		req.Add = []store.Link{l}
	}
	return req, nil
}
