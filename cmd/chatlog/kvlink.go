// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/cmd/chatlog/domain"
	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/store"
	"github.com/atvirokodosprendimai/chatlog/internal/system"
)

// kvLinkCmd is `chatlog kv link S P O`: the MCP tool kv_link for one edge from a shell, by included. It asks the server
// (the one kv writer) over its socket, as `chatlog q` does.
func kvLinkCmd() *cli.Command {
	return &cli.Command{
		Name: "link", ArgsUsage: "S P O",
		Usage: fmt.Sprintf("add (or with --del delete) one edge S -P-> O, as the MCP tool kv_link; P one of %s; --by %s says who stated it",
			strings.Join(store.KVPredicates, ", "), strings.Join(store.KVBy, "|")),
		Description: "P, what it means:\n  " + store.KVPredicateHelp("\n  ") + "\n" + store.KVLinkAdvice(system.Roles{}),
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "by", Usage: "who stated the edge: the owner's word (system/owner_by, default owner: the owner said it), me (the session's claim), src (read from a pointer); left out: unknown"},
			&cli.BoolFlag{Name: "del", Usage: "delete the edge (a tombstone: kv_read at still sees it as it stood)"},
			&cli.StringFlag{Name: "project", Usage: projectUsage + "; default: the project of the current directory"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			req, err := kvLinkRequest(cmd.Args().Slice(), cmd.String("by"), cmd.Bool("del"))
			if err != nil {
				return err
			}
			if err = cliProject(cmd, &req.Project, &req.Cwd); err != nil {
				return err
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

// kvLinkRequest makes the request of one edge from S P O; the server judges the by (store.KVBy), as it does for MCP.
func kvLinkRequest(args []string, by string, del bool) (api.KVLinkRequest, error) {
	var req api.KVLinkRequest
	o := domain.KVLinkArgs(domain.KVLinkArgsIn{Args: args, By: by, Del: del})
	if o.Err != "" {
		return req, errors.New(o.Err)
	}
	l := store.Link{S: o.Edge.S, P: o.Edge.P, O: o.Edge.O, By: o.Edge.By}
	if o.Del {
		req.Del = []store.Link{l}
	} else {
		req.Add = []store.Link{l}
	}
	return req, nil
}
