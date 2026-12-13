// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Atviro kodo sprendimai

package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/atvirokodosprendimai/chatlog/internal/api"
	"github.com/atvirokodosprendimai/chatlog/internal/mcpserver"
)

// callCmd is `chatlog call [TOOL]`: the general CLI face of every MCP tool, over the MCP server's own tool table, so a
// tool added to the server needs no CLI code here.
func callCmd() *cli.Command {
	return &cli.Command{
		Name: "call", ArgsUsage: "[TOOL]",
		Usage: "the general CLI face of every MCP tool: stdin is NDJSON, one line per call, each the tool's MCP arguments object (with no TOOL: {\"tool\": \"NAME\", \"args\": {...}}); stdout is one JSON line per input line; the same handlers as `chatlog mcp`",
		Description: "Lines run strictly one after another, in order. An answer that is JSON is printed compacted; a text answer is {\"text\": \"...\"};\n" +
			"an error is {\"error\": \"...\"}, the next line still runs, and the exit is 1 when any line failed.\n" +
			"Example: echo '{\"prefixes\": [\"now/\"]}' | chatlog call kv_read",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "list", Usage: "print each tool as name<TAB>description and exit"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.NArg() > 1 {
				return fmt.Errorf("chatlog call [TOOL]: %d arguments given", cmd.NArg())
			}
			tools := mcpserver.Tools(mcpserver.ToolsIn{Client: api.NewClient(socketPath(cmd)), Version: version})
			w := cmd.Root().Writer
			if cmd.Bool("list") {
				for _, l := range mcpserver.List(tools) {
					if _, err := fmt.Fprintln(w, l); err != nil {
						return err
					}
				}
				return nil
			}
			var r io.Reader = os.Stdin
			if cmd.Root().Reader != nil {
				r = cmd.Root().Reader
			}
			out, err := mcpserver.CallLines(mcpserver.CallLinesIn{Ctx: ctx, Tools: tools, Tool: cmd.Args().First(), In: r, Out: w})
			if err != nil {
				return fmt.Errorf("chatlog call: %w", err)
			}
			if out.Failed > 0 {
				return cli.Exit(fmt.Sprintf("chatlog call: %d of %d lines failed", out.Failed, out.Lines), 1)
			}
			return nil
		},
	}
}
